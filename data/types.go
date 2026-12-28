package data

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	pmtypes "github.com/bububa/polymarket-client/shared"
)

// Decimal is the shared exact decimal JSON type.
type Decimal = pmtypes.Decimal

const (
	// MaxConditionsPerQuery is the maximum number of distinct condition IDs accepted by Data API v2.
	MaxConditionsPerQuery = 20
	// MaxTokenLookupIDs is the maximum number of token IDs accepted by GET /v2/tokens.
	MaxTokenLookupIDs = 50
	// MaxTokenLookupConditions is the maximum number of conditions accepted by GET /v2/tokens.
	MaxTokenLookupConditions = 10
)

// Envelope wraps single-value and non-paginated Data API v2 responses.
type Envelope[T any] struct {
	Data T `json:"data"`
}

// Pagination describes cursor pagination metadata returned by Data API v2 list endpoints.
type Pagination struct {
	Limit      int     `json:"limit"`
	Offset     int     `json:"offset,omitempty"`
	HasMore    bool    `json:"has_more"`
	NextCursor *string `json:"next_cursor"`
}

// Page wraps cursor-paginated Data API v2 responses.
type Page[T any] struct {
	Data       []T        `json:"data"`
	Pagination Pagination `json:"pagination"`
}

// PositionStatus selects the position lifecycle bucket in GET /v2/positions.
type PositionStatus string

const (
	PositionStatusOpen           PositionStatus = "OPEN"
	PositionStatusRedeemable     PositionStatus = "REDEEMABLE"
	PositionStatusRedeemableLost PositionStatus = "REDEEMABLE_LOST"
	PositionStatusMergeable      PositionStatus = "MERGEABLE"
	PositionStatusClosed         PositionStatus = "CLOSED"
)

// TimePeriod values accepted by Data API v2 leaderboard and builder endpoints.
const (
	TimePeriodDay   = "day"
	TimePeriodWeek  = "week"
	TimePeriodMonth = "month"
	TimePeriodAll   = "all"
)

// SortDirection specifies ascending or descending sort order.
type SortDirection string

const (
	SortAsc  SortDirection = "ASC"
	SortDesc SortDirection = "DESC"
)

// TokenModule identifies the on-chain module owning an outcome token.
type TokenModule string

const (
	TokenModuleV1CTF       TokenModule = "v1_ctf"
	TokenModuleBinary      TokenModule = "binary"
	TokenModuleNegRisk     TokenModule = "neg_risk"
	TokenModuleCombo       TokenModule = "combo"
	TokenModuleDirectional TokenModule = "directional"
)

// InstrumentKind identifies the instrument role inside a directional range event.
type InstrumentKind string

const (
	InstrumentKindBucket    InstrumentKind = "bucket"
	InstrumentKindVoid      InstrumentKind = "void"
	InstrumentKindThreshold InstrumentKind = "threshold"
)

// Instrument identifies a directional market instrument and the event's bucket count.
type Instrument struct {
	Kind        InstrumentKind `json:"kind"`
	Index       pmtypes.Int    `json:"index"`
	BucketCount pmtypes.Int    `json:"bucket_count"`
}

// MarketMetadata identifies the on-chain contract module and, for directional
// markets, the specific instrument attached to a position.
type MarketMetadata struct {
	Module     TokenModule `json:"module"`
	ModuleID   pmtypes.Int `json:"module_id"`
	Instrument *Instrument `json:"instrument,omitempty"`
}

// Activity type constants returned by GET /v2/activity and accepted by ActivityParams.Types.
const (
	ActivityTypeTrade              = "TRADE"
	ActivityTypeSplit              = "SPLIT"
	ActivityTypeMerge              = "MERGE"
	ActivityTypeRedeem             = "REDEEM"
	ActivityTypeReward             = "REWARD"
	ActivityTypeConversion         = "CONVERSION"
	ActivityTypeMigration          = "MIGRATION"
	ActivityTypeMakerRebate        = "MAKER_REBATE"
	ActivityTypeTakerRebate        = "TAKER_REBATE"
	ActivityTypeReferralReward     = "REFERRAL_REWARD"
	ActivityTypeYield              = "YIELD"
	ActivityTypeDeposit            = "DEPOSIT"
	ActivityTypeWithdrawal         = "WITHDRAWAL"
	ActivityTypeTip                = "TIP"
	ActivityTypeDirectionalSplit   = "DIRECTIONAL_SPLIT"
	ActivityTypeDirectionalMerge   = "DIRECTIONAL_MERGE"
	ActivityTypeThresholdCompose   = "THRESHOLD_COMPOSE"
	ActivityTypeThresholdDecompose = "THRESHOLD_DECOMPOSE"
)

// ServiceStatus is returned by GET /v2/status.
type ServiceStatus struct {
	AgeSeconds int64              `json:"age_seconds"`
	ComputedAt pmtypes.Time       `json:"computed_at"`
	Ingestion  IngestionFreshness `json:"ingestion"`
	Serving    ServingFreshness   `json:"serving"`
}

// IngestionFreshness describes chain ingestion block lag.
type IngestionFreshness struct {
	ChainID        int64       `json:"chain_id"`
	Cursors        int         `json:"cursors"`
	Lagging        []CursorLag `json:"lagging"`
	MaxSyncedBlock *int64      `json:"max_synced_block,omitempty"`
	MinSyncedBlock *int64      `json:"min_synced_block,omitempty"`
	MostLagged     *CursorLag  `json:"most_lagged,omitempty"`
	Network        *string     `json:"network,omitempty"`
}

// CursorLag describes lag for one ingestion stream.
type CursorLag struct {
	BehindMax int64  `json:"behind_max"`
	Block     int64  `json:"block"`
	Source    string `json:"source"`
}

// ServingFreshness describes read-path freshness across serving mechanisms.
type ServingFreshness struct {
	LagSeconds *int64             `json:"lag_seconds,omitempty"`
	Mechanisms []ServingMechanism `json:"mechanisms"`
	Worst      *string            `json:"worst,omitempty"`
}

// ServingMechanism describes one read serving mechanism's freshness.
type ServingMechanism struct {
	AgeSeconds   int64  `json:"age_seconds"`
	BlocksBehind *int64 `json:"blocks_behind,omitempty"`
	Name         string `json:"name"`
}

// Position is a single row returned by GET /v2/positions.
type Position struct {
	ProxyWallet        string          `json:"proxy_wallet"`
	ConditionID        string          `json:"condition_id"`
	TokenID            pmtypes.String  `json:"token_id"`
	OppositeTokenID    pmtypes.String  `json:"opposite_token_id"`
	Outcome            string          `json:"outcome"`
	OppositeOutcome    string          `json:"opposite_outcome"`
	OutcomeIndex       pmtypes.Int     `json:"outcome_index"`
	Status             PositionStatus  `json:"status"`
	CurrentSize        pmtypes.Float64 `json:"current_size"`
	TotalSize          pmtypes.Float64 `json:"total_size"`
	AvgPrice           pmtypes.Float64 `json:"avg_price"`
	CurrentPrice       pmtypes.Float64 `json:"current_price"`
	CurrentValue       pmtypes.Float64 `json:"current_value"`
	EntryCostUSDC      pmtypes.Float64 `json:"entry_cost_usdc"`
	EntryFeesUSDC      pmtypes.Float64 `json:"entry_fees_usdc"`
	TotalCostUSDC      pmtypes.Float64 `json:"total_cost_usdc"`
	UnrealizedPnL      pmtypes.Float64 `json:"unrealized_pnl"`
	RealizedPnL        pmtypes.Float64 `json:"realized_pnl"`
	TotalPnL           pmtypes.Float64 `json:"total_pnl"`
	PercentPnL         pmtypes.Float64 `json:"percent_pnl"`
	PercentRealizedPnL pmtypes.Float64 `json:"percent_realized_pnl"`
	Redeemable         bool            `json:"redeemable"`
	Mergeable          bool            `json:"mergeable"`
	NegativeRisk       bool            `json:"negative_risk"`
	Archived           bool            `json:"archived"`
	Title              string          `json:"title"`
	Slug               string          `json:"slug"`
	Icon               string          `json:"icon"`
	EventID            pmtypes.String  `json:"event_id"`
	EventSlug          string          `json:"event_slug"`
	EventTitle         string          `json:"event_title"`
	GroupItemTitle     string          `json:"group_item_title"`
	EndDate            pmtypes.Time    `json:"end_date"`
	FirstEntryAt       pmtypes.Int64   `json:"first_entry_at"`
	LastEventAt        pmtypes.Int64   `json:"last_event_at"`
	Name               string          `json:"name"`
	ProfileImage       string          `json:"profile_image"`
	Verified           bool            `json:"verified"`
	Metadata           *MarketMetadata `json:"metadata,omitempty"`
	Raw                json.RawMessage `json:"-"`
}

func (p *Position) UnmarshalJSON(data []byte) error {
	type alias Position
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	raw := p.Raw[:0]
	*p = Position(out)
	p.Raw = append(raw, data...)
	return nil
}

// PositionParams filters GET /v2/positions requests.
type PositionParams struct {
	User            string
	Conditions      []string
	Limit           int
	Cursor          string
	Status          PositionStatus
	EventIDs        []int
	Title           string
	FilterType      string
	FilterAmount    *float64
	IncludeArchived *bool
	SortBy          string
	Start           int64
	End             int64
	SortDirection   SortDirection
}

func (p *PositionParams) valuesWith(user string, conditions []string, eventIDs []int) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", user)
	setJoinedList(q, "condition", conditions)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	setString(q, "status", string(p.Status))
	setIntList(q, "event_id", eventIDs)
	setString(q, "title", strings.TrimSpace(p.Title))
	setString(q, "filter_type", p.FilterType)
	setFloat(q, "filter_amount", p.FilterAmount)
	setBool(q, "include_archived", p.IncludeArchived)
	setString(q, "sort_by", p.SortBy)
	setInt64(q, "start", p.Start)
	setInt64(q, "end", p.End)
	setString(q, "sort_direction", string(p.SortDirection))
	return q
}

// PositionsSnapshotParams filters GET /v2/positions/snapshot requests.
type PositionsSnapshotParams struct {
	User   string
	Date   string // YYYY-MM-DD closed UTC day
	Limit  int
	Cursor string
}

func (p *PositionsSnapshotParams) values() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", p.User)
	setString(q, "date", p.Date)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	return q
}

// SnapshotValueBySource breaks down snapshot portfolio value by pricing source.
type SnapshotValueBySource struct {
	Basis      pmtypes.Float64 `json:"basis"`
	Mark       pmtypes.Float64 `json:"mark"`
	Settlement pmtypes.Float64 `json:"settlement"`
}

// SnapshotSummary carries day-level totals on the first page of GET /v2/positions/snapshot.
type SnapshotSummary struct {
	ClosedBlock   pmtypes.Int64         `json:"closed_block"`
	CostBasis     pmtypes.Float64       `json:"cost_basis"`
	Cut           pmtypes.Time          `json:"cut"`
	Date          string                `json:"date"`
	Positions     pmtypes.Int64         `json:"positions"`
	Value         pmtypes.Float64       `json:"value"`
	ValueBySource SnapshotValueBySource `json:"value_by_source"`
}

// SnapshotPosition is one position row in GET /v2/positions/snapshot.
type SnapshotPosition struct {
	Asset       pmtypes.String  `json:"asset"`
	AvgPrice    pmtypes.Float64 `json:"avg_price"`
	ConditionID *string         `json:"condition_id,omitempty"`
	CostBasis   pmtypes.Float64 `json:"cost_basis"`
	EventSlug   *string         `json:"event_slug,omitempty"`
	Module      pmtypes.Int     `json:"module"`
	Outcome     *string         `json:"outcome,omitempty"`
	Price       pmtypes.Float64 `json:"price"`
	PriceSource string          `json:"price_source"`
	Size        pmtypes.Float64 `json:"size"`
	Slug        *string         `json:"slug,omitempty"`
	Title       *string         `json:"title,omitempty"`
	Value       pmtypes.Float64 `json:"value"`
}

// PositionsSnapshotPage is returned by GET /v2/positions/snapshot.
type PositionsSnapshotPage struct {
	Data       []SnapshotPosition `json:"data"`
	Pagination Pagination         `json:"pagination"`
	Summary    *SnapshotSummary   `json:"summary,omitempty"`
}

// PortfolioValue is returned inside Envelope by GET /v2/value.
type PortfolioValue struct {
	ProxyWallet string          `json:"proxy_wallet"`
	Value       pmtypes.Float64 `json:"value"`
}

// Trade is one row returned by GET /v2/trades.
type Trade struct {
	ProxyWallet           string          `json:"proxy_wallet"`
	ConditionID           string          `json:"condition_id"`
	TokenID               pmtypes.String  `json:"token_id"`
	Side                  string          `json:"side"`
	Size                  pmtypes.Float64 `json:"size"`
	Price                 pmtypes.Float64 `json:"price"`
	Timestamp             pmtypes.Int64   `json:"timestamp"`
	TransactionHash       string          `json:"transaction_hash"`
	Title                 string          `json:"title"`
	Slug                  string          `json:"slug"`
	Icon                  string          `json:"icon"`
	EventSlug             string          `json:"event_slug"`
	Outcome               string          `json:"outcome"`
	OutcomeIndex          pmtypes.Int     `json:"outcome_index"`
	Name                  string          `json:"name"`
	Pseudonym             string          `json:"pseudonym"`
	Bio                   string          `json:"bio"`
	ProfileImage          string          `json:"profile_image"`
	ProfileImageOptimized string          `json:"profile_image_optimized"`
	Raw                   json.RawMessage `json:"-"`
}

func (t *Trade) UnmarshalJSON(data []byte) error {
	type alias Trade
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	raw := t.Raw[:0]
	*t = Trade(out)
	t.Raw = append(raw, data...)
	return nil
}

// TradeParams filters GET /v2/trades requests. Start and End require User.
// Leave Conditions and EventIDs nil to omit them. Limits count distinct IDs.
type TradeParams struct {
	User         string
	Limit        int
	Cursor       string
	TakerOnly    *bool
	FilterType   string
	FilterAmount *float64
	Start        int64
	End          int64
	Conditions   []string
	EventIDs     []int
	Side         string
}

func (p *TradeParams) valuesWith(conditions []string, eventIDs []int) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", strings.TrimSpace(p.User))
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	setBool(q, "taker_only", p.TakerOnly)
	setString(q, "filter_type", p.FilterType)
	setFloat(q, "filter_amount", p.FilterAmount)
	setInt64(q, "start", p.Start)
	setInt64(q, "end", p.End)
	setJoinedList(q, "condition", conditions)
	setIntList(q, "event_id", eventIDs)
	setString(q, "side", p.Side)
	return q
}

// Activity is one row returned by GET /v2/activity.
type Activity struct {
	ProxyWallet           string          `json:"proxy_wallet"`
	ConditionID           string          `json:"condition_id"`
	TokenID               pmtypes.String  `json:"token_id"`
	Type                  string          `json:"type"`
	Side                  string          `json:"side"`
	Size                  pmtypes.Float64 `json:"size"`
	USDCSize              pmtypes.Float64 `json:"usdc_size"`
	Price                 pmtypes.Float64 `json:"price"`
	Timestamp             pmtypes.Int64   `json:"timestamp"`
	TransactionHash       string          `json:"transaction_hash"`
	IsCombo               *bool           `json:"is_combo,omitempty"`
	Title                 string          `json:"title"`
	Slug                  string          `json:"slug"`
	Icon                  string          `json:"icon"`
	EventID               pmtypes.String  `json:"event_id,omitempty"`
	EventSlug             string          `json:"event_slug"`
	Outcome               string          `json:"outcome"`
	OutcomeIndex          pmtypes.Int     `json:"outcome_index"`
	Name                  string          `json:"name"`
	Pseudonym             string          `json:"pseudonym"`
	Bio                   string          `json:"bio"`
	ProfileImage          string          `json:"profile_image"`
	ProfileImageOptimized string          `json:"profile_image_optimized"`
	Raw                   json.RawMessage `json:"-"`
}

func (a *Activity) UnmarshalJSON(data []byte) error {
	type alias Activity
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	raw := a.Raw[:0]
	*a = Activity(out)
	a.Raw = append(raw, data...)
	return nil
}

// ActivityParams filters GET /v2/activity requests.
type ActivityParams struct {
	User                       string
	Limit                      int
	Cursor                     string
	Types                      []string
	Conditions                 []string
	EventIDs                   []int
	Side                       string
	Start                      int64
	End                        int64
	SortBy                     string
	SortDirection              SortDirection
	ExcludeDepositsWithdrawals *bool
}

func (p *ActivityParams) valuesWith(user string, conditions []string, eventIDs []int) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", user)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	setCommaList(q, "type", p.Types)
	setJoinedList(q, "condition", conditions)
	setIntList(q, "event_id", eventIDs)
	setString(q, "side", p.Side)
	setInt64(q, "start", p.Start)
	setInt64(q, "end", p.End)
	setString(q, "sort_by", p.SortBy)
	setString(q, "sort_direction", string(p.SortDirection))
	setBool(q, "exclude_deposits_withdrawals", p.ExcludeDepositsWithdrawals)
	return q
}

// Holder is one wallet entry inside MetaHolder returned by GET /v2/holders.
type Holder struct {
	ProxyWallet           string           `json:"proxy_wallet"`
	TokenID               pmtypes.String   `json:"token_id"`
	Amount                pmtypes.Float64  `json:"amount"`
	OutcomeIndex          pmtypes.Int      `json:"outcome_index"`
	AvgPrice              *pmtypes.Float64 `json:"avg_price,omitempty"`
	CurrentPrice          *pmtypes.Float64 `json:"current_price,omitempty"`
	CurrentValue          *pmtypes.Float64 `json:"current_value,omitempty"`
	EntryCostUSDC         *pmtypes.Float64 `json:"entry_cost_usdc,omitempty"`
	RealizedPnL           *pmtypes.Float64 `json:"realized_pnl,omitempty"`
	UnrealizedPnL         *pmtypes.Float64 `json:"unrealized_pnl,omitempty"`
	TotalPnL              *pmtypes.Float64 `json:"total_pnl,omitempty"`
	Name                  string           `json:"name"`
	Pseudonym             string           `json:"pseudonym"`
	Bio                   string           `json:"bio"`
	ProfileImage          string           `json:"profile_image"`
	ProfileImageOptimized string           `json:"profile_image_optimized"`
	DisplayUsernamePublic bool             `json:"display_username_public"`
	Verified              bool             `json:"verified"`
}

// MetaHolder groups top holders by outcome token ID in GET /v2/holders.
type MetaHolder struct {
	TokenID pmtypes.String `json:"token_id"`
	Holders []Holder       `json:"holders"`
}

// HoldersParams filters GET /v2/holders requests.
type HoldersParams struct {
	Conditions []string
	Limit      int
	Cursor     string
	MinBalance *float64
	IncludePnL *bool
}

func (p *HoldersParams) valuesWith(conditions []string) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setJoinedList(q, "condition", conditions)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	setFloat(q, "min_balance", p.MinBalance)
	setBool(q, "include_pnl", p.IncludePnL)
	return q
}

// OpenInterest is one entry returned by GET /v2/oi.
type OpenInterest struct {
	ConditionID string          `json:"condition_id"`
	Value       pmtypes.Float64 `json:"value"`
}

// ConditionVolume is per-market volume inside LiveVolume.
type ConditionVolume struct {
	ConditionID string          `json:"condition_id"`
	TakerVolume pmtypes.Float64 `json:"taker_volume"`
}

// LiveVolume is returned inside Envelope by GET /v2/live-volume.
type LiveVolume struct {
	TakerVolumeTotal pmtypes.Float64   `json:"taker_volume_total"`
	Conditions       []ConditionVolume `json:"conditions"`
}

// ApprovalContract describes one Polygon token/operator approval entry.
type ApprovalContract struct {
	ID       string  `json:"id"`
	Feature  string  `json:"feature"`
	Standard string  `json:"standard"`
	Token    string  `json:"token"`
	Spender  string  `json:"spender"`
	Approved bool    `json:"approved"`
	Amount   *string `json:"amount,omitempty"`
}

// Approvals is returned inside Envelope by GET /v2/approvals.
type Approvals struct {
	Address   string             `json:"address"`
	ChainID   int64              `json:"chain_id"`
	CheckedAt pmtypes.Time       `json:"checked_at"`
	Contracts []ApprovalContract `json:"contracts"`
}

// ResolutionUmaProposal describes an open UMA proposal round.
type ResolutionUmaProposal struct {
	ExpiresAt       pmtypes.Time  `json:"expires_at"`
	LogIndex        pmtypes.Int64 `json:"log_index"`
	Price           string        `json:"price"`
	ProposedAt      pmtypes.Time  `json:"proposed_at"`
	Proposer        string        `json:"proposer"`
	TransactionHash string        `json:"transaction_hash"`
}

// ResolutionUmaDispute describes an open UMA dispute round.
type ResolutionUmaDispute struct {
	DisputedAt      pmtypes.Time  `json:"disputed_at"`
	Disputer        string        `json:"disputer"`
	LogIndex        pmtypes.Int64 `json:"log_index"`
	TransactionHash string        `json:"transaction_hash"`
}

// ResolutionUma describes the UMA Optimistic Oracle state on native V2 markets.
type ResolutionUma struct {
	Cycle                  int                    `json:"cycle"`
	State                  string                 `json:"state"`
	RequestedAt            pmtypes.Time           `json:"requested_at"`
	RequestTransactionHash *string                `json:"request_transaction_hash,omitempty"`
	RequestLogIndex        *pmtypes.Int64         `json:"request_log_index,omitempty"`
	ProposalCount          int                    `json:"proposal_count"`
	DisputeCount           int                    `json:"dispute_count"`
	Proposal               *ResolutionUmaProposal `json:"proposal,omitempty"`
	Dispute                *ResolutionUmaDispute  `json:"dispute,omitempty"`
	SettledPrice           *string                `json:"settled_price,omitempty"`
}

// Resolution is one entry returned by GET /v2/resolutions.
type Resolution struct {
	ConditionID            *string         `json:"condition_id,omitempty"`
	QuestionID             *string         `json:"question_id,omitempty"`
	Status                 string          `json:"status"`
	MarketType             *string         `json:"market_type,omitempty"`
	NewVersionQ            bool            `json:"new_version_q"`
	Price                  *string         `json:"price,omitempty"`
	ProposedPrice          *string         `json:"proposed_price,omitempty"`
	ReproposedPrice        *string         `json:"reproposed_price,omitempty"`
	Payouts                []pmtypes.Int64 `json:"payouts,omitempty"`
	Reporter               *string         `json:"reporter,omitempty"`
	ResolutionSource       *string         `json:"resolution_source,omitempty"`
	ResolvedAt             *pmtypes.Time   `json:"resolved_at,omitempty"`
	ResolvedBlock          *pmtypes.Int64  `json:"resolved_block,omitempty"`
	ExpectedSettlementTime *pmtypes.Time   `json:"expected_settlement_time,omitempty"`
	SettlementTimeBasis    *string         `json:"settlement_time_basis,omitempty"`
	ExtendedReview         bool            `json:"extended_review"`
	WasDisputed            bool            `json:"was_disputed"`
	WasArbitrated          *bool           `json:"was_arbitrated,omitempty"`
	LastUpdateTimestamp    pmtypes.Time    `json:"last_update_timestamp"`
	TransactionHash        string          `json:"transaction_hash"`
	LogIndex               pmtypes.String  `json:"log_index"`
	UMA                    *ResolutionUma  `json:"uma,omitempty"`
}

// ResolutionsParams filters GET /v2/resolutions requests (set one selector family).
type ResolutionsParams struct {
	// QuestionID selects a single UMA question identifier.
	QuestionID string
	// QuestionIDs is retained for compatibility; at most one non-empty question ID is allowed.
	QuestionIDs []string
	Conditions  []string
	EventIDs    []int
}

func (p *ResolutionsParams) valuesWith(questionID string, questionIDs, conditions []string, eventIDs []int) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if questionID != "" {
		q.Set("question_id", questionID)
	} else {
		setJoinedList(q, "question_id", questionIDs)
	}
	setJoinedList(q, "condition", conditions)
	setIntList(q, "event_id", eventIDs)
	return q
}

// TokenRef is one resolved token row returned by GET /v2/tokens.
type TokenRef struct {
	TokenID               pmtypes.String   `json:"token_id"`
	ConditionID           string           `json:"condition_id"`
	StructuralConditionID *string          `json:"structural_condition_id,omitempty"`
	Module                TokenModule      `json:"module"`
	Outcome               *string          `json:"outcome,omitempty"`
	OutcomeIndex          pmtypes.Int      `json:"outcome_index"`
	OppositeTokenID       *string          `json:"opposite_token_id,omitempty"`
	CLOBIndex             *pmtypes.Int     `json:"clob_index,omitempty"`
	Closed                *bool            `json:"closed,omitempty"`
	Resolved              bool             `json:"resolved"`
	FinalPrice            *pmtypes.Float64 `json:"final_price,omitempty"`
	NegRisk               *bool            `json:"neg_risk,omitempty"`
	NegRiskMarketID       *string          `json:"neg_risk_market_id,omitempty"`
	QuestionIndex         *pmtypes.Int     `json:"question_index,omitempty"`
	EventID               *pmtypes.Int64   `json:"event_id,omitempty"`
	EventSlug             *string          `json:"event_slug,omitempty"`
	MarketSlug            *string          `json:"market_slug,omitempty"`
	Title                 *string          `json:"title,omitempty"`
}

// TokensParams filters GET /v2/tokens requests (set exactly one of TokenIDs or Conditions).
type TokensParams struct {
	TokenIDs   []string
	Conditions []string
}

func (p *TokensParams) valuesWith(tokenIDs, conditions []string) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setJoinedList(q, "token_id", tokenIDs)
	setJoinedList(q, "condition", conditions)
	return q
}

// PricePoint is one observation returned by GET /v2/prices-history.
type PricePoint struct {
	Price             pmtypes.Float64 `json:"price"`
	ResolutionSeconds pmtypes.Int64   `json:"resolution_seconds"`
	Timestamp         pmtypes.Int64   `json:"timestamp"`
}

// PriceHistoryParams filters GET /v2/prices-history requests.
type PriceHistoryParams struct {
	TokenID       string
	Start         int64
	End           int64
	Interval      string
	BucketSeconds int64
	AsOf          int64
	Limit         int
	Cursor        string
}

func (p *PriceHistoryParams) valuesWith(tokenID string) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "token_id", tokenID)
	setInt64(q, "start", p.Start)
	setInt64(q, "end", p.End)
	setString(q, "interval", p.Interval)
	setInt64(q, "bucket_seconds", p.BucketSeconds)
	setInt64(q, "as_of", p.AsOf)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	return q
}

// UserPnlPoint is one cumulative PnL point in UserPnlSeries and UserStats.
type UserPnlPoint struct {
	Timestamp         pmtypes.Int64    `json:"timestamp"`
	SourceBlock       pmtypes.Int64    `json:"source_block"`
	TradeCount        pmtypes.Int64    `json:"trade_count"`
	Volume            pmtypes.Float64  `json:"volume"`
	VolumeUSDC        pmtypes.Float64  `json:"volume_usdc"`
	RealizedPnL       pmtypes.Float64  `json:"realized_pnl"`
	RealizedMarketPnL pmtypes.Float64  `json:"realized_market_pnl"`
	RealizedComboPnL  pmtypes.Float64  `json:"realized_combo_pnl"`
	RealizedLPPnL     pmtypes.Float64  `json:"realized_lp_pnl"`
	UnrealizedPnL     *pmtypes.Float64 `json:"unrealized_pnl,omitempty"`
	EconomicPnL       *pmtypes.Float64 `json:"economic_pnl,omitempty"`
	PositionPnL       *pmtypes.Float64 `json:"position_pnl,omitempty"`
	SettledPnL        *pmtypes.Float64 `json:"settled_pnl,omitempty"`
	TradePnL          *pmtypes.Float64 `json:"trade_pnl,omitempty"`
	CashflowNet       *pmtypes.Float64 `json:"cashflow_net,omitempty"`
	Deposits          *pmtypes.Float64 `json:"deposits,omitempty"`
	Withdrawals       *pmtypes.Float64 `json:"withdrawals,omitempty"`
	Fees              *pmtypes.Float64 `json:"fees,omitempty"`
	FeesPaid          *pmtypes.Float64 `json:"fees_paid,omitempty"`
	FeesRefunded      *pmtypes.Float64 `json:"fees_refunded,omitempty"`
	MakerRebate       *pmtypes.Float64 `json:"maker_rebate,omitempty"`
	TakerRebate       *pmtypes.Float64 `json:"taker_rebate,omitempty"`
	RewardIncome      *pmtypes.Float64 `json:"reward_income,omitempty"`
	SponsoredIncome   *pmtypes.Float64 `json:"sponsored_income,omitempty"`
	ReferralIncome    *pmtypes.Float64 `json:"referral_income,omitempty"`
	WalletIncome      *pmtypes.Float64 `json:"wallet_income,omitempty"`
	YieldIncome       *pmtypes.Float64 `json:"yield_income,omitempty"`
}

// walletFloat accepts the same decimal strings as Float64, including ".42",
// but a blank API observation must not silently become zero.
type walletFloat pmtypes.Float64

func (v *walletFloat) UnmarshalJSON(raw []byte) error {
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("data: blank wallet observation")
		}
	}
	return (*pmtypes.Float64)(v).UnmarshalJSON(raw)
}

// walletActivity is shared by the volume response and every PnL point.
// Pointers and json.Number distinguish absent or null fields from explicit zero.
type walletActivity struct {
	TradeCount json.Number  `json:"trade_count"`
	Volume     *walletFloat `json:"volume"`
	VolumeUSDC *walletFloat `json:"volume_usdc"`
}

func (a walletActivity) volume() (UserVolume, error) {
	count, err := a.TradeCount.Int64()
	if err != nil || count < 0 {
		return UserVolume{}, fmt.Errorf("data: missing or invalid trade_count")
	}
	if a.Volume == nil || *a.Volume < 0 {
		return UserVolume{}, fmt.Errorf("data: missing or invalid volume")
	}
	if a.VolumeUSDC == nil || *a.VolumeUSDC < 0 {
		return UserVolume{}, fmt.Errorf("data: missing or invalid volume_usdc")
	}
	return UserVolume{TradeCount: pmtypes.Int64(count), Volume: pmtypes.Float64(*a.Volume), VolumeUSDC: pmtypes.Float64(*a.VolumeUSDC)}, nil
}

// Keep strict API decoding private so embedding UserPnlPoint does not take
// over the enclosing object's JSON decoder.
type pnlPoint UserPnlPoint

func (p *pnlPoint) UnmarshalJSON(data []byte) error {
	var wire struct {
		UserPnlPoint
		Fees              *walletFloat `json:"fees"`
		TradeCount        json.Number  `json:"trade_count"`
		Volume            *walletFloat `json:"volume"`
		VolumeUSDC        *walletFloat `json:"volume_usdc"`
		Timestamp         json.Number  `json:"timestamp"`
		SourceBlock       json.Number  `json:"source_block"`
		RealizedPnL       *walletFloat `json:"realized_pnl"`
		RealizedMarketPnL *walletFloat `json:"realized_market_pnl"`
		RealizedComboPnL  *walletFloat `json:"realized_combo_pnl"`
		RealizedLPPnL     *walletFloat `json:"realized_lp_pnl"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	activity := walletActivity{TradeCount: wire.TradeCount, Volume: wire.Volume, VolumeUSDC: wire.VolumeUSDC}
	v, err := activity.volume()
	if err != nil {
		return err
	}
	timestamp, err := wire.Timestamp.Int64()
	if err != nil || timestamp < 0 {
		return fmt.Errorf("data: missing or invalid timestamp")
	}
	block, err := wire.SourceBlock.Int64()
	if err != nil || block < 0 {
		return fmt.Errorf("data: missing or invalid source_block")
	}
	result := pnlPoint(wire.UserPnlPoint)
	result.Fees = (*pmtypes.Float64)(wire.Fees)
	result.Timestamp = pmtypes.Int64(timestamp)
	result.SourceBlock = pmtypes.Int64(block)
	result.TradeCount, result.Volume, result.VolumeUSDC = v.TradeCount, v.Volume, v.VolumeUSDC
	for _, field := range []struct {
		name   string
		number *walletFloat
		dst    *pmtypes.Float64
	}{
		{"realized_pnl", wire.RealizedPnL, &result.RealizedPnL},
		{"realized_market_pnl", wire.RealizedMarketPnL, &result.RealizedMarketPnL},
		{"realized_combo_pnl", wire.RealizedComboPnL, &result.RealizedComboPnL},
		{"realized_lp_pnl", wire.RealizedLPPnL, &result.RealizedLPPnL},
	} {
		if field.number == nil {
			return fmt.Errorf("data: missing or invalid %s", field.name)
		}
		*field.dst = pmtypes.Float64(*field.number)
	}
	*p = result
	return nil
}

// UserPnlSeries is returned inside Envelope by GET /v2/user-pnl.
type UserPnlSeries struct {
	ProxyWallet    string         `json:"proxy_wallet"`
	Interval       string         `json:"interval"`
	Fidelity       string         `json:"fidelity"`
	SourceFidelity string         `json:"source_fidelity"`
	Points         []UserPnlPoint `json:"points"`
}

// UserPnlParams filters GET /v2/user-pnl requests.
type UserPnlParams struct {
	User     string
	Interval string
	Fidelity string
}

func (p *UserPnlParams) valuesWith(user string) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", user)
	setString(q, "interval", p.Interval)
	setString(q, "fidelity", p.Fidelity)
	return q
}

// UserStats is returned inside Envelope by GET /v2/user-stats.
type UserStats struct {
	ProxyWallet string          `json:"proxy_wallet"`
	Trades      pmtypes.Int64   `json:"trades"`
	Views       pmtypes.Int64   `json:"views"`
	BiggestWin  pmtypes.Float64 `json:"biggest_win"`
	JoinDate    *pmtypes.Int64  `json:"join_date,omitempty"`
	AllTimePnL  *UserPnlPoint   `json:"all_time_pnl,omitempty"`
}

// UserVolume is returned inside Envelope by GET /v2/user-volume.
type UserVolume struct {
	TradeCount pmtypes.Int64   `json:"trade_count"`
	Volume     pmtypes.Float64 `json:"volume"`
	VolumeUSDC pmtypes.Float64 `json:"volume_usdc"`
}

// UserVolumeParams filters GET /v2/user-volume requests.
type UserVolumeParams struct {
	User  string
	Start int64
	End   int64
}

func (p *UserVolumeParams) valuesWith(user string) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", user)
	setInt64(q, "start", p.Start)
	setInt64(q, "end", p.End)
	return q
}

// LeaderboardEntry is one ranked row returned by GET /v2/leaderboard.
type LeaderboardEntry struct {
	Rank         pmtypes.Int     `json:"rank"`
	UserID       string          `json:"user_id"`
	UserName     string          `json:"user_name"`
	XUsername    string          `json:"x_username"`
	ProfileImage string          `json:"profile_image"`
	Verified     bool            `json:"verified"`
	PnL          pmtypes.Float64 `json:"pnl"`
	Volume       pmtypes.Float64 `json:"volume"`
}

// LeaderboardUserEntry is returned inside Envelope by GET /v2/leaderboard?user=...
type LeaderboardUserEntry struct {
	UserID       string          `json:"user_id"`
	UserName     string          `json:"user_name"`
	XUsername    string          `json:"x_username"`
	ProfileImage string          `json:"profile_image"`
	Verified     bool            `json:"verified"`
	PnL          pmtypes.Float64 `json:"pnl"`
	Volume       pmtypes.Float64 `json:"volume"`
	RankPnL      *pmtypes.Int    `json:"rank_pnl,omitempty"`
	RankVolume   *pmtypes.Int    `json:"rank_volume,omitempty"`
}

// LeaderboardParams filters GET /v2/leaderboard page queries.
type LeaderboardParams struct {
	TimePeriod string
	Category   string
	SortBy     string
	Limit      int
	Cursor     string
}

func (p *LeaderboardParams) values() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "time_period", p.TimePeriod)
	setString(q, "category", p.Category)
	setString(q, "sort_by", p.SortBy)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	return q
}

// UserLeaderboardParams filters GET /v2/leaderboard single-user queries.
type UserLeaderboardParams struct {
	User       string
	TimePeriod string
	Category   string
	SortBy     string
}

func (p *UserLeaderboardParams) valuesWith(user string) url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "user", user)
	setString(q, "time_period", p.TimePeriod)
	setString(q, "category", p.Category)
	setString(q, "sort_by", p.SortBy)
	return q
}

// BiggestWinner is one row returned by GET /v2/biggest-winners.
type BiggestWinner struct {
	WinRank      pmtypes.Int     `json:"win_rank"`
	UserID       string          `json:"user_id"`
	UserName     string          `json:"user_name"`
	ProfileImage string          `json:"profile_image"`
	Kind         string          `json:"kind"`
	ConditionID  string          `json:"condition_id"`
	PositionID   pmtypes.String  `json:"position_id"`
	EventID      pmtypes.Int64   `json:"event_id"`
	EventSlug    string          `json:"event_slug"`
	EventTitle   string          `json:"event_title"`
	InitialValue pmtypes.Float64 `json:"initial_value"`
	FinalValue   pmtypes.Float64 `json:"final_value"`
	PnL          pmtypes.Float64 `json:"pnl"`
	ResolvedAt   pmtypes.Int64   `json:"resolved_at"`
}

// BiggestWinnersParams filters GET /v2/biggest-winners requests.
type BiggestWinnersParams struct {
	TimePeriod string
	Category   string
	Limit      int
	Cursor     string
}

func (p *BiggestWinnersParams) values() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "time_period", p.TimePeriod)
	setString(q, "category", p.Category)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	return q
}

// BuilderStanding is one row returned by GET /v2/builders/leaderboard.
type BuilderStanding struct {
	Rank         pmtypes.Int64   `json:"rank"`
	BuilderName  string          `json:"builder_name"`
	BuilderCode  string          `json:"builder_code"`
	ProfileImage string          `json:"profile_image"`
	Verified     bool            `json:"verified"`
	Volume       pmtypes.Float64 `json:"volume"`
	ActiveUsers  pmtypes.Int64   `json:"active_users"`
}

// BuilderLeaderboardParams filters GET /v2/builders/leaderboard requests.
type BuilderLeaderboardParams struct {
	TimePeriod string
	Limit      int
	Cursor     string
}

func (p *BuilderLeaderboardParams) values() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "time_period", p.TimePeriod)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	return q
}

// BuilderVolumePoint is one time-series point returned by GET /v2/builders/volume.
type BuilderVolumePoint struct {
	Date         string          `json:"date"`
	Rank         pmtypes.Int64   `json:"rank"`
	BuilderName  string          `json:"builder_name"`
	BuilderCode  string          `json:"builder_code"`
	ProfileImage string          `json:"profile_image"`
	Verified     bool            `json:"verified"`
	Volume       pmtypes.Float64 `json:"volume"`
	ActiveUsers  pmtypes.Int64   `json:"active_users"`
}

// BuilderVolumeParams filters GET /v2/builders/volume requests.
type BuilderVolumeParams struct {
	Interval string
	Limit    int
}

func (p *BuilderVolumeParams) values() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	setString(q, "interval", p.Interval)
	setInt(q, "limit", p.Limit)
	return q
}
