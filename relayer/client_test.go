package relayer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRelayerDocumentedEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/transaction":
			if r.URL.Query().Get("id") != "tx-1" {
				t.Fatalf("transaction query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"transactionID":"tx-1","proxyAddress":"0xproxy","data":"0x01","value":"","signature":"0xsig","type":"SAFE","owner":"0xowner"}]`))
		case "/transactions":
			_, _ = w.Write([]byte(`[]`))
		case "/nonce":
			if r.URL.Query().Get("address") != "0xabc" || r.URL.Query().Get("type") != "SAFE" {
				t.Fatalf("nonce query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"nonce":"31"}`))
		case "/relay-payload":
			if r.URL.Query().Get("address") != "0xabc" || r.URL.Query().Get("type") != "PROXY" {
				t.Fatalf("relay-payload query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"address":"0xrelayer","nonce":"32"}`))
		case "/deployed":
			addr := r.URL.Query().Get("address")
			typ := r.URL.Query().Get("type")
			if addr == "0xsafe" && typ == "" {
				_, _ = w.Write([]byte(`{"deployed":true}`))
			} else if addr == "0xwallet" && typ == "WALLET" {
				_, _ = w.Write([]byte(`{"deployed":false}`))
			} else {
				t.Fatalf("deployed query = %s", r.URL.RawQuery)
			}
		case "/relayer/api/keys":
			_, _ = w.Write([]byte(`[{"apiKey":"key-1","address":"0xabc","createdAt":"2026-02-24T18:20:11.237485Z","updatedAt":"2026-02-24T18:20:11.237485Z"}]`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	tx := Transaction{TransactionID: "tx-1"}
	if err := client.GetTransaction(context.Background(), &tx); err != nil {
		t.Fatal(err)
	}
	if tx.TransactionID != "tx-1" || tx.ProxyAddress != "0xproxy" || tx.Data != "0x01" || tx.Type != "SAFE" {
		t.Fatalf("unexpected transaction: %+v", tx)
	}
	if _, err := client.GetRecentTransactions(context.Background()); err != nil {
		t.Fatal(err)
	}
	nonce := NonceResponse{Address: "0xabc"}
	if err := client.GetNonce(context.Background(), &nonce, NonceTypeSafe); err != nil {
		t.Fatal(err)
	}
	payload := NonceResponse{Address: "0xabc"}
	if err := client.GetRelayPayload(context.Background(), &payload, NonceTypeProxy); err != nil {
		t.Fatal(err)
	}
	deployed := SafeDeployedResponse{Address: "0xsafe"}
	if err := client.IsSafeDeployed(context.Background(), &deployed); err != nil {
		t.Fatal(err)
	}
	if !deployed.Deployed {
		t.Fatalf("expected deployed=true")
	}
	walletDeployed := SafeDeployedResponse{Address: "0xwallet"}
	if err := client.IsDeployed(context.Background(), &walletDeployed, NonceTypeWallet); err != nil {
		t.Fatal(err)
	}
	if walletDeployed.Deployed {
		t.Fatalf("expected wallet deployed=false")
	}
	if err := client.IsDeployed(context.Background(), &walletDeployed, NonceTypeProxy); err == nil {
		t.Fatalf("expected error for unsupported wallet type PROXY")
	}
	keys, err := client.GetAPIKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Key != "key-1" || keys[0].UpdatedAt.IsZero() {
		t.Fatalf("unexpected keys: %+v", keys)
	}

	// On HTTP failure, GetNonce preserves caller's out.Address instead of wiping it before I/O.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"boom"}`, http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	failClient := New(Config{Host: failSrv.URL})
	keep := NonceResponse{Address: "0xkeep"}
	if err := failClient.GetNonce(context.Background(), &keep, NonceTypeSafe); err == nil {
		t.Fatal("expected error from failing server")
	}
	if keep.Address != "0xkeep" {
		t.Fatalf("GetNonce wiped out.Address on failure: got %q, want 0xkeep", keep.Address)
	}
}

func TestSubmitTransactionRequiresTrackingReceipt(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", `{"transactionID":"a"}`, `{"transactionID":" ","state":"STATE_NEW"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if raw == "" {
				w.WriteHeader(204)
				return
			}
			_, _ = fmt.Fprint(w, raw)
		}))
		t.Cleanup(server.Close)
		c := New(Config{Host: server.URL, Credentials: &Credentials{APIKey: "key", Address: "0x1111111111111111111111111111111111111111"}})
		out := SubmitTransactionResponse{TransactionID: "old"}
		if err := c.SubmitTransaction(t.Context(), &SubmitTransactionRequest{}, &out); !errors.Is(err, ErrSubmissionUnknown) || out.TransactionID != "old" {
			t.Fatalf("%s: %+v %v", raw, out, err)
		}
	}
}

func TestTransactionLookupRequiresUniqueMatch(t *testing.T) {
	for _, body := range []string{`{"transactionID":"B"}`, `{"state":"STATE_MINED"}`, `[{"transactionID":"B","state":"STATE_CONFIRMED"}]`, `[{"transactionID":"A"},{"transactionID":"A"}]`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) }))
		c := New(Config{Host: srv.URL})
		out := Transaction{TransactionID: "old"}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := c.WaitTransaction(ctx, "A", time.Millisecond, &out)
		cancel()
		srv.Close()
		if err == nil || errors.Is(err, context.DeadlineExceeded) || out.TransactionID != "old" {
			t.Fatalf("%s %+v %v", body, out, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/transaction" {
			_, _ = fmt.Fprint(w, `[{"transactionID":"B"},{"transactionID":"A","state":"STATE_MINED"}]`)
			return
		}
		_, _ = fmt.Fprint(w, `{"transaction_id":"B","state":"STATE_CONFIRMED"}`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	tx := Transaction{TransactionID: "A"}
	if err := c.GetTransaction(t.Context(), &tx); err != nil || tx.State != StateMined {
		t.Fatal(err, tx)
	}
	if err := c.GetAccountTransaction(t.Context(), "A", &AccountTransactionStatus{}); err == nil {
		t.Fatal("accepted different account transaction")
	}
}

func TestSessionReceiptsAndTimeout(t *testing.T) {
	c := New(Config{})
	h := c.sessionHTTP.HTTPClient
	if h.Timeout != 5*time.Minute || h.Transport.(*http.Transport).ResponseHeaderTimeout != h.Timeout || c.http.HTTPClient.Timeout != 15*time.Second {
		t.Fatal("session timeout")
	}
	custom := &http.Client{Timeout: time.Second}
	if New(Config{HTTPClient: custom}).sessionHTTP.HTTPClient != custom {
		t.Fatal("replaced caller transport")
	}
	for _, body := range []string{"", "{", `{"transactionId":"t"}`, `{"status":"FAILED"}`, `{"transactionId":"t","status":"bogus"}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if body == "" {
				w.WriteHeader(204)
				return
			}
			_, _ = fmt.Fprint(w, body)
		}))
		c := New(Config{Host: srv.URL})
		out := SessionSignerOperationResponse{TransactionID: "old"}
		authErr := c.AuthorizeSessionSigner(t.Context(), "auth", &AuthorizeSessionSignerRequest{}, &out)
		revokeErr := c.RevokeSessionSigner(t.Context(), "rev", &RevokeSessionSignerRequest{}, &out)
		srv.Close()
		if !errors.Is(authErr, ErrSubmissionUnknown) || !errors.Is(revokeErr, ErrSubmissionUnknown) || out.TransactionID != "old" {
			t.Fatalf("%q %v %v %+v", body, authErr, revokeErr, out)
		}
	}
}

func TestWaitAccountConfirmation(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == 1 {
			_, _ = fmt.Fprint(w, `{"transaction_id":"id","state":"STATE_MINED"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"transaction_id":"id","state":"STATE_CONFIRMED"}`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	out := AccountTransactionStatus{TransactionID: "id", TransactionHash: "0x" + strings.Repeat("aa", 32)}
	if err := c.WaitAccountTransaction(t.Context(), time.Millisecond, &out); err != nil || out.State != StateConfirmed || reads.Load() != 2 {
		t.Fatal(err, out)
	}
	out = AccountTransactionStatus{TransactionID: "id"}
	if err := c.WaitAccountTransaction(t.Context(), time.Millisecond, &out); err == nil || out.State != "" {
		t.Fatal("accepted confirmation without hash")
	}
}

func TestInvalidAccountReceipts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = fmt.Fprint(w, `{"transaction_id":"id","state":"STATE_CONFIRMED","transaction_hash":"bad"}`)
			return
		}
		w.Header().Set("Content-Length", "100")
		_, _ = fmt.Fprint(w, `{"transactionId":"id"`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	var tx AccountTransactionStatus
	if err := c.GetAccountTransaction(t.Context(), "id", &tx); err == nil || tx.TransactionID != "" {
		t.Fatal(err, tx)
	}
	out := SessionSignerOperationResponse{TransactionID: "old", Status: "bogus"}
	for _, err := range []error{out.ValidateAuthorization(), out.ValidateRevocation()} {
		if !errors.Is(err, ErrSubmissionUnknown) {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		c.AuthorizeSessionSigner(t.Context(), "auth", &AuthorizeSessionSignerRequest{}, &out),
		c.RevokeSessionSigner(t.Context(), "rev", &RevokeSessionSignerRequest{}, &out),
		c.SubmitTransaction(t.Context(), &SubmitTransactionRequest{}, &SubmitTransactionResponse{}),
	} {
		if !errors.Is(err, ErrSubmissionUnknown) || !errors.Is(err, io.ErrUnexpectedEOF) || out.TransactionID != "old" {
			t.Fatal(err, out)
		}
	}
}
