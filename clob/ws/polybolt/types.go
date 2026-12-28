package polybolt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	pmtypes "github.com/bububa/polymarket-client/shared"
	"github.com/coder/websocket"
)

// Decimal is the shared exact decimal JSON type.
type Decimal = pmtypes.Decimal

const (
	// DefaultURL is the production PolyBolt WebSocket endpoint.
	DefaultURL = "wss://ws-live-v2.polymarket.com/ws"
	// MaxSubscriptions is the maximum number of active (channel, filter) pairs per connection.
	MaxSubscriptions = 64
	// DefaultTwapWindowSeconds is the supported PolyBolt TWAP averaging window.
	DefaultTwapWindowSeconds = 60
)

var (
	// ErrNilOutput is returned when a caller passes a nil output pointer.
	ErrNilOutput = errors.New("polybolt: output parameter must not be nil")
	// ErrEmptyPayload is returned by DecodeBestBidAsk or DecodeEsportsSeries when a
	// snapshot carries an empty array ([]) or null payload (no live data yet).
	ErrEmptyPayload = errors.New("polybolt: empty payload")
)

// Channel identifies a PolyBolt subscription channel.
type Channel string

const (
	ChannelPriceCrypto     Channel = "price.crypto"
	ChannelPriceEquity     Channel = "price.equity"
	ChannelPriceCryptoTwap Channel = "price.crypto.twap"
	ChannelPriceEquityTwap Channel = "price.equity.twap"
	ChannelPricePolymarket Channel = "price.polymarket"
	ChannelEsportsSeries   Channel = "esports.series"
)

// Provider identifies a PolyBolt data provider.
type Provider string

const (
	ProviderChainlink  Provider = "chainlink"
	ProviderPyth       Provider = "pyth"
	ProviderBinance    Provider = "binance"
	ProviderMassive    Provider = "massive"
	ProviderGrid       Provider = "grid"
	ProviderPandascore Provider = "pandascore"
)

// MarketStatus reports the trading status of an equity/forex/commodity instrument.
type MarketStatus string

const (
	MarketStatusOpen    MarketStatus = "open"
	MarketStatusClosed  MarketStatus = "closed"
	MarketStatusUnknown MarketStatus = "unknown"
)

// Documented PolyBolt WebSocket close status codes.
const (
	CloseTokenExpired    websocket.StatusCode = 1008
	CloseAuthFailed      websocket.StatusCode = 4001
	CloseSlowConsumer    websocket.StatusCode = 4002
	CloseServerDraining  websocket.StatusCode = 4003
	ClosePolicyViolation websocket.StatusCode = 4008
)

// Non-closing PolyBolt error ack numeric status codes.
const (
	StatusChainlinkKeyRequired = 4010
	StatusProviderRequired     = 4011
	StatusChainlinkNotEntitled = 4012
)

// Documented PolyBolt error ack codes.
const (
	ErrorCodeBadOp                = "bad_op"
	ErrorCodeBadChannel           = "bad_channel"
	ErrorCodeBadFilter            = "bad_filter"
	ErrorCodeSubLimit             = "sub_limit"
	ErrorCodeRateLimited          = "rate_limited"
	ErrorCodeAuthRequired         = "auth_required"
	ErrorCodeAuthExpired          = "auth_expired"
	ErrorCodeAuthUnavailable      = "auth_unavailable"
	ErrorCodeAuthInvalid          = "auth_invalid"
	ErrorCodeAuthAttempts         = "auth_attempts"
	ErrorCodeChainlinkKeyRequired = "chainlink_key_required"
	ErrorCodeChainlinkNotEntitled = "chainlink_not_entitled"
	ErrorCodeProviderRequired     = "provider_required"
)

// Filter specifies the PolyBolt subscription filter object.
type Filter struct {
	Symbol        string   `json:"symbol,omitempty"`
	Provider      Provider `json:"provider,omitempty"`
	WindowSeconds int      `json:"window_seconds,omitempty"`
	AssetID       string   `json:"asset_id,omitempty"`
	EventID       string   `json:"event_id,omitempty"`
}

// Subscription identifies one (channel, filter) subscription item.
type Subscription struct {
	Channel Channel `json:"channel"`
	Filter  Filter  `json:"filter"`
}

// CryptoPriceSubscription builds a price.crypto subscription.
func CryptoPriceSubscription(symbol string, provider Provider) Subscription {
	return Subscription{
		Channel: ChannelPriceCrypto,
		Filter:  Filter{Symbol: symbol, Provider: provider},
	}
}

// EquityPriceSubscription builds a price.equity subscription.
func EquityPriceSubscription(symbol string, provider Provider) Subscription {
	return Subscription{
		Channel: ChannelPriceEquity,
		Filter:  Filter{Symbol: strings.ToLower(strings.TrimSpace(symbol)), Provider: provider},
	}
}

// CryptoTwapSubscription builds a 60-second price.crypto.twap subscription.
func CryptoTwapSubscription(symbol string, provider Provider) Subscription {
	return Subscription{
		Channel: ChannelPriceCryptoTwap,
		Filter: Filter{
			Symbol:        symbol,
			WindowSeconds: DefaultTwapWindowSeconds,
			Provider:      provider,
		},
	}
}

// EquityTwapSubscription builds a 60-second price.equity.twap subscription.
func EquityTwapSubscription(symbol string, provider Provider) Subscription {
	return Subscription{
		Channel: ChannelPriceEquityTwap,
		Filter: Filter{
			Symbol:        strings.ToLower(strings.TrimSpace(symbol)),
			WindowSeconds: DefaultTwapWindowSeconds,
			Provider:      provider,
		},
	}
}

// PolymarketPriceSubscription builds a price.polymarket subscription for a token asset ID.
func PolymarketPriceSubscription(assetID string) Subscription {
	return Subscription{
		Channel: ChannelPricePolymarket,
		Filter:  Filter{AssetID: assetID},
	}
}

// EsportsSeriesSubscription builds an esports.series subscription for a Gamma event ID.
func EsportsSeriesSubscription(eventID string, provider ...Provider) Subscription {
	f := Filter{EventID: eventID}
	if len(provider) > 0 {
		f.Provider = provider[0]
	}
	return Subscription{
		Channel: ChannelEsportsSeries,
		Filter:  f,
	}
}

// ValidateSubscription validates a PolyBolt subscription against the official contract.
func ValidateSubscription(sub *Subscription) error {
	if sub == nil {
		return errors.New("polybolt: subscription is nil")
	}
	switch sub.Channel {
	case ChannelPriceCrypto, ChannelPriceCryptoTwap:
		if err := validateCryptoSymbol(sub.Filter.Symbol); err != nil {
			return err
		}
		if err := validatePriceProviderForChannel(sub.Channel, sub.Filter.Provider); err != nil {
			return err
		}
		if sub.Channel == ChannelPriceCryptoTwap && sub.Filter.WindowSeconds != DefaultTwapWindowSeconds {
			return fmt.Errorf("polybolt: %s requires window_seconds=%d", sub.Channel, DefaultTwapWindowSeconds)
		}
		return nil
	case ChannelPriceEquity, ChannelPriceEquityTwap:
		if err := validateEquitySymbol(sub.Filter.Symbol); err != nil {
			return err
		}
		if err := validatePriceProviderForChannel(sub.Channel, sub.Filter.Provider); err != nil {
			return err
		}
		if sub.Channel == ChannelPriceEquityTwap && sub.Filter.WindowSeconds != DefaultTwapWindowSeconds {
			return fmt.Errorf("polybolt: %s requires window_seconds=%d", sub.Channel, DefaultTwapWindowSeconds)
		}
		return nil
	case ChannelPricePolymarket:
		if !isDecimalDigits(sub.Filter.AssetID, 1, 78) {
			return fmt.Errorf("polybolt: price.polymarket requires decimal asset_id (1..78 digits), got %q", sub.Filter.AssetID)
		}
		return nil
	case ChannelEsportsSeries:
		if !isCanonicalPositiveInt(sub.Filter.EventID, 10) {
			return fmt.Errorf("polybolt: esports.series requires canonical positive decimal event_id, got %q", sub.Filter.EventID)
		}
		if sub.Filter.Provider != "" && sub.Filter.Provider != ProviderGrid && sub.Filter.Provider != ProviderPandascore {
			return fmt.Errorf("polybolt: esports.series provider must be grid or pandascore, got %q", sub.Filter.Provider)
		}
		return nil
	default:
		return fmt.Errorf("polybolt: unsupported channel %q", sub.Channel)
	}
}

func validatePriceProviderForChannel(ch Channel, p Provider) error {
	if err := validatePriceProvider(p); err != nil {
		return err
	}
	if p == ProviderBinance && ch != ChannelPriceCrypto {
		return fmt.Errorf("polybolt: binance provider is only supported on %s, not %s", ChannelPriceCrypto, ch)
	}
	return nil
}

func validatePriceProvider(p Provider) error {
	switch p {
	case ProviderChainlink, ProviderPyth, ProviderBinance:
		return nil
	case "":
		return errors.New("polybolt: provider is required on price channels (chainlink, pyth, or binance)")
	default:
		return fmt.Errorf("polybolt: unsupported price provider %q (must be chainlink, pyth, or binance)", p)
	}
}

func validateCryptoSymbol(symbol string) error {
	if symbol == "" {
		return errors.New("polybolt: crypto symbol is required")
	}
	if len(symbol) > 64 {
		return fmt.Errorf("polybolt: crypto symbol exceeds 64 characters: %q", symbol)
	}
	if symbol != strings.ToLower(symbol) || strings.Contains(symbol, "/") || strings.ContainsAny(symbol, " \t\r\n") {
		return fmt.Errorf("polybolt: crypto symbol must be lowercase without separators (e.g. btcusd), got %q", symbol)
	}
	if strings.HasSuffix(symbol, "usdt") {
		return fmt.Errorf("polybolt: crypto symbol must use usd suffix, not usdt (e.g. btcusd), got %q", symbol)
	}
	if !strings.HasSuffix(symbol, "usd") || len(symbol) <= 3 {
		return fmt.Errorf("polybolt: crypto symbol must end in usd (e.g. btcusd), got %q", symbol)
	}
	for _, ch := range symbol {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
			return fmt.Errorf("polybolt: crypto symbol contains invalid character %q in %q", ch, symbol)
		}
	}
	return nil
}

func validateEquitySymbol(symbol string) error {
	trimmed := strings.TrimSpace(symbol)
	if trimmed == "" || trimmed != symbol {
		return errors.New("polybolt: equity symbol is required and must not contain whitespace")
	}
	if len(trimmed) > 64 {
		return fmt.Errorf("polybolt: equity symbol exceeds 64 characters: %q", symbol)
	}
	for _, ch := range trimmed {
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		isAllowedPunct := ch == '.' || ch == '_' || ch == ':' || ch == '/' || ch == '-'
		if !isLetter && !isDigit && !isAllowedPunct {
			return fmt.Errorf("polybolt: equity symbol contains invalid character %q in %q", ch, symbol)
		}
	}
	return nil
}

func normalizeSubscription(sub *Subscription) Subscription {
	out := *sub
	if out.Channel == ChannelPriceEquity || out.Channel == ChannelPriceEquityTwap {
		out.Filter.Symbol = strings.ToLower(strings.TrimSpace(out.Filter.Symbol))
	}
	return out
}

func trimLeadingZeros(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	trimmed := strings.TrimLeft(s, "0")
	if trimmed == "" {
		return "0"
	}
	return trimmed
}

func isDecimalDigits(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func isCanonicalPositiveInt(s string, maxLen int) bool {
	if len(s) == 0 || len(s) > maxLen || s[0] < '1' || s[0] > '9' {
		return false
	}
	return isDecimalDigits(s, 1, maxLen)
}

func subscriptionKey(sub *Subscription) string {
	return fmt.Sprintf("%s|%s|%s|%d|%s|%s",
		sub.Channel,
		strings.ToLower(strings.TrimSpace(sub.Filter.Symbol)),
		sub.Filter.Provider,
		sub.Filter.WindowSeconds,
		trimLeadingZeros(sub.Filter.AssetID),
		strings.TrimSpace(sub.Filter.EventID),
	)
}

// Ack represents a PolyBolt server acknowledgement frame (authed, subscribed, unsubscribed, pong, challenge, error).
type Ack struct {
	Message  string   `json:"message,omitempty"`
	Op       string   `json:"op"`
	Channel  Channel  `json:"channel,omitempty"`
	RID      string   `json:"rid,omitempty"`
	Provider Provider `json:"provider,omitempty"`
	Code     string   `json:"code,omitempty"`
	Status   int      `json:"status,omitempty"`
	Nonce    string   `json:"nonce,omitempty"`
}

// ErrorAck represents a server error acknowledgement frame.
// Codes 4010, 4011 and 4012 leave the connection open.
type ErrorAck struct {
	Message string  `json:"message,omitempty"`
	Code    string  `json:"code"`
	Status  int     `json:"status,omitempty"`
	Channel Channel `json:"channel,omitempty"`
	RID     string  `json:"rid,omitempty"`
}

func (e *ErrorAck) Error() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("polybolt: ")
	b.WriteString(e.Code)
	if e.Status != 0 {
		fmt.Fprintf(&b, " (status %d)", e.Status)
	}
	if e.Channel != "" {
		fmt.Fprintf(&b, " on channel %s", e.Channel)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

// IsNonClosing reports whether this error acknowledgement leaves the WebSocket connection open.
func (e *ErrorAck) IsNonClosing() bool {
	if e == nil {
		return false
	}
	switch e.Code {
	case ErrorCodeSubLimit, ErrorCodeRateLimited, ErrorCodeAuthAttempts:
		return false
	default:
		return true
	}
}

// CloseError reports a PolyBolt WebSocket disconnect or close status frame.
type CloseError struct {
	Code       websocket.StatusCode
	HTTPStatus int
	RetryAfter time.Duration
	Operation  string
	Err        error
}

func (e *CloseError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != -1 {
		return fmt.Sprintf("polybolt: %s closed with status %d: %v", e.Operation, e.Code, e.Err)
	}
	return fmt.Sprintf("polybolt: %s: %v", e.Operation, e.Err)
}

func (e *CloseError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// IsDraining reports whether the server closed the connection with 4003 (draining).
func (e *CloseError) IsDraining() bool {
	return e != nil && e.Code == CloseServerDraining
}

// ShouldReconnect reports whether automatic reconnection is safe for this close code.
// Close codes 4001 (auth failed), 4008 (policy violation), and 1008 (token expired)
// require caller intervention and must not blindly reconnect.
func (e *CloseError) ShouldReconnect() bool {
	if e == nil {
		return false
	}
	switch e.Code {
	case CloseAuthFailed, ClosePolicyViolation, CloseTokenExpired:
		return false
	default:
		return true
	}
}

// Envelope is the outer PolyBolt data frame carrying either a snapshot or live update.
type Envelope struct {
	V        int             `json:"v"`
	Channel  Channel         `json:"channel"`
	Seq      int64           `json:"seq"`
	TS       int64           `json:"ts"`
	Snapshot bool            `json:"snapshot,omitempty"`
	Dropped  int64           `json:"dropped,omitempty"`
	Payload  json.RawMessage `json:"payload"`
}

// BatchPoint is one historical price point inside a snapshot batch payload.
type BatchPoint struct {
	Value             pmtypes.Float64 `json:"value"`
	FullAccuracyValue string          `json:"full_accuracy_value"`
	Timestamp         int64           `json:"timestamp"`
}

// CryptoPoint is a live price.crypto payload.
type CryptoPoint struct {
	Symbol            string          `json:"symbol"`
	Value             pmtypes.Float64 `json:"value"`
	FullAccuracyValue string          `json:"full_accuracy_value"`
	Timestamp         int64           `json:"timestamp"`
	Source            Provider        `json:"source"`
	ReceivedAt        *int64          `json:"received_at,omitempty"`
	IsCarriedForward  *bool           `json:"is_carried_forward,omitempty"`
}

// CryptoSnapshot is a snapshot price.crypto payload.
type CryptoSnapshot struct {
	Symbol string       `json:"symbol"`
	Source Provider     `json:"source"`
	Data   []BatchPoint `json:"data"`
}

// EquityPoint is a live price.equity payload.
type EquityPoint struct {
	Symbol            string          `json:"symbol"`
	Value             pmtypes.Float64 `json:"value"`
	FullAccuracyValue string          `json:"full_accuracy_value"`
	Timestamp         int64           `json:"timestamp"`
	Source            Provider        `json:"source"`
	ReceivedAt        *int64          `json:"received_at,omitempty"`
	IsCarriedForward  *bool           `json:"is_carried_forward,omitempty"`
	MarketStatus      MarketStatus    `json:"market_status,omitempty"`
}

// EquitySnapshot is a snapshot price.equity payload.
type EquitySnapshot struct {
	Symbol       string       `json:"symbol"`
	Source       Provider     `json:"source"`
	MarketStatus MarketStatus `json:"market_status,omitempty"`
	Data         []BatchPoint `json:"data"`
}

// TwapPoint is a live price.crypto.twap payload.
type TwapPoint struct {
	Symbol            string          `json:"symbol"`
	Value             pmtypes.Float64 `json:"value"`
	FullAccuracyValue string          `json:"full_accuracy_value"`
	Timestamp         int64           `json:"timestamp"`
	WindowSeconds     int             `json:"window_seconds"`
	Source            Provider        `json:"source"`
}

// TwapSnapshot is a snapshot price.crypto.twap payload.
type TwapSnapshot struct {
	Symbol        string       `json:"symbol"`
	Source        Provider     `json:"source"`
	WindowSeconds int          `json:"window_seconds"`
	Data          []BatchPoint `json:"data"`
}

// EquityTwapPoint is a live price.equity.twap payload.
type EquityTwapPoint struct {
	Symbol            string          `json:"symbol"`
	Value             pmtypes.Float64 `json:"value"`
	FullAccuracyValue string          `json:"full_accuracy_value"`
	Timestamp         int64           `json:"timestamp"`
	WindowSeconds     int             `json:"window_seconds"`
	Source            Provider        `json:"source"`
	MarketStatus      MarketStatus    `json:"market_status,omitempty"`
}

// EquityTwapSnapshot is a snapshot price.equity.twap payload.
type EquityTwapSnapshot struct {
	Symbol        string       `json:"symbol"`
	Source        Provider     `json:"source"`
	MarketStatus  MarketStatus `json:"market_status,omitempty"`
	WindowSeconds int          `json:"window_seconds"`
	Data          []BatchPoint `json:"data"`
}

// BestBidAsk is a price.polymarket payload.
type BestBidAsk struct {
	Market    string `json:"market"`
	AssetID   string `json:"asset_id"`
	BestBid   string `json:"best_bid"`
	BestAsk   string `json:"best_ask"`
	Hash      string `json:"hash"`
	Timestamp int64  `json:"timestamp"`
}

// EsportsSeriesTeam describes a team in an esports.series document.
type EsportsSeriesTeam struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	PolymarketSide string `json:"polymarket_side"`
	GamesWon       int    `json:"games_won"`
	Won            *bool  `json:"won,omitempty"`
}

// EsportsSeriesDoc is a full esports.series document payload.
type EsportsSeriesDoc struct {
	EventID            string              `json:"event_id"`
	Title              string              `json:"title"`
	Source             Provider            `json:"source"`
	ProviderSeriesID   string              `json:"provider_series_id"`
	SchemaVersion      int                 `json:"schema_version"`
	BindingRevision    int                 `json:"binding_revision"`
	Revision           int                 `json:"revision"`
	SourceUpdatedAtMs  *int64              `json:"source_updated_at_ms,omitempty"`
	ObservedAtMs       int64               `json:"observed_at_ms"`
	PublishedAtMs      *int64              `json:"published_at_ms,omitempty"`
	Phase              string              `json:"phase"`
	Valid              *bool               `json:"valid,omitempty"`
	InvalidationReason string              `json:"invalidation_reason"`
	FeedStatus         string              `json:"feed_status"`
	Capabilities       []string            `json:"capabilities"`
	Format             string              `json:"format"`
	BestOf             int                 `json:"best_of"`
	CurrentGame        *int                `json:"current_game,omitempty"`
	LegacyScore        string              `json:"legacy_score"`
	Period             string              `json:"period"`
	Teams              []EsportsSeriesTeam `json:"teams"`
	Games              []EsportsGame       `json:"games"`
	RecentPlays        []EsportsPlay       `json:"recent_plays"`
}

type EsportsClock struct {
	Seconds    int  `json:"seconds"`
	Ticking    bool `json:"ticking"`
	CountsDown bool `json:"counts_down"`
}

type EsportsGame struct {
	Number       int                  `json:"number"`
	Map          string               `json:"map"`
	Started      bool                 `json:"started"`
	Finished     bool                 `json:"finished"`
	Paused       bool                 `json:"paused"`
	WinnerTeamID string               `json:"winner_team_id"`
	Clock        *EsportsClock        `json:"clock,omitempty"`
	Teams        []EsportsGameTeam    `json:"teams"`
	Draft        []EsportsDraftAction `json:"draft"`
	Structures   []EsportsStructure   `json:"structures"`
	Timers       []EsportsTimer       `json:"timers"`
	Rounds       []EsportsRound       `json:"rounds"`
}

type EsportsGameTeam struct {
	TeamID         string             `json:"team_id"`
	Side           string             `json:"side"`
	Kills          *int               `json:"kills,omitempty"`
	Deaths         *int               `json:"deaths,omitempty"`
	Gold           *int               `json:"gold,omitempty"`
	GoldLead       *int               `json:"gold_lead,omitempty"`
	Objectives     []EsportsObjective `json:"objectives"`
	BaronPowerPlay *int               `json:"baron_power_play,omitempty"`
	RoundsWon      *int               `json:"rounds_won,omitempty"`
	Money          *int               `json:"money,omitempty"`
	Players        []EsportsPlayer    `json:"players"`
	Drakes         []string           `json:"drakes"`
	FirstKill      *bool              `json:"first_kill,omitempty"`
}

type EsportsPlayer struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Character   string        `json:"character,omitempty"`
	Kills       *int          `json:"kills,omitempty"`
	Deaths      *int          `json:"deaths,omitempty"`
	Assists     *int          `json:"assists,omitempty"`
	Alive       *bool         `json:"alive,omitempty"`
	Gold        *int          `json:"gold,omitempty"`
	Respawn     *EsportsClock `json:"respawn,omitempty"`
	Buffs       []EsportsBuff `json:"buffs"`
	Health      *int          `json:"health,omitempty"`
	Armor       *int          `json:"armor,omitempty"`
	Money       *int          `json:"money,omitempty"`
	Loadout     []string      `json:"loadout"`
	CharacterID string        `json:"character_id,omitempty"`
}

type EsportsObjective struct {
	Kind    string `json:"kind"`
	Variant string `json:"variant"`
	Count   int    `json:"count"`
	First   *bool  `json:"first,omitempty"`
}

type EsportsStructure struct {
	ID          string        `json:"id"`
	Kind        string        `json:"kind"`
	OwnerTeamID string        `json:"owner_team_id"`
	Destroyed   bool          `json:"destroyed"`
	Respawn     *EsportsClock `json:"respawn,omitempty"`
}

type EsportsTimer struct {
	Kind    string        `json:"kind"`
	Variant string        `json:"variant"`
	Clock   *EsportsClock `json:"clock,omitempty"`
}

type EsportsBuff struct {
	Kind  string        `json:"kind"`
	Clock *EsportsClock `json:"clock,omitempty"`
}

type EsportsDraftAction struct {
	Sequence      int    `json:"sequence"`
	Action        string `json:"action"`
	TeamID        string `json:"team_id"`
	DraftableType string `json:"draftable_type"`
	Draftable     string `json:"draftable"`
	DraftableID   string `json:"draftable_id,omitempty"`
}

type EsportsRound struct {
	Number       int    `json:"number"`
	Started      bool   `json:"started"`
	Finished     bool   `json:"finished"`
	WinnerTeamID string `json:"winner_team_id"`
	WinType      string `json:"win_type"`
}

type EsportsPlay struct {
	ID           string `json:"id"`
	Game         int    `json:"game"`
	Round        *int   `json:"round,omitempty"`
	ClockSeconds *int   `json:"clock_seconds,omitempty"`
	Type         string `json:"type"`
	Kind         string `json:"kind"`
	Variant      string `json:"variant"`
	TeamID       string `json:"team_id"`
	PlayerName   string `json:"player_name"`
	Target       string `json:"target"`
	OccurredAtMs *int64 `json:"occurred_at_ms,omitempty"`
	Multikill    *int   `json:"multikill,omitempty"`
}

// DecodeCryptoPoint decodes a live price.crypto payload into out.
func (e *Envelope) DecodeCryptoPoint(out *CryptoPoint) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if e.Snapshot {
		return errors.New("polybolt: envelope is a snapshot, use DecodeCryptoSnapshot")
	}
	*out = CryptoPoint{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeCryptoSnapshot decodes a snapshot price.crypto payload into out.
func (e *Envelope) DecodeCryptoSnapshot(out *CryptoSnapshot) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if !e.Snapshot {
		return errors.New("polybolt: envelope is not a snapshot, use DecodeCryptoPoint")
	}
	*out = CryptoSnapshot{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeEquityPoint decodes a live price.equity payload into out.
func (e *Envelope) DecodeEquityPoint(out *EquityPoint) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if e.Snapshot {
		return errors.New("polybolt: envelope is a snapshot, use DecodeEquitySnapshot")
	}
	*out = EquityPoint{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeEquitySnapshot decodes a snapshot price.equity payload into out.
func (e *Envelope) DecodeEquitySnapshot(out *EquitySnapshot) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if !e.Snapshot {
		return errors.New("polybolt: envelope is not a snapshot, use DecodeEquityPoint")
	}
	*out = EquitySnapshot{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeTwapPoint decodes a live price.crypto.twap payload into out.
func (e *Envelope) DecodeTwapPoint(out *TwapPoint) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if e.Snapshot {
		return errors.New("polybolt: envelope is a snapshot, use DecodeTwapSnapshot")
	}
	*out = TwapPoint{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeTwapSnapshot decodes a snapshot price.crypto.twap payload into out.
func (e *Envelope) DecodeTwapSnapshot(out *TwapSnapshot) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if !e.Snapshot {
		return errors.New("polybolt: envelope is not a snapshot, use DecodeTwapPoint")
	}
	*out = TwapSnapshot{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeEquityTwapPoint decodes a live price.equity.twap payload into out.
func (e *Envelope) DecodeEquityTwapPoint(out *EquityTwapPoint) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if e.Snapshot {
		return errors.New("polybolt: envelope is a snapshot, use DecodeEquityTwapSnapshot")
	}
	*out = EquityTwapPoint{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeEquityTwapSnapshot decodes a snapshot price.equity.twap payload into out.
func (e *Envelope) DecodeEquityTwapSnapshot(out *EquityTwapSnapshot) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if !e.Snapshot {
		return errors.New("polybolt: envelope is not a snapshot, use DecodeEquityTwapPoint")
	}
	*out = EquityTwapSnapshot{}
	return json.Unmarshal(e.Payload, out)
}

// DecodeBestBidAsk decodes a price.polymarket payload into out.
// Returns ErrEmptyPayload when the snapshot payload is an empty array ([]) or null for a cold token.
func (e *Envelope) DecodeBestBidAsk(out *BestBidAsk) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	trimmed := bytes.TrimSpace(e.Payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("[]")) || bytes.Equal(trimmed, []byte("null")) {
		return ErrEmptyPayload
	}
	*out = BestBidAsk{}
	return json.Unmarshal(trimmed, out)
}

// DecodeEsportsSeries decodes an esports.series payload into out.
// Returns ErrEmptyPayload when a snapshot carries null (no live document yet).
func (e *Envelope) DecodeEsportsSeries(out *EsportsSeriesDoc) error {
	if e == nil {
		return errors.New("polybolt: envelope is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	trimmed := bytes.TrimSpace(e.Payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ErrEmptyPayload
	}
	*out = EsportsSeriesDoc{}
	return json.Unmarshal(trimmed, out)
}
