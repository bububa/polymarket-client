package perps

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/bububa/polymarket-client/shared"
)

// InstrumentID is the exchange's unsigned 32-bit instrument identifier.
type InstrumentID uint32

// InstrumentType identifies how an instrument settles.
type InstrumentType string

// InstrumentPerpetual is the instrument type for perpetual markets.
const InstrumentPerpetual InstrumentType = "perpetual"

// Category is an instrument's asset category.
type Category string

const (
	CategoryEquity    Category = "equity"
	CategoryCommodity Category = "commodity"
	CategoryIndex     Category = "index"
	CategoryCrypto    Category = "crypto"
)

// Exchange describes the Perps deployment and matching engine.
type Exchange struct {
	Name          string `json:"name,omitempty"`
	Version       string `json:"version,omitempty"`
	ChainID       uint64 `json:"chain_id,omitempty"`
	Contract      string `json:"contract,omitempty"`
	CancelOnly    bool   `json:"cancel_only,omitempty"`
	EngineVersion string `json:"engine_version,omitempty"`
}

// Asset describes an accepted collateral asset.
type Asset struct {
	Symbol          string `json:"asset,omitempty"`
	Address         string `json:"address,omitempty"`
	Decimals        uint32 `json:"decimals,omitempty"`
	CollateralRatio string `json:"collateral_ratio,omitempty"`
	WithdrawalFee   string `json:"withdrawal_fee,omitempty"`
}

// Instrument contains market metadata, precision and risk limits.
type Instrument struct {
	InstrumentID      InstrumentID          `json:"instrument_id,omitempty"`
	InstrumentType    InstrumentType        `json:"instrument_type,omitempty"`
	Category          Category              `json:"category,omitempty"`
	Symbol            string                `json:"symbol,omitempty"`
	DisplaySymbol     string                `json:"display_symbol,omitempty"`
	BaseAsset         string                `json:"base_asset,omitempty"`
	QuoteAsset        string                `json:"quote_asset,omitempty"`
	FundingInterval   string                `json:"funding_interval,omitempty"`
	QuantityDecimals  uint32                `json:"quantity_decimals,omitempty"`
	PriceDecimals     uint32                `json:"price_decimals,omitempty"`
	PriceBounds       string                `json:"price_bounds,omitempty"`
	LiquidationFee    string                `json:"liquidation_fee,omitempty"`
	MaxOrderCount     uint64                `json:"max_order_count,omitempty"`
	MinNotional       string                `json:"min_notional,omitempty"`
	MaxMarketNotional string                `json:"max_market_notional,omitempty"`
	MaxLimitNotional  string                `json:"max_limit_notional,omitempty"`
	MaxLeverage       uint32                `json:"max_leverage,omitempty"`
	RiskTiers         []RiskTier            `json:"risk_tiers,omitempty"`
	IsolatedOnly      bool                  `json:"isolated_only,omitempty"`
	CloseOnly         bool                  `json:"close_only,omitempty"`
	PostOnly          bool                  `json:"post_only,omitempty"`
	UILiveTime        *int64                `json:"ui_live_time,omitempty"`
	OpensAt           *int64                `json:"opens_at,omitempty"`
	Sequence          *uint64               `json:"sequence,omitempty"`
	ShareUnitVersion  *uint64               `json:"share_unit_version,omitempty"`
	SplitPhase        string                `json:"split_phase,omitempty"`
	Frozen            *bool                 `json:"frozen,omitempty"`
	PriceObservedAt   *int64                `json:"price_observed_at,omitempty"`
	Settlement        *InstrumentSettlement `json:"settlement,omitempty"`
	FeeOverride       *FeeOverride          `json:"fee_override,omitempty"`
	FundingMultiplier *FundingMultiplier    `json:"funding_multiplier,omitempty"`
	Logo              *InstrumentLogo       `json:"logo,omitempty"`
}

// UnmarshalJSON decodes instrument metadata and its risk tiers.
func (i *Instrument) UnmarshalJSON(data []byte) error {
	type instrument Instrument
	response := struct {
		instrument
		RiskTiers shared.Slice[RiskTier] `json:"risk_tiers,omitempty"`
	}{instrument: instrument(*i), RiskTiers: i.RiskTiers}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.instrument.RiskTiers = response.RiskTiers
	*i = Instrument(response.instrument)
	return nil
}

// RiskTier associates a notional lower bound with a leverage limit.
type RiskTier struct {
	LowerBound  string `json:"lower_bound,omitempty"`
	MaxLeverage uint32 `json:"max_leverage,omitempty"`
}

// InstrumentSettlement describes an instrument's permanent settlement.
type InstrumentSettlement struct {
	Sequence       uint64 `json:"sequence,omitempty"`
	Timestamp      int64  `json:"timestamp,omitempty"`
	Price          string `json:"price,omitempty"`
	InsuranceDebit string `json:"insurance_debit,omitempty"`
}

// FeeOverride describes a scheduled or historical fee window.
type FeeOverride struct {
	StartTime int64             `json:"start_time,omitempty"`
	EndTime   *int64            `json:"end_time,omitempty"`
	Tiers     []FeeOverrideTier `json:"tiers,omitempty"`
}

// UnmarshalJSON decodes a fee override and its tiers.
func (f *FeeOverride) UnmarshalJSON(data []byte) error {
	type override FeeOverride
	response := struct {
		override
		Tiers shared.Slice[FeeOverrideTier] `json:"tiers,omitempty"`
	}{override: override(*f), Tiers: f.Tiers}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.override.Tiers = response.Tiers
	*f = FeeOverride(response.override)
	return nil
}

// FeeOverrideTier contains the maker and taker fee overrides for a tier.
type FeeOverrideTier struct {
	TakerFeeRate string `json:"taker_fee_rate,omitempty"`
	MakerFeeRate string `json:"maker_fee_rate,omitempty"`
}

// FundingMultiplier describes an instrument's funding multiplier window.
type FundingMultiplier struct {
	Multiplier string `json:"multiplier,omitempty"`
	StartTime  int64  `json:"start_time,omitempty"`
	EndTime    *int64 `json:"end_time,omitempty"`
}

// InstrumentLogo contains the light and dark logo URLs.
type InstrumentLogo struct {
	Light string `json:"light,omitempty"`
	Dark  string `json:"dark,omitempty"`
}

// Ticker is a snapshot of current instrument pricing and funding data.
type Ticker struct {
	InstrumentID     InstrumentID   `json:"instrument_id,omitempty"`
	Symbol           string         `json:"symbol,omitempty"`
	IndexPrice       string         `json:"index_price,omitempty"`
	MarkPrice        string         `json:"mark_price,omitempty"`
	LastPrice        string         `json:"last_price,omitempty"`
	MidPrice         string         `json:"mid_price,omitempty"`
	OpenInterest     string         `json:"open_interest,omitempty"`
	LongCount        *uint64        `json:"long_count,omitempty"`
	ShortCount       *uint64        `json:"short_count,omitempty"`
	FundingRate      string         `json:"funding_rate,omitempty"`
	NextFunding      int64          `json:"next_funding,omitempty"`
	Timestamp        int64          `json:"timestamp,omitempty"`
	Sequence         *uint64        `json:"sequence,omitempty"`
	ShareUnitVersion *uint64        `json:"share_unit_version,omitempty"`
	SplitPhase       string         `json:"split_phase,omitempty"`
	Frozen           *bool          `json:"frozen,omitempty"`
	PriceObservedAt  *int64         `json:"price_observed_at,omitempty"`
	PricingStatus    *PricingStatus `json:"pricing_status,omitempty"`
}

// Statistic describes an instrument's rolling 24-hour statistics.
type Statistic struct {
	InstrumentID     InstrumentID `json:"instrument_id,omitempty"`
	Symbol           string       `json:"symbol,omitempty"`
	Volume           string       `json:"volume,omitempty"`
	OpenPrice        string       `json:"open_price,omitempty"`
	Klines           []Kline      `json:"klines,omitempty"`
	ShareUnitVersion *uint64      `json:"share_unit_version,omitempty"`
}

// ExchangeStatistics contains volume, fees and open interest for a time window.
type ExchangeStatistics struct {
	StartTimestamp        int64   `json:"start_timestamp,omitempty"`
	EndTimestamp          int64   `json:"end_timestamp,omitempty"`
	Volume                string  `json:"volume,omitempty"`
	OpenInterest          *string `json:"open_interest,omitempty"`
	OpenInterestTimestamp *int64  `json:"open_interest_timestamp,omitempty"`
	Fees                  string  `json:"fees,omitempty"`
}

// BBO contains the best bid and offer for an instrument.
type BBO struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	BidPrice     string       `json:"bid_price,omitempty"`
	BidQuantity  string       `json:"bid_quantity,omitempty"`
	AskPrice     string       `json:"ask_price,omitempty"`
	AskQuantity  string       `json:"ask_quantity,omitempty"`
	Timestamp    int64        `json:"timestamp,omitempty"`
}

// Book is a snapshot of the instrument's aggregated order book.
type Book struct {
	InstrumentID InstrumentID `json:"instrument_id,omitempty"`
	Bids         []BookLevel  `json:"bids,omitempty"`
	Asks         []BookLevel  `json:"asks,omitempty"`
	Timestamp    int64        `json:"timestamp,omitempty"`
	Sequence     uint64       `json:"sequence,omitempty"`
}

// BookLevel is one aggregated book price and quantity, encoded as [price, quantity].
type BookLevel struct {
	Price    string
	Quantity string
}

// UnmarshalJSON decodes the two-element Perps book-level array.
func (l *BookLevel) UnmarshalJSON(data []byte) error {
	var next BookLevel
	if err := decodeTuple(data, &next.Price, &next.Quantity); err != nil {
		return fmt.Errorf("perps: book level: %w", err)
	}
	*l = next
	return nil
}

// MarshalJSON encodes the Perps book-level array.
func (l BookLevel) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]string{l.Price, l.Quantity})
}

// BookSnapshot is a historical L2 snapshot keyed by its window's opening time.
type BookSnapshot struct {
	Timestamp int64       `json:"timestamp,omitempty"`
	Bids      []BookLevel `json:"bids,omitempty"`
	Asks      []BookLevel `json:"asks,omitempty"`
}

// BookDepth is a sample or bucket of historical market liquidity.
type BookDepth struct {
	Timestamp int64          `json:"timestamp,omitempty"`
	Samples   uint64         `json:"samples,omitempty"`
	Mid       *string        `json:"mid,omitempty"`
	SpreadBPS *string        `json:"spread_bps,omitempty"`
	BidDepth  BookDepthBands `json:"bid_depth,omitzero"`
	AskDepth  BookDepthBands `json:"ask_depth,omitzero"`
}

// BookDepthBands holds quote notional within each basis-point band.
// A nil value means no two-sided snapshot contributed to that band.
type BookDepthBands struct {
	BPS5   *string `json:"5,omitempty"`
	BPS10  *string `json:"10,omitempty"`
	BPS20  *string `json:"20,omitempty"`
	BPS50  *string `json:"50,omitempty"`
	BPS100 *string `json:"100,omitempty"`
}

// Kline is a candle with an opening timestamp in Unix milliseconds.
type Kline struct {
	Timestamp int64
	Open      string
	High      string
	Low       string
	Close     string
	Volume    string
	Trades    uint64
}

// UnmarshalJSON decodes the seven-element Perps kline array.
func (k *Kline) UnmarshalJSON(data []byte) error {
	var next Kline
	if err := decodeTuple(data, &next.Timestamp, &next.Open, &next.High, &next.Low, &next.Close, &next.Volume, &next.Trades); err != nil {
		return fmt.Errorf("perps: kline: %w", err)
	}
	*k = next
	return nil
}

// MarshalJSON encodes the Perps kline array.
func (k Kline) MarshalJSON() ([]byte, error) {
	return json.Marshal([7]any{k.Timestamp, k.Open, k.High, k.Low, k.Close, k.Volume, k.Trades})
}

// MarkPricePoint is the last mark price in a time bucket.
type MarkPricePoint struct {
	Timestamp int64
	Price     string
}

// UnmarshalJSON decodes the two-element Perps mark-price array.
func (p *MarkPricePoint) UnmarshalJSON(data []byte) error {
	var next MarkPricePoint
	if err := decodeTuple(data, &next.Timestamp, &next.Price); err != nil {
		return fmt.Errorf("perps: mark price point: %w", err)
	}
	*p = next
	return nil
}

// MarshalJSON encodes the Perps mark-price array.
func (p MarkPricePoint) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{p.Timestamp, p.Price})
}

func decodeTuple(data []byte, fields ...any) error {
	var values []json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	if len(values) != len(fields) {
		return fmt.Errorf("got %d fields, want %d", len(values), len(fields))
	}
	for i, field := range fields {
		if bytes.Equal(values[i], []byte("null")) {
			return fmt.Errorf("field %d is null", i)
		}
		if err := json.Unmarshal(values[i], field); err != nil {
			return fmt.Errorf("field %d: %w", i, err)
		}
	}
	return nil
}

// Index describes an asset's reference index and its price constituents.
type Index struct {
	Asset            string             `json:"asset,omitempty"`
	IndexPrice       string             `json:"index_price,omitempty"`
	Constituents     []IndexConstituent `json:"constituents,omitempty"`
	Timestamp        int64              `json:"ts,omitempty"`
	Sequence         *uint64            `json:"sequence,omitempty"`
	ShareUnitVersion *uint64            `json:"share_unit_version,omitempty"`
	SplitPhase       string             `json:"split_phase,omitempty"`
	Frozen           *bool              `json:"frozen,omitempty"`
	PriceObservedAt  *int64             `json:"price_observed_at,omitempty"`
	PricingStatus    *PricingStatus     `json:"pricing_status,omitempty"`
}

// PricingStatus describes the exchange's current pricing mode and restrictions.
type PricingStatus struct {
	Mode                   string  `json:"mode,omitempty"`
	Reason                 string  `json:"reason,omitempty"`
	IndexSource            string  `json:"index_source,omitempty"`
	AnchorPrice            string  `json:"anchor_price,omitempty"`
	AnchorTimestamp        *int64  `json:"anchor_timestamp,omitempty"`
	IndexObservedTimestamp *int64  `json:"index_observed_timestamp,omitempty"`
	StateChangedTimestamp  *int64  `json:"state_changed_timestamp,omitempty"`
	SessionID              *uint64 `json:"session_id,omitempty"`
	ConfigVersion          *uint64 `json:"config_version,omitempty"`
	NoIncrease             bool    `json:"no_increase,omitempty"`
	AtLowerBound           bool    `json:"at_lower_bound,omitempty"`
	AtUpperBound           bool    `json:"at_upper_bound,omitempty"`
}

// IndexConstituent is one source used in pricing an index.
type IndexConstituent struct {
	Source string `json:"source,omitempty"`
	Symbol string `json:"symbol,omitempty"`
	Weight string `json:"weight,omitempty"`
	Price  string `json:"price,omitempty"`
}

// TradeSide is the reported direction of a public trade.
type TradeSide string

const (
	TradeSideLong  TradeSide = "long"
	TradeSideShort TradeSide = "short"
)

// Trade is a public trade or permanent-settlement fill.
type Trade struct {
	TradeID            uint64              `json:"trade_id,omitempty"`
	InstrumentID       InstrumentID        `json:"instrument_id,omitempty"`
	Side               TradeSide           `json:"side,omitempty"`
	Price              string              `json:"price,omitempty"`
	Quantity           string              `json:"quantity,omitempty"`
	Timestamp          int64               `json:"timestamp,omitempty"`
	Hash               string              `json:"hash,omitempty"`
	Settlement         bool                `json:"settlement,omitempty"`
	LiquidationDetails *LiquidationDetails `json:"liquidation_details,omitempty"`
}

// FundingRate is a historical funding rate and its timestamp.
type FundingRate struct {
	FundingRate string `json:"funding_rate,omitempty"`
	Timestamp   int64  `json:"timestamp,omitempty"`
}

// Fees contains the exchange's published fee schedules.
type Fees struct {
	FeeSchedule []FeeScheduleEntry `json:"fee_schedule,omitempty"`
}

// UnmarshalJSON decodes the published fee schedules.
func (f *Fees) UnmarshalJSON(data []byte) error {
	type fees Fees
	response := struct {
		fees
		FeeSchedule shared.Slice[FeeScheduleEntry] `json:"fee_schedule,omitempty"`
	}{fees: fees(*f), FeeSchedule: f.FeeSchedule}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.fees.FeeSchedule = response.FeeSchedule
	*f = Fees(response.fees)
	return nil
}

// FeeScheduleEntry describes default rates for an instrument type or the
// effective rates and override for a specific instrument.
type FeeScheduleEntry struct {
	InstrumentType    InstrumentType `json:"instrument_type,omitempty"`
	Category          Category       `json:"category,omitempty"`
	TakerFeeRate      string         `json:"taker_fee_rate,omitempty"`
	MakerFeeRate      string         `json:"maker_fee_rate,omitempty"`
	Tiers             []FeeTier      `json:"tiers,omitempty"`
	InstrumentID      *InstrumentID  `json:"instrument_id,omitempty"`
	VolumeWindowHours uint64         `json:"volume_window_hours,omitempty"`
	FeeOverride       *FeeOverride   `json:"fee_override,omitempty"`
}

// UnmarshalJSON decodes one schedule and its fee tiers.
func (f *FeeScheduleEntry) UnmarshalJSON(data []byte) error {
	type schedule FeeScheduleEntry
	response := struct {
		schedule
		Tiers shared.Slice[FeeTier] `json:"tiers,omitempty"`
	}{schedule: schedule(*f), Tiers: f.Tiers}
	if err := json.Unmarshal(data, &response); err != nil {
		return err
	}
	response.schedule.Tiers = response.Tiers
	*f = FeeScheduleEntry(response.schedule)
	return nil
}

// FeeTier holds rates for a minimum 30-day volume.
type FeeTier struct {
	MinVolume30D      string `json:"min_volume_30d,omitempty"`
	TakerFeeRate      string `json:"taker_fee_rate,omitempty"`
	MakerFeeRate      string `json:"maker_fee_rate,omitempty"`
	VolumeWindowHours uint64 `json:"volume_window_hours,omitempty"`
}

// LimitTier is one of the exchange's published account limit tiers.
type LimitTier struct {
	MinVolume14D             string  `json:"min_volume_14d,omitempty"`
	RatePerMinuteLimit       uint64  `json:"rate_per_minute_limit,omitempty"`
	RateBurstLimit           uint64  `json:"rate_burst_limit,omitempty"`
	ActionsPerMinuteLimit    uint64  `json:"actions_per_minute_limit,omitempty"`
	ActionsBurstLimit        uint64  `json:"actions_burst_limit,omitempty"`
	OpenOrdersLimit          uint64  `json:"open_orders_limit,omitempty"`
	MessagesPerMinute        uint64  `json:"messages_per_minute,omitempty"`
	WSMessagesPerMinuteLimit *uint64 `json:"ws_messages_per_minute_limit,omitempty"`
	WSMessagesBurstLimit     *uint64 `json:"ws_messages_burst_limit,omitempty"`
	MaxConnections           *uint64 `json:"max_connections,omitempty"`
	ConnectsPerMinuteLimit   *uint64 `json:"connects_per_minute_limit,omitempty"`
}
