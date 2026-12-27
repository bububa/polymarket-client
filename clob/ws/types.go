package ws

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/clob"
)

// Channel identifies the WebSocket subscription target.
type Channel string

const (
	// ChannelMarket subscribes to order book updates.
	ChannelMarket Channel = "market"
	// ChannelUser subscribes to user-specific order and trade events.
	ChannelUser Channel = "user"
)

// EventType identifies the kind of WebSocket event.
type EventType string

const (
	// EventTypeBook is an order book snapshot or delta.
	EventTypeBook EventType = "book"
	// EventTypePriceChange signals a price update.
	EventTypePriceChange EventType = "price_change"
	// EventTypeTickSizeChange signals a tick size update.
	EventTypeTickSizeChange EventType = "tick_size_change"
	// EventTypeLastTradePrice signals a new trade.
	EventTypeLastTradePrice EventType = "last_trade_price"
	// EventTypeOrder is an order status change notification.
	EventTypeOrder EventType = "order"
	// EventTypeTrade is a trade confirmation.
	EventTypeTrade EventType = "trade"
	// EventTypeBestBidAsk is the top-of-book update.
	EventTypeBestBidAsk EventType = "best_bid_ask"
	// EventTypeNewMarket signals market listing.
	EventTypeNewMarket EventType = "new_market"
	// EventTypeMarketResolved signals market resolution.
	EventTypeMarketResolved EventType = "market_resolved"
)

// UserSubscription is sent to subscribe to user-channel events.
type UserSubscription struct {
	// Type must be ChannelUser.
	Type Channel `json:"type"`
	// Auth contains WebSocket credentials.
	Auth clob.WSAuth `json:"auth"`
	// Markets optionally scopes subscriptions.
	Markets []string `json:"markets,omitempty"`
	// Operation is "subscribe" or "unsubscribe".
	Operation string `json:"operation,omitempty"`
}

// MarketSubscription is sent to subscribe to market-channel events.
type MarketSubscription struct {
	// Type must be ChannelMarket.
	Type Channel `json:"type"`
	// Operation is "subscribe" or "unsubscribe".
	Operation string `json:"operation,omitempty"`
	// Markets optionally limits to specific condition IDs.
	Markets []string `json:"markets,omitempty"`
	// AssetIDs optionally limits to specific token IDs.
	AssetIDs []string `json:"assets_ids,omitempty"`
	// InitialDump requests a full order book on subscribe.
	InitialDump bool `json:"initial_dump,omitempty"`
	// Level selects the market-channel subscription level (1, 2, or 3; defaults to 2 on server).
	Level int `json:"level,omitempty"`
	// CustomFeatureEnabled enables extended features.
	CustomFeatureEnabled bool `json:"custom_feature_enabled,omitempty"`
}

// BaseEvent is the common prefix of all WebSocket event payloads.
type BaseEvent struct {
	// EventType identifies the specific event variant.
	EventType EventType `json:"event_type"`
}

// Event is the discriminated-union interface for WebSocket events.
type Event interface{ isEvent() }

func (*BookEvent) isEvent()             {}
func (*PriceChangeBatchEvent) isEvent() {}
func (*PriceChangeEvent) isEvent()      {}
func (*TickSizeChangeEvent) isEvent()   {}
func (*LastTradePriceEvent) isEvent()   {}
func (*OrderEvent) isEvent()            {}
func (*TradeEvent) isEvent()            {}
func (*BestBidAskEvent) isEvent()       {}
func (*NewMarketEvent) isEvent()        {}
func (*MarketResolvedEvent) isEvent()   {}
func (*SportsResultUpdate) isEvent()    {}

// OrderBookSequence identifies the position of an order book snapshot or level
// update in its update stream. A different Epoch or a skipped Value means
// updates were missed; resubscribe to receive a fresh snapshot.
type OrderBookSequence struct {
	// Epoch identifies the update stream; a new epoch restarts the counter.
	Epoch string `json:"epoch"`
	// Value is the number of level updates in the stream up to and including this event.
	Value uint64 `json:"value"`
}

func parseOptionalBookEpoch(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return ""
	}
	return s
}

func parseOptionalBookSeq(raw json.RawMessage) *clob.Uint64 {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var digits string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &digits); err != nil {
			return nil
		}
	} else {
		digits = string(trimmed)
	}
	if len(digits) == 0 {
		return nil
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return nil
		}
	}
	v, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return nil
	}
	u := clob.Uint64(v)
	return &u
}

// BookEvent carries an order book update.
type BookEvent struct {
	BaseEvent
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// Market Condition ID of the market
	Market string `json:"market"`
	// Bids are buy order levels.
	Bids []clob.OrderSummary `json:"bids"`
	// Asks are sell order levels.
	Asks []clob.OrderSummary `json:"asks"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
	// Hash is the legacy orderbook hash. May be empty since Dec 18, 2026;
	// prefer Sequence() (Epoch + Seq) to detect missed updates.
	Hash string `json:"hash,omitempty"`
	// Epoch identifies the order book update stream when provided by CLOB.
	Epoch string `json:"epoch,omitempty"`
	// Seq is the per-epoch sequence number when provided by CLOB.
	Seq *clob.Uint64 `json:"seq,omitempty"`
	// MinOrderSize is the minimum order size for the asset when provided by CLOB.
	MinOrderSize clob.Float64 `json:"min_order_size,omitempty"`
	// TickSize is the asset's minimum price increment when provided by CLOB.
	TickSize clob.TickSize `json:"tick_size,omitempty"`
	// NegRisk reports whether the market uses neg-risk when provided by CLOB.
	NegRisk *bool `json:"neg_risk,omitempty"`
	// LastTradePrice is the most recent trade price when provided by CLOB.
	LastTradePrice clob.Float64 `json:"last_trade_price,omitempty"`
}

// UnmarshalJSON decodes BookEvent while ignoring malformed epoch/seq metadata
// rather than failing the entire order book event.
func (b *BookEvent) UnmarshalJSON(data []byte) error {
	type alias BookEvent
	var aux struct {
		alias
		RawEpoch json.RawMessage `json:"epoch"`
		RawSeq   json.RawMessage `json:"seq"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*b = BookEvent(aux.alias)
	b.Epoch = parseOptionalBookEpoch(aux.RawEpoch)
	b.Seq = parseOptionalBookSeq(aux.RawSeq)
	return nil
}

// Sequence returns the parsed OrderBookSequence when both Epoch and Seq are present.
func (b *BookEvent) Sequence() (OrderBookSequence, bool) {
	if b == nil || b.Epoch == "" || b.Seq == nil {
		return OrderBookSequence{}, false
	}
	return OrderBookSequence{Epoch: b.Epoch, Value: uint64(*b.Seq)}, true
}

// PriceChangeBatchEvent carries batch trade price update.
type PriceChangeBatchEvent struct {
	BaseEvent
	// Market is the condition identifier.
	Market string `json:"market"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
	// PriceChanges
	PriceChanges []PriceChangeEvent `json:"price_changes"`
}

// PriceChangeEvent carries a single trade price update.
type PriceChangeEvent struct {
	BaseEvent
	// Market is the condition identifier.
	Market string `json:"market"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// BestBid is the highest bid price when included in price change messages.
	BestBid clob.Float64 `json:"best_bid"`
	// BestAsk is the lowest ask price when included in price change messages.
	BestAsk clob.Float64 `json:"best_ask"`
	// Price is the trade price.
	Price clob.Float64 `json:"price"`
	// Size is the trade quantity.
	Size clob.Float64 `json:"size"`
	// Side is the trade direction.
	Side clob.Side `json:"side"`
	// Hash is the legacy orderbook hash. May be empty since Dec 18, 2026;
	// prefer Sequence() (Epoch + Seq) to detect missed updates.
	Hash string `json:"hash,omitempty"`
	// Epoch identifies the order book update stream when provided by CLOB.
	Epoch string `json:"epoch,omitempty"`
	// Seq is the per-epoch sequence number when provided by CLOB.
	Seq *clob.Uint64 `json:"seq,omitempty"`
}

// UnmarshalJSON decodes PriceChangeEvent while ignoring malformed epoch/seq metadata
// rather than failing the price change event.
func (p *PriceChangeEvent) UnmarshalJSON(data []byte) error {
	type alias PriceChangeEvent
	var aux struct {
		alias
		RawEpoch json.RawMessage `json:"epoch"`
		RawSeq   json.RawMessage `json:"seq"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*p = PriceChangeEvent(aux.alias)
	p.Epoch = parseOptionalBookEpoch(aux.RawEpoch)
	p.Seq = parseOptionalBookSeq(aux.RawSeq)
	return nil
}

// Sequence returns the parsed OrderBookSequence when both Epoch and Seq are present.
func (p *PriceChangeEvent) Sequence() (OrderBookSequence, bool) {
	if p == nil || p.Epoch == "" || p.Seq == nil {
		return OrderBookSequence{}, false
	}
	return OrderBookSequence{Epoch: p.Epoch, Value: uint64(*p.Seq)}, true
}

// TickSizeChangeEvent carries a tick size update notification.
type TickSizeChangeEvent struct {
	BaseEvent
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// Market is the condition ID.
	Market string `json:"market"`
	// OldTickSize is the previous tick size.
	OldTickSize clob.TickSize `json:"old_tick_size"`
	// NewTickSize is the updated tick size.
	NewTickSize clob.TickSize `json:"new_tick_size"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
}

// LastTradePriceEvent carries the most recent trade price.
type LastTradePriceEvent struct {
	BaseEvent
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// Market is the condition ID.
	Market string `json:"market"`
	// Price is the trade price.
	Price clob.Float64 `json:"price"`
	// Size is the trade quantity.
	Size clob.Float64 `json:"size"`
	// Side is the trade direction.
	Side clob.Side `json:"side"`
	// FeeRateBps is the fee rate in basis points.
	FeeRateBps clob.Float64 `json:"fee_rate_bps"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
	// TransactionHash transaction_hash
	TransactionHash string `json:"transaction_hash"`
}

// OrderEvent carries an order status change (fill, cancel, expiry).
type OrderEvent struct {
	BaseEvent
	// OrderID is the affected order identifier from the user-channel id field.
	OrderID string `json:"id"`
	// Owner is the API owner UUID.
	Owner string `json:"owner"`
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// Market is the condition ID.
	Market string `json:"market"`
	// OrderOwner is the owner UUID attached to the order.
	OrderOwner string `json:"order_owner"`
	// Price is the order price.
	Price clob.Float64 `json:"price"`
	// OriginalSize is the initial order quantity.
	OriginalSize clob.Float64 `json:"original_size"`
	// SizeMatched is the quantity already matched.
	SizeMatched clob.Float64 `json:"size_matched"`
	// Side is the order direction.
	Side clob.Side `json:"side"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// Type identifies the order event action, such as PLACEMENT.
	Type string `json:"type"`
	// CreatedAt is when the order was created.
	CreatedAt clob.Time `json:"created_at"`
	// Expiration is the order expiry time (zero for GTC / "0" expiration).
	Expiration clob.Time `json:"expiration"`
	// OrderType is the order execution type.
	OrderType clob.OrderType `json:"order_type"`
	// Status is the updated order status.
	Status OrderStatus `json:"status"`
	// MakerAddress is the wallet address that owns the maker order.
	MakerAddress string `json:"maker_address"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
}

// UnmarshalJSON decodes OrderEvent, treating "expiration": "0" or 0 as zero time (no expiration)
// while properly decoding non-zero GTD expiration timestamps.
func (e *OrderEvent) UnmarshalJSON(data []byte) error {
	type alias OrderEvent
	var aux struct {
		alias
		RawExpiration json.RawMessage `json:"expiration"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*e = OrderEvent(aux.alias)
	raw := bytes.TrimSpace(aux.RawExpiration)
	switch {
	case len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte("0")) || bytes.Equal(raw, []byte(`"0"`)):
		e.Expiration = clob.Time{}
	default:
		if err := json.Unmarshal(raw, &e.Expiration); err != nil {
			return err
		}
	}
	return nil
}

// TradeEvent carries a matched trade notification.
type TradeEvent struct {
	BaseEvent
	// Type identifies the trade event action, such as TRADE.
	Type string `json:"type"`
	// TradeID is the trade identifier from the user-channel id field.
	TradeID string `json:"id"`
	// TakerOrderID is the taker's order identifier.
	TakerOrderID string `json:"taker_order_id"`
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// Market is the condition ID.
	Market string `json:"market"`
	// Price is the execution price.
	Price clob.Float64 `json:"price"`
	// Size is the matched quantity.
	Size clob.Float64 `json:"size"`
	// Side is the trade direction.
	Side clob.Side `json:"side"`
	// FeeRateBps is the fee rate in basis points.
	FeeRateBps clob.Float64 `json:"fee_rate_bps"`
	// Status is the trade processing status.
	Status TradeStatus `json:"status"`
	// MatchTime is when the trade matched. Accepts both match_time and matchtime.
	MatchTime clob.Time `json:"match_time"`
	// MatchTimeMicro is the microsecond-precision Unix match timestamp, when provided.
	MatchTimeMicro clob.String `json:"match_time_micro,omitempty"`
	// LastUpdate is the last status update time.
	LastUpdate clob.Time `json:"last_update"`
	// Outcome is the outcome label.
	Outcome string `json:"outcome"`
	// Owner is the API owner UUID.
	Owner string `json:"owner"`
	// TradeOwner is the trade owner UUID.
	TradeOwner string `json:"trade_owner"`
	// MakerAddress is the maker wallet address from the event.
	MakerAddress string `json:"maker_address"`
	// TransactionHash is the on-chain transaction hash when available.
	TransactionHash string `json:"transaction_hash"`
	// BucketIndex is the price bucket index.
	BucketIndex clob.Int `json:"bucket_index"`
	// MakerOrders lists maker orders matched by this trade.
	MakerOrders []clob.MakerOrder `json:"maker_orders"`
	// TraderSide identifies whether this user's order was MAKER or TAKER.
	TraderSide string `json:"trader_side"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
}

func (t *TradeEvent) UnmarshalJSON(data []byte) error {
	type alias TradeEvent
	var aux struct {
		alias
		MatchTimeLegacy clob.Time `json:"matchtime"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*t = TradeEvent(aux.alias)
	if t.MatchTime.IsZero() && !aux.MatchTimeLegacy.IsZero() {
		t.MatchTime = aux.MatchTimeLegacy
	}
	return nil
}

// MatchedAt returns the trade match timestamp with microsecond precision when
// MatchTimeMicro is present, falling back to MatchTime.
func (t *TradeEvent) MatchedAt() time.Time {
	if t == nil {
		return time.Time{}
	}
	if parsed, ok := clob.ParseMatchTimeMicro(string(t.MatchTimeMicro)); ok {
		return parsed
	}
	return t.MatchTime.Time()
}

// BestBidAskEvent carries top-of-book bid/ask update.
type BestBidAskEvent struct {
	BaseEvent
	// Market is the condition ID.
	Market string `json:"market"`
	// AssetID is the conditional token identifier.
	AssetID string `json:"asset_id"`
	// BestBid is the highest bid price.
	BestBid clob.Float64 `json:"best_bid"`
	// BestAsk is the lowest ask price.
	BestAsk clob.Float64 `json:"best_ask"`
	// Spread is the difference.
	Spread clob.Float64 `json:"spread"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
}

// EventMessage is the embedded sports event metadata.
type EventMessage struct {
	// ID is the message identifier.
	ID string `json:"id"`
	// Ticker is the sports ticker symbol.
	Ticker string `json:"ticker"`
	// Slug is the event slug.
	Slug string `json:"slug"`
	// Title is the event title.
	Title string `json:"title"`
	// Description is the event description.
	Description string `json:"description"`
}

// NewMarketEvent signals a new market listing via WebSocket.
type NewMarketEvent struct {
	BaseEvent
	// ID is the market condition identifier.
	ID string `json:"id"`
	// Question is the market question text.
	Question string `json:"question"`
	// Market is the market name.
	Market string `json:"market"`
	// Slug is the URL-friendly slug.
	Slug string `json:"slug"`
	// Description is the market description.
	Description string `json:"description"`
	// AssetIDs lists the conditional token identifiers.
	AssetIDs []string `json:"assets_ids"`
	// AssetIDsAlt accepts the asset_ids variant sometimes emitted by CLOB.
	AssetIDsAlt []string `json:"asset_ids,omitempty"`
	// Outcomes lists the outcome labels.
	Outcomes []string `json:"outcomes"`
	// EventMessage is optional embedded event metadata.
	EventMessage *EventMessage `json:"event_message,omitempty"`
	// Timestamp is the event time.
	Timestamp             clob.Time       `json:"timestamp"`
	Tags                  []string        `json:"tags,omitempty"`
	ConditionID           string          `json:"condition_id,omitempty"`
	Active                *bool           `json:"active,omitempty"`
	CLOBTokenIDs          []string        `json:"clob_token_ids,omitempty"`
	SportsMarketType      string          `json:"sports_market_type,omitempty"`
	Line                  clob.String     `json:"line,omitempty"`
	GameStartTime         clob.Time       `json:"game_start_time,omitzero"`
	OrderPriceMinTickSize clob.TickSize   `json:"order_price_min_tick_size,omitempty"`
	GroupItemTitle        string          `json:"group_item_title,omitempty"`
	TakerBaseFee          clob.Float64    `json:"taker_base_fee,omitempty"`
	FeesEnabled           *bool           `json:"fees_enabled,omitempty"`
	FeeSchedule           json.RawMessage `json:"fee_schedule,omitempty"`
}

// MarketResolvedEvent signals a market has been resolved.
type MarketResolvedEvent struct {
	BaseEvent
	// ID is the market condition identifier.
	ID string `json:"id"`
	// Question is the market question text.
	Question string `json:"question,omitempty"`
	// Market is the market name.
	Market string `json:"market"`
	// Slug is the URL-friendly slug.
	Slug string `json:"slug,omitempty"`
	// Description is the market description.
	Description string `json:"description,omitempty"`
	// AssetIDs lists the conditional token identifiers.
	AssetIDs []string `json:"assets_ids"`
	// AssetIDsAlt accepts the asset_ids variant sometimes emitted by CLOB.
	AssetIDsAlt []string `json:"asset_ids,omitempty"`
	// Outcomes lists the outcome labels.
	Outcomes []string `json:"outcomes,omitempty"`
	// WinningAssetID is the resolved winning token ID.
	WinningAssetID string `json:"winning_asset_id"`
	// WinningOutcome is the resolved outcome label.
	WinningOutcome string `json:"winning_outcome"`
	// EventMessage is optional embedded event metadata.
	EventMessage *EventMessage `json:"event_message,omitempty"`
	// Timestamp is the event time.
	Timestamp clob.Time `json:"timestamp"`
	Tags      []string  `json:"tags,omitempty"`
}

// OrderStatus identifies the lifecycle state of an order.
type OrderStatus string

const (
	// OrderStatusLive is an active user-channel order.
	OrderStatusLive OrderStatus = "LIVE"
	// OrderStatusOpen is an active unfilled order.
	OrderStatusOpen OrderStatus = "OPEN"
	// OrderStatusMatched has been matched by the matching engine.
	OrderStatusMatched OrderStatus = "MATCHED"
	// OrderStatusDelayed is queued while the market applies a matching delay.
	OrderStatusDelayed OrderStatus = "DELAYED"
	// OrderStatusUnmatched could not be matched.
	OrderStatusUnmatched OrderStatus = "UNMATCHED"
	// OrderStatusConfirmed has been confirmed on-chain.
	OrderStatusConfirmed OrderStatus = "CONFIRMED"
	// OrderStatusCanceled has been canceled by the user.
	OrderStatusCanceled OrderStatus = "CANCELED"
	// OrderStatusInvalid was rejected as invalid.
	OrderStatusInvalid OrderStatus = "INVALID"
	// OrderStatusFilled is fully matched.
	OrderStatusFilled OrderStatus = "FILLED"
	// OrderStatusExpired has passed its expiry time.
	OrderStatusExpired OrderStatus = "EXPIRED"
	// OrderStatusRetrying is being re-submitted after failure.
	OrderStatusRetrying OrderStatus = "RETRYING"
	// OrderStatusFailed was rejected or failed processing.
	OrderStatusFailed OrderStatus = "FAILED"
)

// IsCanceled reports whether the status represents a cancellation, including
// reason-qualified statuses such as CANCELED_MARKET_RESOLVED.
func (s OrderStatus) IsCanceled() bool {
	return s == OrderStatusCanceled || strings.HasPrefix(string(s), "CANCELED_")
}

// TradeStatus identifies the processing state of a trade.
type TradeStatus string

const (
	// TradeStatusMatched is a matched user-channel trade.
	TradeStatusMatched TradeStatus = "MATCHED"
	// TradeStatusMined has been mined on-chain.
	TradeStatusMined TradeStatus = "MINED"
	// TradeStatusConfirmed has reached final on-chain confirmation.
	TradeStatusConfirmed TradeStatus = "CONFIRMED"
	// TradeStatusRetrying is being re-submitted.
	TradeStatusRetrying TradeStatus = "RETRYING"
	// TradeStatusFailed was rejected or failed processing.
	TradeStatusFailed TradeStatus = "FAILED"
)

// Normalize strips an optional "TRADE_STATUS_" wire prefix (e.g. "TRADE_STATUS_CONFIRMED" -> "CONFIRMED").
func (s TradeStatus) Normalize() TradeStatus {
	return TradeStatus(strings.TrimPrefix(string(s), "TRADE_STATUS_"))
}

// UnmarshalJSON normalizes optional "TRADE_STATUS_" prefixes emitted on CLOB v2 feeds.
func (s *TradeStatus) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*s = TradeStatus(raw).Normalize()
	return nil
}

// SportsResultUpdate is a real-time sports match update from the sports channel.
type SportsResultUpdate struct {
	// GameID is the Polymarket numeric game identifier.
	GameID clob.Int `json:"gameId"`
	// SportradarGameID is the external Sportradar game identifier when present.
	SportradarGameID string `json:"sportradarGameId,omitempty"`
	// Slug is the sports match slug.
	Slug string `json:"slug,omitempty"`
	// LeagueAbbreviation identifies the sports league (e.g. "nba", "nfl").
	LeagueAbbreviation string `json:"leagueAbbreviation"`
	// HomeTeam is the home team name or abbreviation.
	HomeTeam string `json:"homeTeam,omitempty"`
	// AwayTeam is the away team name or abbreviation.
	AwayTeam string `json:"awayTeam,omitempty"`
	// Status is the match lifecycle status.
	Status string `json:"status"`
	// Live is true when the match is live.
	Live bool `json:"live"`
	// Ended is true when the match has ended.
	Ended bool `json:"ended"`
	// Score is the current score.
	Score string `json:"score"`
	// Period is the current match period.
	Period string `json:"period,omitempty"`
	// Elapsed is the elapsed match time.
	Elapsed string `json:"elapsed,omitempty"`
	// FinishedTimestamp is the completion timestamp (accepts both finishedTimestamp and finished_timestamp).
	FinishedTimestamp *clob.Time `json:"finishedTimestamp,omitempty"`
	// Turn indicates whose turn/possession it is when applicable.
	Turn string `json:"turn,omitempty"`
	// LastUpdate is the last update timestamp when present.
	LastUpdate clob.Time `json:"last_update,omitempty"`
}

func (s *SportsResultUpdate) UnmarshalJSON(data []byte) error {
	type alias SportsResultUpdate
	var aux struct {
		alias
		FinishedTimestampSnake *clob.Time `json:"finished_timestamp,omitempty"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*s = SportsResultUpdate(aux.alias)
	if s.FinishedTimestamp == nil && aux.FinishedTimestampSnake != nil {
		s.FinishedTimestamp = aux.FinishedTimestampSnake
	}
	return nil
}

// DecodeEvent decodes a raw CLOB WebSocket event payload into a typed Event.
func DecodeEvent(data []byte) (Event, error) {
	var header struct {
		EventType    EventType       `json:"event_type"`
		PriceChanges json.RawMessage `json:"price_changes"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, err
	}
	return decodeEventWithType(data, header.EventType, rawJSONPresent(header.PriceChanges))
}

func decodeEventWithType(data []byte, eventType EventType, hasPriceChanges bool) (Event, error) {
	var out Event
	switch eventType {
	case EventTypeBook:
		out = &BookEvent{}
	case EventTypePriceChange:
		if hasPriceChanges {
			batch := &PriceChangeBatchEvent{}
			if err := json.Unmarshal(data, batch); err != nil {
				return nil, err
			}
			for i := range batch.PriceChanges {
				batch.PriceChanges[i].BaseEvent = batch.BaseEvent
				if batch.PriceChanges[i].Market == "" {
					batch.PriceChanges[i].Market = batch.Market
				}
				if batch.PriceChanges[i].Timestamp.IsZero() {
					batch.PriceChanges[i].Timestamp = batch.Timestamp
				}
			}
			return batch, nil
		}
		out = &PriceChangeEvent{}
	case EventTypeTickSizeChange:
		out = &TickSizeChangeEvent{}
	case EventTypeLastTradePrice:
		out = &LastTradePriceEvent{}
	case EventTypeOrder:
		out = &OrderEvent{}
	case EventTypeTrade:
		out = &TradeEvent{}
	case EventTypeBestBidAsk:
		out = &BestBidAskEvent{}
	case EventTypeNewMarket:
		out = &NewMarketEvent{}
	case EventTypeMarketResolved:
		out = &MarketResolvedEvent{}
	default:
		return nil, fmt.Errorf("unknown websocket event type %q", eventType)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, err
	}
	switch ev := out.(type) {
	case *NewMarketEvent:
		if len(ev.AssetIDs) == 0 && len(ev.AssetIDsAlt) > 0 {
			ev.AssetIDs = ev.AssetIDsAlt
		}
	case *MarketResolvedEvent:
		if len(ev.AssetIDs) == 0 && len(ev.AssetIDsAlt) > 0 {
			ev.AssetIDs = ev.AssetIDsAlt
		}
	}
	return out, nil
}

// DecodeEvents decodes a raw CLOB WebSocket frame (single object, JSON array, or
// batch price_change envelope) into one or more typed Event values.
func DecodeEvents(data []byte) ([]Event, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}
	decoded := decodeEvents(trimmed)
	out := make([]Event, 0, len(decoded))
	for _, item := range decoded {
		if item.err != nil {
			return nil, item.err
		}
		if item.event != nil {
			out = append(out, item.event)
		}
	}
	return out, nil
}
