package perps

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/shared"
)

// Capabilities describes the wire features advertised by the responding gateway.
type Capabilities struct {
	Routes       []string               `json:"routes,omitempty"`
	QueryValues  []CapabilityQuery      `json:"query_values,omitempty"`
	BodyFields   []CapabilityBodyFields `json:"body_fields,omitempty"`
	WSChannels   []string               `json:"ws_channels,omitempty"`
	CookieRoutes []string               `json:"cookie_routes,omitempty"`
}

// UnmarshalJSON decodes the gateway's capability lists.
func (c *Capabilities) UnmarshalJSON(data []byte) error {
	type capabilities Capabilities
	response := struct {
		capabilities
		QueryValues shared.Slice[CapabilityQuery]      `json:"query_values,omitempty"`
		BodyFields  shared.Slice[CapabilityBodyFields] `json:"body_fields,omitempty"`
	}{capabilities: capabilities(*c), QueryValues: c.QueryValues, BodyFields: c.BodyFields}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.capabilities.QueryValues = response.QueryValues
	response.capabilities.BodyFields = response.BodyFields
	*c = Capabilities(response.capabilities)
	return nil
}

// CapabilityQuery lists the accepted values of a route's query parameter.
type CapabilityQuery struct {
	Route  string   `json:"route,omitempty"`
	Param  string   `json:"param,omitempty"`
	Values []string `json:"values,omitempty"`
}

// CapabilityBodyFields lists optional features for a request body.
type CapabilityBodyFields struct {
	Route  string   `json:"route,omitempty"`
	Fields []string `json:"fields,omitempty"`
}

// GetCapabilities reads the production gateway's advertised capabilities.
func (c *Client) GetCapabilities(ctx context.Context, out *Capabilities) error {
	return getInto(ctx, c, "capabilities", nil, out)
}

// CuratedList is a named instrument selection accepted by GetMarkets.
type CuratedList struct {
	Name                string         `json:"name,omitempty"`
	InstrumentIDs       []InstrumentID `json:"instrument_ids,omitempty"`
	ActiveInstrumentIDs []InstrumentID `json:"active_instrument_ids,omitempty"`
}

// UnmarshalJSON decodes instrument selections without replacing null IDs with zero.
func (c *CuratedList) UnmarshalJSON(data []byte) error {
	type curatedList CuratedList
	response := struct {
		curatedList
		InstrumentIDs       shared.Slice[InstrumentID] `json:"instrument_ids,omitempty"`
		ActiveInstrumentIDs shared.Slice[InstrumentID] `json:"active_instrument_ids,omitempty"`
	}{
		curatedList: curatedList(*c), InstrumentIDs: c.InstrumentIDs, ActiveInstrumentIDs: c.ActiveInstrumentIDs,
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.curatedList.InstrumentIDs = response.InstrumentIDs
	response.curatedList.ActiveInstrumentIDs = response.ActiveInstrumentIDs
	*c = CuratedList(response.curatedList)
	return nil
}

// GetCuratedLists lists the public market selections and their active instruments.
func (c *Client) GetCuratedLists(ctx context.Context) ([]CuratedList, error) {
	return getList[CuratedList](ctx, c, "curated-lists", nil)
}

// CopyParams filters localized copy by exact key or key prefix, and locale.
type CopyParams struct {
	Key    string
	Prefix string
	Locale string
}

var copyKeyPattern = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)

// GetCopy lists the exchange's public localized copy entries.
func (c *Client) GetCopy(ctx context.Context, params *CopyParams) ([]json.RawMessage, error) {
	if params == nil {
		return getList[json.RawMessage](ctx, c, "copy", nil)
	}
	if params.Key != "" && params.Prefix != "" {
		return nil, errors.New("perps: copy accepts either a key or a prefix")
	}
	key := params.Key + params.Prefix
	if key != "" && !copyKeyPattern.MatchString(key) {
		return nil, errors.New("perps: copy key or prefix must use dot-separated lowercase segments")
	}
	q := make(url.Values)
	setOptionalQuery(q, "key", params.Key)
	setOptionalQuery(q, "prefix", params.Prefix)
	setOptionalQuery(q, "locale", params.Locale)
	return getList[json.RawMessage](ctx, c, "copy", q)
}

// MarketsParams selects batched market snapshots and optional expansions.
type MarketsParams struct {
	InstrumentIDs []InstrumentID
	CuratedList   string
	Sparkline     bool
	Totals        bool
}

// MarketSnapshot is the compact current market summary.
type MarketSnapshot struct {
	InstrumentID     InstrumentID    `json:"instrument_id,omitempty"`
	Symbol           string          `json:"symbol,omitempty"`
	DisplaySymbol    string          `json:"display_symbol,omitempty"`
	Logo             *InstrumentLogo `json:"logo,omitempty"`
	MaxLeverage      uint32          `json:"max_leverage,omitempty"`
	QuantityDecimals uint32          `json:"quantity_decimals,omitempty"`
	MarkPrice        *string         `json:"mark_price,omitempty"`
	OpenPrice        *string         `json:"open_price,omitempty"`
	Volume           string          `json:"volume,omitempty"`
	Sparkline        []string        `json:"sparkline,omitempty"`
}

// MarketTotals aggregates venue-wide volume and open interest.
type MarketTotals struct {
	Volume       string `json:"volume,omitempty"`
	OpenInterest string `json:"open_interest,omitempty"`
	MarketCount  uint64 `json:"market_count,omitempty"`
}

// Markets contains the requested market snapshots and optional totals.
type Markets struct {
	Markets []MarketSnapshot `json:"markets,omitempty"`
	Totals  *MarketTotals    `json:"totals,omitempty"`
}

// UnmarshalJSON decodes a market snapshot response.
func (m *Markets) UnmarshalJSON(data []byte) error {
	type markets Markets
	response := struct {
		markets
		Markets shared.Slice[MarketSnapshot] `json:"markets,omitempty"`
	}{markets: markets(*m), Markets: m.Markets}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.markets.Markets = response.Markets
	*m = Markets(response.markets)
	return nil
}

// GetMarkets fetches up to 50 explicitly selected markets or the venue default.
func (c *Client) GetMarkets(ctx context.Context, params *MarketsParams, out *Markets) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return getInto(ctx, c, "markets", nil, out)
	}
	if len(params.InstrumentIDs) > 50 {
		return errors.New("perps: market snapshot accepts at most 50 instrument IDs")
	}
	q := make(url.Values)
	if len(params.InstrumentIDs) != 0 {
		ids := make([]string, 0, len(params.InstrumentIDs))
		for _, id := range params.InstrumentIDs {
			ids = append(ids, strconv.FormatUint(uint64(id), 10))
		}
		q.Set("instrument_ids", strings.Join(ids, ","))
	}
	setOptionalQuery(q, "curated_list", params.CuratedList)
	var include []string
	if params.Sparkline {
		include = append(include, "sparkline")
	}
	if params.Totals {
		include = append(include, "totals")
	}
	setOptionalQuery(q, "include", strings.Join(include, ","))
	return getInto(ctx, c, "markets", q, out)
}

// LargestPositionsParams selects one page of an instrument's largest positions.
type LargestPositionsParams struct {
	InstrumentID InstrumentID
	Limit        int
	Offset       int
}

// RankedPosition is a position in the public notional ranking.
type RankedPosition struct {
	Rank          uint64    `json:"rank,omitempty"`
	Account       string    `json:"account,omitempty"`
	Side          TradeSide `json:"side,omitempty"`
	Size          string    `json:"size,omitempty"`
	EntryPrice    string    `json:"entry_price,omitempty"`
	Notional      string    `json:"notional,omitempty"`
	UnrealizedPnL string    `json:"unrealized_pnl,omitempty"`
	Leverage      *uint32   `json:"leverage,omitempty"`
}

// LargestPositions contains one page of positions ranked by notional.
type LargestPositions struct {
	InstrumentID InstrumentID     `json:"instrument_id,omitempty"`
	Symbol       string           `json:"symbol,omitempty"`
	Timestamp    int64            `json:"timestamp,omitempty"`
	Total        uint64           `json:"total,omitempty"`
	Entries      []RankedPosition `json:"entries,omitempty"`
}

// UnmarshalJSON decodes one page of ranked positions.
func (p *LargestPositions) UnmarshalJSON(data []byte) error {
	type positions LargestPositions
	response := struct {
		positions
		Entries shared.Slice[RankedPosition] `json:"entries,omitempty"`
	}{positions: positions(*p), Entries: p.Entries}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.positions.Entries = response.Entries
	*p = LargestPositions(response.positions)
	return nil
}

// GetLargestPositions reads the public position ranking for one instrument.
func (c *Client) GetLargestPositions(ctx context.Context, params *LargestPositionsParams, out *LargestPositions) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: largest positions params are required")
	}
	q := make(url.Values)
	if err := setLimitOffset(q, params.Limit, params.Offset); err != nil {
		return err
	}
	limit := params.Limit
	if limit == 0 {
		limit = 10
	}
	if limit > 100 || params.Offset > 1000-limit {
		return errors.New("perps: largest positions limit is at most 100 and offset plus limit must not exceed 1000")
	}
	setInstrumentID(q, params.InstrumentID)
	return getInto(ctx, c, "largest-positions", q, out)
}

// GetAccountTiers reads the public limits by account volume tier.
func (c *Client) GetAccountTiers(ctx context.Context) ([]LimitTier, error) {
	return getList[LimitTier](ctx, c, "account-tiers", nil)
}

// GetPerpsWhitelist reports the supplied wallet's whitelist status.
func (c *Client) GetPerpsWhitelist(ctx context.Context, address string) (bool, error) {
	if !validAddress(address) {
		return false, errors.New("perps: invalid account address")
	}
	var out struct {
		Whitelisted *bool `json:"whitelisted,omitempty"`
	}
	if err := getInto(ctx, c, "perps-whitelist", url.Values{"address": {address}}, &out); err != nil {
		return false, err
	}
	if out.Whitelisted == nil {
		return false, errors.New("perps: missing whitelist status")
	}
	return *out.Whitelisted, nil
}
