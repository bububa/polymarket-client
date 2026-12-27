package combo

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/clob"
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
	CollateralReturnOpMergeDirectional   CollateralReturnOperationKind = "merge_directional"
	CollateralReturnOpHorizontalMerge    CollateralReturnOperationKind = "horizontal_merge"
	CollateralReturnOpSplitDirectional   CollateralReturnOperationKind = "split_directional"
)

// CollateralReturnScope identifies the scope of a directional positions plan.
type CollateralReturnScope string

const (
	// CollateralReturnScopeDirectional returns collateral from directional positions.
	CollateralReturnScopeDirectional CollateralReturnScope = "directional"
	// CollateralReturnScopeDirectionalSplit spends pUSD and bucket positions to rebuild threshold positions.
	CollateralReturnScopeDirectionalSplit CollateralReturnScope = "directional_split"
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

// DirectionalSplitPlanRequest specifies parameters for planning directional splits
// via POST /v1/positions/plan.
type DirectionalSplitPlanRequest struct {
	// Wallet is the EVM address to compute the directional split plan for.
	Wallet string
	// MaxSpend is the maximum pUSD to spend in decimal units (0.000001..1000000000,
	// with at most six decimal places), sent as max_pusd_input.
	MaxSpend string
	// EventID optionally limits the plan to one directional event (bytes29 or zero-padded bytes32).
	// Mutually exclusive with ConditionID.
	EventID string
	// ConditionID optionally limits the plan to the directional event containing this condition
	// (bytes31 or zero-padded bytes32). Mutually exclusive with EventID.
	ConditionID string
}

// DirectionalMergeSource identifies the earlier directional merge restored by a split operation.
type DirectionalMergeSource struct {
	TransactionHash   string         `json:"transaction_hash"`
	LogIndex          int            `json:"log_index"`
	OriginalAmount    pmtypes.String `json:"original_amount"`
	OutstandingAmount pmtypes.String `json:"outstanding_amount"`
}

// DirectionalPlanOperation describes one planned operation in a directional plan response.
type DirectionalPlanOperation struct {
	Kind        CollateralReturnOperationKind `json:"kind"`
	EventID     string                        `json:"event_id"`
	ConditionID string                        `json:"condition_id,omitempty"`
	LowLine     *int                          `json:"low_line,omitempty"`
	HighLine    *int                          `json:"high_line,omitempty"`
	Outcome     *int                          `json:"outcome,omitempty"`
	Amount      pmtypes.String                `json:"amount"`
	PUSDOut     pmtypes.String                `json:"pusd_out"`
	PUSDIn      pmtypes.String                `json:"pusd_in,omitempty"`
	SourceMerge *DirectionalMergeSource       `json:"source_merge,omitempty"`
}

// DirectionalPlanResponse is returned by POST /v1/positions/plan for directional
// collateral return and directional split plans.
type DirectionalPlanResponse struct {
	PlanHash             string                           `json:"plan_hash"`
	ChainID              int64                            `json:"chain_id"`
	Wallet               string                           `json:"wallet"`
	Scope                CollateralReturnScope            `json:"scope"`
	BlockNumber          pmtypes.String                   `json:"block_number"`
	StartingPUSD         pmtypes.String                   `json:"starting_pusd"`
	NetPUSDOut           pmtypes.String                   `json:"net_pusd_out"`
	FinalPUSD            pmtypes.String                   `json:"final_pusd"`
	Operations           []DirectionalPlanOperation       `json:"operations"`
	OperationCount       int                              `json:"operation_count"`
	Truncated            bool                             `json:"truncated"`
	EstimatedCost        pmtypes.Float64                  `json:"estimated_cost"`
	RequiredPUSDInput    pmtypes.String                   `json:"required_pusd_input"`
	RequiredPositions    []CollateralReturnPositionAmount `json:"required_positions"`
	PositionSummary      *CollateralReturnPositionSummary `json:"position_summary,omitempty"`
	CandidatePositionIDs []pmtypes.String                 `json:"candidate_position_ids"`
	RouterCalls          []CollateralReturnRouterCall     `json:"router_calls"`
}

// DirectionalPlanSubmitRequest is the request body for POST /v1/positions/plan/submit.
type DirectionalPlanSubmitRequest struct {
	PlanHash string                           `json:"plan_hash"`
	Scope    CollateralReturnScope            `json:"scope"`
	Envelope relayer.SubmitTransactionRequest `json:"envelope"`
}

type directionalPlanWireRequest struct {
	Wallet       string                `json:"wallet"`
	Operation    string                `json:"operation"`
	Scope        CollateralReturnScope `json:"scope"`
	MaxPUSDInput string                `json:"max_pusd_input,omitempty"`
	EventID      string                `json:"event_id,omitempty"`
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

// PlanDirectional requests a directional collateral-return plan for wallet via POST /v1/positions/plan.
// Relayer or Builder credentials are optional for PlanDirectional and attached if configured.
func (c *CollateralReturnClient) PlanDirectional(ctx context.Context, wallet string, out *DirectionalPlanResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	wallet = strings.TrimSpace(wallet)
	if !common.IsHexAddress(wallet) {
		return errors.New("combo: wallet must be a valid evm address")
	}
	if err := c.do(ctx, http.MethodPost, "/v1/positions/plan", directionalPlanWireRequest{
		Wallet:    common.HexToAddress(wallet).Hex(),
		Operation: "collateral_return",
		Scope:     CollateralReturnScopeDirectional,
	}, false, out); err != nil {
		return err
	}
	if out.Scope != CollateralReturnScopeDirectional {
		return fmt.Errorf("combo: unexpected directional plan scope %q, want %q", out.Scope, CollateralReturnScopeDirectional)
	}
	return nil
}

// PlanDirectionalSplit requests a directional split plan via POST /v1/positions/plan.
// MaxSpend must be between 0.000001 and 1000000000 pUSD with at most 6 decimal places.
func (c *CollateralReturnClient) PlanDirectionalSplit(ctx context.Context, req DirectionalSplitPlanRequest, out *DirectionalPlanResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	wallet := strings.TrimSpace(req.Wallet)
	if !common.IsHexAddress(wallet) {
		return errors.New("combo: wallet must be a valid evm address")
	}
	maxPUSD, err := normalizeDirectionalMaxSpend(req.MaxSpend)
	if err != nil {
		return err
	}
	var eventID32 string
	hasEvent := strings.TrimSpace(req.EventID) != ""
	hasCond := strings.TrimSpace(req.ConditionID) != ""
	if hasEvent && hasCond {
		return errors.New("combo: provide either event_id or condition_id, not both")
	}
	if hasEvent {
		ev, _, err := clob.NormalizeV2DirectionalEventID(req.EventID)
		if err != nil {
			return err
		}
		eventID32 = "0x" + hex.EncodeToString(ev[:]) + "000000"
	} else if hasCond {
		ev, _, _, _, err := clob.ParseV2DirectionalConditionID(req.ConditionID)
		if err != nil {
			return err
		}
		eventID32 = "0x" + hex.EncodeToString(ev[:]) + "000000"
	}
	if err := c.do(ctx, http.MethodPost, "/v1/positions/plan", directionalPlanWireRequest{
		Wallet:       common.HexToAddress(wallet).Hex(),
		Operation:    "split",
		Scope:        CollateralReturnScopeDirectional,
		MaxPUSDInput: maxPUSD,
		EventID:      eventID32,
	}, false, out); err != nil {
		return err
	}
	if out.Scope != CollateralReturnScopeDirectionalSplit {
		return fmt.Errorf("combo: unexpected directional split plan scope %q, want %q", out.Scope, CollateralReturnScopeDirectionalSplit)
	}
	return nil
}

// SubmitDirectional submits a signed relayer envelope for a directional plan via POST /v1/positions/plan/submit.
// Requires Relayer or Builder credentials.
func (c *CollateralReturnClient) SubmitDirectional(ctx context.Context, req DirectionalPlanSubmitRequest, out *relayer.SubmitTransactionResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	req.PlanHash = strings.TrimSpace(req.PlanHash)
	if req.PlanHash == "" {
		return errors.New("combo: plan_hash is required")
	}
	if req.Scope != CollateralReturnScopeDirectional && req.Scope != CollateralReturnScopeDirectionalSplit {
		return fmt.Errorf("combo: scope must be %q or %q, got %q", CollateralReturnScopeDirectional, CollateralReturnScopeDirectionalSplit, req.Scope)
	}
	if req.Envelope.Type == "" {
		return errors.New("combo: envelope type is required")
	}
	return c.do(ctx, http.MethodPost, "/v1/positions/plan/submit", req, true, out)
}

const maxDirectionalSpendMicros int64 = 1_000_000_000 * 1_000_000

func normalizeDirectionalMaxSpend(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("combo: max_spend is required")
	}
	if strings.ContainsAny(s, "+-eE") {
		return "", fmt.Errorf("combo: max_spend %q must be a positive plain decimal number", raw)
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return "", fmt.Errorf("combo: invalid max_spend %q", raw)
	}
	wholeStr := parts[0]
	fracStr := ""
	if len(parts) == 2 {
		fracStr = parts[1]
	}
	if wholeStr == "" && fracStr == "" {
		return "", fmt.Errorf("combo: invalid max_spend %q", raw)
	}
	if wholeStr == "" {
		wholeStr = "0"
	}
	for i := 0; i < len(wholeStr); i++ {
		if wholeStr[i] < '0' || wholeStr[i] > '9' {
			return "", fmt.Errorf("combo: invalid max_spend %q", raw)
		}
	}
	for i := 0; i < len(fracStr); i++ {
		if fracStr[i] < '0' || fracStr[i] > '9' {
			return "", fmt.Errorf("combo: invalid max_spend %q", raw)
		}
	}
	if len(fracStr) > 6 {
		return "", fmt.Errorf("combo: max_spend %q must have at most 6 decimal places", raw)
	}
	wholeVal, err := strconv.ParseInt(wholeStr, 10, 64)
	if err != nil || wholeVal > 1_000_000_000 {
		return "", fmt.Errorf("combo: max_spend %q exceeds 1000000000 pUSD", raw)
	}
	paddedFrac := fracStr + strings.Repeat("0", 6-len(fracStr))
	fracVal, err := strconv.ParseInt(paddedFrac, 10, 64)
	if err != nil {
		return "", fmt.Errorf("combo: invalid max_spend %q", raw)
	}
	micros := wholeVal*1_000_000 + fracVal
	if micros < 1 {
		return "", fmt.Errorf("combo: max_spend %q must be at least 0.000001 pUSD", raw)
	}
	if micros > maxDirectionalSpendMicros {
		return "", fmt.Errorf("combo: max_spend %q exceeds 1000000000 pUSD", raw)
	}
	trimmedFrac := strings.TrimRight(fracStr, "0")
	canonWhole := strconv.FormatInt(wholeVal, 10)
	if trimmedFrac == "" {
		return canonWhole, nil
	}
	return canonWhole + "." + trimmedFrac, nil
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
