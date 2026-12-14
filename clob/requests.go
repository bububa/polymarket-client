package clob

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
	// After filters trades after this Unix timestamp.
	After int64 `url:"after,omitempty"`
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

// BatchPriceHistoryParams is the request body for POST /batch-prices-history.
type BatchPriceHistoryParams struct {
	// Markets lists the market asset IDs (token/position IDs, 1 to 20) to query.
	Markets []string `json:"markets"`
	// StartTS is the start Unix timestamp.
	StartTS int64 `json:"start_ts,omitempty"`
	// EndTS is the end Unix timestamp.
	EndTS int64 `json:"end_ts,omitempty"`
	// Fidelity controls the data point density.
	Fidelity int `json:"fidelity,omitempty"`
	// Interval sets the bucket size (e.g. "5m", "1h").
	Interval string `json:"interval,omitempty"`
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
	Sponsored bool `url:"sponsored,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// RewardsMarketParams filters GET /rewards/markets/{condition_id} requests.
type RewardsMarketParams struct {
	// Sponsored folds sponsored daily rates into each config's rate_per_day.
	Sponsored bool `url:"sponsored,omitempty"`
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
	MinVolume24h Float64 `url:"min_volume_24hr,omitempty"`
	// MaxVolume24h filters by maximum 24h volume.
	MaxVolume24h Float64 `url:"max_volume_24hr,omitempty"`
	// MinSpread filters by minimum current spread.
	MinSpread Float64 `url:"min_spread,omitempty"`
	// MaxSpread filters by maximum current spread.
	MaxSpread Float64 `url:"max_spread,omitempty"`
	// MinPrice filters by minimum outcome token price.
	MinPrice Float64 `url:"min_price,omitempty"`
	// MaxPrice filters by maximum outcome token price.
	MaxPrice Float64 `url:"max_price,omitempty"`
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
	Sponsored bool `url:"sponsored,omitempty"`
	// NextCursor is the pagination cursor.
	NextCursor string `url:"next_cursor,omitempty"`
}

// EarningsParams filters GET /rewards/user/markets requests.
type EarningsParams struct {
	// Date filters by reward date.
	Date string `url:"date,omitempty"`
	// Sponsored selects sponsored reward earnings.
	Sponsored bool `url:"sponsored,omitempty"`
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
