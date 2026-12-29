package perps

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"testing"
)

func TestBuilderReadRoutes(t *testing.T) {
	testStage4Routes(t, []stage4Route{
		{
			name: "public profile", method: "GET", path: "/v1/info/builder", query: "address=" + testProxy,
			response: `{"address":"` + testProxy + `","registered":false,"enabled":false,"admission_enabled":true,"max_fee_rate":"0.001","name":null}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *BuilderProfile) error {
				return c.GetBuilder(ctx, testProxy, out)
			}, func(out BuilderProfile) bool {
				return out.Address == testProxy && out.Name == nil && out.AdmissionEnabled && out.MaxFeeRate == "0.001"
			}),
		},
		{
			name: "retained revocation", method: "GET", path: "/v1/account/builder-approvals",
			query: "builder=" + fundingDestination, private: true,
			response: `{"data":[{"trader":"` + testProxy + `","builder":"` + fundingDestination +
				`","max_fee_rate":"0","approval_version":5,"timestamp":101,"sequence":9007199254740993}]}`,
			call: func(t *testing.T, c *Client) {
				out, err := c.GetBuilderApprovals(t.Context(), fundingDestination)
				if err != nil || len(out) != 1 || out[0].MaxFeeRate != "0" || out[0].Version != 5 ||
					out[0].Sequence != 9007199254740993 {
					t.Fatalf("approvals = %+v, %v", out, err)
				}
			},
		},
		{
			name: "fixed cutoff summary", method: "GET", path: "/v1/account/builder-earnings-summary",
			query: "as_of_sequence=0&end_timestamp=2000&start_timestamp=1000", private: true,
			response: `{"data":[{"fee_asset":"pUSD","fill_count":2,"notional":"23.000000001","builder_fee":"0.001"}],"start_timestamp":1000,"end_timestamp":2000,"as_of_sequence":0,"trader_count":1,"active_approval_count":3}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *BuilderEarningsSummary) error {
				start, end := int64(1000), int64(2000)
				params := &BuilderEarningsSummaryParams{
					AccountHistoryParams: AccountHistoryParams{StartTimestamp: &start, EndTimestamp: &end},
					AsOfSequence:         new(uint64),
				}
				return c.GetBuilderEarningsSummary(ctx, params, out)
			}, func(out BuilderEarningsSummary) bool {
				return out.TraderCount == 1 && out.ActiveApprovalCount == 3 && len(out.Data) == 1 &&
					out.Data[0].Notional == "23.000000001"
			}),
		},
	})
}

func TestSignedBuilderWrites(t *testing.T) {
	local, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, method, path, op string
		wireArgs               string
		signArgs               []any
		response               string
		call                   func(*testing.T, *Client, Signer) error
	}{
		{
			name: "owner revocation", method: "POST", path: "/v1/account/builder-approvals", op: "approveBuilder",
			wireArgs: `{"approval_version":9007199254740993,"builder":"` + fundingDestination + `","max_fee_rate":"0"}`,
			signArgs: []any{fundingDestination, "0", uint64(9007199254740993)},
			response: `{"trader":"` + local.Address().Hex() + `","builder":"` + fundingDestination +
				`","max_fee_rate":"0.000","approval_version":9007199254740993,"timestamp":101,"sequence":33}`,
			call: func(t *testing.T, c *Client, signer Signer) error {
				params := &BuilderApprovalParams{Owner: signer, Builder: fundingDestination, MaxFeeRate: "0", Version: 9007199254740993}
				var out BuilderApproval
				err := c.ApproveBuilderFee(t.Context(), params, &out)
				if err == nil && (out.Version != params.Version || out.Sequence != 33) {
					t.Errorf("approval = %+v", out)
				}
				return err
			},
		},
		{
			name: "owner name update", method: "PATCH", path: "/v1/account/builder", op: "updateBuilder",
			wireArgs: `{"name":"流动性"}`, signArgs: []any{"流动性"},
			response: `{"address":"` + local.Address().Hex() + `","name":"流动性","registered":true,"enabled":false,"admission_enabled":true,"max_fee_rate":"0.001"}`,
			call: func(t *testing.T, c *Client, signer Signer) error {
				var out BuilderProfile
				err := c.UpdateBuilder(t.Context(), &UpdateBuilderParams{Owner: signer, Name: " 流动性 "}, &out)
				if err == nil && (out.Name == nil || *out.Name != "流动性" || !out.Registered || out.Enabled) {
					t.Errorf("updated builder = %+v", out)
				}
				return err
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			signer := &recordingAccountSigner{Signer: local}
			var wire struct {
				Operation struct {
					Type string          `json:"type,omitempty"`
					Args json.RawMessage `json:"args,omitempty"`
				} `json:"op,omitzero"`
				Salt      *uint64 `json:"salt,omitempty"`
				Timestamp int64   `json:"ts,omitempty"`
				Signature string  `json:"sig,omitempty"`
			}
			// RoundTrip runs synchronously so the fixture and signer share the
			// same request without synchronizing state across goroutines.
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, tt.method, tt.path, false, "")
				defer r.Body.Close()
				err := json.NewDecoder(r.Body).Decode(&wire)
				if err != nil || wire.Operation.Type != tt.op || string(wire.Operation.Args) != tt.wireArgs ||
					wire.Signature == "" || wire.Salt == nil {
					t.Fatalf("signed builder request = %+v, %v", wire, err)
				}
				return jsonTestResponse(http.StatusOK, tt.response), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
			if err := tt.call(t, client, signer); err != nil {
				t.Fatal(err)
			}
			checkAccountOp(t, signer.data, tt.op, tt.signArgs)
			if signer.data.Message["salt"] != strconv.FormatUint(*wire.Salt, 10) ||
				signer.data.Message["ts"] != strconv.FormatInt(wire.Timestamp, 10) || wire.Timestamp < 1_000_000_000_000 {
				t.Fatalf("wire salt or millisecond timestamp differs from signed data: %+v", wire)
			}
		})
	}
}

func TestBuilderVersionConflictDoesNotResubmit(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		requests++
		return jsonTestResponse(http.StatusConflict, `{"status":"err","error":"builder_approval_version"}`), nil
	})
	client := New(Config{HTTPClient: &http.Client{Transport: transport}})
	out := BuilderApproval{Version: 4}
	err = client.ApproveBuilderFee(t.Context(), &BuilderApprovalParams{
		Owner: signer, Builder: fundingDestination, Version: 2, MaxFeeRate: "0.001",
	}, &out)
	api, ok := errors.AsType[*APIError](err)
	if !ok || api.Code != "builder_approval_version" || errors.Is(err, ErrBuilderResultUnknown) ||
		requests != 1 || out.Version != 4 {
		t.Fatalf("conflict = %v, out = %+v, requests = %d", err, out, requests)
	}
}
