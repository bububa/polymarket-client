package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/bububa/polymarket-client/internal/polyhttp"
	pmtypes "github.com/bububa/polymarket-client/shared"
)

type ComboPositionStatus string

const (
	ComboPositionOpen            ComboPositionStatus = "OPEN"
	ComboPositionPartial         ComboPositionStatus = "PARTIAL"
	ComboPositionResolvedWin     ComboPositionStatus = "RESOLVED_WIN"
	ComboPositionResolvedLoss    ComboPositionStatus = "RESOLVED_LOSS"
	ComboPositionResolvedPartial ComboPositionStatus = "RESOLVED_PARTIAL"
	ComboPositionRedeemable      ComboPositionStatus = "REDEEMABLE"
)

type ComboPositionSort string

const (
	ComboPositionSortFirstEntry   ComboPositionSort = "FIRST_ENTRY"
	ComboPositionSortEntryCost    ComboPositionSort = "ENTRY_COST"
	ComboPositionSortCurrentValue ComboPositionSort = "CURRENT_VALUE"
	ComboPositionSortUpdated      ComboPositionSort = "UPDATED"
)

// ComboPositionParams filters GET /v2/positions/combos requests.
type ComboPositionParams struct {
	User          string
	Conditions    []string
	Status        ComboPositionStatus
	Statuses      []ComboPositionStatus
	SortBy        ComboPositionSort
	SortDirection SortDirection
	Limit         int
	Cursor        string
	UpdatedAfter  *int64
	UpdatedBefore *int64
}

func (p *ComboPositionParams) effectiveStatuses() []ComboPositionStatus {
	if len(p.Statuses) == 0 {
		if p.Status == "" {
			return nil
		}
		return []ComboPositionStatus{p.Status}
	}
	out := make([]ComboPositionStatus, 0, len(p.Statuses)+1)
	if p.Status != "" {
		out = append(out, p.Status)
	}
	for _, s := range p.Statuses {
		dup := false
		for _, existing := range out {
			if existing == s {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}

func (p *ComboPositionParams) valuesWith(user string, conditions []string, statuses []ComboPositionStatus) url.Values {
	q := url.Values{}
	setString(q, "user", user)
	setJoinedList(q, "condition", conditions)
	setCommaList(q, "status", statuses)
	setString(q, "sort_by", string(p.SortBy))
	setString(q, "sort_direction", string(p.SortDirection))
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	setInt64Ptr(q, "updated_after", p.UpdatedAfter)
	setInt64Ptr(q, "updated_before", p.UpdatedBefore)
	return q
}

// ComboActivityParams filters GET /v2/activity/combos requests.
type ComboActivityParams struct {
	User       string
	Conditions []string
	Limit      int
	Cursor     string
}

func (p *ComboActivityParams) valuesWith(user string, conditions []string) url.Values {
	q := url.Values{}
	setString(q, "user", user)
	setJoinedList(q, "condition", conditions)
	setInt(q, "limit", p.Limit)
	setString(q, "cursor", p.Cursor)
	return q
}

// ComboPosition is one row in Page[ComboPosition] from GET /v2/positions/combos.
type ComboPosition struct {
	ConditionID        string              `json:"combo_condition_id"`
	PositionID         pmtypes.String      `json:"combo_position_id"`
	ProxyWallet        string              `json:"proxy_wallet"`
	OutcomeIndex       pmtypes.Int         `json:"outcome_index"`
	OutcomeLabel       string              `json:"outcome_label"`
	CurrentSize        pmtypes.Float64     `json:"current_size"`
	EntryAveragePrice  pmtypes.Float64     `json:"entry_avg_price_usdc"`
	EntryCost          pmtypes.Float64     `json:"entry_cost_usdc"`
	EntryFees          pmtypes.Float64     `json:"entry_fees_usdc"`
	GrossEntryCost     pmtypes.Float64     `json:"gross_entry_cost_usdc"`
	RealizedPayout     pmtypes.Float64     `json:"realized_payout_usdc"`
	Status             ComboPositionStatus `json:"status"`
	Redeemable         bool                `json:"redeemable"`
	FirstEntryAt       pmtypes.Time        `json:"first_entry_at"`
	FirstEntryAtMicros *pmtypes.Int64      `json:"first_entry_at_micros,omitempty"`
	ResolvedAt         *pmtypes.Time       `json:"resolved_at,omitempty"`
	UpdatedAt          pmtypes.Time        `json:"updated_at"`
	UpdatedAtMicros    pmtypes.Int64       `json:"updated_at_micros"`
	LegsTotal          pmtypes.Int         `json:"legs_total"`
	LegsResolved       pmtypes.Int         `json:"legs_resolved"`
	LegsPending        pmtypes.Int         `json:"legs_pending"`
	Legs               []ComboLeg          `json:"legs"`
}

// ComboLeg describes one leg inside a ComboPosition or ComboActivity.
type ComboLeg struct {
	Index        pmtypes.Int         `json:"leg_index"`
	PositionID   pmtypes.String      `json:"leg_position_id"`
	ConditionID  string              `json:"leg_condition_id"`
	OutcomeIndex pmtypes.Int         `json:"leg_outcome_index"`
	OutcomeLabel string              `json:"leg_outcome_label"`
	Status       ComboPositionStatus `json:"leg_status"`
	ResolvedAt   *pmtypes.Time       `json:"leg_resolved_at,omitempty"`
	CurrentPrice pmtypes.Float64     `json:"leg_current_price"`
	Market       *ComboLegMarket     `json:"market,omitempty"`
}

// ComboLegMarket describes the underlying market of a combo leg.
type ComboLegMarket struct {
	MarketID         pmtypes.String   `json:"market_id"`
	Slug             string           `json:"slug"`
	Title            string           `json:"title"`
	Question         string           `json:"question,omitempty"`
	GroupItemTitle   string           `json:"group_item_title,omitempty"`
	Outcome          string           `json:"outcome"`
	Outcomes         []string         `json:"outcomes,omitempty"`
	ImageURL         string           `json:"image_url"`
	IconURL          string           `json:"icon_url"`
	Category         string           `json:"category"`
	Subcategory      string           `json:"subcategory"`
	SportsMarketType string           `json:"sports_market_type,omitempty"`
	Line             *pmtypes.Float64 `json:"line,omitempty"`
	Tags             []string         `json:"tags"`
	EndDate          pmtypes.Time     `json:"end_date"`
	Event            *ComboLegEvent   `json:"event,omitempty"`
}

// ComboLegEvent describes the parent event of a combo leg market.
type ComboLegEvent struct {
	EventID    pmtypes.String `json:"event_id"`
	EventSlug  string         `json:"event_slug"`
	EventTitle string         `json:"event_title"`
	EventImage string         `json:"event_image"`
}

type ComboActivityType string

const (
	ComboActivitySplit    ComboActivityType = "SPLIT"
	ComboActivityMerge    ComboActivityType = "MERGE"
	ComboActivityConvert  ComboActivityType = "CONVERT"
	ComboActivityCompress ComboActivityType = "COMPRESS"
	ComboActivityWrap     ComboActivityType = "WRAP"
	ComboActivityUnwrap   ComboActivityType = "UNWRAP"
	ComboActivityRedeem   ComboActivityType = "REDEEM"
)

// UnknownComboActivity preserves a lifecycle event introduced by the server
// before this client has a typed representation for it.
type UnknownComboActivity struct {
	Type ComboActivityType
	Raw  json.RawMessage
}

// ComboActivity is one row in Page[ComboActivity] from GET /v2/activity/combos.
type ComboActivity struct {
	ID              pmtypes.String    `json:"id"`
	Type            ComboActivityType `json:"type"`
	ProxyWallet     string            `json:"proxy_wallet"`
	ConditionID     string            `json:"combo_condition_id"`
	PositionID      pmtypes.String    `json:"combo_position_id"`
	AmountUSDC      *pmtypes.Float64  `json:"amount_usdc,omitempty"`
	PayoutUSDC      *pmtypes.Float64  `json:"payout_usdc,omitempty"`
	Timestamp       pmtypes.Int64     `json:"timestamp"`
	TransactionHash string            `json:"transaction_hash"`
	BlockNumber     pmtypes.Int64     `json:"block_number"`
	Legs            []ComboLeg        `json:"legs"`
	Raw             json.RawMessage   `json:"-"`
}

func (a *ComboActivity) UnmarshalJSON(data []byte) error {
	rawBuf := a.Raw[:0]
	type alias ComboActivity
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*a = ComboActivity(out)
	a.Raw = append(rawBuf, data...)
	return nil
}

func (a *ComboActivity) IsKnown() bool {
	if a == nil {
		return false
	}
	switch a.Type {
	case ComboActivitySplit, ComboActivityMerge, ComboActivityConvert, ComboActivityCompress,
		ComboActivityWrap, ComboActivityUnwrap, ComboActivityRedeem:
		return true
	default:
		return false
	}
}

func (a *ComboActivity) Unknown() *UnknownComboActivity {
	if a == nil || a.IsKnown() {
		return nil
	}
	return &UnknownComboActivity{Type: a.Type, Raw: append(json.RawMessage(nil), a.Raw...)}
}

// GetComboPositions writes combo positions into out via GET /v2/positions/combos.
func (c *Client) GetComboPositions(ctx context.Context, params *ComboPositionParams, out *Page[ComboPosition]) error {
	if params == nil {
		return errors.New("data: combo position params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	user := strings.TrimSpace(params.User)
	if user == "" {
		return errors.New("data: user is required")
	}
	conditions := cleanStringSlice(params.Conditions)
	if err := validateConditionsLimit(conditions, MaxConditionsPerQuery); err != nil {
		return err
	}
	if err := validatePageLimit("combo positions", params.Limit, 1000); err != nil {
		return err
	}
	if params.UpdatedAfter != nil && *params.UpdatedAfter < 0 {
		return errors.New("data: updated_after must be non-negative")
	}
	if params.UpdatedBefore != nil && *params.UpdatedBefore < 0 {
		return errors.New("data: updated_before must be non-negative")
	}
	if params.UpdatedAfter != nil && params.UpdatedBefore != nil && *params.UpdatedBefore < *params.UpdatedAfter {
		return errors.New("data: updated_before must be >= updated_after")
	}
	if params.Statuses != nil && len(params.Statuses) == 0 {
		return errors.New("data: explicit statuses must not be empty")
	}
	if (params.UpdatedAfter != nil && *params.UpdatedAfter > 253402300799) || (params.UpdatedBefore != nil && *params.UpdatedBefore > 253402300799) {
		return errors.New("data: combo timestamps exceed maximum Unix seconds")
	}
	if err := validateDirection(params.SortDirection); err != nil {
		return err
	}
	switch params.SortBy {
	case "", ComboPositionSortFirstEntry, ComboPositionSortEntryCost, ComboPositionSortCurrentValue, ComboPositionSortUpdated:
	default:
		return errors.New("data: invalid combo sort_by")
	}
	statuses := params.effectiveStatuses()
	for _, status := range statuses {
		switch status {
		case ComboPositionRedeemable:
			if len(statuses) > 1 {
				return errors.New("data: status REDEEMABLE cannot be combined with other statuses")
			}
		case ComboPositionOpen, ComboPositionPartial, ComboPositionResolvedWin, ComboPositionResolvedLoss, ComboPositionResolvedPartial:
		default:
			return errors.New("data: invalid combo position status")
		}
	}
	return c.http.GetJSON(ctx, "/v2/positions/combos", params.valuesWith(user, conditions, statuses), polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetComboActivity writes combo lifecycle and redemption events into out via GET /v2/activity/combos.
func (c *Client) GetComboActivity(ctx context.Context, params *ComboActivityParams, out *Page[ComboActivity]) error {
	if params == nil {
		return errors.New("data: combo activity params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	user := strings.TrimSpace(params.User)
	if user == "" {
		return errors.New("data: user is required")
	}
	conditions := cleanStringSlice(params.Conditions)
	if err := validateConditionsLimit(conditions, MaxConditionsPerQuery); err != nil {
		return err
	}
	if err := validatePageLimit("combo activity", params.Limit, 1000); err != nil {
		return err
	}
	return c.http.GetJSON(ctx, "/v2/activity/combos", params.valuesWith(user, conditions), polyhttp.AuthNone, polyhttp.Fresh(out))
}
