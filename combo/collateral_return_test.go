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
	err := client.Submit(context.Background(), &CollateralReturnSubmitRequest{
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
	if err := unauthClient.Submit(context.Background(), &CollateralReturnSubmitRequest{
		PlanHash: "0xabc123",
		Envelope: relayer.SubmitTransactionRequest{Type: relayer.NonceTypeWallet},
	}, &submitResp); err == nil {
		t.Fatal("expected unauthenticated Submit to fail")
	}
}

func TestCollateralReturnDirectionalPlanSplitAndSubmit(t *testing.T) {
	const (
		walletAddr = "0x1111111111111111111111111111111111111111"
		eventHex   = "0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000"
		condHex    = eventHex + "8001"
	)

	var seenRequests []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode %s: %v", r.URL.Path, err)
		}
		body["_path"] = r.URL.Path
		seenRequests = append(seenRequests, body)
		switch r.URL.Path {
		case "/v1/positions/plan":
			if body["operation"] == "split" {
				_, _ = w.Write([]byte(`{
					"plan_hash":"0xsplitplan",
					"chain_id":137,
					"wallet":"0x1111111111111111111111111111111111111111",
					"scope":"directional_split",
					"block_number":"70000010",
					"starting_pusd":"10.000000",
					"net_pusd_out":"-2.500000",
					"final_pusd":"7.500000",
					"operations":[{
						"kind":"split_directional",
						"event_id":"0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000",
						"low_line":1,
						"high_line":3,
						"amount":"2500000",
						"pusd_out":"0",
						"pusd_in":"2500000",
						"source_merge":{
							"transaction_hash":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
							"log_index":4,
							"original_amount":"5000000",
							"outstanding_amount":"2500000"
						}
					}],
					"operation_count":1,
					"truncated":false,
					"estimated_cost":0.02,
					"required_pusd_input":"2.500000",
					"required_positions":[],
					"position_summary":{"consumed":[],"created":[{"position_id":"200","amount":"2500000"}]},
					"candidate_position_ids":["200"],
					"router_calls":[{"to":"0x12121212006e4CD160D18e3f00711DA5c3372600","data":"0xdeadbeef"},{"to":"0x12121212006e4CD160D18e3f00711DA5c3372600","data":"0xfeedface"}]
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"plan_hash":"0xdirplan",
				"chain_id":137,
				"wallet":"0x1111111111111111111111111111111111111111",
				"scope":"directional",
				"block_number":"70000005",
				"starting_pusd":"10.000000",
				"net_pusd_out":"2.000000",
				"final_pusd":"12.000000",
				"operations":[{"kind":"merge_directional","event_id":"0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000","low_line":1,"high_line":4,"amount":"2000000","pusd_out":"2000000"}],
				"operation_count":1,
				"truncated":false,
				"estimated_cost":0.01,
				"required_pusd_input":"0.000000",
				"required_positions":[],
				"position_summary":{"consumed":[],"created":[]},
				"candidate_position_ids":[],
				"router_calls":[{"to":"0x12121212006e4CD160D18e3f00711DA5c3372600","data":"0x12345678"}]
			}`))
		case "/v1/positions/plan/submit":
			_, _ = w.Write([]byte(`{"transactionID":"tx-dir-plan-1","state":"STATE_NEW","transactionHash":"0xbbbb"}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	client := NewCollateralReturnClient(CollateralReturnConfig{
		Host:               srv.URL,
		RelayerCredentials: &relayer.Credentials{APIKey: "rk-1", Address: walletAddr},
	})

	// 1. PlanDirectional
	var dirPlan DirectionalPlanResponse
	if err := client.PlanDirectional(context.Background(), walletAddr, &dirPlan); err != nil {
		t.Fatalf("PlanDirectional: %v", err)
	}
	if dirPlan.Scope != CollateralReturnScopeDirectional || len(dirPlan.Operations) != 1 || dirPlan.Operations[0].Kind != CollateralReturnOpMergeDirectional {
		t.Fatalf("unexpected dirPlan: %+v", dirPlan)
	}
	if dirPlan.Operations[0].LowLine == nil || *dirPlan.Operations[0].LowLine != 1 || dirPlan.Operations[0].HighLine == nil || *dirPlan.Operations[0].HighLine != 4 {
		t.Fatalf("unexpected lines: %+v", dirPlan.Operations[0])
	}

	// 2. PlanDirectionalSplit with ConditionID -> bytes32 event_id & normalized max_pusd_input
	var splitPlan DirectionalPlanResponse
	if err := client.PlanDirectionalSplit(context.Background(), &DirectionalSplitPlanRequest{
		Wallet:      walletAddr,
		MaxSpend:    "2.500",
		ConditionID: condHex,
	}, &splitPlan); err != nil {
		t.Fatalf("PlanDirectionalSplit: %v", err)
	}
	if splitPlan.Scope != CollateralReturnScopeDirectionalSplit || len(splitPlan.RouterCalls) != 2 {
		t.Fatalf("unexpected splitPlan: %+v", splitPlan)
	}
	if splitPlan.Operations[0].SourceMerge == nil || splitPlan.Operations[0].SourceMerge.LogIndex != 4 {
		t.Fatalf("unexpected source_merge: %+v", splitPlan.Operations[0].SourceMerge)
	}
	if seenRequests[1]["max_pusd_input"] != "2.5" || seenRequests[1]["event_id"] != eventHex+"000000" {
		t.Fatalf("unexpected split wire body: %+v", seenRequests[1])
	}

	// 3. SubmitDirectional -> POST /v1/positions/plan/submit
	var submitResp relayer.SubmitTransactionResponse
	err := client.SubmitDirectional(context.Background(), &DirectionalPlanSubmitRequest{
		PlanHash: splitPlan.PlanHash,
		Scope:    splitPlan.Scope,
		Envelope: relayer.SubmitTransactionRequest{Type: relayer.NonceTypeWallet, From: walletAddr},
	}, &submitResp)
	if err != nil {
		t.Fatalf("SubmitDirectional: %v", err)
	}
	if submitResp.TransactionID != "tx-dir-plan-1" || seenRequests[2]["_path"] != "/v1/positions/plan/submit" || seenRequests[2]["scope"] != "directional_split" {
		t.Fatalf("unexpected submit: resp=%+v req=%+v", submitResp, seenRequests[2])
	}

	// 4. Validation errors on MaxSpend & Scope
	for _, badSpend := range []string{"", "0", "0.0000001", "1000000000.000001", "-1", "1e2", "abc"} {
		if err := client.PlanDirectionalSplit(context.Background(), &DirectionalSplitPlanRequest{
			Wallet:   walletAddr,
			MaxSpend: badSpend,
		}, &splitPlan); err == nil {
			t.Fatalf("expected error for invalid MaxSpend %q", badSpend)
		}
	}
	if err := client.SubmitDirectional(context.Background(), &DirectionalPlanSubmitRequest{
		PlanHash: "0x1",
		Scope:    CollateralReturnScope("invalid"),
		Envelope: relayer.SubmitTransactionRequest{Type: relayer.NonceTypeWallet},
	}, &submitResp); err == nil {
		t.Fatal("expected error for invalid directional submit scope")
	}
}

func TestPlanSubmissionRequiresTrackableReceipt(t *testing.T) {
	for _, body := range []string{"", "null", "{}", "{", `{"transactionID":"id"}`, `{"state":"STATE_NEW"}`} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if body == "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = fmt.Fprint(w, body)
		}))
		client := NewCollateralReturnClient(CollateralReturnConfig{
			Host:               server.URL,
			RelayerCredentials: &relayer.Credentials{APIKey: "key", Address: "0x1111111111111111111111111111111111111111"},
		})
		env := relayer.SubmitTransactionRequest{Type: "WALLET"}
		out := relayer.SubmitTransactionResponse{TransactionID: "prior"}
		err := client.Submit(t.Context(), &CollateralReturnSubmitRequest{PlanHash: "hash", Envelope: env}, &out)
		dirErr := client.SubmitDirectional(t.Context(), &DirectionalPlanSubmitRequest{
			PlanHash: "hash", Scope: CollateralReturnScopeDirectional, Envelope: env,
		}, &out)
		server.Close()
		if !errors.Is(err, relayer.ErrSubmissionUnknown) || !errors.Is(dirErr, relayer.ErrSubmissionUnknown) || out.TransactionID != "prior" || calls.Load() != 2 {
			t.Fatalf("body %q: %v %v, output %+v calls %d", body, err, dirErr, out, calls.Load())
		}
	}
}
