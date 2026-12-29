package combo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
)

func TestExecutePlanWalletBranches(t *testing.T) {
	signer, err := clob.ParsePrivateKey("0x" + strings.Repeat("01", 32))
	if err != nil {
		t.Fatal(err)
	}
	const chain = clob.PolygonChainID
	wallet, err := clob.DeriveDepositWalletAddress(signer.Address(), chain)
	if err != nil {
		t.Fatal(err)
	}
	safe, err := relayer.DeriveSafeAddress(signer.Address(), chain)
	if err != nil {
		t.Fatal(err)
	}
	proxy := relayer.DeriveProxyWalletAddress(signer.Address())
	calls := []CollateralReturnRouterCall{{To: clob.ContractAddressRouter, Data: "0xdeadbeef"}, {To: clob.ContractAddressRouter, Data: "0x01020304"}}
	var reads, writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/account/transactions/params":
			reads.Add(1)
			_, _ = fmt.Fprint(w, `{"nonce":"42","address":"0x1111111111111111111111111111111111111111"}`)
		case "/v1/positions/plan/submit", "/v1/collateral-return/submit":
			writes.Add(1)
			var req DirectionalPlanSubmitRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			env := req.Envelope
			if r.Header.Get("RELAYER_API_KEY") != "key" || env.Signature == "" || env.Nonce != "42" || req.PlanHash != "0x1234" {
				t.Errorf("invalid envelope %+v", env)
			}
			if r.URL.Path == "/v1/collateral-return/submit" {
				if req.Scope != "" || env.Type != relayer.NonceTypeProxy || !strings.Contains(env.Data, "deadbeef") {
					t.Errorf("proxy %+v", req)
				}
			} else if req.Scope != CollateralReturnScopeDirectional {
				t.Error(req.Scope)
			} else if env.Type == relayer.NonceTypeWallet {
				if env.SignatureParams != nil || env.DepositWalletParams == nil || len(env.DepositWalletParams.Calls) != 2 || env.DepositWalletParams.Calls[0].Data != calls[0].Data || env.DepositWalletParams.Calls[1].Data != calls[1].Data {
					t.Errorf("wallet %+v", env)
				}
			} else if env.Type != relayer.NonceTypeSafe || !strings.EqualFold(env.To, clob.ContractAddressSafeMultisendCallOnly) || !strings.Contains(env.Data, "deadbeef") || strings.Index(env.Data, "01020304") < strings.Index(env.Data, "deadbeef") {
				t.Errorf("safe %+v", env)
			}
			_, _ = fmt.Fprint(w, `{"transactionID":"id","state":"STATE_NEW"}`)
		default:
			t.Errorf("unexpected path %s", r.URL)
		}
	}))
	defer srv.Close()
	c := NewCollateralReturnClient(CollateralReturnConfig{Host: srv.URL, RelayerCredentials: &relayer.Credentials{APIKey: "key", Address: signer.Address().Hex()}})
	args := ExecutePlanArgs{Signer: signer, ChainID: chain, Relayer: relayer.New(relayer.Config{Host: srv.URL})}
	for _, account := range []struct {
		wallet common.Address
		kind   relayer.NonceType
	}{{wallet, relayer.NonceTypeWallet}, {safe, relayer.NonceTypeSafe}, {proxy, relayer.NonceTypeProxy}} {
		args.Wallet, args.WalletType = account.wallet, account.kind
		if account.wallet == proxy {
			args.Directional = nil
			args.Plan = &CollateralReturnPlanResponse{Wallet: proxy.Hex(), ChainID: chain, PlanHash: "0x1234", RouterCall: calls[0]}
		} else {
			args.Directional = &DirectionalPlanResponse{Wallet: account.wallet.Hex(), ChainID: chain, Scope: CollateralReturnScopeDirectional, PlanHash: "0x1234", RouterCalls: calls}
		}
		out := relayer.SubmitTransactionResponse{TransactionID: "old"}
		if err := c.ExecutePlan(t.Context(), &args, &out); err != nil || out.TransactionID != "id" {
			t.Fatalf("%s: %v %+v", account.kind, err, out)
		}
	}
	for _, mutate := range []func(*ExecutePlanArgs){
		func(a *ExecutePlanArgs) { a.Plan = nil }, func(a *ExecutePlanArgs) { a.ChainID++ },
		func(a *ExecutePlanArgs) { a.Wallet = wallet }, func(a *ExecutePlanArgs) { a.Plan.RouterCall.To = wallet.Hex() },
		func(a *ExecutePlanArgs) { a.Plan.PlanHash = "" }, func(a *ExecutePlanArgs) { a.Plan.RouterCall.Data = "0x0" },
		func(a *ExecutePlanArgs) {
			a.Plan = nil
			a.WalletType = relayer.NonceTypeWallet
			a.SessionSigner = true
			a.Directional = &DirectionalPlanResponse{PlanHash: "0x1234", ChainID: chain, Wallet: proxy.Hex(), Scope: CollateralReturnScopeDirectionalSplit, RouterCalls: calls}
		},
	} {
		bad := args
		plan := *args.Plan
		bad.Plan = &plan
		mutate(&bad)
		if err := c.ExecutePlan(t.Context(), &bad, &relayer.SubmitTransactionResponse{}); err == nil {
			t.Fatal("accepted invalid plan")
		}
	}
	if reads.Load() != 3 || writes.Load() != 3 {
		t.Fatalf("reads=%d writes=%d", reads.Load(), writes.Load())
	}
}

func TestWaitForComboFillOnlyPolls(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/builder/rfq/requests/id" {
			t.Error(r.URL)
		}
		switch reads.Add(1) - 1 {
		case 0:
			_, _ = fmt.Fprint(w, `{"rfq_id":"id","status":"AWAITING_MAKER_CONFIRMATION"}`)
		case 1:
			_, _ = fmt.Fprint(w, `{"rfq_id":"id","status":"MATCHED"}`)
		case 2:
			_, _ = fmt.Fprint(w, `{"rfq_id":"id","status":"CONFIRMED","tx_hash":"0xabababababababababababababababababababababababababababababababab"}`)
		case 3:
			_, _ = fmt.Fprint(w, `{"rfq_id":"id","status":"FAILED"}`)
		case 4:
			_, _ = fmt.Fprint(w, `{"rfq_id":"id","status":"FILLED"}`)
		default:
			_, _ = fmt.Fprint(w, `{"rfq_id":"id","status":"RETRYING"}`)
		}
	}))
	defer srv.Close()
	c := NewBuilderRFQClient(BuilderRFQConfig{Host: srv.URL, Credentials: &clob.Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}, AuthAddress: "0x" + strings.Repeat("1", 40)})
	var out BuilderRFQStatusResponse
	if err := c.WaitForComboFill(t.Context(), "id", time.Millisecond, &out); err != nil || out.TxHash != "0xabababababababababababababababababababababababababababababababab" {
		t.Fatalf("%v %+v", err, out)
	}
	if err := c.WaitForComboFill(t.Context(), "id", 0, &out); err != nil || out.Status != "FAILED" || out.TxHash != "" {
		t.Fatalf("%v %+v", err, out)
	}
	if err := c.WaitForComboFill(t.Context(), "id", 0, &out); err == nil {
		t.Fatal("missing tx_hash")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := c.WaitForComboFill(ctx, "id", time.Second, &out); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
