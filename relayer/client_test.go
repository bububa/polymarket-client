package relayer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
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
			fmt.Fprint(w, raw)
		}))
		t.Cleanup(server.Close)
		c := New(Config{Host: server.URL, Credentials: &Credentials{APIKey: "key", Address: "0x1111111111111111111111111111111111111111"}})
		out := SubmitTransactionResponse{TransactionID: "old"}
		if err := c.SubmitTransaction(t.Context(), &SubmitTransactionRequest{}, &out); !errors.Is(err, ErrSubmissionUnknown) || out.TransactionID != "old" {
			t.Fatalf("%s: %+v %v", raw, out, err)
		}
	}
}
