package perps

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/bububa/polymarket-client/perps/internal/wire"
	"github.com/bububa/polymarket-client/shared"
)

// CorporateAction tracks a split, rebase, or a related instrument maintenance event.
// Times are Unix milliseconds and share ratios are strings to preserve precision.
type CorporateAction struct {
	EventID                string       `json:"event_id,omitempty"`
	InstrumentID           InstrumentID `json:"instrument_id,omitempty"`
	Kind                   string       `json:"kind,omitempty"`
	Phase                  string       `json:"phase,omitempty"`
	ActionAvailable        string       `json:"action_available,omitempty"`
	Announcement           string       `json:"announcement,omitempty"`
	StatusMessage          string       `json:"status_message,omitempty"`
	OldShares              string       `json:"old_shares,omitempty"`
	NewShares              string       `json:"new_shares,omitempty"`
	ShareUnitVersion       *uint64      `json:"share_unit_version,omitempty"`
	QuantityDecimalsBefore *uint32      `json:"quantity_decimals_before,omitempty"`
	QuantityDecimalsAfter  *uint32      `json:"quantity_decimals_after,omitempty"`
	Fresh                  *bool        `json:"fresh,omitempty"`
	Frozen                 *bool        `json:"frozen,omitempty"`
	ReadinessRestarting    *bool        `json:"readiness_restarting,omitempty"`
	IssuerEffectiveAt      *int64       `json:"issuer_effective_at,omitempty"`
	PlannedPauseAt         *int64       `json:"planned_pause_at,omitempty"`
	StartedAt              *int64       `json:"started_at,omitempty"`
	AppliedAt              *int64       `json:"applied_at,omitempty"`
	ResumedAt              *int64       `json:"resumed_at,omitempty"`
	ReopeningAt            *int64       `json:"reopening_at,omitempty"`
	EarliestReleaseAt      *int64       `json:"earliest_release_at,omitempty"`
	PriceObservedAt        *int64       `json:"price_observed_at,omitempty"`
	UnitHandoffAt          *int64       `json:"unit_handoff_at,omitempty"`
}

// StockSplits contains the instrument maintenance events known to the gateway.
type StockSplits struct {
	Events   []CorporateAction `json:"events,omitempty"`
	Sequence *uint64           `json:"sequence,omitempty"`
}

// GetStockSplits reads stock-split events, optionally for one instrument.
func (c *Client) GetStockSplits(ctx context.Context, filter *InstrumentFilter, out *StockSplits) error {
	if out == nil {
		return ErrNilOutput
	}
	var response struct {
		StockSplits
		Events shared.Slice[CorporateAction] `json:"events,omitempty"`
	}
	if err := getInto(ctx, c, "stock-splits", filter.query(), &response); err != nil {
		return err
	}
	response.StockSplits.Events = response.Events
	*out = response.StockSplits
	return nil
}

// GetTradeHistory reads the authenticated trade-history feed. Keep filters and
// sort fixed when following a cursor. Rows are raw JSON so adjustment entries
// can be consumed alongside fills without discarding event-specific fields.
func (c *Client) GetTradeHistory(ctx context.Context, params *FillsParams, out *HistoryPage[json.RawMessage]) error {
	if out == nil {
		return ErrNilOutput
	}
	query, err := params.query()
	if err != nil {
		return err
	}
	var page historyResponse[json.RawMessage]
	headerCursor, err := accountGetWithNextCursor(ctx, c, "trade-history", query, &page)
	if err != nil {
		return err
	}
	if page.Cursor == "" {
		page.Cursor = headerCursor
	}
	if page.Data == nil || page.More == nil {
		return errors.New("perps: trade history response requires data and more")
	}
	if *page.More && (page.Cursor == "" || page.Cursor == query.Get("cursor")) {
		return errors.New("perps: trade history response requires a new continuation cursor")
	}
	if err := wire.ValidateTradeHistoryRows(page.Data); err != nil {
		return err
	}
	*out = HistoryPage[json.RawMessage]{Data: page.Data, More: *page.More, Cursor: page.Cursor}
	return nil
}
