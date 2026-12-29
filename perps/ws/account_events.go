package ws

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/perps"
)

// BalanceEvent updates one asset balance.
type BalanceEvent struct {
	EventMeta
	Balance perps.Balance `json:",omitzero"`
}

// PortfolioEvent provides a private portfolio snapshot.
type PortfolioEvent struct {
	EventMeta
	Portfolio perps.Portfolio `json:",omitzero"`
}

// OrderEvent reports an order lifecycle update.
type OrderEvent struct {
	EventMeta
	Order OrderUpdate `json:",omitzero"`
}

// OrderUpdate is the compact WebSocket representation of an order.
type OrderUpdate = perps.OrderUpdate

// FillsEvent contains the account fills delivered together in one frame.
type FillsEvent struct {
	EventMeta
	Fills []FillUpdate `json:",omitempty"`
}

// FillUpdate is the compact WebSocket representation of an account fill.
type FillUpdate struct {
	TradeID            uint64                    `json:"tid,omitempty"`
	OrderID            uint64                    `json:"oid,omitempty"`
	InstrumentID       perps.InstrumentID        `json:"iid,omitempty"`
	Side               perps.TradeSide           `json:"side,omitempty"`
	Price              string                    `json:"p,omitempty"`
	Quantity           string                    `json:"qty,omitempty"`
	Taker              bool                      `json:"taker,omitempty"`
	Fee                string                    `json:"fee,omitempty"`
	BuilderFee         string                    `json:"builder_fee,omitempty"`
	TotalFee           string                    `json:"total_fee,omitempty"`
	FeeAsset           string                    `json:"fea,omitempty"`
	PreviousSize       string                    `json:"psz,omitempty"`
	PreviousEntryPrice string                    `json:"pep,omitempty"`
	PnL                string                    `json:"pnl,omitempty"`
	Liquidation        bool                      `json:"liq,omitempty"`
	ADL                bool                      `json:"adl,omitempty"`
	Timestamp          int64                     `json:"ts,omitempty"`
	Settlement         bool                      `json:"settlement,omitempty"`
	ClientOrderID      string                    `json:"coid,omitempty"`
	Builder            *perps.BuilderTerms       `json:"builder,omitempty"`
	LiquidationDetails *perps.LiquidationDetails `json:"liquidation_details,omitempty"`
}

// FundingEvent reports an account funding payment.
type FundingEvent struct {
	EventMeta
	Payment FundingUpdate `json:",omitzero"`
}

// FundingUpdate is the compact WebSocket representation of a funding payment.
type FundingUpdate struct {
	ID           uint64             `json:"id,omitempty"`
	InstrumentID perps.InstrumentID `json:"iid,omitempty"`
	Size         string             `json:"sz,omitempty"`
	FundingRate  string             `json:"fr,omitempty"`
	Funding      string             `json:"fund,omitempty"`
	FundingAsset string             `json:"fua,omitempty"`
	Timestamp    int64              `json:"ts,omitempty"`
}

// DepositsEvent contains deposit status updates.
type DepositsEvent struct {
	EventMeta
	Deposits []DepositUpdate `json:",omitempty"`
}

// DepositUpdate represents a deposit on the WebSocket feed.
type DepositUpdate struct {
	Hash   string `json:"hash,omitempty"`
	Asset  string `json:"asset,omitempty"`
	Amount string `json:"amount,omitempty"`
	Status string `json:"status,omitempty"`
}

// WithdrawalsEvent contains withdrawal status updates.
type WithdrawalsEvent struct {
	EventMeta
	Withdrawals []WithdrawalUpdate `json:",omitempty"`
}

// WithdrawalUpdate represents a withdrawal on the WebSocket feed.
type WithdrawalUpdate struct {
	WithdrawalID uint64 `json:"withdraw_id,omitempty"`
	Asset        string `json:"asset,omitempty"`
	Amount       string `json:"amount,omitempty"`
	Fee          string `json:"fee,omitempty"`
	To           string `json:"to,omitempty"`
	Status       string `json:"status,omitempty"`
	Hash         string `json:"hash,omitempty"`
}

// BackstopEvent reports a backstop liquidation and its position legs.
type BackstopEvent struct {
	EventMeta
	Backstop BackstopUpdate `json:",omitzero"`
}

// BackstopUpdate is the compact WebSocket representation of a backstop.
type BackstopUpdate struct {
	LiquidationID uint64             `json:"lid,omitempty"`
	Cross         bool               `json:"cross,omitempty"`
	Margin        string             `json:"mgn,omitempty"`
	Positions     []BackstopPosition `json:"pos,omitempty"`
}

// BackstopPosition is one position leg of a backstop.
type BackstopPosition struct {
	TradeID      uint64             `json:"tid,omitempty"`
	InstrumentID perps.InstrumentID `json:"iid,omitempty"`
	Side         perps.TradeSide    `json:"side,omitempty"`
	Quantity     string             `json:"qty,omitempty"`
	Price        string             `json:"p,omitempty"`
}

// TPSLEvent reports a take-profit or stop-loss order transition.
type TPSLEvent struct {
	EventMeta
	OrderID uint64 `json:"oid,omitempty"`
	Status  string `json:"st,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// NotificationEvent contains an account notification. Multiple notifications
// may share a sequence; deduplicate by notification ID.
type NotificationEvent struct {
	EventMeta
	Notification perps.Notification `json:",omitzero"`
}

// BuilderFillsEvent contains live builder receipts. Deduplicate receipts by earning ID.
type BuilderFillsEvent struct {
	EventMeta
	Earnings []perps.BuilderEarning `json:",omitempty"`
}

func decodePrivateEvent(topic Topic, msg *frame) (Event, error) {
	if msg.Timestamp == nil || msg.Sequence == nil {
		return nil, errors.New("private frame requires ts and sq")
	}
	if msg.Channel != string(topic) {
		_, order, _ := strings.Cut(msg.Channel, "::")
		if _, err := strconv.ParseUint(order, 10, 64); topic != TopicTPSL || err != nil {
			return nil, errors.New("invalid private update channel")
		}
	}
	meta := EventMeta{Channel: msg.Channel, Timestamp: *msg.Timestamp, Sequence: *msg.Sequence}
	if msg.EventTimestamp != nil && *msg.EventTimestamp != 0 {
		meta.EventTimestamp = msg.EventTimestamp
	}
	if msg.Type == "resync" && (topic == TopicNotifications || topic == TopicBuilderFills) {
		return ResyncEvent{
			Reason: ResyncServer, Channel: meta.Channel, Timestamp: meta.Timestamp,
			EventTimestamp: meta.EventTimestamp, Sequence: meta.Sequence,
		}, nil
	}
	switch topic {
	case TopicBalances:
		value, err := decodeUpdate[perps.Balance](msg.Data)
		return BalanceEvent{EventMeta: meta, Balance: value}, err
	case TopicPortfolio:
		value, err := decodeUpdate[perps.Portfolio](msg.Data)
		return PortfolioEvent{EventMeta: meta, Portfolio: value}, err
	case TopicOrders:
		value, err := decodeUpdate[OrderUpdate](msg.Data)
		return OrderEvent{EventMeta: meta, Order: value}, err
	case TopicFills:
		values, err := decodeUpdate[[]FillUpdate](msg.Data)
		return FillsEvent{EventMeta: meta, Fills: values}, err
	case TopicFunding:
		value, err := decodeUpdate[FundingUpdate](msg.Data)
		return FundingEvent{EventMeta: meta, Payment: value}, err
	case TopicDeposits:
		values, err := decodeUpdate[[]DepositUpdate](msg.Data)
		return DepositsEvent{EventMeta: meta, Deposits: values}, err
	case TopicWithdrawals:
		values, err := decodeUpdate[[]WithdrawalUpdate](msg.Data)
		return WithdrawalsEvent{EventMeta: meta, Withdrawals: values}, err
	case TopicBackstop:
		value, err := decodeUpdate[BackstopUpdate](msg.Data)
		return BackstopEvent{EventMeta: meta, Backstop: value}, err
	case TopicTPSL:
		value, err := decodeUpdate[TPSLEvent](msg.Data)
		value.EventMeta = meta
		return value, err
	case TopicNotifications:
		value, err := decodeUpdate[perps.Notification](msg.Data)
		return NotificationEvent{EventMeta: meta, Notification: value}, err
	case TopicBuilderFills:
		values, err := decodeUpdate[[]perps.BuilderEarning](msg.Data)
		return BuilderFillsEvent{EventMeta: meta, Earnings: values}, err
	default:
		return nil, errors.New("unknown private channel")
	}
}

func decodeUpdate[T any](data json.RawMessage) (T, error) {
	var out T
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return out, errors.New("null private update")
	}
	err := json.Unmarshal(data, &out)
	return out, err
}
