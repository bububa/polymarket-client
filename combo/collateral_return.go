package combo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/relayer"
	pmtypes "github.com/bububa/polymarket-client/shared"
	"github.com/ethereum/go-ethereum/common"
)

// DefaultCollateralReturnHost is the production Combos Collateral Return API host.
const DefaultCollateralReturnHost = "https://combos-rfq-collateral-return.polymarket.com"

// CollateralReturnOperationKind identifies one operation inside a collateral-return plan.
// Unknown values returned by newer service builds pass through as plain strings.
type CollateralReturnOperationKind string

const (
	CollateralReturnOpSplit              CollateralReturnOperationKind = "split"
	CollateralReturnOpMerge              CollateralReturnOperationKind = "merge"
	CollateralReturnOpRedeem             CollateralReturnOperationKind = "redeem"
	CollateralReturnOpSplitOnCondition   CollateralReturnOperationKind = "split_on_condition"
	CollateralReturnOpMergeOnCondition   CollateralReturnOperationKind = "merge_on_condition"
	CollateralReturnOpSplitOnEvent       CollateralReturnOperationKind = "split_on_event"
	CollateralReturnOpMergeOnEvent       CollateralReturnOperationKind = "merge_on_event"
	CollateralReturnOpConvertOnEvent     CollateralReturnOperationKind = "convert_on_event"
	CollateralReturnOpExtract            CollateralReturnOperationKind = "extract"
	CollateralReturnOpInject             CollateralReturnOperationKind = "inject"
	CollateralReturnOpConvertToYesBasket CollateralReturnOperationKind = "convert_to_yes_basket"
	CollateralReturnOpMergeFromYesBasket CollateralReturnOperationKind = "merge_from_yes_basket"
	CollateralReturnOpCompress           CollateralReturnOperationKind = "compress"
)

// CollateralReturnOperation describes a planned router operation.
type CollateralReturnOperation struct {
	Kind           CollateralReturnOperationKind `json:"kind"`
	ConditionID    ComboConditionID              `json:"condition_id,omitempty"`
	EventID        string                        `json:"event_id,omitempty"`
	PositionID     pmtypes.String                `json:"position_id,omitempty"`
	ConditionIndex int                           `json:"condition_index,omitempty"`
	Amount         pmtypes.String                `json:"amount"`
}

// CollateralReturnPositionAmount pairs a position ID with an e6 base-unit amount.
type CollateralReturnPositionAmount struct {
	PositionID pmtypes.String `json:"position_id"`
	Amount     pmtypes.String `json:"amount"`
}

// CollateralReturnPositionSummary summarizes positions consumed and created by a plan.
type CollateralReturnPositionSummary struct {
	Consumed []CollateralReturnPositionAmount `json:"consumed"`
	Created  []CollateralReturnPositionAmount `json:"created"`
}

// CollateralReturnRouterCall is the exact on-chain router call to execute for a plan.
type CollateralReturnRouterCall struct {
	To   string `json:"to"`
	Data string `json:"data"`
}

// CollateralReturnPlanRequest is the request body for POST /v1/collateral-return/plan.
type CollateralReturnPlanRequest struct {
	Wallet string `json:"wallet"`
}

// CollateralReturnPlanResponse is returned by POST /v1/collateral-return/plan.
type CollateralReturnPlanResponse struct {
	PlanHash             string                           `json:"plan_hash"`
	ChainID              int64                            `json:"chain_id"`
	Wallet               string                           `json:"wallet"`
	BlockNumber          pmtypes.String                   `json:"block_number"`
	StartingPUSD         pmtypes.String                   `json:"starting_pusd"`
	NetPUSDOut           pmtypes.String                   `json:"net_pusd_out"`
	FinalPUSD            pmtypes.String                   `json:"final_pusd"`
	Operations           []CollateralReturnOperation      `json:"operations"`
	OperationCount       int                              `json:"operation_count"`
	Truncated            bool                             `json:"truncated"`
	EstimatedCost        pmtypes.Float64                  `json:"estimated_cost"`
	RequiredPUSDInput    pmtypes.String                   `json:"required_pusd_input"`
	RequiredPositions    []CollateralReturnPositionAmount `json:"required_positions"`
	PositionSummary      *CollateralReturnPositionSummary `json:"position_summary,omitempty"`
	CandidatePositionIDs []pmtypes.String                 `json:"candidate_position_ids"`
	RouterCall           CollateralReturnRouterCall       `json:"router_call"`
}

// CollateralReturnSubmitRequest is the request body for POST /v1/collateral-return/submit.
type CollateralReturnSubmitRequest struct {
	PlanHash string                           `json:"plan_hash"`
	Envelope relayer.SubmitTransactionRequest `json:"envelope"`
}

// CollateralReturnConfig configures a Combos Collateral Return API client.
type CollateralReturnConfig struct {
	Host               string
	HTTPClient         *http.Client
	UserAgent          string
	RelayerCredentials *relayer.Credentials
	BuilderCredentials *relayer.BuilderCredentials
}

// CollateralReturnClient interacts with Polymarket's Combos Collateral Return service.
type CollateralReturnClient struct {
	host       string
	httpClient *http.Client
	userAgent  string
	relayer    *relayer.Credentials
	builder    *relayer.BuilderCredentials
}

// NewCollateralReturnClient creates a Collateral Return API client.
func NewCollateralReturnClient(cfg CollateralReturnConfig) *CollateralReturnClient {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = DefaultCollateralReturnHost
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		// Server-side wallet state planning/revalidation can exceed standard 15s timeout.
		httpClient = &http.Client{Timeout: 2 * time.Minute}
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "polymarket-client-go/combo-collateral-return"
	}
	return &CollateralReturnClient{
		host:       strings.TrimRight(host, "/"),
		httpClient: httpClient,
		userAgent:  ua,
		relayer:    cfg.RelayerCredentials,
		builder:    cfg.BuilderCredentials,
	}
}

// Host returns the configured Collateral Return API host.
func (c *CollateralReturnClient) Host() string { return c.host }

// Plan requests a collateral-return plan for wallet via POST /v1/collateral-return/plan.
// Relayer or Builder credentials are optional for Plan and attached if configured.
func (c *CollateralReturnClient) Plan(ctx context.Context, wallet string, out *CollateralReturnPlanResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	wallet = strings.TrimSpace(wallet)
	if !common.IsHexAddress(wallet) {
		return errors.New("combo: wallet must be a valid evm address")
	}
	return c.do(ctx, http.MethodPost, "/v1/collateral-return/plan", CollateralReturnPlanRequest{
		Wallet: common.HexToAddress(wallet).Hex(),
	}, false, out)
}

// Submit submits a signed relayer envelope for a planned collateral return via POST /v1/collateral-return/submit.
// Requires Relayer or Builder credentials.
func (c *CollateralReturnClient) Submit(ctx context.Context, req CollateralReturnSubmitRequest, out *relayer.SubmitTransactionResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	req.PlanHash = strings.TrimSpace(req.PlanHash)
	if req.PlanHash == "" {
		return errors.New("combo: plan_hash is required")
	}
	if req.Envelope.Type == "" {
		return errors.New("combo: envelope type is required")
	}
	return c.do(ctx, http.MethodPost, "/v1/collateral-return/submit", req, true, out)
}

func (c *CollateralReturnClient) do(ctx context.Context, method, path string, body any, requireAuth bool, out any) error {
	if requireAuth && c.relayer == nil && c.builder == nil {
		return errors.New("combo: relayer or builder credentials are required for collateral return")
	}
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("combo: marshal collateral return request: %w", err)
		}
	}
	var reader io.Reader
	if len(payload) > 0 {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.host+path, reader)
	if err != nil {
		return fmt.Errorf("combo: create collateral return request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.relayer != nil {
		req.Header.Set("RELAYER_API_KEY", c.relayer.APIKey)
		req.Header.Set("RELAYER_API_KEY_ADDRESS", c.relayer.Address)
	}
	if c.builder != nil {
		ts := time.Now().Unix()
		sig, err := polyauth.HMACSignature(c.builder.Secret, ts, method, path, payload)
		if err != nil {
			return fmt.Errorf("combo: sign builder headers: %w", err)
		}
		req.Header.Set("POLY_BUILDER_API_KEY", c.builder.APIKey)
		req.Header.Set("POLY_BUILDER_TIMESTAMP", strconv.FormatInt(ts, 10))
		req.Header.Set("POLY_BUILDER_PASSPHRASE", c.builder.Passphrase)
		req.Header.Set("POLY_BUILDER_SIGNATURE", sig)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("combo: perform collateral return request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("combo: read collateral return response: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return polyhttp.NewAPIError(resp, data, payload)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("combo: decode collateral return response: %w", err)
	}
	return nil
}
