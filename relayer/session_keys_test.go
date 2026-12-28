package relayer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSessionSignerRelayerEndpoints(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/account/transactions/params":
			if r.URL.Query().Get("address") != "0xowner" || r.URL.Query().Get("type") != "WALLET" {
				t.Fatalf("unexpected params query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"address":"0xrelayer","nonce":"7"}`))
		case "/v1/session-signers/authorizations":
			if r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") != "idem-1" {
				t.Fatalf("unexpected auth request: %s idem=%q", r.Method, r.Header.Get("Idempotency-Key"))
			}
			if r.Header.Get("RELAYER_API_KEY") != "rk" {
				t.Fatalf("missing relayer auth header")
			}
			var body AuthorizeSessionSignerRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.WalletAddress != "0xdw" || body.SessionSignerAddress != "0xsess" || len(body.Scopes) != 2 {
				t.Fatalf("unexpected auth body: %+v", body)
			}
			_, _ = w.Write([]byte(`{"operationId":"op-1","status":"SUBMITTED","transactionHash":"0x1212121212121212121212121212121212121212121212121212121212121212","transactionId":"tid-1"}`))
		case "/v1/session-signers/revocations":
			if r.Method != http.MethodPost || r.Header.Get("Idempotency-Key") != "idem-2" {
				t.Fatalf("unexpected revoke request: %s idem=%q", r.Method, r.Header.Get("Idempotency-Key"))
			}
			_, _ = w.Write([]byte(`{"fenced":true,"operationId":"op-2","status":"FENCED","transactionId":"tid-2"}`))
		case "/v1/account/transactions/tid-1":
			_, _ = w.Write([]byte(`{"transaction_id":"tid-1","transaction_hash":"0x1212121212121212121212121212121212121212121212121212121212121212","state":"STATE_CONFIRMED","error_msg":null}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{
		Host:        srv.URL,
		Credentials: &Credentials{APIKey: "rk", Address: "0xowner"},
	})
	ctx := context.Background()

	nonceOut := NonceResponse{Address: "0xowner"}
	if err := client.GetAccountTransactionParams(ctx, &nonceOut, NonceTypeWallet); err != nil || nonceOut.Nonce.String() != "7" {
		t.Fatalf("GetAccountTransactionParams = %+v, err=%v", nonceOut, err)
	}

	var authResp SessionSignerOperationResponse
	if err := client.AuthorizeSessionSigner(ctx, "idem-1", &AuthorizeSessionSignerRequest{
		WalletAddress:        "0xdw",
		SessionSignerAddress: "0xsess",
		Scopes:               []string{"CLOB", "COMBOSRFQ"},
		ValidUntil:           "1800000000",
		Nonce:                "7",
		Deadline:             "1760000100",
		Signature:            "0xsig",
	}, &authResp); err != nil || authResp.TransactionID != "tid-1" {
		t.Fatalf("AuthorizeSessionSigner = %+v, err=%v", authResp, err)
	}

	var revResp SessionSignerOperationResponse
	if err := client.RevokeSessionSigner(ctx, "idem-2", &RevokeSessionSignerRequest{
		WalletAddress:        "0xdw",
		SessionSignerAddress: "0xsess",
		Nonce:                "8",
		Deadline:             "1760000100",
		Signature:            "0xsig",
	}, &revResp); err != nil || !revResp.Fenced || revResp.TransactionID != "tid-2" {
		t.Fatalf("RevokeSessionSigner = %+v, err=%v", revResp, err)
	}

	var status AccountTransactionStatus
	if err := client.GetAccountTransaction(ctx, "tid-1", &status); err != nil || status.State != "STATE_CONFIRMED" {
		t.Fatalf("GetAccountTransaction = %+v, err=%v", status, err)
	}
}
