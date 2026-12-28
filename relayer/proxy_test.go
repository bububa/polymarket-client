package relayer

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestEncodeProxyTransactionDataIncludesSelectorAndEncodesTupleOrder(t *testing.T) {
	txs := []ProxyTransaction{
		{
			To:       "0x00000000000000000000000000000000000000aa",
			TypeCode: CallTypeCall,
			Value:    "123",
			Data:     "0x01020304",
		},
		{
			To:       "0x00000000000000000000000000000000000000bb",
			TypeCode: CallTypeDelegateCall,
			Value:    "",
			Data:     "0xdeadbeef",
		},
	}

	got, err := EncodeProxyTransactionData(txs)
	if err != nil {
		t.Fatalf("EncodeProxyTransactionData: %v", err)
	}

	if !strings.HasPrefix(got, proxySubmitTransactionSelector) {
		t.Fatalf("encoded data must start with selector %s, got %s", proxySubmitTransactionSelector, got)
	}

	selectorless := strings.TrimPrefix(got, proxySubmitTransactionSelector)
	if strings.HasPrefix(selectorless, proxySubmitTransactionSelector[2:]) {
		t.Fatalf("encoded data appears to contain duplicate selector prefix: %s", got)
	}

	expected, err := encodeExpectedProxyTransactionDataForTest()
	if err != nil {
		t.Fatalf("encode expected proxy transaction data: %v", err)
	}

	if got != expected {
		t.Fatalf("encoded proxy data mismatch:\n got:  %s\n want: %s", got, expected)
	}
}

func encodeExpectedProxyTransactionDataForTest() (string, error) {
	arrayT, err := abi.NewType("tuple[]", "", []abi.ArgumentMarshaling{
		{Name: "typeCode", Type: "uint8"},
		{Name: "to", Type: "address"},
		{Name: "value", Type: "uint256"},
		{Name: "data", Type: "bytes"},
	})
	if err != nil {
		return "", err
	}

	type expectedProxyTuple struct {
		TypeCode uint8
		To       common.Address
		Value    *big.Int
		Data     []byte
	}

	args := abi.Arguments{{Type: arrayT}}

	encoded, err := args.Pack([]expectedProxyTuple{
		{
			TypeCode: 1,
			To:       common.HexToAddress("0x00000000000000000000000000000000000000aa"),
			Value:    big.NewInt(123),
			Data:     hexutil.MustDecode("0x01020304"),
		},
		{
			TypeCode: 2,
			To:       common.HexToAddress("0x00000000000000000000000000000000000000bb"),
			Value:    big.NewInt(0),
			Data:     hexutil.MustDecode("0xdeadbeef"),
		},
	})
	if err != nil {
		return "", err
	}

	encodedData := hexutil.Encode(encoded)
	return proxySubmitTransactionSelector + encodedData[2:], nil
}

func TestDeriveProxyWalletAddressOfficialVector(t *testing.T) {
	// Official vector from ts-sdk/packages/client/src/wallet.test.ts:30,62-64
	// and builder-relayer-client PROXY_INIT_CODE_HASH.
	gotInitHash := proxyCloneFactoryInitCodeHash(
		common.HexToAddress(proxyFactoryPolygon),
		common.HexToAddress(proxyImplementationPolygon),
	)
	wantInitHash := common.HexToHash("0xd21df8dc65880a8606f09fe0ce3df9b8869287ab0b058be05aa9e8af6330a00b")
	if gotInitHash != wantInitHash {
		t.Fatalf("proxy initCodeHash = %s, want %s", gotInitHash.Hex(), wantInitHash.Hex())
	}

	signer := common.HexToAddress("0x0000000000000000000000000000000000000001")
	got := DeriveProxyWalletAddress(signer)
	want := common.HexToAddress("0x7754536ecd85c00b2e0cf9c1aa679340d8550756")
	if got != want {
		t.Fatalf("DeriveProxyWalletAddress(%s) = %s, want %s", signer.Hex(), got.Hex(), want.Hex())
	}

	// EncodeProxyTransactionData accepts empty Data and rejects >uint256 Value
	if _, err := EncodeProxyTransactionData([]ProxyTransaction{{
		To:       "0x00000000000000000000000000000000000000aa",
		TypeCode: CallTypeCall,
		Value:    "1",
		Data:     "",
	}}); err != nil {
		t.Fatalf("EncodeProxyTransactionData(empty data): %v", err)
	}
	overflow := new(big.Int).Lsh(big.NewInt(1), 256).String()
	if _, err := EncodeProxyTransactionData([]ProxyTransaction{{
		To:       "0x00000000000000000000000000000000000000aa",
		TypeCode: CallTypeCall,
		Value:    overflow,
		Data:     "0x",
	}}); err == nil {
		t.Fatal("expected uint256 overflow error on proxy tx value")
	}

	// Amoy 80002 is supported in relayerContractConfig
	amoyCfg, err := relayerContractConfig(80002)
	if err != nil || amoyCfg.SafeFactory == (common.Address{}) || amoyCfg.SafeMultisend == (common.Address{}) {
		t.Fatalf("relayerContractConfig(80002) = %+v, err=%v", amoyCfg, err)
	}

	// WaitTransaction polls until terminal STATE_CONFIRMED and returns error on STATE_FAILED
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("id") == "tx-invalid" {
			_, _ = w.Write([]byte(`{"transactionID":"tx-invalid","state":"STATE_INVALID"}`))
			return
		}
		if r.URL.Query().Get("id") == "tx-fail" {
			_, _ = w.Write([]byte(`{"transactionID":"tx-fail","state":"STATE_FAILED"}`))
			return
		}
		if calls == 1 {
			_, _ = w.Write([]byte(`{"transactionID":"tx-ok","state":"STATE_NEW"}`))
			return
		}
		_, _ = w.Write([]byte(`{"transactionID":"tx-ok","state":"STATE_CONFIRMED","transactionHash":"0xconfirmed"}`))
	}))
	defer srv.Close()

	rc := New(Config{Host: srv.URL})
	var tx Transaction
	if err := rc.WaitTransaction(context.Background(), "tx-ok", 5*time.Millisecond, &tx); err != nil || tx.State != StateConfirmed || tx.TransactionHash != "0xconfirmed" || calls < 2 {
		t.Fatalf("WaitTransaction(ok) = %+v, calls=%d, err=%v", tx, calls, err)
	}
	if err := rc.WaitTransaction(t.Context(), "tx-invalid", time.Millisecond, &tx); err == nil || tx.State != StateInvalid || tx.TransactionHash != "" {
		t.Fatalf("invalid transaction: %+v %v", tx, err)
	}
	var failTx Transaction
	if err := rc.WaitTransaction(context.Background(), "tx-fail", 5*time.Millisecond, &failTx); err == nil || failTx.State != StateFailed {
		t.Fatalf("WaitTransaction(STATE_FAILED) = %+v, err=%v", failTx, err)
	}
	if err := rc.WaitTransaction(context.Background(), "tx-ok", 5*time.Millisecond, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("WaitTransaction(nil out) = %v, want ErrNilOutput", err)
	}
}

func TestWave41RelayerNotFoundRetryRelayAddressClearAndAutoDerivedProxyWallet(t *testing.T) {
	// 1. WaitTransaction retries when GetTransaction returns [] (ErrTransactionNotFound).
	txCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/transaction":
			txCalls++
			if txCalls == 1 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"transactionID":"tx-eventual","state":"STATE_MINED","transactionHash":"0xmined"}]`))
		case "/v1/account/transactions/params":
			if strings.EqualFold(r.URL.Query().Get("address"), "0x000000000000000000000000000000000000dead") {
				// Simulate omitted relay address in server response.
				_, _ = w.Write([]byte(`{"nonce":"5"}`))
				return
			}
			if strings.EqualFold(r.URL.Query().Get("address"), "0x000000000000000000000000000000000000babe") {
				http.Error(w, `{"error":"unsupported type PROXY"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"address":"0x00000000000000000000000000000000000000ff","nonce":"5"}`))
		case "/relay-payload":
			if strings.EqualFold(r.URL.Query().Get("address"), "0x000000000000000000000000000000000000dead") {
				_, _ = w.Write([]byte(`{"nonce":"5"}`))
				return
			}
			_, _ = w.Write([]byte(`{"address":"0x00000000000000000000000000000000000000ee","nonce":"8"}`))
		default:
			t.Fatalf("unexpected request: %s", r.URL.String())
		}
	}))
	defer srv.Close()

	rc := New(Config{Host: srv.URL})
	var tx Transaction
	if err := rc.WaitTransaction(context.Background(), "tx-eventual", 5*time.Millisecond, &tx); err != nil || tx.State != StateMined || txCalls < 2 {
		t.Fatalf("WaitTransaction(eventual) = %+v, calls=%d, err=%v", tx, txCalls, err)
	}

	// 2. Omitted server address in GetAccountTransactionParams must clear out.Address instead of keeping EOA from.
	paramsOut := NonceResponse{Address: "0x000000000000000000000000000000000000dead"}
	if err := rc.GetAccountTransactionParams(context.Background(), &paramsOut, NonceTypeProxy); err != nil {
		t.Fatalf("GetAccountTransactionParams: %v", err)
	}
	if paramsOut.Address != "" {
		t.Fatalf("expected out.Address cleared when server omits address, got %q", paramsOut.Address)
	}

	// 3. ProxySubmitTransactionRequest auto-derives ProxyWallet when omitted and rejects omitted relay address.
	signer, err := polyauth.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	var submitReq SubmitTransactionRequest
	err = rc.ProxySubmitTransactionRequest(context.Background(), signer, &ProxySubmitTransactionArgs{
		Data: "0x1234",
	}, &submitReq)
	if err != nil {
		t.Fatalf("ProxySubmitTransactionRequest(auto-derived proxy): %v", err)
	}
	wantProxy := DeriveProxyWalletAddress(signer.Address()).Hex()
	if submitReq.ProxyWallet != wantProxy {
		t.Fatalf("auto-derived ProxyWallet = %q, want %q", submitReq.ProxyWallet, wantProxy)
	}
	if err := rc.ProxySubmitTransactionRequest(context.Background(), signer, &ProxySubmitTransactionArgs{
		From: "0x000000000000000000000000000000000000dead",
		Data: "0x1234",
	}, &submitReq); err == nil {
		t.Fatal("expected error when relay payload omits relay address")
	}

	// 4. PROXY falls back to /relay-payload when /v1/account/transactions/params returns HTTP 400.
	if err := rc.ProxySubmitTransactionRequest(context.Background(), signer, &ProxySubmitTransactionArgs{
		From: "0x000000000000000000000000000000000000babe",
		Data: "0x1234",
	}, &submitReq); err != nil {
		t.Fatalf("expected PROXY fallback to /relay-payload on HTTP 400, got: %v", err)
	}
	if submitReq.Nonce != "8" {
		t.Fatalf("fallback nonce = %q, want %q", submitReq.Nonce, "8")
	}

	// 5. WalletCreateSubmitTransactionRequest trims whitespace on From and Factory.
	var wcReq SubmitTransactionRequest
	if err := WalletCreateSubmitTransactionRequest(signer, &WalletCreateSubmitTransactionArgs{
		From:     "  " + signer.Address().Hex() + "  ",
		Factory:  "  0x00000000000000000000000000000000000000aa  ",
		Metadata: "m",
	}, &wcReq); err != nil {
		t.Fatalf("WalletCreateSubmitTransactionRequest(trimmed): %v", err)
	}
	if wcReq.To != "0x00000000000000000000000000000000000000AA" || wcReq.Metadata != "m" {
		t.Fatalf("unexpected wallet create req: %+v", wcReq)
	}
}
