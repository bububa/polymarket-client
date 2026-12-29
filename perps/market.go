package perps

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/shared"
)

// InstrumentParams filters the instrument list. A nil InstrumentID lists all
// instruments that match the other filters.
type InstrumentParams struct {
	InstrumentID   *InstrumentID
	InstrumentType InstrumentType
	Category       Category
}

// InstrumentFilter selects an instrument for endpoints that also support
// listing all instruments. A nil InstrumentID omits the filter.
type InstrumentFilter struct {
	InstrumentID *InstrumentID
}

// BookParams selects an instrument and the number of levels per side.
// Depth 0 uses the server default.
type BookParams struct {
	InstrumentID InstrumentID
	Depth        int
}

// GetExchange returns exchange metadata.
func (c *Client) GetExchange(ctx context.Context, out *Exchange) error {
	return getInto(ctx, c, "exchange", nil, out)
}

// GetAssets lists supported collateral assets.
func (c *Client) GetAssets(ctx context.Context) ([]Asset, error) {
	return getList[Asset](ctx, c, "assets", nil)
}

// GetInstruments lists instruments. An explicit ID can also find a permanently
// settled instrument and its final settlement.
func (c *Client) GetInstruments(ctx context.Context, params *InstrumentParams) ([]Instrument, error) {
	query := make(url.Values)
	if params != nil {
		if params.InstrumentID != nil {
			setInstrumentID(query, *params.InstrumentID)
		}
		if params.InstrumentType != "" {
			query.Set("instrument_type", string(params.InstrumentType))
		}
		if params.Category != "" {
			query.Set("category", string(params.Category))
		}
	}
	return getList[Instrument](ctx, c, "instruments", query)
}

// GetTickers lists live ticker snapshots without fetching 24-hour statistics.
func (c *Client) GetTickers(ctx context.Context, filter *InstrumentFilter) ([]Ticker, error) {
	return getList[Ticker](ctx, c, "tickers", filter.query())
}

// TickerParams filters tickers by instrument ID, exact canonical symbol, or both.
type TickerParams struct {
	InstrumentID *InstrumentID
	Symbol       string
}

// GetFilteredTickers lists tickers matching every supplied filter.
func (c *Client) GetFilteredTickers(ctx context.Context, params *TickerParams) ([]Ticker, error) {
	if params == nil {
		return c.GetTickers(ctx, nil)
	}
	q := (&InstrumentFilter{InstrumentID: params.InstrumentID}).query()
	if params.Symbol != "" {
		if q == nil {
			q = make(url.Values)
		}
		q.Set("symbol", params.Symbol)
	}
	return getList[Ticker](ctx, c, "tickers", q)
}

// GetStatistics lists rolling 24-hour statistics for the selected instruments.
func (c *Client) GetStatistics(ctx context.Context, filter *InstrumentFilter) ([]Statistic, error) {
	rows, err := getList[Statistic](ctx, c, "statistics", filter.query())
	if err != nil || filter == nil || filter.InstrumentID == nil {
		return rows, err
	}
	id := *filter.InstrumentID
	// Some gateways return the unfiltered statistics list even with instrument_id.
	return slices.DeleteFunc(rows, func(row Statistic) bool { return row.InstrumentID != id }), nil
}

// GetBBO lists best bids and offers for the selected instruments.
func (c *Client) GetBBO(ctx context.Context, filter *InstrumentFilter) ([]BBO, error) {
	return getList[BBO](ctx, c, "bbo", filter.query())
}

// GetBook retrieves an instrument's aggregated order book.
func (c *Client) GetBook(ctx context.Context, params *BookParams, out *Book) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: book params are required")
	}
	query := make(url.Values)
	setInstrumentID(query, params.InstrumentID)
	switch params.Depth {
	case 0:
	case 10, 100, 500, 1000:
		query.Set("depth", strconv.Itoa(params.Depth))
	default:
		return fmt.Errorf("perps: invalid book depth %d", params.Depth)
	}
	var response struct {
		Book
		InstrumentID *InstrumentID `json:"instrument_id,omitempty"`
		Timestamp    *int64        `json:"timestamp,omitempty"`
		Sequence     *uint64       `json:"sequence,omitempty"`
	}
	if err := getInto(ctx, c, "book", query, &response); err != nil {
		return err
	}
	if response.InstrumentID == nil || *response.InstrumentID != params.InstrumentID {
		return errors.New("perps: order book instrument does not match request")
	}
	if response.Bids == nil || response.Asks == nil || response.Timestamp == nil || response.Sequence == nil {
		return errors.New("perps: order book requires bids, asks, timestamp and sequence")
	}
	response.Book.InstrumentID = *response.InstrumentID
	response.Book.Timestamp = *response.Timestamp
	response.Book.Sequence = *response.Sequence
	*out = response.Book
	return nil
}

// GetIndex retrieves the reference index for a named asset.
func (c *Client) GetIndex(ctx context.Context, asset string, out *Index) error {
	if out == nil {
		return ErrNilOutput
	}
	if strings.TrimSpace(asset) == "" {
		return errors.New("perps: index asset is required")
	}
	var response struct {
		Index
		Constituents shared.Slice[IndexConstituent] `json:"constituents,omitempty"`
	}
	if err := getInto(ctx, c, "index", url.Values{"asset": {asset}}, &response); err != nil {
		return err
	}
	response.Index.Constituents = response.Constituents
	*out = response.Index
	return nil
}

// GetFees returns the fee schedules, including every published tier.
func (c *Client) GetFees(ctx context.Context, out *Fees) error {
	return getInto(ctx, c, "fees", nil, out)
}

// GetInstrumentFees returns the effective fee schedule and any override for
// the requested instrument.
func (c *Client) GetInstrumentFees(ctx context.Context, id InstrumentID, out *Fees) error {
	query := make(url.Values)
	setInstrumentID(query, id)
	return getInto(ctx, c, "fees", query, out)
}

// GetLimitTiers lists account trading limits by volume tier.
func (c *Client) GetLimitTiers(ctx context.Context) ([]LimitTier, error) {
	return getList[LimitTier](ctx, c, "limit-tiers", nil)
}

func (f *InstrumentFilter) query() url.Values {
	if f == nil || f.InstrumentID == nil {
		return nil
	}
	query := make(url.Values)
	setInstrumentID(query, *f.InstrumentID)
	return query
}

func setInstrumentID(query url.Values, id InstrumentID) {
	query.Set("instrument_id", strconv.FormatUint(uint64(id), 10))
}
