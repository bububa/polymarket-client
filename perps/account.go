package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/bububa/polymarket-client/perps/internal/wire"
	"github.com/bububa/polymarket-client/shared"
)

// Balance describes an asset balance and its quote value.
type Balance struct {
	Asset   string `json:"asset,omitempty"`
	Balance string `json:"balance,omitempty"`
	Value   string `json:"value,omitempty"`
}

// PublicPosition describes the portion of a position visible to anonymous callers.
type PublicPosition struct {
	InstrumentID   InstrumentID `json:"instrument_id,omitempty"`
	Symbol         string       `json:"symbol,omitempty"`
	Size           string       `json:"size,omitempty"`
	EntryPrice     string       `json:"entry_price,omitempty"`
	UnrealizedPnL  string       `json:"unrealized_pnl,omitempty"`
	ReturnOnEquity string       `json:"return_on_equity,omitempty"`
	Leverage       *uint32      `json:"leverage,omitempty"`
}

// Position describes an authenticated account's position and margin.
type Position struct {
	PublicPosition
	Leverage          uint32  `json:"leverage,omitempty"`
	Cross             bool    `json:"cross,omitempty"`
	InitialMargin     string  `json:"initial_margin,omitempty"`
	MaintenanceMargin string  `json:"maintenance_margin,omitempty"`
	PositionValue     string  `json:"position_value,omitempty"`
	LiquidationPrice  *string `json:"liquidation_price,omitempty"`
	CumulativeFunding string  `json:"cumulative_funding,omitempty"`
	ADLIndex          *uint32 `json:"adl_index,omitempty"`
	Sequence          *uint64 `json:"sequence,omitempty"`
	ShareUnitVersion  *uint64 `json:"share_unit_version,omitempty"`
}

// UnmarshalJSON populates both the legacy private leverage field and the
// embedded public view from the single wire field.
func (p *Position) UnmarshalJSON(data []byte) error {
	type wirePosition Position
	next := wirePosition(*p)
	wire := struct {
		*wirePosition
		Leverage json.RawMessage `json:"leverage,omitempty"`
	}{wirePosition: &next}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Leverage != nil {
		var leverage *uint32
		if err := json.Unmarshal(wire.Leverage, &leverage); err != nil {
			return err
		}
		next.PublicPosition.Leverage = leverage
		next.Leverage = 0
		if leverage != nil {
			next.Leverage = *leverage
		}
	}
	*p = Position(next)
	return nil
}

// MarginSummary holds the account's aggregate equity and margin figures.
type MarginSummary struct {
	TotalAccountValue      string `json:"total_account_value,omitempty"`
	AvailableOrderMargin   string `json:"available_order_margin,omitempty"`
	TotalInitialMargin     string `json:"total_initial_margin,omitempty"`
	TotalMaintenanceMargin string `json:"total_maintenance_margin,omitempty"`
	TotalPositionValue     string `json:"total_position_value,omitempty"`
}

// Portfolio is a private snapshot of positions, equity and withdrawable collateral.
type Portfolio struct {
	Positions     []Position            `json:"positions,omitempty"`
	Margin        MarginSummary         `json:"margin,omitzero"`
	Withdrawable  string                `json:"withdrawable,omitempty"`
	InLiquidation bool                  `json:"in_liquidation,omitempty"`
	FeeTier       uint32                `json:"fee_tier,omitempty"`
	Timestamp     int64                 `json:"timestamp,omitempty"`
	Sequence      *uint64               `json:"sequence,omitempty"`
	Coverage      *PortfolioCoverage    `json:"coverage,omitempty"`
	TradingCredit *TradingCreditBalance `json:"trading_credit,omitempty"`
}

// TradingCreditBalance reports the account's available credit and locked profit.
type TradingCreditBalance struct {
	Balance      string `json:"balance,omitempty"`
	LockedProfit string `json:"locked_profit,omitempty"`
}

// PortfolioCoverage describes the availability of metadata and collateral valuation.
type PortfolioCoverage struct {
	MetadataAvailable    *bool          `json:"metadata_available,omitempty"`
	MissingInstrumentIDs []InstrumentID `json:"missing_instrument_ids,omitempty"`
	Collateral           string         `json:"collateral,omitempty"`
}

// PublicPortfolio holds public position snapshots for an account address.
type PublicPortfolio struct {
	Positions []PublicPosition   `json:"positions,omitempty"`
	Equity    string             `json:"equity,omitempty"`
	Timestamp int64              `json:"timestamp,omitempty"`
	Coverage  *PortfolioCoverage `json:"coverage,omitempty"`
}

// BuilderTerms identifies the builder and fee rate attributed to an order or fill.
type BuilderTerms struct {
	Address string `json:"address,omitempty"`
	FeeRate string `json:"fee_rate,omitempty"`
}

// TPSLOrderFields describes a take-profit or stop-loss order.
type TPSLOrderFields struct {
	Kind            string  `json:"kind,omitempty"`
	Scope           string  `json:"scope,omitempty"`
	TriggerPrice    string  `json:"trp,omitempty"`
	ParentOrderID   *uint64 `json:"parent_oid,omitempty"`
	ArmedQuantity   string  `json:"armed_qty,omitempty"`
	SlippageBPS     *uint32 `json:"slip_bps,omitempty"`
	TrailingBPS     *uint32 `json:"trail_bps,omitempty"`
	ActivationPrice string  `json:"act,omitempty"`
	TrailingAnchor  string  `json:"trail_anchor,omitempty"`
	TrailingActive  *bool   `json:"trail_active,omitempty"`
}

// Order is the latest known state of an account order.
type Order struct {
	OrderID          uint64           `json:"order_id,omitempty"`
	InstrumentID     InstrumentID     `json:"instrument_id,omitempty"`
	Buy              bool             `json:"buy,omitempty"`
	Price            string           `json:"price,omitempty"`
	Quantity         string           `json:"quantity,omitempty"`
	TimeInForce      string           `json:"tif,omitempty"`
	PostOnly         bool             `json:"post_only,omitempty"`
	ReduceOnly       bool             `json:"ro,omitempty"`
	RestingQuantity  string           `json:"resting_quantity,omitempty"`
	FilledQuantity   string           `json:"filled_quantity,omitempty"`
	Status           string           `json:"status,omitempty"`
	CreatedTimestamp int64            `json:"created_timestamp,omitempty"`
	UpdatedTimestamp int64            `json:"updated_timestamp,omitempty"`
	ClientOrderID    string           `json:"client_order_id,omitempty"`
	TPSL             *TPSLOrderFields `json:"tpsl,omitempty"`
	Builder          *BuilderTerms    `json:"builder,omitempty"`
}

// OrdersParams filters historical order snapshots. Timestamps use Unix milliseconds.
type OrdersParams struct {
	OrderID        *uint64
	ClientOrderID  string
	InstrumentID   *InstrumentID
	StartTimestamp *int64
	EndTimestamp   *int64
	// Cursor continues an order history page. Keep the other filters unchanged.
	Cursor string
}

// OrdersPage contains one page of order snapshots and the venue's next cursor.
type OrdersPage struct {
	Data       []Order `json:"data,omitempty"`
	NextCursor string  `json:"next_cursor,omitempty"`
}

// AccountStats contains seven-day account trading statistics.
type AccountStats struct {
	Volume7D            string  `json:"volume_7d,omitempty"`
	TakerVolume7D       string  `json:"taker_volume_7d,omitempty"`
	MakerVolume7D       string  `json:"maker_volume_7d,omitempty"`
	AccountMakerShare7D string  `json:"account_maker_share_7d,omitempty"`
	EntityMakerShare7D  *string `json:"entity_maker_share_7d,omitempty"`
	EntityID            *uint64 `json:"entity_id,omitempty"`
	EntityName          string  `json:"entity_name,omitempty"`
}

// AccountLimits contains current usage and limits for the authenticated account.
type AccountLimits struct {
	ActionsPerMinute      uint64 `json:"actions_per_minute,omitempty"`
	ActionsPerMinuteLimit uint64 `json:"actions_per_minute_limit,omitempty"`
	ActionsBurst          uint64 `json:"actions_burst,omitempty"`
	ActionsBurstLimit     uint64 `json:"actions_burst_limit,omitempty"`
	OpenOrders            uint64 `json:"open_orders,omitempty"`
	OpenOrdersLimit       uint64 `json:"open_orders_limit,omitempty"`
	Reset                 int64  `json:"reset,omitempty"`
	MessagesPerMinute     uint64 `json:"messages_per_minute,omitempty"`
}

// AccountConfig is the resolved leverage and margin mode for an instrument.
type AccountConfig struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Leverage     uint32       `json:"leverage,omitempty"`
	Cross        bool         `json:"cross,omitempty"`
}

// AutoCancelStatus reports the current scheduled cancellation, if any.
type AutoCancelStatus struct {
	Deadline   int64  `json:"deadline,omitempty"`
	Triggered  uint64 `json:"triggered,omitempty"`
	DailyLimit uint64 `json:"daily_limit,omitempty"`
	NextReset  int64  `json:"next_reset,omitempty"`
}

// GetBalances retrieves the authenticated account's asset balances.
func (c *Client) GetBalances(ctx context.Context) ([]Balance, error) {
	rows, err := accountList[json.RawMessage](ctx, c, "balances", nil)
	if err != nil {
		return nil, err
	}
	return wire.DecodeRows[Balance](rows, "balance", "asset", "balance", "value")
}

// GetPortfolio retrieves the authenticated account's positions and margin.
func (c *Client) GetPortfolio(ctx context.Context, out *Portfolio) error {
	if out == nil {
		return ErrNilOutput
	}
	var data json.RawMessage
	if err := accountGet(ctx, c, "portfolio", nil, &data); err != nil {
		return err
	}
	var snapshot Portfolio
	if err := wire.DecodePortfolio(data, &snapshot); err != nil {
		return err
	}
	*out = snapshot
	return nil
}

// GetPublicPortfolio reads the anonymous portfolio view for an account.
func (c *Client) GetPublicPortfolio(ctx context.Context, address string, out *PublicPortfolio) error {
	if out == nil {
		return ErrNilOutput
	}
	if !validAddress(address) {
		return errors.New("perps: invalid account address")
	}
	var response struct {
		PublicPortfolio
		Positions shared.Slice[PublicPosition] `json:"positions,omitempty"`
	}
	if err := getInto(ctx, c, "portfolio", url.Values{"address": {address}}, &response); err != nil {
		return err
	}
	response.PublicPortfolio.Positions = response.Positions
	*out = response.PublicPortfolio
	return nil
}

// GetOpenOrders retrieves currently resting orders, optionally for one instrument.
func (c *Client) GetOpenOrders(ctx context.Context, filter *InstrumentFilter) ([]Order, error) {
	query := filter.query()
	rows, err := accountList[json.RawMessage](ctx, c, "open-orders", query)
	if err != nil {
		return nil, err
	}
	return decodeOrders(rows, query)
}

func decodeOrders(rows []json.RawMessage, query url.Values) ([]Order, error) {
	orders, err := wire.DecodeRows[Order](rows, "order", "order_id", "instrument_id", "status")
	if err != nil {
		return nil, err
	}
	orderID, clientOrderID, instrumentID := query.Get("order_id"), query.Get("client_order_id"), query.Get("instrument_id")
	for i, order := range orders {
		if (orderID != "" && orderID != strconv.FormatUint(order.OrderID, 10)) ||
			(clientOrderID != "" && clientOrderID != order.ClientOrderID) ||
			(instrumentID != "" && instrumentID != strconv.FormatUint(uint64(order.InstrumentID), 10)) {
			return nil, fmt.Errorf("perps: order at index %d does not match the requested filters", i)
		}
	}
	return orders, nil
}

// GetOrders retrieves up to 100 historical order snapshots from one page.
// Use GetOrdersPage to obtain the continuation.
func (c *Client) GetOrders(ctx context.Context, params *OrdersParams) ([]Order, error) {
	var page OrdersPage
	if err := c.GetOrdersPage(ctx, params, &page); err != nil {
		return nil, err
	}
	return page.Data, nil
}

// GetOrdersPage reads one page of historical orders. Pass the returned
// NextCursor as OrdersParams.Cursor, or stop when NextCursor is empty.
func (c *Client) GetOrdersPage(ctx context.Context, params *OrdersParams, out *OrdersPage) error {
	if out == nil {
		return ErrNilOutput
	}
	query := make(url.Values)
	if params != nil {
		if err := validateWindow(params.StartTimestamp, params.EndTimestamp); err != nil {
			return err
		}
		setWindow(query, params.StartTimestamp, params.EndTimestamp)
		if params.OrderID != nil {
			query.Set("order_id", strconv.FormatUint(*params.OrderID, 10))
		}
		setOptionalQuery(query, "client_order_id", params.ClientOrderID)
		if params.InstrumentID != nil {
			setInstrumentID(query, *params.InstrumentID)
		}
		setOptionalQuery(query, "cursor", params.Cursor)
	}
	var rows shared.Slice[json.RawMessage]
	cursor, err := accountGetWithNextCursor(ctx, c, "orders", query, &rows)
	if err != nil {
		return err
	}
	if cursor != "" && cursor == query.Get("cursor") {
		return errors.New("perps: orders response cursor did not advance")
	}
	orders, err := decodeOrders(rows, query)
	if err != nil {
		return err
	}
	*out = OrdersPage{Data: orders, NextCursor: cursor}
	return nil
}

func accountGetWithNextCursor[T any](ctx context.Context, c *Client, route string, query url.Values, out *T) (string, error) {
	var cursor string
	client := *c
	accountHTTP := *c.accountHTTP
	accountHTTP.OnResponse = func(resp *http.Response) {
		cursor = resp.Header.Get("X-Next-Cursor")
		if c.accountHTTP.OnResponse != nil {
			c.accountHTTP.OnResponse(resp)
		}
	}
	client.accountHTTP = &accountHTTP
	if err := accountGet(ctx, &client, route, query, out); err != nil {
		return "", err
	}
	return cursor, nil
}

// GetAccountStats retrieves seven-day trading statistics.
func (c *Client) GetAccountStats(ctx context.Context, out *AccountStats) error {
	return accountGet(ctx, c, "stats", nil, out)
}

// GetAccountLimits retrieves the account's effective limits and recent usage.
func (c *Client) GetAccountLimits(ctx context.Context, out *AccountLimits) error {
	if out == nil {
		return ErrNilOutput
	}
	var raw json.RawMessage
	if err := accountGet(ctx, c, "limits", nil, &raw); err != nil {
		return err
	}
	if err := wire.RequireFields(raw, "actions_per_minute", "actions_per_minute_limit", "actions_burst",
		"actions_burst_limit", "open_orders", "open_orders_limit", "reset", "messages_per_minute"); err != nil {
		return fmt.Errorf("perps: incomplete account limits: %w", err)
	}
	var limits AccountLimits
	if err := json.Unmarshal(raw, &limits); err != nil {
		return fmt.Errorf("perps: decode account limits: %w", err)
	}
	*out = limits
	return nil
}

// GetAccountConfig retrieves the account's per-instrument settings.
func (c *Client) GetAccountConfig(ctx context.Context, filter *InstrumentFilter) ([]AccountConfig, error) {
	query := filter.query()
	raw, err := accountList[json.RawMessage](ctx, c, "config", query)
	if err != nil {
		return nil, err
	}
	rows, err := wire.DecodeRows[AccountConfig](raw, "account config", "instrument_id", "leverage", "cross")
	if err != nil {
		return nil, err
	}
	if instrumentID := query.Get("instrument_id"); instrumentID != "" {
		for i, row := range rows {
			if instrumentID != strconv.FormatUint(uint64(row.InstrumentID), 10) {
				return nil, fmt.Errorf("perps: account config at index %d does not match the requested instrument", i)
			}
		}
	}
	return rows, nil
}

// GetAutoCancelStatus reads the account's dead-man switch schedule.
func (c *Client) GetAutoCancelStatus(ctx context.Context, out *AutoCancelStatus) error {
	if out == nil {
		return ErrNilOutput
	}
	var status struct {
		Deadline   *int64  `json:"deadline,omitempty"`
		Triggered  *uint64 `json:"triggered,omitempty"`
		DailyLimit *uint64 `json:"daily_limit,omitempty"`
		NextReset  *int64  `json:"next_reset,omitempty"`
	}
	if err := accountGet(ctx, c, "auto-cancel", nil, &status); err != nil {
		return err
	}
	if status.Deadline == nil || status.Triggered == nil || status.DailyLimit == nil || status.NextReset == nil {
		return errors.New("perps: auto-cancel response requires deadline, triggered, daily_limit and next_reset")
	}
	*out = AutoCancelStatus{
		Deadline: *status.Deadline, Triggered: *status.Triggered, DailyLimit: *status.DailyLimit, NextReset: *status.NextReset,
	}
	return nil
}

func accountList[T any](ctx context.Context, c *Client, route string, query url.Values) ([]T, error) {
	var out shared.Slice[T]
	if err := accountGet(ctx, c, route, query, &out); err != nil {
		return nil, err
	}
	return out, nil
}
