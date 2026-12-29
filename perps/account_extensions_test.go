package perps

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestAccountExtensionWritesDistinguishDialFailureFromLostReceipt(t *testing.T) {
	t.Parallel()
	dialFailure := errors.New("fixture connection refused")
	unreachable := &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: dialFailure}
		},
	}
	defer unreachable.CloseIdleConnections()
	beforeSend := New(Config{
		Host: "http://127.0.0.1", HTTPClient: &http.Client{Transport: unreachable}, Credentials: stage4Credentials(),
	})

	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("read write request: %v", err)
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		writes.Add(1)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("close connection before acknowledgement: %v", err)
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()
	afterSend := New(Config{Host: srv.URL, HTTPClient: srv.Client(), Credentials: stage4Credentials()})

	for _, tc := range []struct {
		name  string
		write func(context.Context, *Client, *json.RawMessage) error
	}{
		{"add favorite", func(ctx context.Context, c *Client, out *json.RawMessage) error {
			return c.AddFavorites(ctx, json.RawMessage(`{"instrument_id":0}`), out)
		}},
		{"remove favorite", func(ctx context.Context, c *Client, out *json.RawMessage) error {
			return c.RemoveFavorites(ctx, json.RawMessage(`{"instrument_id":0}`), out)
		}},
		{"claim credit", func(ctx context.Context, c *Client, out *json.RawMessage) error {
			return c.ClaimTradingCredit(ctx, json.RawMessage(`{"campaign_id":"fixture"}`), out)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const prior = `{"prior":true}`
			out := json.RawMessage(prior)
			err := tc.write(t.Context(), beforeSend, &out)
			if !errors.Is(err, dialFailure) || errors.Is(err, ErrAccountWriteResultUnknown) || string(out) != prior {
				t.Fatalf("dial failure changed output or outcome: %s, %v", out, err)
			}
			previousWrites := writes.Load()
			err = tc.write(t.Context(), afterSend, &out)
			if !errors.Is(err, ErrAccountWriteResultUnknown) || !errors.Is(err, io.EOF) ||
				string(out) != prior || writes.Load() != previousWrites+1 {
				t.Fatalf("lost acknowledgement: output = %s, err = %v, request count = %d", out, err, writes.Load()-previousWrites)
			}
		})
	}
}

func TestFavoritesPageAndWrites(t *testing.T) {
	for _, cookieAuth := range []bool{false, true} {
		name := "proxy credentials"
		if cookieAuth {
			name = "session cookie"
		}
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/info/position-snapshots" {
					checkStage4Request(t, r, http.MethodPost, "/v1/info/position-snapshots", false, "")
					if len(r.Cookies()) != 0 {
						t.Error("anonymous position snapshots received a session cookie")
					}
					_, _ = io.WriteString(w, `{"active":[{"instrument_id":0,"status":"not_found"}],"history":[],"history_as_of_at":123}`)
					return
				}
				if cookieAuth {
					cookie, err := r.Cookie("session")
					if err != nil || cookie.Value != "fixture" {
						t.Errorf("session cookie = %v, %v", cookie, err)
					}
				}
				switch r.Method {
				case http.MethodGet:
					checkStage4Request(t, r, http.MethodGet, favoritesPath, !cookieAuth, "cursor=old%2B&limit=1")
					_, _ = io.WriteString(w, `{"data":[{"instrument_id":0,"favorited_at":123,"logo":{"light":"example.svg"}}],"more":true,"cursor":"next"}`)
				case http.MethodPost, http.MethodDelete:
					checkStage4Request(t, r, r.Method, favoritesPath, !cookieAuth, "")
					body, err := io.ReadAll(r.Body)
					if err != nil || string(body) != `{"instrument_id":0}` {
						t.Errorf("favorite write body = %q, %v", body, err)
					}
					if r.Method == http.MethodPost {
						_, _ = io.WriteString(w, `{"status":"ok"}`)
					} else {
						w.WriteHeader(http.StatusNoContent)
					}
				default:
					t.Errorf("unexpected HTTP method %s", r.Method)
				}
			}))
			defer srv.Close()
			cfg := Config{Host: srv.URL, Credentials: stage4Credentials()}
			if cookieAuth {
				origin, err := url.Parse(srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				jar, err := cookiejar.New(nil)
				if err != nil {
					t.Fatal(err)
				}
				jar.SetCookies(origin, []*http.Cookie{{Name: "session", Value: "fixture", Path: "/"}})
				cfg.Credentials = nil
				cfg.HTTPClient = &http.Client{Jar: jar}
			}
			client := New(cfg)
			var page FavoritesPage
			ctx := t.Context()
			var snapshots PositionSnapshots
			params := &PositionSnapshotsParams{Address: testOwner, ActiveInstrumentIDs: []InstrumentID{0}}
			if err := client.GetPositionSnapshots(ctx, params, &snapshots); err != nil || snapshots.HistoryAsOfAt != 123 {
				t.Fatalf("public snapshots = %+v, %v", snapshots, err)
			}
			if err := client.GetFavoritesPage(ctx, &FavoritesParams{Cursor: "old+", Limit: 1}, &page); err != nil ||
				!page.More || page.Cursor != "next" || len(page.Data) != 1 || page.Data[0].InstrumentID != 0 ||
				page.Data[0].FavoritedAt != 123 || page.Data[0].Logo == nil || page.Data[0].Logo.Light != "example.svg" {
				t.Fatalf("favorites page = %+v, %v", page, err)
			}
			if err := client.AddFavorite(ctx, 0); err != nil {
				t.Fatal(err)
			}
			if err := client.RemoveFavorite(ctx, 0); err != nil {
				t.Fatal(err)
			}
			out := json.RawMessage(`{"old":true}`)
			if err := client.RemoveFavorites(ctx, json.RawMessage(`{"instrument_id":0}`), &out); err != nil || out != nil {
				t.Fatalf("raw remove = %s, %v", out, err)
			}
		})
	}
}

func TestFavoritesPageRejectsIncompletePagination(t *testing.T) {
	for _, tc := range []struct {
		name, body string
	}{
		{name: "missing more", body: `{"data":[]}`},
		{name: "missing data", body: `{"more":false}`},
		{name: "missing cursor", body: `{"data":[{"instrument_id":0}],"more":true}`},
		{name: "cursor did not advance", body: `{"data":[],"more":true,"cursor":"old+"}`},
		{name: "null row before advancing cursor", body: `{"data":[null],"more":true,"cursor":"next"}`},
		{name: "empty row before advancing cursor", body: `{"data":[{}],"more":true,"cursor":"next"}`},
		{name: "missing favorite timestamp", body: `{"data":[{"instrument_id":0}],"more":true,"cursor":"next"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkStage4Request(t, r, http.MethodGet, favoritesPath, true, "cursor=old%2B")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client := New(Config{Host: srv.URL, Credentials: stage4Credentials()})
			params := &FavoritesParams{Cursor: "old+"}
			out := FavoritesPage{Cursor: "prior", Data: []Favorite{{InstrumentID: 97}}}
			if err := client.GetFavoritesPage(t.Context(), params, &out); err == nil ||
				out.Cursor != "prior" || len(out.Data) != 1 || out.Data[0].InstrumentID != 97 {
				t.Fatalf("incomplete favorites page = %+v, %v", out, err)
			}
			var raw json.RawMessage
			if err := client.GetFavorites(t.Context(), params, &raw); err != nil || string(raw) != tc.body {
				t.Fatalf("raw favorites = %s, %v", raw, err)
			}
		})
	}
}

func TestFavoriteMissingOrInvalidAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "empty OK"},
		{name: "empty object", body: "{ \n }"},
		{name: "null body", body: "null"},
		{name: "boolean body", body: "true"},
		{name: "array body", body: `[{"status":"err","error":"denied"}]`},
		{name: "missing rejection code", body: `{"status":"err"}`},
		{name: "unexpected status", body: `{"status":"denied"}`},
		{name: "null status", body: `{"status":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkStage4Request(t, r, r.Method, favoritesPath, true, "")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client := New(Config{Host: srv.URL, Credentials: stage4Credentials()})
			out := json.RawMessage(`{"old":true}`)
			err := client.RemoveFavorites(t.Context(), json.RawMessage(`{"instrument_id":0}`), &out)
			if !errors.Is(err, ErrAccountWriteResultUnknown) || string(out) != `{"old":true}` {
				t.Fatalf("uncertain remove = %s, %v", out, err)
			}
			if err := client.AddFavorite(t.Context(), 0); !errors.Is(err, ErrAccountWriteResultUnknown) {
				t.Fatalf("uncertain add: %v", err)
			}
		})
	}
}

func TestTradingCreditClaimRequiresObjectAcknowledgement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		status     int
		valid      bool
	}{
		{name: "boolean acknowledgement", body: "true", status: http.StatusOK},
		{name: "empty object", body: `{}`, status: http.StatusOK},
		{name: "missing acknowledgement", status: http.StatusNoContent},
		{name: "object receipt without status", body: `{"voucher_id":"fixture"}`, status: http.StatusOK, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodPost, "/v1/credit/claim", true, "")
				return jsonTestResponse(tc.status, tc.body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			out := json.RawMessage(`{"prior":true}`)
			err := client.ClaimTradingCredit(t.Context(), json.RawMessage(`{"campaign_id":"fixture"}`), &out)
			if tc.valid {
				if err != nil || string(out) != tc.body {
					t.Fatalf("claim receipt = %s, %v", out, err)
				}
			} else if !errors.Is(err, ErrAccountWriteResultUnknown) || string(out) != `{"prior":true}` {
				t.Fatalf("indeterminate claim changed output: %s, %v", out, err)
			}
		})
	}
}
