package perps

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

func TestCancelOrdersWithRetry(t *testing.T) {
	t.Parallel()
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	const first = `[{"status":"ok","oid":1},{"status":"err","oid":2,"error":"order_in_flight"},{"status":"err","oid":3,"error":"order_already_terminal"}]`
	const stillInFlight = `[{"status":"err","oid":2,"error":"order_in_flight"}]`
	for _, tc := range []struct {
		name        string
		acks        []string
		want        []string
		maxAttempts int
		maxElapsed  time.Duration
		wantUnknown bool
		stopWaiting bool
	}{
		{
			name: "retry only the transient rejection and keep positions",
			acks: []string{first, `[{"status":"ok","oid":2}]`},
			want: []string{"ok", "ok", "order_already_terminal"},
		},
		{
			name: "attempt budget exhausted",
			acks: []string{first, stillInFlight}, maxAttempts: 2,
			want: []string{"ok", "order_in_flight", "order_already_terminal"},
		},
		{
			name: "elapsed budget exhausted",
			acks: []string{first}, maxElapsed: time.Nanosecond,
			want: []string{"ok", "order_in_flight", "order_already_terminal"},
		},
		{
			name: "unknown row is not retried",
			acks: []string{`[{"status":"ok","oid":1},{"status":"err","oid":2,"error":"internal_error"},{"status":"err","oid":3,"error":"order_already_terminal"}]`},
			want: []string{"ok", "internal_error", "order_already_terminal"},
		},
		{
			name: "follow-up acknowledgement lost",
			acks: []string{first, ""}, wantUnknown: true,
		},
		{
			name: "context canceled during retry backoff",
			acks: []string{first}, stopWaiting: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls int
			var firstSignature string
			client := New(Config{HTTPClient: &http.Client{Transport: tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodDelete, tradeOrdersPath, false, "")
				if calls >= len(tc.acks) {
					t.Error("unexpected cancellation retry")
					return nil, io.ErrUnexpectedEOF
				}
				ack := tc.acks[calls]
				calls++
				var body struct {
					Operation struct {
						Args []uint64 `json:"args,omitempty"`
					} `json:"op,omitzero"`
					Signature string `json:"sig,omitempty"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode signed cancellation: %v", err)
					return nil, err
				}
				wantIDs := []uint64{2}
				if calls == 1 {
					wantIDs = []uint64{1, 2, 3}
					firstSignature = body.Signature
				} else if body.Signature == firstSignature {
					t.Error("retry replayed the original signed request")
				}
				if body.Signature == "" || !slices.Equal(body.Operation.Args, wantIDs) {
					t.Errorf("attempt %d = %v; want signed cancellation of %v", calls, body.Operation.Args, wantIDs)
				}
				if ack == "" {
					return nil, io.ErrUnexpectedEOF
				}
				return jsonTestResponse(http.StatusOK, ack), nil
			})}})
			submit := client.SubmitTrade
			if tc.stopWaiting {
				submit = func(ctx context.Context, trade *SignedTrade, out *TradeReceipt) error {
					err := client.SubmitTrade(ctx, trade, out)
					cancel()
					return err
				}
			}
			out := TradeReceipt{Results: []TradeResult{{Ref: "prior"}}}
			err := CancelOrdersWithRetry(ctx, submit, CancelOrders{1, 2, 3}, &CancelRetryOptions{
				TradeOptions: TradeOptions{Signer: signer}, MaxAttempts: tc.maxAttempts, MaxElapsed: tc.maxElapsed,
			}, &out)
			if calls != len(tc.acks) {
				t.Fatalf("attempts = %d, want %d; err = %v", calls, len(tc.acks), err)
			}
			if tc.wantUnknown || tc.stopWaiting {
				retry, ok := errors.AsType[*CancelRetryError](err)
				if !ok || errors.Is(err, ErrTradeResultUnknown) != tc.wantUnknown ||
					errors.Is(err, context.Canceled) != tc.stopWaiting ||
					len(out.Results) != 1 || out.Results[0].Ref != "prior" {
					t.Fatalf("retry failure = %+v, %v", out, err)
				}
				if !slices.Equal(retry.PendingIndexes, []int{1}) || len(retry.Results) != 3 ||
					retry.Results[0].Status != "ok" || retry.Results[1].Error != "order_in_flight" ||
					retry.Results[2].Error != "order_already_terminal" {
					t.Fatalf("previous results = %+v, pending = %v", retry.Results, retry.PendingIndexes)
				}
				return
			}
			if err != nil || len(out.Results) != len(tc.want) {
				t.Fatalf("retry results = %+v, %v", out, err)
			}
			for i, result := range out.Results {
				if result.OrderID == nil || *result.OrderID != uint64(i+1) ||
					(result.Status != tc.want[i] && result.Error != tc.want[i]) ||
					result.OutcomeUnknown != (tc.want[i] == "internal_error") {
					t.Errorf("result %d = %+v, want %s", i, result, tc.want[i])
				}
			}
		})
	}
}

func TestCancelRetryBudgetCoversSigningButNotAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name            string
		retrySignDelay  time.Duration
		retryAckDelay   time.Duration
		wantSubmissions int
		wantStatus      string
	}{
		{name: "signing finishes after the budget", retrySignDelay: time.Second, wantSubmissions: 1, wantStatus: "err"},
		{name: "ack arrives after the budget", retryAckDelay: time.Second, wantSubmissions: 2, wantStatus: "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				key, err := ParsePrivateKey(testKey)
				if err != nil {
					t.Fatal(err)
				}
				signer := &retryTestSigner{Signer: key, retryDelay: tc.retrySignDelay}
				var submissions int
				client := New(Config{HTTPClient: &http.Client{Transport: tradeTestTransport(func(r *http.Request) (*http.Response, error) {
					submissions++
					if _, err := io.Copy(io.Discard, r.Body); err != nil {
						return nil, err
					}
					if submissions == 1 {
						return jsonTestResponse(http.StatusOK, `[{"status":"err","oid":1,"error":"order_in_flight"}]`), nil
					}
					time.Sleep(tc.retryAckDelay)
					if err := r.Context().Err(); err != nil {
						return nil, err
					}
					return jsonTestResponse(http.StatusOK, `[{"status":"ok","oid":1}]`), nil
				})}})
				var out TradeReceipt
				err = CancelOrdersWithRetry(t.Context(), client.SubmitTrade, CancelOrders{1}, &CancelRetryOptions{
					TradeOptions: TradeOptions{Signer: signer}, MaxElapsed: 400 * time.Millisecond,
				}, &out)
				if err != nil || signer.calls != 2 || submissions != tc.wantSubmissions || len(out.Results) != 1 ||
					out.Results[0].Status != tc.wantStatus {
					t.Fatalf("signatures = %d, submissions = %d, receipt = %+v, err = %v", signer.calls, submissions, out, err)
				}
				if tc.wantStatus == "err" && out.Results[0].Error != "order_in_flight" {
					t.Fatalf("last confirmed result = %+v", out.Results[0])
				}
			})
		})
	}
}

func TestCancelRetryExpiresWhileWaitingForHTTPConnection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	holdStarted := make(chan struct{})
	holdDone := make(chan struct{})
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hold":
			close(holdStarted)
			<-holdDone
		case tradeOrdersPath:
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				return
			}
			if writes.Add(1) != 1 {
				t.Error("cancel retry reached the server after waiting for a connection")
			}
			_, _ = io.WriteString(w, `[{"status":"err","oid":1,"error":"order_in_flight"}]`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}
	}))
	defer server.Close()
	defer close(holdDone)
	transport := &http.Transport{MaxConnsPerHost: 1}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{Transport: transport}
	client := New(Config{Host: server.URL, HTTPClient: httpClient})
	var attempts int
	var waitingForConnection atomic.Bool
	submit := func(ctx context.Context, trade *SignedTrade, out *TradeReceipt) error {
		attempts++
		if attempts > 1 {
			ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
				GetConn: func(string) { waitingForConnection.Store(true) },
			})
			return client.SubmitTrade(ctx, trade, out)
		}
		if err := client.SubmitTrade(ctx, trade, out); err != nil {
			return err
		}
		go func() {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/hold", nil)
			if err != nil {
				t.Error(err)
				return
			}
			resp, err := httpClient.Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		select {
		case <-holdStarted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var out TradeReceipt
	err = CancelOrdersWithRetry(ctx, submit, CancelOrders{1}, &CancelRetryOptions{
		TradeOptions: TradeOptions{Signer: signer}, MaxAttempts: 2, MaxElapsed: time.Second,
	}, &out)
	if err != nil || !waitingForConnection.Load() || writes.Load() != 1 || len(out.Results) != 1 ||
		out.Results[0].Error != "order_in_flight" {
		t.Fatalf("queued retry: err = %v, waited = %t, writes = %d, receipt = %+v",
			err, waitingForConnection.Load(), writes.Load(), out)
	}
}

type retryTestSigner struct {
	Signer
	retryDelay time.Duration
	calls      int
}

func (s *retryTestSigner) SignTypedData(ctx context.Context, data *apitypes.TypedData) (string, error) {
	s.calls++
	if s.calls > 1 {
		// A signer can ignore cancellation and still return a signature.
		time.Sleep(s.retryDelay)
	}
	return s.Signer.SignTypedData(context.WithoutCancel(ctx), data)
}
