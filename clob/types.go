package clob

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/shopspring/decimal"
)

const (
	MainnetHost = "https://clob.polymarket.com"
	StagingHost = "https://clob-staging.polymarket.com"

	// PolygonChainID is Polygon mainnet, the only chain currently listed by
	// Polymarket's official contract-address documentation.
	PolygonChainID = 137
	AmoyChainID    = 80002

	// MaxBatchOrders is the maximum number of orders allowed in POST /orders.
	MaxBatchOrders = 15
	// MaxBatchCancelOrders is the maximum number of order IDs allowed in DELETE /orders.
	MaxBatchCancelOrders = 1000
	// MaxWalletCancelOrders is the maximum number of order IDs allowed in DELETE /cancel-wallet-orders.
	MaxWalletCancelOrders = 1000
	// MaxBatchLastTradePrices is the maximum number of token IDs allowed in GET/POST /last-trades-prices.
	MaxBatchLastTradePrices = 500
	// MaxWalletOpenOrderSessionKeys is the maximum number of signer addresses in GET /data/wallet-open-orders session_keys.
	MaxWalletOpenOrderSessionKeys = 50
	// MaxSafeOrderSalt is the maximum IEEE-754 safe integer (2^53 - 1) accepted as a JSON number order salt.
	MaxSafeOrderSalt int64 = (1 << 53) - 1
	// MinGTDExpirationSeconds is the minimum lead time (seconds) required for GTD order expiration.
	MinGTDExpirationSeconds int64 = 180

	ZeroBytes32 = "0x0000000000000000000000000000000000000000000000000000000000000000"
	ZeroAddress = "0x0000000000000000000000000000000000000000"
)

type Side string

const (
	Buy  Side = "BUY"
	Sell Side = "SELL"
)

type OrderType string

const (
	GTC OrderType = "GTC"
	FOK OrderType = "FOK"
	GTD OrderType = "GTD"
	FAK OrderType = "FAK"
)

type SignatureType int

const (
	SignatureTypeEOA SignatureType = iota
	SignatureTypeProxy
	SignatureTypeGnosisSafe
	// SignatureTypePoly1271 is for EIP-1271 contract wallet validation.
	// Supported by the exchange contract, but not listed on the simplified
	// Create Order documentation page.
	SignatureTypePoly1271
)

type AssetType string

const (
	AssetCollateral    AssetType = "COLLATERAL"
	AssetConditional   AssetType = "CONDITIONAL"
	AssetConditionalV2 AssetType = "CONDITIONAL-V2"
)

type TickSize string

// UnmarshalJSON accepts both quoted and numeric tick sizes returned by CLOB.
func (t *TickSize) UnmarshalJSON(data []byte) error {
	var value String
	if err := value.UnmarshalJSON(data); err != nil {
		return err
	}
	*t = TickSize(value.String())
	return nil
}

const (
	TickSizeTenth       TickSize = "0.1"
	TickSizeHundredth   TickSize = "0.01"
	TickSizeHalfCent    TickSize = "0.005"
	TickSizeQuarterCent TickSize = "0.0025"
	TickSizeThousandth  TickSize = "0.001"
	TickSizeTenThousand TickSize = "0.0001"
)

// Credentials holds Polymarket API authentication material returned by CreateAPIKey
// or CreateBuilderAPIKey. UnmarshalJSON accepts both "apiKey" and "key".
type Credentials struct {
	// Key is the API key identifier.
	Key string `json:"apiKey"`
	// Secret is the HMAC secret used to sign requests.
	Secret string `json:"secret"`
	// Passphrase protects the API key secret.
	Passphrase string `json:"passphrase"`
}

func (c *Credentials) UnmarshalJSON(data []byte) error {
	var raw struct {
		APIKey     string `json:"apiKey"`
		Key        string `json:"key"`
		Secret     string `json:"secret"`
		Passphrase string `json:"passphrase"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.Key = raw.APIKey
	if c.Key == "" {
		c.Key = raw.Key
	}
	c.Secret = raw.Secret
	c.Passphrase = raw.Passphrase
	return nil
}

// WSAuth holds WebSocket authentication material.
type WSAuth struct {
	// APIKey is the WebSocket API key.
	APIKey string `json:"apiKey"`
	// Secret is the WebSocket HMAC secret.
	Secret string `json:"secret"`
	// Passphrase protects the WebSocket API key.
	Passphrase string `json:"passphrase"`
}

// apiKeysResponse is the envelope returned by GET /auth/api-keys.
type apiKeysResponse struct {
	APIKeys []string `json:"apiKeys"`
}

// A nil field means missing or null. Empty strings are invalid even for
// size_matched, where an explicit zero is a valid value.
type orderDecimal Decimal

func (v *orderDecimal) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			return errors.New("polymarket: empty order number")
		}
	}
	return (*Decimal)(v).UnmarshalJSON(data)
}

type orderRow struct {
	OpenOrder
	SignerAddress string        `json:"signer_address"`
	OriginalSize  *orderDecimal `json:"original_size"`
	SizeMatched   *orderDecimal `json:"size_matched"`
	Price         *orderDecimal `json:"price"`
	Expiration    *Time         `json:"expiration"`
}

func (row orderRow) order(wallet bool) (OpenOrder, error) {
	order := row.OpenOrder
	if strings.TrimSpace(order.ID) == "" || strings.TrimSpace(order.Status) == "" ||
		strings.TrimSpace(order.MakerAddress) == "" || strings.TrimSpace(order.Market) == "" ||
		strings.TrimSpace(string(order.AssetID)) == "" || strings.TrimSpace(string(order.Side)) == "" ||
		strings.TrimSpace(string(order.OrderType)) == "" || strings.TrimSpace(order.Outcome) == "" ||
		order.CreatedAt.IsZero() {
		return OpenOrder{}, errors.New("polymarket: incomplete order response")
	}
	if wallet && strings.TrimSpace(row.SignerAddress) == "" {
		return OpenOrder{}, errors.New("polymarket: wallet order missing signer_address")
	}
	if !wallet && strings.TrimSpace(order.Owner) == "" {
		return OpenOrder{}, errors.New("polymarket: order missing owner")
	}
	// GTC responses use null, "", Unix zero or no field for no expiry.
	if row.Expiration != nil && !row.Expiration.IsZero() {
		if row.Expiration.Time().Unix() < 0 {
			return OpenOrder{}, errors.New("polymarket: invalid order expiration")
		}
		if row.Expiration.Time().Unix() > 0 {
			order.Expiration = *row.Expiration
		}
	}
	if order.OrderType == GTD && order.Expiration.IsZero() {
		return OpenOrder{}, errors.New("polymarket: missing GTD expiration")
	}
	if order.Side != Buy && order.Side != Sell {
		return OpenOrder{}, errors.New("polymarket: invalid order side")
	}
	if row.OriginalSize == nil || !row.OriginalSize.IsPositive() || row.SizeMatched == nil ||
		row.SizeMatched.IsNegative() || row.SizeMatched.GreaterThan(row.OriginalSize.Decimal) {
		return OpenOrder{}, errors.New("polymarket: missing or invalid order sizes")
	}
	if row.Price == nil || !row.Price.IsPositive() || row.Price.GreaterThan(decimal.NewFromInt(1)) {
		return OpenOrder{}, errors.New("polymarket: missing or invalid order price")
	}
	order.OriginalSize = Decimal(*row.OriginalSize)
	order.SizeMatched = Decimal(*row.SizeMatched)
	order.Price = Decimal(*row.Price)
	return order, nil
}

// Account endpoints also return unpaged arrays and named list wrappers.
// Only the standard data envelope requires all pagination fields.
type accountPage[T any] struct {
	Page[T]
	listKey string
}

func (r *accountPage[T]) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '[' {
		return json.Unmarshal(data, &r.Data)
	}
	var wire struct {
		Data       json.RawMessage `json:"data"`
		Orders     []T             `json:"orders"`
		Trades     []T             `json:"trades"`
		Limit      *json.Number    `json:"limit"`
		Count      *json.Number    `json:"count"`
		NextCursor *string         `json:"next_cursor"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	switch {
	case wire.Data != nil:
		if wire.Limit == nil || wire.Count == nil || wire.NextCursor == nil {
			return errors.New("polymarket: incomplete account pagination")
		}
		if err := json.Unmarshal(wire.Data, &r.Data); err != nil {
			return err
		}
		if r.Data == nil {
			return errors.New("polymarket: null account list")
		}
	case r.listKey == "orders" && wire.Orders != nil:
		r.Data = wire.Orders
	case r.listKey == "trades" && wire.Trades != nil:
		r.Data = wire.Trades
	default:
		return errors.New("polymarket: missing account list")
	}
	if wire.Limit != nil {
		limit, err := strconv.Atoi(wire.Limit.String())
		if err != nil || limit <= 0 || len(r.Data) > limit {
			return errors.New("polymarket: invalid account page limit")
		}
		r.Limit = Int(limit)
	}
	if wire.Count != nil {
		count, err := strconv.Atoi(wire.Count.String())
		// The published trade example has count=2 with one trade.
		exactCount := r.listKey == "orders" || len(r.Data) == 0
		if err != nil || count < len(r.Data) || (exactCount && count != len(r.Data)) {
			return errors.New("polymarket: invalid account page count")
		}
		r.Count = Int(count)
	}
	if wire.NextCursor != nil {
		if strings.TrimSpace(*wire.NextCursor) != *wire.NextCursor {
			return errors.New("polymarket: invalid account page cursor")
		}
		r.NextCursor = *wire.NextCursor
	}
	return nil
}

// BookParams identifies a token/side combination for bulk price queries.
type BookParams struct {
	// TokenID is the conditional token identifier.
	TokenID string `json:"token_id" url:"token_id"`
	// Side is required for prices. Request both sides using two entries.
	Side Side `json:"side,omitempty" url:"side,omitempty"`
}

// OrderSummary represents a single price/size level in an order book.
type OrderSummary struct {
	// Price is the limit order price.
	Price Float64 `json:"price"`
	// Size is the available quantity at this price.
	Size Float64 `json:"size"`
}

// OrderBookSummary is a snapshot of the order book for a single asset.
type OrderBookSummary struct {
	Version string `json:"version,omitempty"`
	// Market is the condition ID.
	Market string `json:"market"`
	// AssetID is the token ID.
	AssetID String `json:"asset_id"`
	// Timestamp is when the snapshot was taken.
	Timestamp Time `json:"timestamp"`
	// Bids are buy order levels returned by the CLOB.
	// Note: Polymarket does not guarantee best-first ordering (live responses
	// commonly return bids ascending from 0.01). Use BestBid() to get the highest bid.
	Bids []OrderSummary `json:"bids"`
	// Asks are sell order levels returned by the CLOB.
	// Note: Polymarket does not guarantee best-first ordering (live responses
	// commonly return asks descending from 0.99). Use BestAsk() to get the lowest ask.
	Asks []OrderSummary `json:"asks"`
	// MinOrderSize is the minimum order quantity.
	MinOrderSize Float64 `json:"min_order_size"`
	// NegRisk indicates a negative-risk market.
	NegRisk bool `json:"neg_risk"`
	// TickSize is the minimum price increment.
	TickSize Float64 `json:"tick_size"`
	// LastTradePrice is the price of the most recent trade.
	LastTradePrice Float64 `json:"last_trade_price"`
	// Hash is the legacy order book snapshot hash. May be empty since Dec 18, 2026;
	// do not require a non-empty hash to validate snapshots.
	Hash string `json:"hash,omitempty"`
}

// BestBid returns the highest-priced bid level in the order book.
func (b *OrderBookSummary) BestBid() (OrderSummary, bool) {
	if b == nil || len(b.Bids) == 0 {
		return OrderSummary{}, false
	}
	best := b.Bids[0]
	for _, lvl := range b.Bids[1:] {
		if lvl.Price > best.Price {
			best = lvl
		}
	}
	return best, true
}

// BestAsk returns the lowest-priced ask level in the order book.
func (b *OrderBookSummary) BestAsk() (OrderSummary, bool) {
	if b == nil || len(b.Asks) == 0 {
		return OrderSummary{}, false
	}
	best := b.Asks[0]
	for _, lvl := range b.Asks[1:] {
		if lvl.Price < best.Price {
			best = lvl
		}
	}
	return best, true
}

// Token represents a conditional outcome token.
type Token struct {
	// TokenID is the ERC-1155 token identifier.
	TokenID String `json:"token_id"`
	// Outcome is the outcome label (e.g. "Yes", "No").
	Outcome string `json:"outcome"`
	// Price is the current market price.
	Price Float64 `json:"price"`
	// Winner is true when this outcome has been resolved as correct.
	Winner bool `json:"winner,omitempty"`
}

// RewardRate describes daily rewards for a specific asset.
type RewardRate struct {
	// AssetAddress is the reward asset contract address.
	AssetAddress string `json:"asset_address"`
	// RewardsDailyRate is the daily reward amount.
	RewardsDailyRate Float64 `json:"rewards_daily_rate"`
}

// Rewards contains reward parameters for a market.
type Rewards struct {
	// Rates is the list of asset-specific reward rates.
	Rates []RewardRate `json:"rates"`
	// MinSize is the minimum order size to qualify for rewards.
	MinSize Float64 `json:"min_size"`
	// MaxSpread is the maximum bid-ask spread to qualify for rewards.
	MaxSpread Float64 `json:"max_spread"`
}

// Market is the full CLOB market data structure.
type Market struct {
	// Version identifies the market protocol (v1 or v2).
	Version string `json:"version,omitempty"`
	// EnableOrderBook indicates order book functionality is available.
	EnableOrderBook bool `json:"enable_order_book"`
	// Active is true when the market is accepting trades.
	Active bool `json:"active"`
	// Closed is true when the market has closed.
	Closed bool `json:"closed"`
	// Archived is true when the market is archived.
	Archived bool `json:"archived"`
	// AcceptingOrders indicates the order book is accepting new orders.
	AcceptingOrders bool `json:"accepting_orders"`
	// AcceptingOrderTimestamp is when the market started accepting orders.
	AcceptingOrderTimestamp *Time `json:"accepting_order_timestamp"`
	// MinimumOrderSize is the smallest allowed order.
	MinimumOrderSize Float64 `json:"minimum_order_size"`
	// MinimumTickSize is the price increment granularity.
	MinimumTickSize Float64 `json:"minimum_tick_size"`
	// ConditionID is the CTF condition identifier.
	ConditionID string `json:"condition_id"`
	// QuestionID identifies the underlying Polymarket question.
	QuestionID string `json:"question_id"`
	// Question is the market question text.
	Question string `json:"question"`
	// Description is the market description.
	Description string `json:"description"`
	// MarketSlug is the URL-friendly market slug.
	MarketSlug string `json:"market_slug"`
	// EndDateISO is the market resolution date.
	EndDateISO *Time `json:"end_date_iso"`
	// GameStartTime is the event start time.
	GameStartTime *Time `json:"game_start_time"`
	// SecondsDelay is the delay period before order book acceptance.
	SecondsDelay Uint64 `json:"seconds_delay"`
	// FPMM is the Fixed Product Market Maker address.
	FPMM string `json:"fpmm"`
	// NotificationsEnabled indicates push notifications are active.
	NotificationsEnabled bool `json:"notifications_enabled"`
	// NegRisk indicates a negative-risk market resolution.
	NegRisk bool `json:"neg_risk"`
	// NegRiskMarketID identifies the neg-risk grouping.
	NegRiskMarketID string `json:"neg_risk_market_id"`
	// NegRiskRequestID is the original request identifier.
	NegRiskRequestID string `json:"neg_risk_request_id"`
	// Icon is the market icon URL.
	Icon string `json:"icon"`
	// Image is the market banner image URL.
	Image string `json:"image"`
	// Rewards contains reward parameters.
	Rewards Rewards `json:"rewards"`
	// Is5050Outcome is true for binary 50/50 markets.
	Is5050Outcome bool `json:"is_50_50_outcome"`
	// Tokens lists the conditional outcome tokens.
	Tokens []Token `json:"tokens"`
	// Tags categorize the market.
	Tags []string `json:"tags"`
}

// SimplifiedMarket is a lightweight market record.
type SimplifiedMarket struct {
	// Version identifies the market protocol (v1 or v2).
	Version string `json:"version,omitempty"`
	// ConditionID is the CTF condition identifier.
	ConditionID string `json:"condition_id"`
	// Tokens lists the conditional outcome tokens.
	Tokens []Token `json:"tokens"`
	// Rewards contains reward parameters.
	Rewards Rewards `json:"rewards"`
	// Active is true when the market is accepting trades.
	Active bool `json:"active"`
	// Closed is true when the market has closed.
	Closed bool `json:"closed"`
	// Archived is true when the market is archived.
	Archived bool `json:"archived"`
	// AcceptingOrders indicates the order book is accepting new orders.
	AcceptingOrders bool `json:"accepting_orders"`
}

// MarketByToken maps a primary and secondary token to a condition.
type MarketByToken struct {
	// ConditionID is the CTF condition identifier.
	ConditionID string `json:"condition_id"`
	// PrimaryTokenID is the primary outcome token ID (e.g. Yes or Over).
	PrimaryTokenID String `json:"primary_token_id"`
	// SecondaryTokenID is the secondary outcome token ID (e.g. No or Under).
	SecondaryTokenID String `json:"secondary_token_id"`
}

// FeeInfo describes the fee curve parameters for a CLOB market.
// Fields are pointers so JSON null / absent values are not collapsed to zero.
type FeeInfo struct {
	// Rate is the fee rate.
	Rate *Float64 `json:"r,omitempty"`
	// Exponent is the fee curve exponent.
	Exponent *Float64 `json:"e,omitempty"`
	// TakerOnly is true when fees apply only to takers.
	TakerOnly *bool `json:"to,omitempty"`
}

// ClobMarketToken is a lightweight token in ClobMarketInfo.
type ClobMarketToken struct {
	// TokenID is the conditional token identifier.
	TokenID String `json:"t"`
	// Outcome is the outcome label.
	Outcome string `json:"o"`
}

// ClobMarketInfo is the compact market info from GET /clob-markets/{condition_id}.
type ClobMarketInfo struct {
	// ConditionID is the CTF or Protocol V2 condition identifier.
	ConditionID string `json:"c"`
	// GameStartTime is the sports game start time (ISO 8601) or nil.
	GameStartTime *Time `json:"gst,omitempty"`
	// Rewards contains rewards configuration for the market when present.
	Rewards map[string]any `json:"r,omitempty"`
	// MinimumTickSize is the price increment granularity.
	MinimumTickSize Float64 `json:"mts"`
	// MinimumOrderSize is the smallest allowed order.
	MinimumOrderSize Float64 `json:"mos"`
	// NegRisk indicates a negative-risk market resolution when present in the payload.
	NegRisk *bool `json:"nr,omitempty"`
	// FeeDetails describes the fee curve parameters.
	FeeDetails *FeeInfo `json:"fd,omitempty"`
	// Tokens lists the conditional outcome tokens.
	Tokens []ClobMarketToken `json:"t"`
	// RFQEnabled indicates request-for-quote is active.
	RFQEnabled bool `json:"rfqe"`
	// TakerOrderDelayEnabled indicates taker order delay is active for this market.
	TakerOrderDelayEnabled bool `json:"itode"`
	// BlockaidCheckEnabled indicates Blockaid check is enabled.
	BlockaidCheckEnabled bool `json:"ibce"`
	// MinOrderAgeSeconds is the minimum order age in seconds, when present.
	MinOrderAgeSeconds *Int `json:"oas,omitempty"`
	// Version is the market protocol version returned by live CLOB (e.g. "v1" or "v2").
	Version string `json:"v,omitempty"`
	// AcceptingOrders indicates whether the market is currently accepting orders.
	AcceptingOrders *bool `json:"ao,omitempty"`
	// AcceptingOrderTimestamp is when the market began accepting orders.
	AcceptingOrderTimestamp *Time `json:"aot,omitempty"`
	// SecondsDelay is the market taker delay in seconds when present.
	SecondsDelay *Int `json:"sd,omitempty"`
	// ClearBookOnStart indicates whether the book clears on start.
	ClearBookOnStart *bool `json:"cbos,omitempty"`
}

// MidpointResponse contains the order book midpoint price.
// Live CLOB and official SDKs use "mid"; UnmarshalJSON also accepts "mid_price"
// from clob-openapi.yaml as a fallback.
type MidpointResponse struct {
	// Mid is the midpoint between best bid and best ask.
	Mid Float64 `json:"mid"`
}

func (m *MidpointResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		Mid      *Float64 `json:"mid"`
		MidPrice *Float64 `json:"mid_price"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch {
	case raw.Mid != nil:
		m.Mid = *raw.Mid
	case raw.MidPrice != nil:
		m.Mid = *raw.MidPrice
	}
	return nil
}

// PriceResponse contains the current price for a token/side.
type PriceResponse struct {
	// Price is the current price.
	Price Float64 `json:"price"`
}

// SpreadResponse contains the current bid-ask spread.
type SpreadResponse struct {
	// Spread is the difference between best ask and best bid.
	Spread Float64 `json:"spread"`
}

// TickSizeResponse contains the minimum price increment.
type TickSizeResponse struct {
	// MinimumTickSize is the minimum price increment.
	MinimumTickSize TickSize `json:"minimum_tick_size"`
}

// NegRiskResponse indicates whether a market uses neg-risk resolution.
type NegRiskResponse struct {
	// NegRisk is true for neg-risk markets.
	NegRisk bool `json:"neg_risk"`
}

// Rebate documents current rebated fees for a maker on one market asset.
type Rebate struct {
	// Date is the rebate date.
	Date Date `json:"date"`
	// ConditionID is the market condition identifier.
	ConditionID string `json:"condition_id"`
	// AssetAddress is the reward asset contract address.
	AssetAddress string `json:"asset_address"`
	// MakerAddress is the maker wallet address.
	MakerAddress string `json:"maker_address"`
	// RebatedFeesUSDC is the total rebated fee in USDC.
	RebatedFeesUSDC Float64 `json:"rebated_fees_usdc"`
}

// LastTradePriceResponse contains the most recent trade price.
type LastTradePriceResponse struct {
	// Price is the trade price.
	Price Float64 `json:"price"`
	// Side is the trade direction.
	Side Side `json:"side"`
}

// LastTradesPricesResponse contains per-token last trade prices.
type LastTradesPricesResponse struct {
	// TokenID is the conditional token identifier.
	TokenID String `json:"token_id"`
	// Price is the last trade price.
	Price Float64 `json:"price"`
	// Side is the trade direction.
	Side Side `json:"side"`
}

// SignedOrder is an EIP-712 signed order ready for submission.
type SignedOrder struct {
	// Salt is the order uniqueness salt. Marshalled as a JSON number
	// (not string) — Polymarket's CLOB v2 backend rejects salt-as-string
	// with the generic "Invalid order payload" error. Bug discovered
	// 2026-04-28 against production. The salt generator is bounded to
	// the current ms timestamp (≤ ~1.78e12) so int64 safely fits.
	Salt Int64 `json:"salt"`
	// Maker is the order creator address.
	Maker string `json:"maker"`
	// Signer is the signing authority address.
	Signer string `json:"signer"`
	// TokenID is the conditional token identifier.
	TokenID String `json:"tokenId"`
	// MakerAmount is the amount the maker offers.
	MakerAmount String `json:"makerAmount"`
	// TakerAmount is the amount the maker wants.
	TakerAmount String `json:"takerAmount"`
	// Expiration is the order expiry Unix timestamp (GTD orders only).
	// Present in REST wire format but excluded from EIP-712 signing.
	Expiration String `json:"expiration,omitempty"`
	// Side is the order direction.
	Side Side `json:"side"`
	// SignatureType identifies the signature method.
	SignatureType SignatureType `json:"signatureType"`
	// Timestamp is when the order was created.
	Timestamp String `json:"timestamp"`
	// Metadata is optional order metadata.
	Metadata string `json:"metadata"`
	// Builder is the builder code for fee splits.
	Builder string `json:"builder"`
	// Signature is the EIP-712 signature bytes.
	Signature string `json:"signature"`

	// The REST payload omits the EIP-712 domain. Keep it for local preflight.
	signedDomain orderDomain
}

// PostOrderRequest wraps a SignedOrder for POST /order and POST /orders.
type PostOrderRequest struct {
	// Order is the signed order payload.
	Order SignedOrder `json:"order"`
	// Owner is the UUID of the API key owner.
	Owner string `json:"owner"`
	// OrderType is the execution type (GTC, FOK, GTD, FAK).
	OrderType OrderType `json:"orderType"`
	// DeferExec defers order execution for later processing.
	DeferExec *bool `json:"deferExec,omitempty"`
	// PostOnly ensures the order rests on the book instead of matching immediately.
	// Only supported for GTC and GTD orders.
	PostOnly *bool `json:"postOnly,omitempty"`
}

// Order placement statuses returned in PostOrderResponse.Status.
const (
	OrderPostStatusLive      = "live"
	OrderPostStatusMatched   = "matched"
	OrderPostStatusDelayed   = "delayed"
	OrderPostStatusCanceled  = "canceled"
	OrderPostStatusUnmatched = "unmatched"
)

// PostOrderResponse is returned after order submission.
type PostOrderResponse struct {
	// Success is the venue flag. Check IsAccepted for the placement outcome.
	Success bool `json:"success"`
	// ErrorMsg holds the original venue message. Missing and null messages are empty.
	ErrorMsg string `json:"errorMsg"`
	// OrderID is the assigned order identifier.
	OrderID string `json:"orderID"`
	// TransactionHashes lists on-chain transaction hashes (omitted on async FAK/FOK fills; use TradeIDs).
	TransactionHashes []string `json:"transactionsHashes,omitzero"`
	// Status is the order processing status ("live", "matched", "delayed", "canceled", or "unmatched").
	Status string `json:"status"`
	// TakingAmount is the amount provided by the taker, in six-decimal fixed-point units.
	TakingAmount *Decimal `json:"takingAmount,omitempty"`
	// MakingAmount is the amount provided by the maker, in six-decimal fixed-point units.
	MakingAmount *Decimal `json:"makingAmount,omitempty"`
	// TradeIDs lists the resulting trade identifiers (official field name: tradeIDs).
	TradeIDs []string `json:"tradeIDs,omitzero"`
}

// The placement API rejects explicit null amounts while permitting absent ones.
// Keep strict validation here so embedded receipts never take over an outer
// type's JSON methods.
type placementAmount struct{ value *Decimal }

func (a *placementAmount) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return errors.New("polymarket: null order amount")
	}
	// Only the exact empty string represents an unset amount on the wire.
	if len(data) > 2 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			return errors.New("polymarket: blank order amount")
		}
	}
	a.value = new(Decimal)
	return a.value.UnmarshalJSON(data)
}

func (r *PostOrderResponse) decode(data []byte) error {
	var wire struct {
		PostOrderResponse
		Success      *bool           `json:"success"`
		OrderID      *string         `json:"orderID"`
		Status       *string         `json:"status"`
		MakingAmount placementAmount `json:"makingAmount"`
		TakingAmount placementAmount `json:"takingAmount"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Success == nil || wire.OrderID == nil || wire.Status == nil {
		return errors.New("polymarket: missing success, orderID or status")
	}
	*r = wire.PostOrderResponse
	r.Success = *wire.Success
	r.OrderID = *wire.OrderID
	r.Status = *wire.Status
	r.MakingAmount = wire.MakingAmount.value
	r.TakingAmount = wire.TakingAmount.value
	return nil
}

// ErrorMessage returns the rejection text, or an empty string if omitted.
func (r PostOrderResponse) ErrorMessage() string {
	return r.ErrorMsg
}

// MarshalReceiptJSON encodes a receipt using the normal JSON representation.
func (r PostOrderResponse) MarshalReceiptJSON() ([]byte, error) { return json.Marshal(r) }

// IsAccepted reports whether the venue accepted the order at placement.
// Orders canceled at placement without filling (e.g. self-trade prevention with
// status "canceled") return false even if Success is true.
func (r *PostOrderResponse) IsAccepted() bool {
	if r == nil || !r.Success || r.ErrorMsg != "" || strings.TrimSpace(r.OrderID) == "" {
		return false
	}
	switch r.Status {
	case OrderPostStatusLive, OrderPostStatusMatched, OrderPostStatusDelayed:
		return true
	default:
		return false
	}
}

// OpenOrder represents an active order returned by GET /data/orders.
type OpenOrder struct {
	// ID is the order identifier.
	ID string `json:"id"`
	// Status is the current order status.
	Status string `json:"status"`
	// Owner is the order owner UUID. MakerAddress identifies the wallet.
	Owner string `json:"owner"`
	// MakerAddress is the maker wallet address.
	MakerAddress string `json:"maker_address"`
	// Market is the condition ID the order belongs to.
	Market string `json:"market"`
	// AssetID is the conditional token identifier.
	AssetID String `json:"asset_id"`
	// Side is the order direction.
	Side Side `json:"side"`
	// OriginalSize is the initial order quantity.
	OriginalSize Decimal `json:"original_size"`
	// SizeMatched is the quantity already filled.
	SizeMatched Decimal `json:"size_matched"`
	// Price is the limit price.
	Price Decimal `json:"price"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// CreatedAt is when the order was placed.
	CreatedAt Time `json:"created_at"`
	// Expiration is zero for a missing or zero GTC expiry. GTD requires a positive expiry.
	Expiration Time `json:"expiration"`
	// OrderType is the execution type.
	OrderType OrderType `json:"order_type"`
}

// WalletOpenOrder represents a live order on a Deposit Wallet returned by GET /data/wallet-open-orders.
type WalletOpenOrder struct {
	// ID is the order identifier (order hash).
	ID string `json:"id"`
	// Status is the current order status ("LIVE").
	Status string `json:"status"`
	// Owner is the API key identifier; empty/null when placed by another key.
	Owner string `json:"owner,omitempty"`
	// SignerAddress is the EOA whose key placed the order (wallet owner or session signer).
	SignerAddress string `json:"signer_address"`
	// MakerAddress is the Deposit Wallet address.
	MakerAddress string `json:"maker_address"`
	// Market is the condition ID.
	Market string `json:"market"`
	// AssetID is the outcome token / position ID.
	AssetID String `json:"asset_id"`
	// Side is the order direction.
	Side Side `json:"side"`
	// OriginalSize is the initial order quantity.
	OriginalSize Decimal `json:"original_size"`
	// SizeMatched is the quantity already filled.
	SizeMatched Decimal `json:"size_matched"`
	// Price is the limit price.
	Price Decimal `json:"price"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// CreatedAt is when the order was placed.
	CreatedAt Time `json:"created_at"`
	// Expiration is zero for a missing or zero GTC expiry. GTD requires a positive expiry.
	Expiration Time `json:"expiration"`
	// OrderType is the execution type.
	OrderType OrderType `json:"order_type"`
}

// WalletOpenOrdersPage is a cursor-paginated response from GET /data/wallet-open-orders.
type WalletOpenOrdersPage struct {
	// Data contains orders on this page (may be empty while NextCursor is non-empty).
	Data []WalletOpenOrder `json:"data"`
	// NextCursor is passed as cursor on the next request until empty.
	NextCursor string `json:"next_cursor"`
}

// RateLimitTierDetails describes token-bucket rates and bursts for a trading tier.
type RateLimitTierDetails struct {
	Name             string `json:"name"`
	VolumeThreshold  Int64  `json:"volume_threshold"`
	CancelRatePerSec Int    `json:"cancel_rate_per_sec"`
	OrderRatePerSec  Int    `json:"order_rate_per_sec"`
	OrderBurst       Int    `json:"order_burst"`
	CancelBurst      Int    `json:"cancel_burst"`
	AllowNegative    bool   `json:"allow_negative"`
}

// RateLimitEffectiveLimits describes a signer's enforced limits after the
// global rate-limit multiplier is applied.
type RateLimitEffectiveLimits struct {
	OrderRatePerSec  Int `json:"order_rate_per_sec"`
	OrderBurst       Int `json:"order_burst"`
	CancelRatePerSec Int `json:"cancel_rate_per_sec"`
	CancelBurst      Int `json:"cancel_burst"`
}

// RateLimitTierResponse is returned by GET /v1/user/rate-limit-tier.
type RateLimitTierResponse struct {
	Tier                string                    `json:"tier"`
	USDCVolume          *Float64                  `json:"usdc_volume,omitempty"`
	NextTierThreshold   *Int64                    `json:"next_tier_threshold,omitempty"`
	Period              Int                       `json:"period"`
	TierDetails         RateLimitTierDetails      `json:"tier_details"`
	RateLimitMultiplier *Float64                  `json:"rate_limit_multiplier,omitempty"`
	EffectiveLimits     *RateLimitEffectiveLimits `json:"effective_limits,omitempty"`
}

// MakerOrder represents a single maker fill in a trade.
type MakerOrder struct {
	// OrderID is the order that was filled.
	OrderID string `json:"order_id"`
	// Owner is the order owner identifier (API key UUID).
	Owner string `json:"owner"`
	// MakerAddress is the maker wallet address.
	MakerAddress string `json:"maker_address"`
	// MatchedAmount is the quantity matched.
	MatchedAmount Decimal `json:"matched_amount"`
	// Price is the fill price.
	Price Decimal `json:"price"`
	// AssetID is the conditional token identifier.
	AssetID String `json:"asset_id"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// OutcomeIndex is the zero-based outcome index when provided by the API.
	OutcomeIndex Int `json:"outcome_index,omitempty"`
	// Side is the order direction.
	Side Side `json:"side"`
	// BuilderFee is the builder fee for attributed orders.
	BuilderFee Float64 `json:"builder_fee,omitempty"`
	// BuilderCode is the builder attribution code.
	BuilderCode string `json:"builder_code,omitempty"`
}

// tradeRow keeps the required zero-valued bucket distinct from a missing field.
// Price and size must be positive, so missing, null and blank values all fail.
type tradeRow struct {
	Trade
	Bucket json.Number `json:"bucket_index"`
}

func (row *tradeRow) validate() error {
	t := &row.Trade
	if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.TakerOrderID) == "" ||
		strings.TrimSpace(t.Market) == "" || strings.TrimSpace(string(t.AssetID)) == "" ||
		strings.TrimSpace(t.Owner) == "" || strings.TrimSpace(t.MakerAddress) == "" ||
		strings.TrimSpace(t.Outcome) == "" || strings.TrimSpace(t.Status) == "" ||
		t.MatchTime.IsZero() || t.LastUpdate.IsZero() || t.MakerOrders == nil {
		return errors.New("polymarket: incomplete trade")
	}
	if (t.Side != Buy && t.Side != Sell) || (t.TraderSide != "MAKER" && t.TraderSide != "TAKER") {
		return errors.New("polymarket: invalid trade side or trader_side")
	}
	one := decimal.NewFromInt(1)
	if !t.Size.IsPositive() || !t.Price.IsPositive() || t.Price.GreaterThan(one) {
		return errors.New("polymarket: invalid trade size or price")
	}
	bucket, err := strconv.Atoi(row.Bucket.String())
	if err != nil || bucket < 0 {
		return errors.New("polymarket: missing or invalid trade bucket_index")
	}
	t.BucketIndex = Int(bucket)
	for i := range t.MakerOrders {
		m := &t.MakerOrders[i]
		if strings.TrimSpace(m.OrderID) == "" || strings.TrimSpace(m.MakerAddress) == "" ||
			strings.TrimSpace(m.Owner) == "" || strings.TrimSpace(string(m.AssetID)) == "" ||
			strings.TrimSpace(m.Outcome) == "" || (m.Side != Buy && m.Side != Sell) ||
			!m.MatchedAmount.IsPositive() || !m.Price.IsPositive() || m.Price.GreaterThan(one) {
			return errors.New("polymarket: incomplete or invalid maker fill")
		}
	}
	return nil
}

// Trade represents a matched fill between maker and taker.
type Trade struct {
	// ID is the trade identifier.
	ID string `json:"id"`
	// TakerOrderID is the taker's order ID.
	TakerOrderID string `json:"taker_order_id"`
	// Market is the condition ID.
	Market string `json:"market"`
	// AssetID is the conditional token identifier.
	AssetID String `json:"asset_id"`
	// Side is the trade direction.
	Side Side `json:"side"`
	// Size is the matched quantity.
	Size Decimal `json:"size"`
	// Price is the execution price.
	Price Decimal `json:"price"`
	// Status is the trade processing status.
	Status string `json:"status"`
	// MatchTime is when the trade was matched.
	MatchTime Time `json:"match_time"`
	// MatchTimeMicro is the microsecond-precision Unix match timestamp, when returned.
	MatchTimeMicro String `json:"match_time_micro,omitempty"`
	// MatchTimeNano is the nanosecond-precision match timestamp, when returned.
	MatchTimeNano string `json:"match_time_nano,omitempty"`
	// LastUpdate is the last status change.
	LastUpdate Time `json:"last_update"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// BucketIndex is the price bucket index.
	BucketIndex Int `json:"bucket_index"`
	// Owner is the trade owner identifier (API key UUID).
	Owner string `json:"owner"`
	// MakerAddress is the maker wallet address.
	MakerAddress string `json:"maker_address"`
	// MakerOrders lists the maker orders that were filled.
	MakerOrders []MakerOrder `json:"maker_orders"`
	// TransactionHash is the on-chain transaction hash.
	TransactionHash string `json:"transaction_hash"`
	// TraderSide identifies taker or maker role.
	TraderSide string `json:"trader_side"`
	// ErrorMsg contains error details on failure.
	ErrorMsg string `json:"error_msg"`
	// ErrMsg contains error details on failure in the official SDK response shape.
	ErrMsg string `json:"err_msg"`
}

// MatchedAt returns the trade match timestamp with microsecond precision when
// MatchTimeMicro is present, falling back to MatchTime.
func (t *Trade) MatchedAt() time.Time {
	if t == nil {
		return time.Time{}
	}
	if parsed, ok := ParseMatchTimeMicro(string(t.MatchTimeMicro)); ok {
		return parsed
	}
	return t.MatchTime.Time()
}

// ParseMatchTimeMicro parses a microsecond-precision match timestamp (digit string
// representing Unix microseconds, or RFC3339Nano fallback) into a UTC time.Time.
func ParseMatchTimeMicro(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if us, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.UnixMicro(us).UTC(), true
	}
	if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return parsed.UTC(), true
	}
	return time.Time{}, false
}

// MarketTradeEvent is the event shape documented by Polymarket's official
// SDKs for market live activity.
type MarketTradeEvent struct {
	// EventType identifies the live activity event type.
	EventType string `json:"event_type"`
	// Market describes the market and asset for the event.
	Market MarketTradeEventMarket `json:"market"`
	// User describes the public profile attached to the event.
	User MarketTradeEventUser `json:"user"`
	// Side is the trade direction.
	Side Side `json:"side"`
	// Size is the matched quantity.
	Size Float64 `json:"size"`
	// Price is the execution price.
	Price Float64 `json:"price"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// OutcomeIndex is the 0-based outcome index.
	OutcomeIndex Int `json:"outcome_index"`
	// TransactionHash is the on-chain transaction hash.
	TransactionHash string `json:"transaction_hash"`
	// Timestamp is when the event occurred.
	Timestamp Time `json:"timestamp"`
}

// MarketTradeEventMarket is the market fragment in a live activity event.
type MarketTradeEventMarket struct {
	// ConditionID is the market condition identifier.
	ConditionID string `json:"condition_id"`
	// AssetID is the conditional token identifier.
	AssetID String `json:"asset_id"`
	// Question is the market question.
	Question string `json:"question"`
	// Icon is the market icon URL.
	Icon string `json:"icon"`
	// Slug is the market slug.
	Slug string `json:"slug"`
}

// MarketTradeEventUser is the user fragment in a live activity event.
type MarketTradeEventUser struct {
	// Address is the user's profile wallet address.
	Address string `json:"address"`
	// Username is the display username.
	Username string `json:"username"`
	// ProfilePicture is the profile image URL.
	ProfilePicture string `json:"profile_picture"`
	// OptimizedProfilePicture is the optimized profile image URL.
	OptimizedProfilePicture string `json:"optimized_profile_picture"`
	// Pseudonym is the user's pseudonym.
	Pseudonym string `json:"pseudonym"`
}

// MarketLiveActivity is the current /markets/live-activity/{condition_id}
// response. Official SDKs expose this endpoint as getMarketTradesEvents, but
// the live REST response can be market metadata instead of an event array.
type MarketLiveActivity struct {
	// ConditionID is the market condition identifier.
	ConditionID string `json:"condition_id"`
	// ID is the numeric market identifier.
	ID Int `json:"id"`
	// Question is the market question.
	Question string `json:"question"`
	// MarketSlug is the market slug.
	MarketSlug string `json:"market_slug"`
	// EventSlug is the parent event slug.
	EventSlug string `json:"event_slug"`
	// SeriesSlug is the parent series slug.
	SeriesSlug string `json:"series_slug"`
	// Icon is the market icon URL.
	Icon string `json:"icon"`
	// Image is the market image URL.
	Image string `json:"image"`
	// Tags are the market tags.
	Tags []string `json:"tags"`
	// Events contains live activity events when the endpoint returns an array
	// or an events/data envelope.
	Events []MarketTradeEvent `json:"events,omitempty"`
	// Raw contains the unparsed JSON response.
	Raw json.RawMessage `json:"-"`
}

func (m *MarketLiveActivity) UnmarshalJSON(data []byte) error {
	var events []MarketTradeEvent
	if err := json.Unmarshal(data, &events); err == nil {
		*m = MarketLiveActivity{
			Events: events,
			Raw:    append(m.Raw[:0], data...),
		}
		return nil
	}

	type alias MarketLiveActivity
	var wrapped struct {
		alias
		Data []MarketTradeEvent `json:"data"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	out := MarketLiveActivity(wrapped.alias)
	if out.Events == nil && wrapped.Data != nil {
		out.Events = wrapped.Data
	}
	out.Raw = append(out.Raw[:0], data...)
	*m = out
	return nil
}

// CancelOrdersResponse reports cancellation results.
type CancelOrdersResponse struct {
	// Canceled lists successfully canceled order IDs.
	Canceled []string `json:"canceled"`
	// NotCanceled maps failed order IDs to error messages.
	NotCanceled map[string]string `json:"not_canceled"`
}

// BalanceAllowanceParams identifies the asset whose balance/allowance cache
// should be read or refreshed by CLOB.
//
// For deposit wallet / POLY_1271, set SignatureType to SignatureTypePoly1271.
// CONDITIONAL and CONDITIONAL-V2 assets require TokenID.
type BalanceAllowanceParams struct {
	// AssetType specifies COLLATERAL, CONDITIONAL, or CONDITIONAL-V2.
	AssetType AssetType `json:"asset_type" url:"asset_type"`
	// TokenID is the conditional token / V2 position ID (required for CONDITIONAL and CONDITIONAL-V2).
	TokenID string `json:"token_id,omitempty" url:"token_id,omitempty"`
	// SignatureType selects the wallet/funder type (0=EOA, 1=POLY_PROXY, 2=POLY_GNOSIS_SAFE, 3=POLY_1271).
	// Encoded without omitempty so explicit SignatureTypeEOA (0) is always sent.
	SignatureType SignatureType `json:"signature_type" url:"signature_type"`
}

// BalanceAllowanceResponse contains user balance and allowance info.
type BalanceAllowanceResponse struct {
	// Balance is the current token balance.
	Balance Float64 `json:"balance"`
	// Allowance is the approved amount for the exchange contract.
	Allowance Float64 `json:"allowance,omitempty"`
	// Allowances maps spender addresses to approved amounts.
	Allowances map[string]string `json:"allowances,omitempty"`
}

// NotificationType identifies the category discriminant on Notification.Type.
type NotificationType int

const (
	NotificationTypeOrderCancellation   NotificationType = 1
	NotificationTypeOrderFill           NotificationType = 2
	NotificationTypeMarketRegistered    NotificationType = 3
	NotificationTypeMarketResolved      NotificationType = 4
	NotificationTypeRewardPayout        NotificationType = 5
	NotificationTypeChildCommentCreated NotificationType = 6
	NotificationTypeYieldPayout         NotificationType = 7
	NotificationTypeOrderFillFailed     NotificationType = 8
	NotificationTypeAutoRedeemed        NotificationType = 9
	NotificationTypeComboAutoRedeemed   NotificationType = 10
	NotificationTypeTakerTierUpgraded   NotificationType = 11
)

// Notification is a user notification from the CLOB.
type Notification struct {
	// ID is the notification identifier (used with DropNotifications).
	ID String `json:"id,omitempty"`
	// Type identifies the notification category (see NotificationType constants).
	Type Int `json:"type"`
	// Owner is the recipient address.
	Owner string `json:"owner"`
	// Payload contains the raw JSON notification payload.
	Payload json.RawMessage `json:"payload"`
	// Timestamp is when the notification was created.
	Timestamp Time `json:"timestamp,omitempty"`
}

// DecodePayload decodes n.Payload directly into a typed notification payload struct.
func (n *Notification) DecodePayload(dst any) error {
	if n == nil || len(n.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(n.Payload, dst)
}

// OrderNotificationPayload is the payload for ORDER_CANCELLATION (1), ORDER_FILL (2), and ORDER_FILL_FAILED (8).
type OrderNotificationPayload struct {
	AssetID         string    `json:"asset_id"`
	Market          string    `json:"market"`
	OrderID         string    `json:"order_id"`
	OrderType       OrderType `json:"type,omitempty"`
	Side            Side      `json:"side"`
	Price           String    `json:"price"`
	OriginalSize    String    `json:"original_size"`
	MatchedSize     String    `json:"matched_size"`
	RemainingSize   String    `json:"remaining_size"`
	Outcome         string    `json:"outcome"`
	OutcomeIndex    Int       `json:"outcome_index"`
	Question        string    `json:"question,omitempty"`
	MarketSlug      string    `json:"market_slug,omitempty"`
	EventSlug       string    `json:"eventSlug,omitempty"`
	SeriesSlug      string    `json:"seriesSlug,omitempty"`
	Icon            string    `json:"icon,omitempty"`
	Image           string    `json:"image,omitempty"`
	TradeID         string    `json:"trade_id,omitempty"`
	TransactionHash string    `json:"transaction_hash,omitempty"`
}

// MarketNotificationToken describes one outcome token in a market notification.
type MarketNotificationToken struct {
	Outcome string `json:"outcome"`
	Price   String `json:"price,omitempty"`
	TokenID string `json:"token_id"`
	Winner  bool   `json:"winner"`
}

// MarketNotificationPayload is the payload for MARKET_REGISTERED (3) and MARKET_RESOLVED (4).
type MarketNotificationPayload struct {
	ConditionID             string                    `json:"condition_id,omitempty"`
	Market                  string                    `json:"market,omitempty"`
	Question                string                    `json:"question,omitempty"`
	QuestionID              string                    `json:"question_id,omitempty"`
	Description             string                    `json:"description,omitempty"`
	MarketSlug              string                    `json:"market_slug,omitempty"`
	EventSlug               string                    `json:"eventSlug,omitempty"`
	EventTitle              string                    `json:"eventTitle,omitempty"`
	SeriesSlug              string                    `json:"seriesSlug,omitempty"`
	SeriesTitle             string                    `json:"seriesTitle,omitempty"`
	Icon                    string                    `json:"icon,omitempty"`
	Image                   string                    `json:"image,omitempty"`
	FPMM                    string                    `json:"fpmm,omitempty"`
	Active                  *bool                     `json:"active,omitempty"`
	Closed                  *bool                     `json:"closed,omitempty"`
	Archived                *bool                     `json:"archived,omitempty"`
	AcceptingOrders         *bool                     `json:"accepting_orders,omitempty"`
	AcceptingOrderTimestamp String                    `json:"accepting_order_timestamp,omitempty"`
	EnableOrderBook         *bool                     `json:"enable_order_book,omitempty"`
	NotificationsEnabled    *bool                     `json:"notifications_enabled,omitempty"`
	Is5050Outcome           *bool                     `json:"is_50_50_outcome,omitempty"`
	NegRisk                 *bool                     `json:"neg_risk,omitempty"`
	NegRiskMarketID         string                    `json:"neg_risk_market_id,omitempty"`
	NegRiskRequestID        string                    `json:"neg_risk_request_id,omitempty"`
	MinimumOrderSize        String                    `json:"minimum_order_size,omitempty"`
	MinimumTickSize         String                    `json:"minimum_tick_size,omitempty"`
	SecondsDelay            Int                       `json:"seconds_delay,omitempty"`
	EndDateISO              String                    `json:"end_date_iso,omitempty"`
	GameStartTime           String                    `json:"game_start_time,omitempty"`
	Rewards                 json.RawMessage           `json:"rewards,omitempty"`
	Tags                    []string                  `json:"tags,omitempty"`
	Tokens                  []MarketNotificationToken `json:"tokens,omitempty"`
}

// ChildCommentNotificationPayload is the payload for CHILD_COMMENT_CREATED (6).
type ChildCommentNotificationPayload struct {
	ID               String          `json:"id"`
	Body             string          `json:"body,omitempty"`
	CreatedAt        String          `json:"createdAt,omitempty"`
	EventSlug        string          `json:"eventSlug,omitempty"`
	EventTitle       string          `json:"eventTitle,omitempty"`
	Image            string          `json:"image,omitempty"`
	ParentCommentID  String          `json:"parentCommentID,omitempty"`
	ParentEntityID   *Int            `json:"parentEntityID,omitempty"`
	ParentEntityType string          `json:"parentEntityType,omitempty"`
	Profile          json.RawMessage `json:"profile,omitempty"`
	SeriesSlug       string          `json:"seriesSlug,omitempty"`
	SeriesTitle      string          `json:"seriesTitle,omitempty"`
	UserAddress      string          `json:"userAddress,omitempty"`
}

// RewardNotificationPayload is the payload for REWARD_PAYOUT (5) and YIELD_PAYOUT (7).
type RewardNotificationPayload struct {
	Amount          String `json:"amount,omitempty"`
	Reward          String `json:"reward,omitempty"`
	TransactionHash string `json:"txnHash,omitempty"`
	ProxyWallet     string `json:"proxyWallet,omitempty"`
	UserAddress     string `json:"userAddress,omitempty"`
	MarketURL       string `json:"marketUrl,omitempty"`
	PortfolioURL    string `json:"portfolioUrl,omitempty"`
}

// AutoRedeemedNotificationPayload is the payload for AUTO_REDEEMED (9) and COMBO_AUTO_REDEEMED (10).
type AutoRedeemedNotificationPayload struct {
	ConditionID     string `json:"conditionId,omitempty"`
	PositionID      string `json:"positionId,omitempty"`
	Position        string `json:"position,omitempty"`
	Amount          String `json:"amount,omitempty"`
	TransactionHash string `json:"txnHash,omitempty"`
	Legs            Int    `json:"legs,omitempty"`
	OutcomeIndex    Int    `json:"outcomeIndex,omitempty"`
	ProxyWallet     string `json:"proxyWallet,omitempty"`
	Question        string `json:"question,omitempty"`
	Slug            string `json:"slug,omitempty"`
	Image           string `json:"image,omitempty"`
	NegRisk         *bool  `json:"negRisk,omitempty"`
	MarketURL       string `json:"marketUrl,omitempty"`
	PortfolioURL    string `json:"portfolioUrl,omitempty"`
	EventSlug       string `json:"eventSlug,omitempty"`
	EventTitle      string `json:"eventTitle,omitempty"`
}

// TakerTierUpgradedNotificationPayload is the payload for TAKER_TIER_UPGRADED (11).
type TakerTierUpgradedNotificationPayload struct {
	PreviousTier Int    `json:"previous_tier,omitempty"`
	Tier         Int    `json:"tier,omitempty"`
	RebateBps    Int    `json:"rebate_bps,omitempty"`
	SnapshotDate string `json:"snapshot_date,omitempty"`
}

// BanStatus reports whether a user is in closed-only mode.
type BanStatus struct {
	// ClosedOnly is true when the account can only reduce positions.
	ClosedOnly bool `json:"closed_only"`
}

// OrderScoring reports whether an order is actively scoring.
type OrderScoring struct {
	// Scoring is true when the order is in the scoring queue.
	Scoring bool `json:"scoring"`
}

// GeoblockResponse reports geographic access restrictions.
type GeoblockResponse struct {
	// Blocked is true when the IP is in a restricted jurisdiction.
	Blocked bool `json:"blocked"`
	// IP is the detected client IP.
	IP string `json:"ip"`
	// Country is the ISO country code.
	Country string `json:"country"`
	// Region is the geographic region.
	Region string `json:"region"`
}

// UserEarning records a maker's reward earning for one market asset.
type UserEarning struct {
	// Date is the earning date.
	Date Time `json:"date"`
	// ConditionID is the market condition identifier.
	ConditionID string `json:"condition_id"`
	// AssetAddress is the reward asset contract address.
	AssetAddress string `json:"asset_address"`
	// MakerAddress is the maker wallet address.
	MakerAddress string `json:"maker_address"`
	// Earnings is the total reward earned in USDC.
	Earnings Float64 `json:"earnings"`
	// AssetRate is the reward asset exchange rate.
	AssetRate Float64 `json:"asset_rate"`
}

// TotalUserEarning records a maker's total reward earning for one reward asset.
type TotalUserEarning struct {
	// Date is the earning date.
	Date Time `json:"date"`
	// AssetAddress is the reward asset contract address.
	AssetAddress string `json:"asset_address"`
	// MakerAddress is the maker wallet address.
	MakerAddress string `json:"maker_address"`
	// Earnings is the total reward amount.
	Earnings Float64 `json:"earnings"`
	// NativeEarnings is the native rewards included in the total, when returned.
	NativeEarnings *Float64 `json:"native_earnings,omitempty"`
	// SponsoredEarnings is the sponsored rewards included in the total, when returned.
	SponsoredEarnings *Float64 `json:"sponsored_earnings,omitempty"`
	// AssetRate is the reward asset exchange rate.
	AssetRate Float64 `json:"asset_rate"`
}

type UserRewardsEarning struct {
	ConditionID           string          `json:"condition_id"`
	MarketID              Int             `json:"market_id"`
	EventID               Int             `json:"event_id"`
	Question              string          `json:"question"`
	MarketSlug            string          `json:"market_slug"`
	EventSlug             string          `json:"event_slug"`
	Image                 string          `json:"image"`
	RewardsMaxSpread      Float64         `json:"rewards_max_spread"`
	RewardsMinSize        Float64         `json:"rewards_min_size"`
	MarketCompetitiveness Float64         `json:"market_competitiveness"`
	Spread                Float64         `json:"spread"`
	Volume24h             Float64         `json:"volume_24hr"`
	Tokens                []Token         `json:"tokens"`
	RewardsConfig         []RewardsConfig `json:"rewards_config"`
	MakerAddress          string          `json:"maker_address"`
	EarningPercentage     Float64         `json:"earning_percentage"`
	Earnings              []Earning       `json:"earnings"`
}

type RewardsConfig struct {
	ID                    Int     `json:"id"`
	AssetAddress          string  `json:"asset_address"`
	StartDate             Date    `json:"start_date"`
	EndDate               Date    `json:"end_date"`
	RatePerDay            Float64 `json:"rate_per_day"`
	TotalRewards          Float64 `json:"total_rewards"`
	RemainingRewardAmount Float64 `json:"remaining_reward_amount,omitempty"`
	TotalDays             Float64 `json:"total_days"`
}

// MarketRewardsConfig describes the reward period for one market asset.
type MarketRewardsConfig struct {
	// ID is the config identifier.
	ID Int `json:"id"`
	// AssetAddress is the reward asset contract address.
	AssetAddress string `json:"asset_address"`
	// StartDate is the reward start date.
	StartDate Date `json:"start_date"`
	// EndDate is the reward end date.
	EndDate Date `json:"end_date"`
	// RatePerDay is the daily reward rate.
	RatePerDay Float64 `json:"rate_per_day"`
	// TotalRewards is the total reward pool.
	TotalRewards Float64 `json:"total_rewards"`
	// RemainingRewardAmount is the remaining reward pool amount.
	RemainingRewardAmount Float64 `json:"remaining_reward_amount,omitempty"`
	// TotalDays is the duration in days.
	TotalDays Float64 `json:"total_days"`
}

// Earning records a single reward earning entry.
type Earning struct {
	// AssetAddress is the reward asset contract address.
	AssetAddress string `json:"asset_address"`
	// Earnings is the total reward amount.
	Earnings Float64 `json:"earnings"`
	// AssetRate is the reward asset exchange rate.
	AssetRate Float64 `json:"asset_rate"`
}

// CurrentReward describes active reward configuration for a market.
type CurrentReward struct {
	// ConditionID is the market condition identifier.
	ConditionID string `json:"condition_id"`
	// Question is the market question text.
	Question string `json:"question"`
	// MarketSlug is the URL-friendly market slug.
	MarketSlug string `json:"market_slug"`
	// EventSlug is the parent event slug.
	EventSlug string `json:"event_slug"`
	// RewardsConfig lists the active reward periods.
	RewardsConfig []RewardsConfig `json:"rewards_config"`
	// RewardsMaxSpread is the max spread to qualify for rewards.
	RewardsMaxSpread Float64 `json:"rewards_max_spread"`
	// RewardsMinSize is the minimum order size to qualify.
	RewardsMinSize Float64 `json:"rewards_min_size"`
	// MarketCompetitiveness indicates market saturation.
	MarketCompetitiveness Float64 `json:"market_competitiveness"`
	// Tokens lists the conditional outcome tokens.
	Tokens []Token `json:"tokens"`
	// NegRisk indicates a negative-risk market.
	NegRisk bool `json:"neg_risk"`
	// Spread is the current bid-ask spread.
	Spread Float64 `json:"spread"`
	// Volume24h is the 24h traded volume.
	Volume24h Float64 `json:"volume_24hr"`
	// EndDate is the market end date.
	EndDate Time `json:"end_date"`
	// SponsoredDailyRate is the sponsor-funded daily reward rate.
	SponsoredDailyRate Float64 `json:"sponsored_daily_rate"`
	// NativeDailyRate is the native daily reward rate.
	NativeDailyRate Float64 `json:"native_daily_rate"`
	// TotalDailyRate is the total daily reward rate.
	TotalDailyRate Float64 `json:"total_daily_rate"`
	// SponsorsCount is the number of reward sponsors.
	SponsorsCount Int `json:"sponsors_count"`
}

// MarketReward describes reward eligibility for a specific market.
type MarketReward struct {
	// ConditionID is the market condition identifier.
	ConditionID string `json:"condition_id"`
	// EventID is the parent event identifier.
	EventID Int `json:"event_id"`
	// Question is the market question text.
	Question string `json:"question"`
	// MarketID is the market identifier.
	MarketID Int `json:"market_id"`
	// MarketSlug is the URL-friendly market slug.
	MarketSlug string `json:"market_slug"`
	// EventSlug is the parent event slug.
	EventSlug string `json:"event_slug"`
	// CreatedAt is when the market was created.
	CreatedAt Time `json:"created_at"`
	// GroupItemTitle is the market title inside a grouped event.
	GroupItemTitle string `json:"group_item_title"`
	// Image is the market banner image URL.
	Image string `json:"image"`
	// OneDayPriceChange is the first token price change over the last day.
	OneDayPriceChange Float64 `json:"one_day_price_change"`
	// RewardsMaxSpread is the max spread to qualify.
	RewardsMaxSpread Float64 `json:"rewards_max_spread"`
	// RewardsMinSize is the minimum order size to qualify.
	RewardsMinSize Float64 `json:"rewards_min_size"`
	// MarketCompetitiveness indicates market saturation.
	MarketCompetitiveness Float64 `json:"market_competitiveness"`
	// Tokens lists the conditional outcome tokens.
	Tokens []Token `json:"tokens"`
	// NegRisk indicates a negative-risk market.
	NegRisk bool `json:"neg_risk"`
	// Spread is the current bid-ask spread.
	Spread Float64 `json:"spread"`
	// Volume24h is the 24h traded volume.
	Volume24h Float64 `json:"volume_24hr"`
	// EndDate is the market end date.
	EndDate Time `json:"end_date"`
	// SponsoredDailyRate is the sponsor-funded daily reward rate.
	SponsoredDailyRate Float64 `json:"sponsored_daily_rate"`
	// NativeDailyRate is the native daily reward rate.
	NativeDailyRate Float64 `json:"native_daily_rate"`
	// TotalDailyRate is the total daily reward rate.
	TotalDailyRate Float64 `json:"total_daily_rate"`
	// SponsorsCount is the number of reward sponsors.
	SponsorsCount Int `json:"sponsors_count"`
	// RewardsConfig lists the active reward periods.
	RewardsConfig []MarketRewardsConfig `json:"rewards_config"`
}

// BuilderAPIKey describes a builder API key returned by GET /auth/builder-api-key.
// UnmarshalJSON accepts both object entries and bare key strings.
type BuilderAPIKey struct {
	// Key is the API key value.
	Key string `json:"key"`
	// CreatedAt is when the key was created.
	CreatedAt Time `json:"createdAt"`
	// RevokedAt is when the key was revoked, zero if active.
	RevokedAt Time `json:"revokedAt"`
}

func (b *BuilderAPIKey) UnmarshalJSON(data []byte) error {
	var bare string
	if err := json.Unmarshal(data, &bare); err == nil {
		b.Key = bare
		b.CreatedAt = Time{}
		b.RevokedAt = Time{}
		return nil
	}
	type alias BuilderAPIKey
	var out alias
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*b = BuilderAPIKey(out)
	return nil
}

// BuilderFeeRates describes maker and taker fee rates from GET /fees/builder-fees/{builderCode}.
type BuilderFeeRates struct {
	// MakerFeeRateBps is the builder maker fee rate in basis points.
	MakerFeeRateBps Float64 `json:"builder_maker_fee_rate_bps"`
	// TakerFeeRateBps is the builder taker fee rate in basis points.
	TakerFeeRateBps Float64 `json:"builder_taker_fee_rate_bps"`
}

// BuilderTrade represents a trade attributed to a builder.
type BuilderTrade struct {
	// ID is the trade identifier.
	ID string `json:"id"`
	// TradeType identifies the trade category.
	TradeType string `json:"tradeType"`
	// TakerOrderHash is the taker order hash.
	TakerOrderHash string `json:"takerOrderHash"`
	// Builder is the builder address or identifier.
	Builder string `json:"builder"`
	// BuilderCode is the builder attribution code when present.
	BuilderCode string `json:"builderCode,omitempty"`
	// BuilderFee is the builder fee amount when present.
	BuilderFee Float64 `json:"builderFee,omitempty"`
	// Market is the condition ID.
	Market string `json:"market"`
	// AssetID is the conditional token identifier.
	AssetID String `json:"assetId"`
	// Side is the trade direction.
	Side Side `json:"side"`
	// Size is the matched quantity.
	Size Float64 `json:"size"`
	// SizeUSDC is the quantity in USDC.
	SizeUSDC Float64 `json:"sizeUsdc"`
	// Price is the execution price.
	Price Float64 `json:"price"`
	// Status is the trade processing status.
	Status string `json:"status"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// OutcomeIndex is the 0-based index of the outcome.
	OutcomeIndex Int `json:"outcomeIndex"`
	// Owner is the trade owner address.
	Owner string `json:"owner"`
	// Maker is the maker wallet address.
	Maker string `json:"maker"`
	// TransactionHash is the on-chain transaction hash.
	TransactionHash string `json:"transactionHash"`
	// MatchTime is when the trade was matched.
	MatchTime Time `json:"matchTime"`
	// BucketIndex is the price bucket index.
	BucketIndex Int `json:"bucketIndex"`
	// Fee is the fee amount.
	Fee Float64 `json:"fee"`
	// FeeUSDC is the fee in USDC.
	FeeUSDC Float64 `json:"feeUsdc"`
	// ErrMsg contains error details on failure (accepts both err_msg and errMsg).
	ErrMsg string `json:"err_msg,omitempty"`
	// CreatedAt is when the trade record was created.
	CreatedAt Time `json:"createdAt"`
	// UpdatedAt is the last record update.
	UpdatedAt Time `json:"updatedAt"`
}

func (bt *BuilderTrade) UnmarshalJSON(data []byte) error {
	type alias BuilderTrade
	var aux struct {
		alias
		AssetIDSnake String `json:"asset_id"`
		TokenID      String `json:"token_id"`
		ErrMsgCamel  string `json:"errMsg"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*bt = BuilderTrade(aux.alias)
	if bt.AssetID == "" {
		bt.AssetID = aux.AssetIDSnake
	}
	if bt.AssetID == "" {
		bt.AssetID = aux.TokenID
	}
	if bt.ErrMsg == "" && aux.ErrMsgCamel != "" {
		bt.ErrMsg = aux.ErrMsgCamel
	}
	return nil
}

// HeartbeatRequest is the request body for POST /v1/heartbeats.
type HeartbeatRequest struct {
	// HeartbeatID is the rotating heartbeat ID from the previous response (empty string on first send).
	HeartbeatID string `json:"heartbeat_id"`
}

// HeartbeatResponse is returned by POST /v1/heartbeats.
type HeartbeatResponse struct {
	// HeartbeatID is the new rotating UUID to send on the next heartbeat request.
	HeartbeatID string `json:"heartbeat_id"`
}

// ReadonlyAPIKey describes a read-only API key.
type ReadonlyAPIKey struct {
	// APIKey is the read-only key value.
	APIKey string `json:"apiKey"`
}

// DepositWalletBatchArgs contains input for building a signed WALLET batch relayer request.
//
// WALLET batches are used by deposit wallets for approvals, transfers,
// withdrawals, splits, merges, and other wallet-level calls.
type DepositWalletBatchArgs struct {
	// From is the owner address. If empty, the client's signer address is used.
	From string
	// Factory optionally overrides Contracts(chainID).DepositWalletFactory.
	// Leave empty for normal chain-aware behavior.
	Factory string
	// DepositWallet is the deterministic deposit wallet address. Required.
	DepositWallet string
	// Nonce is the WALLET nonce. If empty, BuildDepositWalletBatchRelayerRequest
	// fetches it from the configured relayer using type=WALLET.
	Nonce string
	// Deadline is the Unix timestamp after which the batch is invalid. Required.
	Deadline string
	// Calls are the wallet calls executed by the batch.
	Calls []relayer.DepositWalletCall
	// Metadata is optional caller-provided relayer metadata.
	Metadata string
	// SessionSigner wraps the EIP-712 Batch signature in the Deposit Wallet
	// session-signer ERC-6492 envelope when signing with an authorized session key.
	SessionSigner bool
}

// DepositWalletCTFArgs contains deposit-wallet WALLET batch options for a CTF transaction.
type DepositWalletCTFArgs struct {
	// From is the owner address. If empty, the client's signer address is used.
	From string
	// Factory optionally overrides Contracts(chainID).DepositWalletFactory.
	Factory string
	// DepositWallet is the deterministic deposit wallet address. Required.
	DepositWallet string
	// Nonce is the WALLET nonce. If empty, the client fetches it from the relayer.
	Nonce string
	// Deadline is the Unix timestamp after which the batch is invalid. Required.
	Deadline string
	// Metadata is optional caller-provided relayer metadata.
	Metadata string
	// SessionSigner wraps the EIP-712 Batch signature in the Deposit Wallet
	// session-signer ERC-6492 envelope when signing with an authorized session key.
	SessionSigner bool
}
