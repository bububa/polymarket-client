package ws

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/bububa/polymarket-client/perps"
)

// Event is a market or account update, or a signal that state needs reconciliation.
type Event interface {
	perpsEvent()
}

// EventMeta holds the original channel and exchange timing information.
// Timestamp and EventTimestamp use Unix milliseconds. EventTimestamp is nil
// when the exchange did not attest an event horizon.
type EventMeta struct {
	Channel        string `json:",omitempty"`
	Timestamp      int64  `json:",omitempty"`
	EventTimestamp *int64 `json:",omitempty"`
	Sequence       uint64 `json:",omitempty"`
}

func (EventMeta) perpsEvent() {}

// ResyncReason identifies a channel-specific interruption.
type ResyncReason string

const (
	// ResyncServer marks a gap reported by the venue.
	ResyncServer ResyncReason = "server"
	// ResyncSequenceGap marks a discontinuity in a private channel's sequence.
	ResyncSequenceGap ResyncReason = "sequence_gap"
	// ResyncBufferOverflow marks local loss during replay.
	ResyncBufferOverflow ResyncReason = "buffer_overflow"
)

// ReplayRejection identifies a subscription rejected during reconnect.
type ReplayRejection struct {
	Channel string `json:"channel,omitempty"`
	Error   string `json:"error,omitempty"`
	Ref     string `json:"ref,omitempty"`
}

// ResyncEvent marks a gap. An empty Channel means all streams are affected.
// After reconnect, RejectedSubscriptions lists channels that could not be
// restored and can be subscribed to again. For a server notification gap,
// Sequence is the high sequence to backfill through.
type ResyncEvent struct {
	Reason                ResyncReason      `json:",omitempty"`
	Channel               string            `json:",omitempty"`
	Timestamp             int64             `json:",omitempty"`
	EventTimestamp        *int64            `json:",omitempty"`
	Sequence              uint64            `json:",omitempty"`
	PreviousSequence      uint64            `json:",omitempty"`
	RejectedSubscriptions []ReplayRejection `json:",omitempty"`
}

func (ResyncEvent) perpsEvent() {}

// BookEvent contains a full book snapshot at the selected depth, not a delta.
type BookEvent struct {
	EventMeta
	InstrumentID perps.InstrumentID `json:",omitempty"`
	Depth        int                `json:",omitempty"`
	Bids         []perps.BookLevel  `json:",omitempty"`
	Asks         []perps.BookLevel  `json:",omitempty"`
}

// BBOEvent contains the best bid and offer for an instrument.
type BBOEvent struct {
	EventMeta
	Quote Quote `json:",omitzero"`
}

// Quote is the best bid and offer payload carried on the wire.
type Quote struct {
	InstrumentID perps.InstrumentID `json:"iid,omitempty"`
	BidPrice     string             `json:"bp,omitempty"`
	BidQuantity  string             `json:"bq,omitempty"`
	AskPrice     string             `json:"ap,omitempty"`
	AskQuantity  string             `json:"aq,omitempty"`
}

// TradesEvent contains the public trades delivered together in one frame.
type TradesEvent struct {
	EventMeta
	Trades []perps.Trade `json:",omitempty"`
}

// KlinesEvent contains the candles for an instrument and interval.
type KlinesEvent struct {
	EventMeta
	InstrumentID perps.InstrumentID  `json:",omitempty"`
	Interval     perps.KlineInterval `json:",omitempty"`
	Klines       []perps.Kline       `json:",omitempty"`
}

// TickersEvent contains one or more ticker updates from the same frame.
type TickersEvent struct {
	EventMeta
	Tickers []Ticker `json:",omitempty"`
}

// Ticker carries the venue's streaming prices, open interest and funding data.
type Ticker struct {
	InstrumentID     perps.InstrumentID   `json:"iid,omitempty"`
	IndexPrice       string               `json:"idx,omitempty"`
	MarkPrice        string               `json:"mark,omitempty"`
	LastPrice        string               `json:"last,omitempty"`
	MidPrice         string               `json:"mid,omitempty"`
	OpenInterest     string               `json:"oi,omitempty"`
	FundingRate      string               `json:"fr,omitempty"`
	NextFunding      int64                `json:"nxf,omitempty"`
	ShareUnitVersion *uint64              `json:"share_unit_version,omitempty"`
	PricingStatus    *perps.PricingStatus `json:"pricing_status,omitempty"`
}

// StatisticsEvent contains one or more instrument statistics from the same frame.
type StatisticsEvent struct {
	EventMeta
	Statistics []Statistic `json:",omitempty"`
}

// Statistic carries an instrument's rolling 24-hour market statistics.
type Statistic struct {
	InstrumentID     perps.InstrumentID `json:"iid,omitempty"`
	Volume           string             `json:"vol,omitempty"`
	OpenPrice        string             `json:"open,omitempty"`
	Klines           []perps.Kline      `json:"klines,omitempty"`
	ShareUnitVersion *uint64            `json:"share_unit_version,omitempty"`
}

type frame struct {
	ID             *uint64         `json:"id,omitempty"`
	Channel        string          `json:"ch,omitempty"`
	Timestamp      *int64          `json:"ts,omitempty"`
	EventTimestamp *int64          `json:"ets,omitempty"`
	Sequence       *uint64         `json:"sq,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
	Type           string          `json:"type,omitempty"`
}

func decodeEvent(msg *frame) (Event, error) {
	sub, err := parseChannel(msg.Channel)
	if err != nil {
		return nil, err
	}
	if msg.Timestamp == nil || msg.Sequence == nil || len(msg.Data) == 0 {
		return nil, errors.New("market frame requires ts, sq and data")
	}
	meta := EventMeta{Channel: msg.Channel, Timestamp: *msg.Timestamp, Sequence: *msg.Sequence}
	if msg.EventTimestamp != nil && *msg.EventTimestamp != 0 {
		meta.EventTimestamp = msg.EventTimestamp
	}
	switch sub.Topic {
	case TopicBook:
		var book struct {
			Bids []perps.BookLevel `json:"b,omitempty"`
			Asks []perps.BookLevel `json:"a,omitempty"`
		}
		if err := json.Unmarshal(msg.Data, &book); err != nil {
			return nil, err
		}
		if book.Bids == nil || book.Asks == nil {
			return nil, errors.New("book snapshot requires both sides")
		}
		return BookEvent{
			EventMeta: meta, InstrumentID: *sub.InstrumentID,
			Depth: sub.Depth, Bids: book.Bids, Asks: book.Asks,
		}, nil
	case TopicBBO:
		var quote *Quote
		if err := json.Unmarshal(msg.Data, &quote); err != nil {
			return nil, err
		}
		if quote == nil || quote.InstrumentID != *sub.InstrumentID {
			return nil, errors.New("invalid bbo payload for channel")
		}
		return BBOEvent{EventMeta: meta, Quote: *quote}, nil
	case TopicTrades:
		trades, err := decodeTrades(msg.Data, *sub.InstrumentID)
		return TradesEvent{EventMeta: meta, Trades: trades}, err
	case TopicKlines:
		var klines []perps.Kline
		if err := json.Unmarshal(msg.Data, &klines); err != nil {
			return nil, err
		}
		if klines == nil {
			return nil, errors.New("klines payload must be an array")
		}
		return KlinesEvent{
			EventMeta: meta, InstrumentID: *sub.InstrumentID,
			Interval: sub.Interval, Klines: klines,
		}, nil
	case TopicTickers:
		tickers, err := decodeRows[Ticker](msg.Data, sub.InstrumentID)
		return TickersEvent{EventMeta: meta, Tickers: tickers}, err
	case TopicStatistics:
		stats, err := decodeRows[Statistic](msg.Data, sub.InstrumentID)
		return StatisticsEvent{EventMeta: meta, Statistics: stats}, err
	default:
		return nil, fmt.Errorf("unknown channel %q", msg.Channel)
	}
}

func decodeTrades(data []byte, instrumentID perps.InstrumentID) ([]perps.Trade, error) {
	var rows []*struct {
		TradeID      uint64              `json:"tid,omitempty"`
		InstrumentID *perps.InstrumentID `json:"iid,omitempty"`
		Side         perps.TradeSide     `json:"side,omitempty"`
		Price        string              `json:"p,omitempty"`
		Quantity     string              `json:"qty,omitempty"`
		Timestamp    int64               `json:"ts,omitempty"`
		Hash         string              `json:"hash,omitempty"`
		Settlement   bool                `json:"settlement,omitempty"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("trades payload must be an array")
	}
	trades := make([]perps.Trade, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.InstrumentID == nil || *row.InstrumentID != instrumentID {
			return nil, errors.New("invalid trade payload for channel")
		}
		trades = append(trades, perps.Trade{
			TradeID: row.TradeID, InstrumentID: *row.InstrumentID,
			Side: row.Side, Price: row.Price, Quantity: row.Quantity,
			Timestamp: row.Timestamp, Hash: row.Hash, Settlement: row.Settlement,
		})
	}
	return trades, nil
}

func decodeRows[T Ticker | Statistic](data []byte, instrumentID *perps.InstrumentID) ([]T, error) {
	isObject := bytes.HasPrefix(bytes.TrimSpace(data), []byte("{"))
	if instrumentID == nil && !isObject {
		var rows []*T
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, errors.New("all-instruments payload must be an object or array")
		}
		out := make([]T, 0, len(rows))
		for _, row := range rows {
			if row == nil {
				return nil, errors.New("null market update")
			}
			out = append(out, *row)
		}
		return out, nil
	}
	if !isObject {
		return nil, errors.New("single-instrument payload must be an object")
	}
	var id struct {
		InstrumentID *perps.InstrumentID `json:"iid,omitempty"`
	}
	if err := json.Unmarshal(data, &id); err != nil {
		return nil, err
	}
	if id.InstrumentID == nil {
		return nil, errors.New("market update requires instrument id")
	}
	if instrumentID != nil && *id.InstrumentID != *instrumentID {
		return nil, errors.New("market update instrument does not match channel")
	}
	var item T
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, err
	}
	return []T{item}, nil
}
