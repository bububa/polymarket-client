package relayer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/internal/polyauth"
)

func TestSafeSubmitTransactionRequestGoldenVector(t *testing.T) {
	// Official golden vector from Polymarket/builder-relayer-client/tests/signatures/index.test.ts:37-136
	const (
		privateKey      = "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
		expectedAddress = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
		usdc            = "0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"
		approveCalldata = "0x095ea7b30000000000000000000000004d97dcd97ec945f40cf65f87097ace5ea0476045ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
		expectedSig     = "0xf368488355b0566e99eff3bccc35e98b77d8f3a6e6866176188488c34f0305b07e4a4c600c7a1592e4ac1e96b5887ebff2cb26987a3ad501006b39944df098c21f"
	)

	signer, err := polyauth.ParsePrivateKey(privateKey)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	if !strings.EqualFold(signer.Address().Hex(), expectedAddress) {
		t.Fatalf("address = %s, want %s", signer.Address().Hex(), expectedAddress)
	}

	var seenPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		if r.URL.Path != "/v1/account/transactions/params" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"address":"0xae700edfd9ab986395f3999fe11177b9903a52f1","nonce":"0"}`))
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	var out SubmitTransactionRequest
	err = client.SafeSubmitTransactionRequest(context.Background(), signer, &SafeSubmitTransactionArgs{
		From:    expectedAddress,
		ChainID: 137,
		Transactions: []SafeTransaction{
			{
				To:        usdc,
				Operation: OperationCall,
				Value:     "0",
				Data:      approveCalldata,
			},
		},
	}, &out)
	if err != nil {
		t.Fatalf("SafeSubmitTransactionRequest: %v", err)
	}
	if seenPath != "/v1/account/transactions/params" {
		t.Fatalf("path = %s, want /v1/account/transactions/params", seenPath)
	}
	if out.Signature != expectedSig {
		t.Fatalf("Safe signature =\n  %s\nwant:\n  %s", out.Signature, expectedSig)
	}
}

func TestGetExecuteParamsFallsBackToRelayPayloadOn404(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/v1/account/transactions/params":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		case "/relay-payload":
			_, _ = w.Write([]byte(`{"address":"0xae700edfd9ab986395f3999fe11177b9903a52f1","nonce":"9"}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	out := NonceResponse{Address: "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"}
	if err := client.getExecuteParams(context.Background(), &out, NonceTypeProxy); err != nil {
		t.Fatalf("getExecuteParams fallback failed: %v", err)
	}
	if out.Nonce != "9" || len(paths) != 2 || paths[0] != "/v1/account/transactions/params" || paths[1] != "/relay-payload" {
		t.Fatalf("unexpected fallback result: out=%+v paths=%v", out, paths)
	}
}

func TestSafeAndProxyRejectNilRequestArgs(t *testing.T) {
	signer, err := polyauth.ParsePrivateKey("0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	if err != nil {
		t.Fatal(err)
	}
	client := New(Config{Host: "https://example.invalid"})
	var out SubmitTransactionRequest
	if err := client.SafeSubmitTransactionRequest(context.Background(), signer, nil, &out); err == nil {
		t.Fatal("expected error for nil SafeSubmitTransactionArgs")
	}
	if err := client.ProxySubmitTransactionRequest(context.Background(), signer, nil, &out); err == nil {
		t.Fatal("expected error for nil ProxySubmitTransactionArgs")
	}
}

func TestGetAPIKeysDoesNotSendBuilderHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("POLY_BUILDER_API_KEY") != "" || r.Header.Get("POLY_BUILDER_SIGNATURE") != "" {
			t.Fatalf("unexpected builder headers on /relayer/api/keys: %v", r.Header)
		}
		if r.Header.Get("RELAYER_API_KEY") != "relayer-key" {
			t.Fatalf("missing RELAYER_API_KEY")
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	client := New(Config{
		Host:               srv.URL,
		Credentials:        &Credentials{APIKey: "relayer-key", Address: "0xabc"},
		BuilderCredentials: &BuilderCredentials{APIKey: "bk", Secret: "c2VjcmV0", Passphrase: "bp"},
	})
	if _, err := client.GetAPIKeys(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSafeCreateSubmitTransactionRequestGoldenVector(t *testing.T) {
	// Official golden vector from Polymarket/builder-relayer-client/tests/signatures/index.test.ts:138-169
	const (
		privateKey      = "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
		expectedAddress = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
		expectedSig     = "0xe3e791c24134b7bebe93b4771bd07c7fe7bbe115eeb0bf629ac3b7a435e7ac8d05f979729d873f7d0e16205becf48ee450aa382bc28c65eedcd6454e81d81f921b"
	)

	signer, err := polyauth.ParsePrivateKey(privateKey)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}

	var out SubmitTransactionRequest
	err = SafeCreateSubmitTransactionRequest(signer, &SafeCreateSubmitTransactionArgs{
		From:    expectedAddress,
		ChainID: 137,
	}, &out)
	if err != nil {
		t.Fatalf("SafeCreateSubmitTransactionRequest: %v", err)
	}
	if out.Type != NonceTypeSafeCreate {
		t.Fatalf("type = %q, want %q", out.Type, NonceTypeSafeCreate)
	}
	if out.Data != "0x" {
		t.Fatalf("data = %q, want 0x", out.Data)
	}
	if !strings.EqualFold(out.To, safeFactoryPolygon) {
		t.Fatalf("to = %s, want %s", out.To, safeFactoryPolygon)
	}
	if out.Signature != expectedSig {
		t.Fatalf("SAFE-CREATE signature =\n  %s\nwant:\n  %s", out.Signature, expectedSig)
	}
	if out.SignatureParams == nil || out.SignatureParams.Payment != "0" || !strings.EqualFold(out.SignatureParams.PaymentToken, zeroAddress) || !strings.EqualFold(out.SignatureParams.PaymentReceiver, zeroAddress) {
		t.Fatalf("unexpected signatureParams: %+v", out.SignatureParams)
	}
	if out.ProxyWallet == "" {
		t.Fatal("expected derived proxyWallet address")
	}
}

func TestSafeSubmitTransactionRequestMultisendCallOnlyOverride(t *testing.T) {
	signer, err := polyauth.ParsePrivateKey("0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nonce":"9"}`))
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	var out SubmitTransactionRequest
	err = client.SafeSubmitTransactionRequest(context.Background(), signer, &SafeSubmitTransactionArgs{
		ChainID:       137,
		SafeMultisend: SafeMultisendCallOnlyPolygon,
		Transactions: []SafeTransaction{
			{To: "0x12121212006e4CD160D18e3f00711DA5c3372600", Operation: OperationCall, Data: "0xdeadbeef", Value: "0"},
			{To: "0x12121212006e4CD160D18e3f00711DA5c3372600", Operation: OperationCall, Data: "0xfeedface", Value: "0"},
		},
	}, &out)
	if err != nil {
		t.Fatalf("SafeSubmitTransactionRequest: %v", err)
	}
	if !strings.EqualFold(out.To, SafeMultisendCallOnlyPolygon) {
		t.Fatalf("To = %s, want %s", out.To, SafeMultisendCallOnlyPolygon)
	}
	if out.SignatureParams == nil || out.SignatureParams.Operation != "1" {
		t.Fatalf("expected DelegateCall operation=1 for MultiSendCallOnly, got %+v", out.SignatureParams)
	}

	if err := client.SafeSubmitTransactionRequest(context.Background(), signer, &SafeSubmitTransactionArgs{
		ChainID:       137,
		SafeMultisend: "not-an-address",
		Transactions: []SafeTransaction{
			{To: "0x12121212006e4CD160D18e3f00711DA5c3372600", Operation: OperationCall, Data: "0xdeadbeef", Value: "0"},
		},
	}, &out); err == nil {
		t.Fatal("expected error for invalid SafeMultisend override")
	}
}
