package clob

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

func (p *TradeParams) validate() error {
	if p == nil {
		return nil
	}
	for _, s := range []string{p.ID, p.AssetID, p.Market, p.NextCursor} {
		if strings.TrimSpace(s) != s {
			return errors.New("polymarket: unexpected whitespace in trade filter")
		}
	}
	if p.MakerAddress != "" {
		if !strings.HasPrefix(p.MakerAddress, "0x") {
			return errors.New("polymarket: maker_address must use 0x-prefixed hex")
		}
		if err := ValidateHexAddress("maker_address", p.MakerAddress, false); err != nil {
			return err
		}
	}
	if p.Market != "" {
		if len(p.Market) == 64 {
			if _, err := NormalizeV2ConditionID(p.Market); err != nil {
				return err
			}
		} else if !strings.HasPrefix(p.Market, "0x") || ValidateBytes32Hex("market", p.Market) != nil {
			return errors.New("polymarket: invalid trade market condition ID")
		}
	}
	if p.Before < 0 || p.After < 0 {
		return errors.New("polymarket: trade timestamps cannot be negative")
	}
	return nil
}

func (p *TradeParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.ID != "" {
		q.Set("id", p.ID)
	}
	if p.MakerAddress != "" {
		q.Set("maker_address", p.MakerAddress)
	}
	if p.Market != "" {
		q.Set("market", p.Market)
	}
	if p.AssetID != "" {
		q.Set("asset_id", p.AssetID)
	}
	if p.Before != 0 || p.BeforeSet {
		q.Set("before", strconv.FormatInt(p.Before, 10))
	}
	if p.After != 0 || p.AfterSet {
		q.Set("after", strconv.FormatInt(p.After, 10))
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *OpenOrderParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.ID != "" {
		q.Set("id", p.ID)
	}
	if p.Market != "" {
		q.Set("market", p.Market)
	}
	if p.AssetID != "" {
		q.Set("asset_id", p.AssetID)
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *RebateParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.Date != "" {
		q.Set("date", p.Date)
	}
	if p.MakerAddress != "" {
		q.Set("maker_address", p.MakerAddress)
	}
	return q
}

func (p *BalanceAllowanceParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	q.Set("asset_type", string(p.AssetType))
	if p.TokenID != "" {
		q.Set("token_id", p.TokenID)
	}
	q.Set("signature_type", strconv.Itoa(int(p.SignatureType)))
	return q
}

func (p *CurrentRewardsParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.Sponsored != nil {
		q.Set("sponsored", strconv.FormatBool(*p.Sponsored))
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *RewardsMarketParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.Sponsored != nil {
		q.Set("sponsored", strconv.FormatBool(*p.Sponsored))
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *RewardsMarketsMultiParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.Q != "" {
		q.Set("q", p.Q)
	}
	if p.MarketID != "" {
		q.Set("market_id", p.MarketID)
	}
	for _, slug := range p.TagSlugs {
		q.Add("tag_slug", slug)
	}
	for _, eid := range p.EventID {
		q.Add("event_id", strconv.Itoa(eid))
	}
	if p.EventTitle != "" {
		q.Set("event_title", p.EventTitle)
	}
	if p.OrderBy != "" {
		q.Set("order_by", p.OrderBy)
	}
	if p.Position != "" {
		q.Set("position", p.Position)
	}
	if p.PageSize != 0 {
		q.Set("page_size", strconv.Itoa(p.PageSize))
	}
	if p.MinVolume24h != nil {
		q.Set("min_volume_24hr", strconv.FormatFloat(float64(*p.MinVolume24h), 'g', -1, 64))
	}
	if p.MaxVolume24h != nil {
		q.Set("max_volume_24hr", strconv.FormatFloat(float64(*p.MaxVolume24h), 'g', -1, 64))
	}
	if p.MinSpread != nil {
		q.Set("min_spread", strconv.FormatFloat(float64(*p.MinSpread), 'g', -1, 64))
	}
	if p.MaxSpread != nil {
		q.Set("max_spread", strconv.FormatFloat(float64(*p.MaxSpread), 'g', -1, 64))
	}
	if p.MinPrice != nil {
		q.Set("min_price", strconv.FormatFloat(float64(*p.MinPrice), 'g', -1, 64))
	}
	if p.MaxPrice != nil {
		q.Set("max_price", strconv.FormatFloat(float64(*p.MaxPrice), 'g', -1, 64))
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *UserRewardsParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.Date != "" {
		q.Set("date", p.Date)
	}
	q.Set("signature_type", strconv.Itoa(int(p.SignatureType)))
	if p.MakerAddress != "" {
		q.Set("maker_address", p.MakerAddress)
	}
	if p.Sponsored != nil {
		q.Set("sponsored", strconv.FormatBool(*p.Sponsored))
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *EarningsParams) toQuery() url.Values {
	if p == nil {
		return url.Values{}
	}
	q := url.Values{}
	if p.Date != "" {
		q.Set("date", p.Date)
	}
	if p.Sponsored != nil {
		q.Set("sponsored", strconv.FormatBool(*p.Sponsored))
	}
	if p.Q != "" {
		q.Set("q", p.Q)
	}
	for _, slug := range p.TagSlugs {
		q.Add("tag_slug", slug)
	}
	if p.FavoriteMarkets {
		q.Set("favorite_markets", "true")
	}
	if p.OrderBy != "" {
		q.Set("order_by", p.OrderBy)
	}
	if p.Position != "" {
		q.Set("position", p.Position)
	}
	if p.NoCompetition {
		q.Set("no_competition", "true")
	}
	if p.OnlyMergeable {
		q.Set("only_mergeable", "true")
	}
	if p.OnlyOpenOrders {
		q.Set("only_open_orders", "true")
	}
	if p.OnlyOpenPositions {
		q.Set("only_open_positions", "true")
	}
	if p.PageSize != 0 {
		q.Set("page_size", strconv.Itoa(p.PageSize))
	}
	q.Set("signature_type", strconv.Itoa(int(p.SignatureType)))
	if p.MakerAddress != "" {
		q.Set("maker_address", p.MakerAddress)
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

func (p *BuilderTradeParams) toQuery() url.Values {
	if p == nil {
		return nil
	}
	q := url.Values{}
	if p.ID != "" {
		q.Set("id", p.ID)
	}
	if p.MakerAddress != "" {
		q.Set("maker_address", p.MakerAddress)
	}
	if p.Market != "" {
		q.Set("market", p.Market)
	}
	if p.AssetID != "" {
		q.Set("asset_id", p.AssetID)
	}
	if p.Before != 0 {
		q.Set("before", strconv.FormatInt(p.Before, 10))
	}
	if p.After != 0 {
		q.Set("after", strconv.FormatInt(p.After, 10))
	}
	if p.BuilderCode != "" {
		q.Set("builder_code", p.BuilderCode)
	}
	if p.NextCursor != "" {
		q.Set("next_cursor", p.NextCursor)
	}
	return q
}

// TradeParams filters GET /data/trades requests.
type TradeParams struct {
	// ID filters by trade identifier.
	ID string `url:"id,omitempty"`
	// MakerAddress filters by maker wallet address.
	MakerAddress string `url:"maker_address,omitempty"`
	// Market filters by condition ID.
	Market string `url:"market,omitempty"`
	// AssetID filters by conditional token identifier.
	AssetID string `url:"asset_id,omitempty"`
	// Before filters trades before this Unix timestamp.
	Before int64 `url:"before,omitempty"`
	// BeforeSet includes Before even when it is Unix epoch zero.
	BeforeSet bool `url:"-"`
	// After filters trades after this Unix timestamp.
	After int64 `url:"after,omitempty"`
	// AfterSet includes After even when it is Unix epoch zero.
	AfterSet bool `url:"-"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// OpenOrderParams filters GET /data/orders requests.
// Note: as of December 14, 2026, setting AssetID requires also setting Market.
type OpenOrderParams struct {
	// ID filters by order identifier.
	ID string `url:"id,omitempty"`
	// Market filters by condition ID.
	Market string `url:"market,omitempty"`
	// AssetID filters by conditional token / position identifier (requires Market).
	AssetID string `url:"asset_id,omitempty"`
	// NextCursor Cursor for pagination (base64 encoded offset)
	NextCursor string `url:"next_cursor,omitempty" json:"next_cursor,omitempty"`
}

// WalletOpenOrderParams filters GET /data/wallet-open-orders requests.
type WalletOpenOrderParams struct {
	// Market filters by condition ID.
	Market string
	// AssetID filters by outcome token / position ID.
	AssetID string
	// SessionKeys filters by up to 50 signer EOA addresses (wallet owner or session signers).
	SessionKeys []string
	// Cursor is the opaque pagination cursor from the previous page's next_cursor.
	Cursor string
}

// CancelWalletOrdersRequest is the request body for DELETE /cancel-wallet-orders.
// Set exactly one of OrderIDs (1..1000) or All (true).
type CancelWalletOrdersRequest struct {
	OrderIDs []string `json:"order_ids,omitempty"`
	All      bool     `json:"all,omitempty"`
}

// RebateParams filters current maker rebate requests.
type RebateParams struct {
	// Date filters by reward date.
	Date string `url:"date,omitempty"`
	// MakerAddress filters by maker wallet address.
	MakerAddress string `url:"maker_address,omitempty"`
}

// DropNotificationParams identifies notifications to dismiss.
type DropNotificationParams struct {
	// IDs is the list of notification identifiers to drop (encoded as comma-separated ids).
	IDs []string
	// SignatureType optionally specifies the wallet signature mode.
	SignatureType *SignatureType
}

// OrderMarketCancelParams targets orders for partial cancellation.
type OrderMarketCancelParams struct {
	// Market is the condition ID to cancel orders for.
	Market string `json:"market,omitempty"`
	// AssetID is the conditional token to cancel.
	AssetID string `json:"asset_id,omitempty"`
}

// CurrentRewardsParams filters GET /rewards/markets/current requests.
type CurrentRewardsParams struct {
	// Sponsored selects sponsored reward configurations.
	Sponsored *bool `url:"sponsored,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// RewardsMarketParams filters GET /rewards/markets/{condition_id} requests.
type RewardsMarketParams struct {
	// Sponsored folds sponsored daily rates into each config's rate_per_day.
	Sponsored *bool `url:"sponsored,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// RewardsMarketsMultiParams filters GET /rewards/markets/multi requests.
type RewardsMarketsMultiParams struct {
	// Q searches market questions/descriptions.
	Q string `url:"q,omitempty"`
	// MarketID filters by market ID.
	MarketID string `url:"market_id,omitempty"`
	// TagSlugs filters by tag slug. Multiple values are ORed by the API.
	TagSlugs []string `url:"tag_slug,omitempty"`
	// EventID filters by event ID. Multiple values are ORed by the API.
	EventID []int `url:"event_id,omitempty"`
	// EventTitle searches event titles case-insensitively.
	EventTitle string `url:"event_title,omitempty"`
	// OrderBy sets the sort field.
	OrderBy string `url:"order_by,omitempty"`
	// Position sets the sort direction or result position.
	Position string `url:"position,omitempty"`
	// PageSize sets the maximum number of results returned on this page.
	PageSize int `url:"page_size,omitempty"`
	// MinVolume24h filters by minimum 24h volume.
	MinVolume24h *Float64 `url:"min_volume_24hr,omitempty"`
	// MaxVolume24h filters by maximum 24h volume.
	MaxVolume24h *Float64 `url:"max_volume_24hr,omitempty"`
	// MinSpread filters by minimum current spread.
	MinSpread *Float64 `url:"min_spread,omitempty"`
	// MaxSpread filters by maximum current spread.
	MaxSpread *Float64 `url:"max_spread,omitempty"`
	// MinPrice filters by minimum outcome token price.
	MinPrice *Float64 `url:"min_price,omitempty"`
	// MaxPrice filters by maximum outcome token price.
	MaxPrice *Float64 `url:"max_price,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// UserRewardsParams filters authenticated user reward endpoints.
type UserRewardsParams struct {
	// Date filters by reward date.
	Date string `url:"date,omitempty"`
	// SignatureType identifies the wallet signature mode.
	SignatureType SignatureType `url:"signature_type"`
	// MakerAddress filters rewards by the maker/funder wallet address.
	MakerAddress string `url:"maker_address,omitempty"`
	// Sponsored selects sponsored reward earnings where supported.
	Sponsored *bool `url:"sponsored,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// EarningsParams filters GET /rewards/user/markets requests.
type EarningsParams struct {
	// Date filters by reward date.
	Date string `url:"date,omitempty"`
	// Sponsored selects sponsored reward earnings.
	Sponsored *bool `url:"sponsored,omitempty"`
	// Q searches market questions/descriptions.
	Q string `url:"q,omitempty"`
	// TagSlugs filters by tag slug. Multiple values are ORed by the API.
	TagSlugs []string `url:"tag_slug,omitempty"`
	// FavoriteMarkets limits results to favorited markets.
	FavoriteMarkets bool `url:"favorite_markets,omitempty"`
	// OrderBy sets the sort field.
	OrderBy string `url:"order_by,omitempty"`
	// Position sets the sort direction.
	Position string `url:"position,omitempty"`
	// NoCompetition skips low-competition markets.
	NoCompetition bool `url:"no_competition,omitempty"`
	// OnlyMergeable limits results to mergeable markets.
	OnlyMergeable bool `url:"only_mergeable,omitempty"`
	// OnlyOpenOrders limits results to markets where the user has open orders.
	OnlyOpenOrders bool `url:"only_open_orders,omitempty"`
	// OnlyOpenPositions limits results to markets where the user has open positions.
	OnlyOpenPositions bool `url:"only_open_positions,omitempty"`
	// PageSize sets the maximum number of results returned on this page.
	PageSize int `url:"page_size,omitempty"`
	// SignatureType identifies the wallet signature mode.
	SignatureType SignatureType `url:"signature_type"`
	// MakerAddress filters rewards by the maker/funder wallet address.
	MakerAddress string `url:"maker_address,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// BuilderTradeParams filters GET /builder/trades requests.
type BuilderTradeParams struct {
	// ID filters by trade identifier.
	ID string `url:"id,omitempty"`
	// MakerAddress filters by maker wallet address.
	MakerAddress string `url:"maker_address,omitempty"`
	// Market filters by condition ID.
	Market string `url:"market,omitempty"`
	// AssetID filters by conditional token identifier.
	AssetID string `url:"asset_id,omitempty"`
	// Before filters trades before this Unix timestamp.
	Before int64 `url:"before,omitempty"`
	// After filters trades after this Unix timestamp.
	After int64 `url:"after,omitempty"`
	// BuilderCode filters by builder attribution code.
	BuilderCode string `url:"builder_code,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}
