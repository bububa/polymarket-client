package combo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/relayer"
)

func TestCollateralReturnClientPlanAndSubmit(t *testing.T) {
	const walletAddr = "0x1111111111111111111111111111111111111111"
	var seenPaths []string
	var seenRelayerKey, seenBuilderKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.Method+" "+r.URL.Path)
		seenRelayerKey = r.Header.Get("RELAYER_API_KEY")
		seenBuilderKey = r.Header.Get("POLY_BUILDER_API_KEY")
		switch r.URL.Path {
		case "/v1/collateral-return/plan":
			var req CollateralReturnPlanRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode plan req: %v", err)
			}
			if !strings.EqualFold(req.Wallet, walletAddr) {
				t.Fatalf("wallet = %s, want %s", req.Wallet, walletAddr)
			}
			_, _ = w.Write([]byte(`{
				"plan_hash":"0xabc123",
				"chain_id":137,
				"wallet":"0x1111111111111111111111111111111111111111",
				"block_number":"70000000",
				"starting_pusd":"10.000000",
				"net_pusd_out":"5.500000",
				"final_pusd":"15.500000",
				"operations":[{"kind":"merge_on_condition","condition_id":"0x031111","amount":"5500000"}],
				"operation_count":1,
				"truncated":false,
				"estimated_cost":0.01,
				"required_pusd_input":"0",
				"required_positions":[{"position_id":"100","amount":"5500000"}],
				"position_summary":{"consumed":[{"position_id":"100","amount":"5500000"}],"created":[]},
				"candidate_position_ids":["100"],
				"router_call":{"to":"0x12121212006e4CD160D18e3f00711DA5c3372600","data":"0xdeadbeef"}
			}`))
		case "/v1/collateral-return/submit":
			var req CollateralReturnSubmitRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode submit req: %v", err)
			}
			if req.PlanHash != "0xabc123" || req.Envelope.Type != relayer.NonceTypeWallet {
				t.Fatalf("unexpected submit req: %+v", req)
			}
			_, _ = w.Write([]byte(`{"transactionID":"tx-cr-1","state":"STATE_NEW","transactionHash":"0x9999"}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	client := NewCollateralReturnClient(CollateralReturnConfig{
		Host:               srv.URL,
		RelayerCredentials: &relayer.Credentials{APIKey: "rk-1", Address: walletAddr},
		BuilderCredentials: &relayer.BuilderCredentials{APIKey: "bk-1", Secret: "c2VjcmV0", Passphrase: "bp"},
	})

	var plan CollateralReturnPlanResponse
	if err := client.Plan(context.Background(), walletAddr, &plan); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.PlanHash != "0xabc123" || plan.OperationCount != 1 || plan.Operations[0].Kind != CollateralReturnOpMergeOnCondition {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if plan.RouterCall.Data != "0xdeadbeef" || plan.PositionSummary == nil || len(plan.PositionSummary.Consumed) != 1 {
		t.Fatalf("unexpected routerCall/summary: %+v", plan)
	}

	var submitResp relayer.SubmitTransactionResponse
	err := client.Submit(context.Background(), CollateralReturnSubmitRequest{
		PlanHash: plan.PlanHash,
		Envelope: relayer.SubmitTransactionRequest{
			Type: relayer.NonceTypeWallet,
			From: walletAddr,
			To:   "0x00000000000Fb5C9ADea0298D729A0CB3823Cc07",
		},
	}, &submitResp)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if submitResp.TransactionID != "tx-cr-1" || submitResp.State != "STATE_NEW" {
		t.Fatalf("unexpected submitResp: %+v", submitResp)
	}
	if seenRelayerKey != "rk-1" || seenBuilderKey != "bk-1" {
		t.Fatalf("expected relayer & builder headers, got relayer=%q builder=%q", seenRelayerKey, seenBuilderKey)
	}
	if len(seenPaths) != 2 || seenPaths[0] != "POST /v1/collateral-return/plan" || seenPaths[1] != "POST /v1/collateral-return/submit" {
		t.Fatalf("unexpected paths: %v", seenPaths)
	}

	// Plan works without relayer/builder credentials; Submit still requires them.
	unauthClient := NewCollateralReturnClient(CollateralReturnConfig{Host: srv.URL})
	var unauthPlan CollateralReturnPlanResponse
	if err := unauthClient.Plan(context.Background(), walletAddr, &unauthPlan); err != nil {
		t.Fatalf("unauthenticated Plan failed: %v", err)
	}
	if err := unauthClient.Submit(context.Background(), CollateralReturnSubmitRequest{
		PlanHash: "0xabc123",
		Envelope: relayer.SubmitTransactionRequest{Type: relayer.NonceTypeWallet},
	}, &submitResp); err == nil {
		t.Fatal("expected unauthenticated Submit to fail")
	}
}
