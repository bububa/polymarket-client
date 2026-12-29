package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/bububa/polymarket-client/perps/internal/wire"
	"github.com/bububa/polymarket-client/shared"
)

// KlineInterval is a Perps candle or mark-price bucket size.
type KlineInterval string

const (
	Kline1s  KlineInterval = "1s"
	Kline1m  KlineInterval = "1m"
	Kline5m  KlineInterval = "5m"
	Kline15m KlineInterval = "15m"
	Kline30m KlineInterval = "30m"
	Kline1h  KlineInterval = "1h"
	Kline4h  KlineInterval = "4h"
	Kline6h  KlineInterval = "6h"
	Kline12h KlineInterval = "12h"
	Kline1d  KlineInterval = "1d"
	Kline1w  KlineInterval = "1w"
)

// Valid reports whether the Perps API accepts the interval for candles.
func (i KlineInterval) Valid() bool {
	switch i {
	case Kline1s, Kline1m, Kline5m, Kline15m, Kline30m, Kline1h, Kline4h, Kline6h, Kline12h, Kline1d, Kline1w:
		return true
	default:
		return false
	}
}

// BookDepthInterval is a bucket size for historical book liquidity.
type BookDepthInterval string

const (
	BookDepth30s BookDepthInterval = "30s"
	BookDepth1m  BookDepthInterval = "1m"
	BookDepth5m  BookDepthInterval = "5m"
	BookDepth15m BookDepthInterval = "15m"
	BookDepth1h  BookDepthInterval = "1h"
	BookDepth4h  BookDepthInterval = "4h"
	BookDepth1d  BookDepthInterval = "1d"
)

// SortDirection controls the ordering of historical results.
type SortDirection string

const (
	SortAscending  SortDirection = "asc"
	SortDescending SortDirection = "desc"
)

// ExchangeStatisticsParams specifies a half-open time window in Unix milliseconds.
type ExchangeStatisticsParams struct {
	StartTimestamp int64
	EndTimestamp   int64
}

// KlineParams specifies a bucket size and time window in Unix milliseconds.
// A nil EndTimestamp uses the server's current time.
type KlineParams struct {
	InstrumentID   InstrumentID
	Interval       KlineInterval
	StartTimestamp int64
	EndTimestamp   *int64
}

// HistoryParams filters public trades or funding history with optional Unix
// millisecond bounds.
type HistoryParams struct {
	InstrumentID   InstrumentID
	StartTimestamp *int64
	EndTimestamp   *int64
	// Cursor continues GetRecentTrades with the same instrument, bounds and sort.
	Cursor string
	// Sort orders GetRecentTrades results. The default is newest first.
	// Funding history does not accept Sort or Cursor.
	Sort SortDirection
}

// BookHistoryParams filters historical L2 snapshots. Timestamps are inclusive
// Unix milliseconds. Keep the filters the same when continuing with Cursor.
type BookHistoryParams struct {
	InstrumentID   InstrumentID
	StartTimestamp int64
	EndTimestamp   *int64
	Depth          int
	Sort           SortDirection
	Cursor         string
}

// BookDepthParams filters historical liquidity by bucket size and inclusive
// Unix millisecond bounds.
type BookDepthParams struct {
	InstrumentID   InstrumentID
	Interval       BookDepthInterval
	StartTimestamp int64
	EndTimestamp   *int64
}

// HistoryPage is one response from a time-window history endpoint.
type HistoryPage[T any] struct {
	Data []T  `json:"data,omitempty"`
	More bool `json:"more,omitempty"`
	// Cursor is the optional continuation token. Endpoints that only accept
	// time windows leave it empty.
	Cursor string `json:"cursor,omitempty"`
}

// BookHistoryPage is a page of L2 snapshots with a server-issued cursor.
type BookHistoryPage struct {
	Data   []BookSnapshot `json:"data,omitempty"`
	More   bool           `json:"more,omitempty"`
	Cursor string         `json:"cursor,omitempty"`
}

// GetExchangeStatistics retrieves aggregate activity for a window of up to 31 days.
func (c *Client) GetExchangeStatistics(ctx context.Context, params *ExchangeStatisticsParams, out *ExchangeStatistics) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: exchange statistics params are required")
	}
	const maxWindow = 31 * 24 * 60 * 60 * 1000
	start, end := params.StartTimestamp, params.EndTimestamp
	if start < 0 || end <= start || end-start > maxWindow {
		return errors.New("perps: exchange statistics requires a positive window of at most 31 days")
	}
	query := make(url.Values)
	setWindow(query, &start, &end)
	return getInto(ctx, c, "exchange-stats", query, out)
}

// GetKlines retrieves one page of candles.
func (c *Client) GetKlines(ctx context.Context, params *KlineParams, out *HistoryPage[Kline]) error {
	return getBucketHistory(ctx, c, "klines", params, out)
}

// GetMarkPriceHistory retrieves one page of bucketed mark prices.
func (c *Client) GetMarkPriceHistory(ctx context.Context, params *KlineParams, out *HistoryPage[MarkPricePoint]) error {
	return getBucketHistory(ctx, c, "mark-history", params, out)
}

// GetBookHistory retrieves one page of historical L2 snapshots. Pass the
// returned Cursor unchanged with the same filters to get the next page.
func (c *Client) GetBookHistory(ctx context.Context, params *BookHistoryParams, out *BookHistoryPage) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: book history params are required")
	}
	query, err := historyQuery(params.InstrumentID, &params.StartTimestamp, params.EndTimestamp)
	if err != nil {
		return err
	}
	if params.Depth < 0 || params.Depth > 100 {
		return fmt.Errorf("perps: invalid book history depth %d", params.Depth)
	}
	if params.Depth != 0 {
		query.Set("depth", strconv.Itoa(params.Depth))
	}
	switch params.Sort {
	case "":
	case SortAscending, SortDescending:
		query.Set("sort", string(params.Sort))
	default:
		return fmt.Errorf("perps: invalid book history sort %q", params.Sort)
	}
	if params.Cursor != "" {
		query.Set("cursor", params.Cursor)
	}
	page, err := readHistory[json.RawMessage](ctx, c, "book-history", query)
	if err != nil {
		return err
	}
	snapshots, err := wire.DecodeRows[BookSnapshot](page.Data, "book history snapshot", "timestamp", "bids", "asks")
	if err != nil {
		return err
	}
	*out = BookHistoryPage{Data: snapshots, More: *page.More, Cursor: page.Cursor}
	return nil
}

// GetBookDepthHistory retrieves one page of historical liquidity buckets.
// Continue with a time window; the endpoint does not accept a cursor.
func (c *Client) GetBookDepthHistory(ctx context.Context, params *BookDepthParams, out *HistoryPage[BookDepth]) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: book depth history params are required")
	}
	switch params.Interval {
	case BookDepth30s, BookDepth1m, BookDepth5m, BookDepth15m, BookDepth1h, BookDepth4h, BookDepth1d:
	default:
		return fmt.Errorf("perps: invalid book depth interval %q", params.Interval)
	}
	query, err := historyQuery(params.InstrumentID, &params.StartTimestamp, params.EndTimestamp)
	if err != nil {
		return err
	}
	query.Set("interval", string(params.Interval))
	return getHistory(ctx, c, "book-depth", query, out)
}

// GetRecentTrades retrieves one page of public trades. Pass the returned Cursor
// with the same instrument, time bounds and sort direction to continue the query.
func (c *Client) GetRecentTrades(ctx context.Context, params *HistoryParams, out *HistoryPage[Trade]) error {
	if out == nil {
		return ErrNilOutput
	}
	page, err := readWindowHistory(ctx, c, "trades", params)
	if err != nil {
		return err
	}
	trades, err := wire.DecodeRows[Trade](page.Data, "public trade", "trade_id", "instrument_id",
		"side", "price", "quantity", "timestamp", "settlement", "hash")
	if err != nil {
		return err
	}
	for i, trade := range trades {
		if trade.InstrumentID != params.InstrumentID {
			return fmt.Errorf("perps: public trade at index %d does not match the requested instrument", i)
		}
	}
	*out = HistoryPage[Trade]{Data: trades, More: *page.More, Cursor: page.Cursor}
	return nil
}

// GetFundingHistory retrieves one page of public funding rates.
func (c *Client) GetFundingHistory(ctx context.Context, params *HistoryParams, out *HistoryPage[FundingRate]) error {
	if out == nil {
		return ErrNilOutput
	}
	page, err := readWindowHistory(ctx, c, "funding", params)
	if err != nil {
		return err
	}
	rates, err := wire.DecodeRows[FundingRate](page.Data, "funding rate", "funding_rate", "timestamp")
	if err != nil {
		return err
	}
	*out = HistoryPage[FundingRate]{Data: rates, More: *page.More, Cursor: page.Cursor}
	return nil
}

func getBucketHistory[T any](ctx context.Context, c *Client, route string, params *KlineParams, out *HistoryPage[T]) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: bucket history params are required")
	}
	if !params.Interval.Valid() {
		return fmt.Errorf("perps: invalid interval %q", params.Interval)
	}
	query, err := historyQuery(params.InstrumentID, &params.StartTimestamp, params.EndTimestamp)
	if err != nil {
		return err
	}
	query.Set("interval", string(params.Interval))
	return getHistory(ctx, c, route, query, out)
}

func readWindowHistory(ctx context.Context, c *Client, route string, params *HistoryParams) (historyResponse[json.RawMessage], error) {
	var page historyResponse[json.RawMessage]
	if params == nil {
		return page, errors.New("perps: history params are required")
	}
	query, err := historyQuery(params.InstrumentID, params.StartTimestamp, params.EndTimestamp)
	if err != nil {
		return page, err
	}
	if params.Cursor != "" {
		if route != "trades" {
			return page, errors.New("perps: funding history does not accept a cursor")
		}
		query.Set("cursor", params.Cursor)
	}
	if params.Sort != "" {
		if route != "trades" {
			return page, errors.New("perps: funding history does not accept a sort direction")
		}
		if params.Sort != SortAscending && params.Sort != SortDescending {
			return page, errors.New("perps: invalid trade sort direction")
		}
		query.Set("sort", string(params.Sort))
	}
	return readHistory[json.RawMessage](ctx, c, route, query)
}

func getHistory[T any](ctx context.Context, c *Client, route string, query url.Values, out *HistoryPage[T]) error {
	page, err := readHistory[T](ctx, c, route, query)
	if err != nil {
		return err
	}
	*out = HistoryPage[T]{Data: page.Data, More: *page.More, Cursor: page.Cursor}
	return nil
}

type historyResponse[T any] struct {
	Data   shared.Slice[T] `json:"data,omitempty"`
	More   *bool           `json:"more,omitempty"`
	Cursor string          `json:"cursor,omitempty"`
}

func readHistory[T any](ctx context.Context, c *Client, route string, query url.Values) (historyResponse[T], error) {
	var page historyResponse[T]
	if err := getInto(ctx, c, route, query, &page); err != nil {
		return page, err
	}
	if page.Data == nil || page.More == nil {
		return page, fmt.Errorf("perps: %s response requires data and more", route)
	}
	if *page.More && (route == "trades" || route == "book-history") {
		if page.Cursor == "" || page.Cursor == query.Get("cursor") {
			return page, fmt.Errorf("perps: %s response requires a new continuation cursor", route)
		}
	}
	return page, nil
}

func historyQuery(id InstrumentID, start, end *int64) (url.Values, error) {
	if err := validateWindow(start, end); err != nil {
		return nil, err
	}
	query := make(url.Values)
	setInstrumentID(query, id)
	setWindow(query, start, end)
	return query, nil
}

func validateWindow(start, end *int64) error {
	switch {
	case start != nil && *start < 0:
		return errors.New("perps: start timestamp cannot be negative")
	case end != nil && *end < 0:
		return errors.New("perps: end timestamp cannot be negative")
	case start != nil && end != nil && *end < *start:
		return errors.New("perps: end timestamp precedes start timestamp")
	}
	return nil
}

func setWindow(query url.Values, start, end *int64) {
	if start != nil {
		query.Set("start_timestamp", strconv.FormatInt(*start, 10))
	}
	if end != nil {
		query.Set("end_timestamp", strconv.FormatInt(*end, 10))
	}
}
