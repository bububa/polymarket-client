package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/bububa/polymarket-client/perps/internal/wire"
)

// ErrMissingFillsCursor means a fills response has more results but provides
// no usable continuation.
var ErrMissingFillsCursor = errors.New("perps: fills response has no continuation cursor")

// AccountHistoryParams filters account history. Time bounds are Unix milliseconds.
type AccountHistoryParams struct {
	StartTimestamp *int64
	EndTimestamp   *int64
}

func (p *AccountHistoryParams) query() (url.Values, error) {
	q := make(url.Values)
	if p != nil {
		if err := validateWindow(p.StartTimestamp, p.EndTimestamp); err != nil {
			return nil, err
		}
		setWindow(q, p.StartTimestamp, p.EndTimestamp)
	}
	return q, nil
}

func accountHistoryPage[T any](ctx context.Context, c *Client, route string, query url.Values, out *HistoryPage[T]) error {
	var page historyResponse[T]
	if err := accountGet(ctx, c, route, query, &page); err != nil {
		return err
	}
	if page.Data == nil || page.More == nil {
		return fmt.Errorf("perps: %s response requires data and more", route)
	}
	*out = HistoryPage[T]{Data: page.Data, More: *page.More, Cursor: page.Cursor}
	return nil
}

func validatedAccountHistoryPage[T any](
	ctx context.Context, c *Client, route string, query url.Values, out *HistoryPage[T], required ...string,
) error {
	var page HistoryPage[json.RawMessage]
	if err := accountHistoryPage(ctx, c, route, query, &page); err != nil {
		return err
	}
	rows, err := wire.DecodeRows[T](page.Data, route+" record", required...)
	if err != nil {
		return err
	}
	*out = HistoryPage[T]{Data: rows, More: page.More, Cursor: page.Cursor}
	return nil
}

// FillsParams filters fills for a private or public account.
type FillsParams struct {
	AccountHistoryParams
	InstrumentID *InstrumentID
	// Cursor is the server's opaque continuation. Keep all other filters fixed.
	Cursor string
	Sort   SortDirection
}

// PositionFillsParams identifies the current position cycle to query.
type PositionFillsParams struct {
	Address      string
	InstrumentID InstrumentID
	Cursor       string
	Sort         SortDirection
}

// LiquidationDetails describes the liquidation associated with a fill.
type LiquidationDetails struct {
	LiquidatedUser string `json:"liquidated_user,omitempty"`
	Mark           string `json:"mark,omitempty"`
	Method         string `json:"method,omitempty"`
}

// AccountFill is a trade from an account's perspective.
type AccountFill struct {
	TradeID            uint64              `json:"trade_id,omitempty"`
	OrderID            uint64              `json:"order_id,omitempty"`
	InstrumentID       InstrumentID        `json:"instrument_id,omitempty"`
	Side               TradeSide           `json:"side,omitempty"`
	Price              string              `json:"price,omitempty"`
	Quantity           string              `json:"quantity,omitempty"`
	Taker              bool                `json:"taker,omitempty"`
	Fee                string              `json:"fee,omitempty"`
	BuilderFee         string              `json:"builder_fee,omitempty"`
	TotalFee           string              `json:"total_fee,omitempty"`
	FeeAsset           string              `json:"fee_asset,omitempty"`
	PreviousSize       string              `json:"previous_size,omitempty"`
	PreviousEntryPrice string              `json:"previous_entry_price,omitempty"`
	PnL                string              `json:"pnl,omitempty"`
	Liquidation        bool                `json:"liquidation,omitempty"`
	ADL                bool                `json:"adl,omitempty"`
	Timestamp          int64               `json:"timestamp,omitempty"`
	Hash               string              `json:"hash,omitempty"`
	Settlement         bool                `json:"settlement,omitempty"`
	Builder            *BuilderTerms       `json:"builder,omitempty"`
	LiquidationDetails *LiquidationDetails `json:"liquidation_details,omitempty"`
}

// FillsPage contains a page of fills and its server-provided continuation.
type FillsPage = HistoryPage[AccountFill]

func (p *FillsParams) query() (url.Values, error) {
	if p == nil {
		return nil, nil
	}
	q, err := p.AccountHistoryParams.query()
	if err != nil {
		return nil, err
	}
	if p.InstrumentID != nil {
		setInstrumentID(q, *p.InstrumentID)
	}
	return q, setFillPaging(q, p.Cursor, p.Sort)
}

func setFillPaging(q url.Values, cursor string, sort SortDirection) error {
	if sort != "" && sort != SortAscending && sort != SortDescending {
		return errors.New("perps: invalid fills sort direction")
	}
	setOptionalQuery(q, "cursor", cursor)
	setOptionalQuery(q, "sort", string(sort))
	return nil
}

// GetFills retrieves one page of private fills.
func (c *Client) GetFills(ctx context.Context, params *FillsParams, out *FillsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	q, err := params.query()
	if err != nil {
		return err
	}
	return readFills(ctx, c, "fills", q, true, out)
}

// GetPublicFills retrieves one anonymous page of fills for an account.
func (c *Client) GetPublicFills(ctx context.Context, address string, params *FillsParams, out *FillsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	if !validAddress(address) {
		return errors.New("perps: invalid account address")
	}
	q, err := params.query()
	if err != nil {
		return err
	}
	if q == nil {
		q = make(url.Values)
	}
	q.Set("address", address)
	return readFills(ctx, c, "fills", q, false, out)
}

// GetPositionFills reads fills in the current public position cycle. If the
// server rejects a cursor because the cycle changed, restart from page one.
func (c *Client) GetPositionFills(ctx context.Context, params *PositionFillsParams, out *FillsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil || !validAddress(params.Address) {
		return errors.New("perps: valid position fills account address is required")
	}
	q := url.Values{"address": {params.Address}}
	setInstrumentID(q, params.InstrumentID)
	if err := setFillPaging(q, params.Cursor, params.Sort); err != nil {
		return err
	}
	return readFills(ctx, c, "position-fills", q, false, out)
}

func readFills(ctx context.Context, c *Client, route string, q url.Values, private bool, out *FillsPage) error {
	// Preserve the missing-cursor error when a legacy page ends with an
	// incomplete record. DecodeRows checks every record before publishing it.
	type fillsResponse struct {
		historyResponse[json.RawMessage]
		Data []json.RawMessage `json:"data,omitempty"`
	}
	var response fillsResponse
	get := getInto[fillsResponse]
	if private {
		get = accountGet[fillsResponse]
	}
	if err := get(ctx, c, route, q, &response); err != nil {
		return err
	}
	if response.Data == nil || response.More == nil {
		return fmt.Errorf("perps: %s response requires data and more", route)
	}
	legacyCursor := *response.More && response.Cursor == ""
	if legacyCursor {
		// The legacy last-trade-ID cursor is accepted for private fills and
		// unfiltered public fills only.
		requiresServerCursor := route == "position-fills" || (!private && q.Has("instrument_id"))
		if requiresServerCursor || len(response.Data) == 0 {
			return fmt.Errorf("%w: %s", ErrMissingFillsCursor, route)
		}
		if err := wire.RequireFields(response.Data[len(response.Data)-1], "trade_id"); err != nil {
			return fmt.Errorf("%w: %s last fill has no trade ID", ErrMissingFillsCursor, route)
		}
	}
	rows, err := wire.DecodeRows[AccountFill](response.Data, "fill", "trade_id", "order_id", "instrument_id",
		"side", "price", "quantity", "timestamp")
	if err != nil {
		return fmt.Errorf("perps: %s: %w", route, err)
	}
	if instrumentID := q.Get("instrument_id"); instrumentID != "" {
		for i, row := range rows {
			if instrumentID != strconv.FormatUint(uint64(row.InstrumentID), 10) {
				return fmt.Errorf("perps: %s fill at index %d does not match the requested instrument", route, i)
			}
		}
	}
	if legacyCursor {
		response.Cursor = strconv.FormatUint(rows[len(rows)-1].TradeID, 10)
	}
	if *response.More && response.Cursor == q.Get("cursor") {
		return fmt.Errorf("%w: %s cursor did not advance", ErrMissingFillsCursor, route)
	}
	*out = FillsPage{Data: rows, More: *response.More, Cursor: response.Cursor}
	return nil
}

// AccountSeriesParams selects a bounded series of equity or net PnL values.
type AccountSeriesParams struct {
	Interval       KlineInterval
	StartTimestamp int64
	EndTimestamp   *int64
}

// AccountSeriesPoint is an equity or net PnL value at a Unix millisecond timestamp.
type AccountSeriesPoint struct {
	Timestamp int64
	Value     string
}

// UnmarshalJSON decodes the venue's [timestamp, value] tuple.
func (p *AccountSeriesPoint) UnmarshalJSON(data []byte) error {
	var next AccountSeriesPoint
	if err := decodeTuple(data, &next.Timestamp, &next.Value); err != nil {
		return fmt.Errorf("perps: account series point: %w", err)
	}
	*p = next
	return nil
}

// MarshalJSON encodes the venue's [timestamp, value] tuple.
func (p AccountSeriesPoint) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{p.Timestamp, p.Value})
}

// GetAccountEquity retrieves one page of equity series points.
func (c *Client) GetAccountEquity(ctx context.Context, params *AccountSeriesParams, out *HistoryPage[AccountSeriesPoint]) error {
	return accountSeries(ctx, c, "equity", params, out)
}

// GetAccountPnL retrieves one page of net PnL points, inclusive of fees and funding.
func (c *Client) GetAccountPnL(ctx context.Context, params *AccountSeriesParams, out *HistoryPage[AccountSeriesPoint]) error {
	return accountSeries(ctx, c, "pnl", params, out)
}

func accountSeries(
	ctx context.Context, c *Client, route string, p *AccountSeriesParams, out *HistoryPage[AccountSeriesPoint],
) error {
	if out == nil {
		return ErrNilOutput
	}
	if p == nil {
		return errors.New("perps: account series params are required")
	}
	if !p.Interval.Valid() {
		return errors.New("perps: invalid account series interval")
	}
	if route == "pnl" {
		switch p.Interval {
		case Kline1h, Kline4h, Kline1d, Kline1w:
		default:
			return errors.New("perps: invalid PnL interval")
		}
	}
	q, err := (&AccountHistoryParams{StartTimestamp: &p.StartTimestamp, EndTimestamp: p.EndTimestamp}).query()
	if err != nil {
		return err
	}
	q.Set("interval", string(p.Interval))
	return accountHistoryPage(ctx, c, route, q, out)
}

// AccountFundingParams filters funding payments, optionally for one instrument.
type AccountFundingParams struct {
	AccountHistoryParams
	InstrumentID *InstrumentID
}

// FundingPayment is a funding transfer applied to a position.
type FundingPayment struct {
	ID           uint64       `json:"id,omitempty"`
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Size         string       `json:"size,omitempty"`
	FundingRate  string       `json:"funding_rate,omitempty"`
	FundingAsset string       `json:"funding_asset,omitempty"`
	Funding      string       `json:"funding,omitempty"`
	Timestamp    int64        `json:"timestamp,omitempty"`
}

// GetAccountFunding retrieves one page of account funding payments.
func (c *Client) GetAccountFunding(ctx context.Context, params *AccountFundingParams, out *HistoryPage[FundingPayment]) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		var err error
		q, err = params.query()
		if err != nil {
			return err
		}
		if params.InstrumentID != nil {
			setInstrumentID(q, *params.InstrumentID)
		}
	}
	return validatedAccountHistoryPage(ctx, c, "funding", q, out,
		"id", "instrument_id", "size", "funding_rate", "funding_asset", "funding", "timestamp")
}

// BackstopsParams selects backstop history. Keep the bounds unchanged across pages.
type BackstopsParams struct {
	AccountHistoryParams
	Cursor string
}

// AccountBackstop is the account's quote cash transfer for a backstop.
type AccountBackstop struct {
	ID           uint64        `json:"id,omitempty"`
	Cross        bool          `json:"cross,omitempty"`
	InstrumentID *InstrumentID `json:"instrument_id,omitempty"`
	Asset        string        `json:"asset,omitempty"`
	Transferred  string        `json:"transferred,omitempty"`
	CashBefore   string        `json:"cash_before,omitempty"`
	CashAfter    string        `json:"cash_after,omitempty"`
	Timestamp    int64         `json:"timestamp,omitempty"`
	Sequence     uint64        `json:"sequence,omitempty"`
}

// BackstopCoverage is present when the venue cannot provide backstop history.
type BackstopCoverage struct {
	Notes []string `json:"notes,omitempty"`
}

// BackstopsPage includes the venue's coverage and a continuation derived from
// the last row ID, as prescribed by the backstops endpoint.
type BackstopsPage struct {
	HistoryPage[AccountBackstop]
	Coverage *BackstopCoverage `json:"coverage,omitempty"`
}

// GetBackstops retrieves a page of account backstop transfers.
func (c *Client) GetBackstops(ctx context.Context, params *BackstopsParams, out *BackstopsPage) error {
	if out == nil {
		return ErrNilOutput
	}
	var q url.Values
	if params != nil {
		var err error
		q, err = params.query()
		if err != nil {
			return err
		}
		setOptionalQuery(q, "cursor", params.Cursor)
	}
	type backstopRow struct {
		AccountBackstop
		InstrumentID json.RawMessage `json:"instrument_id,omitempty"`
	}
	var response struct {
		historyResponse[json.RawMessage]
		Coverage *BackstopCoverage `json:"coverage,omitempty"`
	}
	if err := accountGet(ctx, c, "backstops", q, &response); err != nil {
		return err
	}
	if response.Data == nil || response.More == nil {
		return errors.New("perps: backstops response requires data and more")
	}
	records, err := wire.DecodeRows[backstopRow](response.Data, "backstop transfer",
		"id", "cross", "asset", "transferred", "cash_before", "cash_after", "timestamp", "sequence")
	if err != nil {
		return err
	}
	rows := make([]AccountBackstop, len(records))
	for i, record := range records {
		if record.InstrumentID == nil {
			return fmt.Errorf("perps: backstop transfer at index %d requires instrument_id", i)
		}
		if err := json.Unmarshal(record.InstrumentID, &record.AccountBackstop.InstrumentID); err != nil {
			return fmt.Errorf("perps: decode backstop transfer instrument_id at index %d: %w", i, err)
		}
		rows[i] = record.AccountBackstop
	}
	if *response.More && len(rows) != 0 {
		response.Cursor = strconv.FormatUint(rows[len(rows)-1].ID, 10)
	}
	if *response.More && (response.Cursor == "" || response.Cursor == q.Get("cursor")) {
		return errors.New("perps: backstops response requires a new continuation cursor")
	}
	*out = BackstopsPage{
		HistoryPage: HistoryPage[AccountBackstop]{Data: rows, More: *response.More, Cursor: response.Cursor},
		Coverage:    response.Coverage,
	}
	return nil
}

func setOptionalQuery(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}
