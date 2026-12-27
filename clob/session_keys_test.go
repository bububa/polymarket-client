package clob

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/relayer"
)

func TestSessionKeyAuthorizeRevokeAndList(t *testing.T) {
	t.Parallel()

	signer := testKey()
	wallet, err := DeriveBeaconDepositWalletAddress(signer.Address(), PolygonChainID)
	if err != nil {
		t.Fatal(err)
	}
	depositWallet := wallet.Hex()
	sessionAddr := "0x2222222222222222222222222222222222222222"

	relSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/account/transactions/params":
			_, _ = w.Write([]byte(`{"address":"0xrelayer","nonce":"12"}`))
		case "/v1/session-signers/authorizations":
			var req relayer.AuthorizeSessionSignerRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.Nonce != "12" || req.Signature == "" || len(req.Scopes) != 2 {
				t.Fatalf("unexpected authorize req: %+v", req)
			}
			_, _ = w.Write([]byte(`{"operationId":"op-a","status":"SUBMITTED","transactionId":"tx-a"}`))
		case "/v1/session-signers/revocations":
			var req relayer.RevokeSessionSignerRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.Nonce != "13" || req.Signature == "" {
				t.Fatalf("unexpected revoke req: %+v", req)
			}
			_, _ = w.Write([]byte(`{"fenced":true,"operationId":"op-r","status":"SUBMITTED","transactionId":"tx-r"}`))
		default:
			t.Fatalf("unexpected relayer path: %s", r.URL.Path)
		}
	}))
	defer relSrv.Close()

	clobSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/user/session-signers" {
			t.Fatalf("unexpected clob request: %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"wallet":"` + depositWallet + `","signers":[{"address":"` + sessionAddr + `","scopes":["CLOB","COMBOSRFQ"],"valid_until":1800000000}]}`))
	}))
	defer clobSrv.Close()

	relClient := relayer.New(relayer.Config{
		Host:        relSrv.URL,
		Credentials: &relayer.Credentials{APIKey: "rk", Address: signer.Address().Hex()},
	})
	client := NewClient(
		clobSrv.URL,
		WithSigner(signer),
		WithChainID(PolygonChainID),
		WithCredentials(Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}),
		WithRelayerClient(relClient),
	)

	ctx := context.Background()

	// Reject combining ALL with other scopes.
	if err := client.BuildAuthorizeSessionSignerRequest(ctx, &AuthorizeSessionSignerArgs{
		DepositWallet: depositWallet,
		SessionSigner: sessionAddr,
		Scopes:        []SessionKeyScope{SessionKeyScopeAll, SessionKeyScopeCLOB},
		Deadline:      strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10),
	}, &relayer.AuthorizeSessionSignerRequest{}); err == nil {
		t.Fatal("expected error when combining ALL with other scopes")
	}

	// Authorize (fetches WALLET nonce via /v1/account/transactions/params).
	var authOut relayer.SessionSignerOperationResponse
	if err := client.AuthorizeSessionSigner(ctx, "idem-auth", &AuthorizeSessionSignerArgs{
		DepositWallet: depositWallet,
		SessionSigner: sessionAddr,
		Scopes:        []SessionKeyScope{SessionKeyScopeCLOB, SessionKeyScopeCombosRFQ},
		ValidUntil:    strconv.FormatInt(time.Now().Add(SessionKeyDefaultTTL).Unix(), 10),
		Deadline:      strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10),
	}, &authOut); err != nil || authOut.TransactionID != "tx-a" {
		t.Fatalf("AuthorizeSessionSigner = %+v, err=%v", authOut, err)
	}

	// List active session signers via CLOB.
	var listOut SessionSignersResponse
	if err := client.GetSessionSigners(ctx, &listOut); err != nil || len(listOut.Signers) != 1 || listOut.Signers[0].Address != sessionAddr {
		t.Fatalf("GetSessionSigners = %+v, err=%v", listOut, err)
	}

	// Revoke with explicit nonce.
	var revOut relayer.SessionSignerOperationResponse
	if err := client.RevokeSessionSigner(ctx, "idem-rev", &RevokeSessionSignerArgs{
		DepositWallet: depositWallet,
		SessionSigner: sessionAddr,
		Nonce:         "13",
		Deadline:      strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10),
	}, &revOut); err != nil || !revOut.Fenced || revOut.TransactionID != "tx-r" {
		t.Fatalf("RevokeSessionSigner = %+v, err=%v", revOut, err)
	}
}

func TestSessionKeyWindowAndSigningDeadline(t *testing.T) {
	c := NewClient("", WithSigner(testKey()))
	args := AuthorizeSessionSignerArgs{
		DepositWallet: "0x1111111111111111111111111111111111111111",
		SessionSigner: "0x2222222222222222222222222222222222222222",
		ValidUntil:    strconv.FormatInt(time.Now().Add(181*24*time.Hour).Unix(), 10),
		Deadline:      strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10),
		Nonce:         "1",
	}
	var out relayer.AuthorizeSessionSignerRequest
	if err := c.BuildAuthorizeSessionSignerRequest(t.Context(), &args, &out); err == nil {
		t.Fatal("accepted excessive session lifetime")
	}
	deadline := strconv.FormatInt(time.Now().Add(5*time.Second).Unix(), 10)
	if _, err := c.signSessionKeyBatch(testKey().Address(), "1", deadline, []byte{1}); err == nil {
		t.Fatal("signed with insufficient deadline after nonce lookup")
	}
}

func TestSessionSignerListChecksOwnerWallet(t *testing.T) {
	wallet, err := DeriveUupsDepositWalletAddress(testKey().Address(), PolygonChainID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{fmt.Sprintf(`{"wallet":%q,"signers":[]}`, wallet.Hex()), true},
		{fmt.Sprintf(`{"wallet":%q}`, wallet.Hex()), false},
		{`{"wallet":"0x1111111111111111111111111111111111111111","signers":[]}`, false},
		{`{"signers":[]}`, false},
	} {
		client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, tc.body)
		})
		out := SessionSignersResponse{Wallet: "prior"}
		err := client.GetSessionSigners(t.Context(), &out)
		if tc.valid {
			if err != nil || out.Wallet != wallet.Hex() || out.Signers == nil {
				t.Fatalf("UUPS response: %+v %v", out, err)
			}
		} else if err == nil || out.Wallet != "prior" {
			t.Fatalf("invalid response %s: %+v %v", tc.body, out, err)
		}
	}
}
