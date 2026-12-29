package perps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/bububa/polymarket-client/shared"
)

// ErrTradeResultUnknown means the operation may have applied. Reconcile
// account state before issuing another signed operation.
var ErrTradeResultUnknown = errors.New("perps: trade result is unknown")

// TradeRejection describes a command-level rejection received as a trade ACK.
type TradeRejection struct {
	Code             string
	Timestamp        *int64
	ArrivalTimestamp *int64
	Ref              string
}

func (e *TradeRejection) Error() string { return "perps: trade rejected: " + e.Code }

// TradeReceipt contains one ACK per submitted item in request order, or one
// result for a non-batch command. A create ACK only confirms queue entry.
type TradeReceipt struct {
	Results []TradeResult `json:"results,omitempty"`
}

// TradeResult is a command ACK. Check Status on each batch item. OutcomeUnknown
// flags an individual result that could not be confirmed by the venue.
type TradeResult struct {
	Status           string        `json:"status,omitempty"`
	Error            string        `json:"error,omitempty"`
	OutcomeUnknown   bool          `json:"-"`
	OrderID          *uint64       `json:"oid,omitempty"`
	ClientOrderID    string        `json:"coid,omitempty"`
	Builder          *BuilderTerms `json:"builder,omitempty"`
	Order            *OrderUpdate  `json:"order,omitempty"`
	Timestamp        *int64        `json:"ts,omitempty"`
	ArrivalTimestamp *int64        `json:"arts,omitempty"`
	Ref              string        `json:"ref,omitempty"`
	InstrumentID     *InstrumentID `json:"instrument_id,omitempty"`
	Leverage         *uint32       `json:"leverage,omitempty"`
	Cross            *bool         `json:"cross,omitempty"`
	Deadline         *int64        `json:"deadline,omitempty"`
}

// OrderUpdate is the compact order format returned by modify ACKs and the
// private orders stream.
type OrderUpdate struct {
	OrderID          uint64           `json:"oid,omitempty"`
	InstrumentID     InstrumentID     `json:"iid,omitempty"`
	Buy              bool             `json:"buy,omitempty"`
	Price            string           `json:"p,omitempty"`
	Quantity         string           `json:"qty,omitempty"`
	TimeInForce      string           `json:"tif,omitempty"`
	PostOnly         bool             `json:"po,omitempty"`
	ReduceOnly       bool             `json:"ro,omitempty"`
	RestingQuantity  string           `json:"rest,omitempty"`
	FilledQuantity   string           `json:"fill,omitempty"`
	CreatedTimestamp int64            `json:"cts,omitempty"`
	UpdatedTimestamp int64            `json:"uts,omitempty"`
	Status           string           `json:"status,omitempty"`
	ClientOrderID    string           `json:"coid,omitempty"`
	Builder          *BuilderTerms    `json:"builder,omitempty"`
	TPSL             *TPSLOrderFields `json:"tpsl,omitempty"`
}

type tradeReceiptRow struct {
	TradeResult
	Order *tradeReceiptOrder `json:"order,omitempty"`
}

// A modify ACK carries a complete order. Keep presence checks local to ACKs
// so the public order model can still decode partial updates.
type tradeReceiptOrder struct{ OrderUpdate }

func (o *tradeReceiptOrder) UnmarshalJSON(data []byte) error {
	var wire struct {
		OrderUpdate
		OrderID          *uint64       `json:"oid,omitempty"`
		InstrumentID     *InstrumentID `json:"iid,omitempty"`
		Buy              *bool         `json:"buy,omitempty"`
		PostOnly         *bool         `json:"po,omitempty"`
		ReduceOnly       *bool         `json:"ro,omitempty"`
		CreatedTimestamp *int64        `json:"cts,omitempty"`
		UpdatedTimestamp *int64        `json:"uts,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.OrderID == nil || wire.InstrumentID == nil || wire.Buy == nil || wire.PostOnly == nil ||
		wire.ReduceOnly == nil || wire.CreatedTimestamp == nil || wire.UpdatedTimestamp == nil ||
		wire.Price == "" || wire.Quantity == "" || wire.TimeInForce == "" ||
		wire.Status == "" || wire.RestingQuantity == "" || wire.FilledQuantity == "" {
		return errors.New("perps: incomplete amended order")
	}
	o.OrderUpdate = wire.OrderUpdate
	o.OrderID = *wire.OrderID
	o.InstrumentID = *wire.InstrumentID
	o.Buy = *wire.Buy
	o.PostOnly = *wire.PostOnly
	o.ReduceOnly = *wire.ReduceOnly
	o.CreatedTimestamp = *wire.CreatedTimestamp
	o.UpdatedTimestamp = *wire.UpdatedTimestamp
	return nil
}

// DecodeReceipt validates and decodes an ACK body, allowing the shorter
// WebSocket acknowledgements for auto-cancel and single leverage updates.
// It leaves out untouched if the receipt is unavailable or cannot be matched.
func (t *SignedTrade) DecodeReceipt(data []byte, out *TradeReceipt) error {
	return t.decodeReceipt(data, out, false)
}

func (t *SignedTrade) decodeReceipt(data []byte, out *TradeReceipt, httpReceipt bool) error {
	if out == nil {
		return ErrNilOutput
	}
	if t == nil || len(t.payload) == 0 {
		return errors.New("perps: prepared trade is required")
	}
	var rows shared.Slice[tradeReceiptRow]
	data = bytes.TrimSpace(data)
	isArray := bytes.HasPrefix(data, []byte("["))
	if isArray {
		if err := json.Unmarshal(data, &rows); err != nil {
			return fmt.Errorf("%w: decode batch acknowledgement: %w", ErrTradeResultUnknown, err)
		}
	} else {
		var row tradeReceiptRow
		if err := json.Unmarshal(data, &row); err != nil {
			return fmt.Errorf("%w: decode acknowledgement: %w", ErrTradeResultUnknown, err)
		}
		rows = []tradeReceiptRow{row}
	}

	op := &t.operation
	expected := 1
	if op.batch {
		expected = len(op.identity)
	}
	if len(rows) == 1 && rows[0].Status == "err" && rows[0].Error != "" {
		row := &rows[0]
		// Item-level rejections may omit IDs. Only a command-level error
		// can stand in for all results of a batch.
		if !op.batch || row.wholeRequestError(op.name) {
			err := row.rejection()
			if indeterminateTradeError(row.Error) {
				return fmt.Errorf("%w: %w", ErrTradeResultUnknown, err)
			}
			return err
		}
	}
	if op.batch && !isArray {
		return fmt.Errorf("%w: expected an array of trade acknowledgements", ErrTradeResultUnknown)
	}
	if len(rows) != expected {
		return fmt.Errorf("%w: got %d acknowledgements for %d trade items", ErrTradeResultUnknown, len(rows), expected)
	}
	results := make([]TradeResult, len(rows))
	for i := range rows {
		row := &rows[i]
		switch {
		case row.Status == "err" && row.Error != "":
			row.OutcomeUnknown = indeterminateTradeError(row.Error)
		case row.Status == "ok" && row.Error == "":
		default:
			return fmt.Errorf("%w: invalid trade acknowledgement at index %d", ErrTradeResultUnknown, i)
		}
		var identity tradeIdentity
		if len(op.identity) > i {
			identity = op.identity[i]
		}
		if !row.matches(op, identity, httpReceipt) {
			return fmt.Errorf("%w: mismatched trade acknowledgement at index %d", ErrTradeResultUnknown, i)
		}
		if row.Order != nil {
			row.TradeResult.Order = &row.Order.OrderUpdate
		}
		results[i] = row.TradeResult
	}
	*out = TradeReceipt{Results: results}
	return nil
}

func (r TradeResult) rejection() *TradeRejection {
	return &TradeRejection{Code: r.Error, Timestamp: r.Timestamp, ArrivalTimestamp: r.ArrivalTimestamp, Ref: r.Ref}
}

func (r TradeResult) hasIdentity() bool {
	return r.OrderID != nil || r.ClientOrderID != "" || r.Order != nil || r.InstrumentID != nil
}

func (r *tradeReceiptRow) wholeRequestError(operation string) bool {
	if r.Order != nil || r.hasIdentity() {
		return false
	}
	// A singleton cancel rejection without an order ID is a request failure.
	if operation == "cancelOrders" || operation == "cancelOrdersCOID" {
		return true
	}
	switch r.Error {
	case "invalid_request", "invalid request", "unauthorized", "not_found", "read_only_key",
		"message_rate_limited", "ip_rate_limited", "action_rate_limited", "rate_limited",
		"signature_already_used", "service_unavailable", "internal_error", "invalid signature":
		return true
	case "command expired":
		return operation == "createOrders" || operation == "modifyOrders" || operation == "modifyOrdersCOID"
	case "open_orders_limit":
		return operation == "createOrders"
	default:
		return false
	}
}

func indeterminateTradeError(code string) bool {
	switch code {
	case "internal_error", "service_unavailable", "signature_already_used":
		return true
	default:
		return false
	}
}

func (r *tradeReceiptRow) matches(op *tradeOperation, id tradeIdentity, httpReceipt bool) bool {
	if id.clientOrderID != "" && r.ClientOrderID != "" && r.ClientOrderID != id.clientOrderID {
		return false
	}
	switch op.name {
	case "createOrders", "cancelOrdersCOID":
		return r.Status == "err" || r.OrderID != nil
	case "cancelOrders":
		if r.OrderID == nil {
			return r.Status == "err"
		}
		return *r.OrderID == id.orderID
	case "modifyOrders", "modifyOrdersCOID":
		if r.Status == "err" {
			return op.name != "modifyOrders" || r.OrderID == nil || *r.OrderID == id.orderID
		}
		if r.Order == nil || !sameTradeDecimal(r.Order.Price, id.price) || !sameTradeDecimal(r.Order.Quantity, id.quantity) {
			return false
		}
		if op.name == "modifyOrders" {
			return r.Order.OrderID == id.orderID
		}
		// Modify acknowledgements are ordered by request row, and the
		// returned order's client ID is optional.
		return r.Order.ClientOrderID == "" || r.Order.ClientOrderID == id.clientOrderID
	case "updateLeverage", "updateLeverages":
		if op.name == "updateLeverage" && !httpReceipt && r.InstrumentID == nil && r.Leverage == nil && r.Cross == nil {
			return true
		}
		setting := id.leverage
		return r.InstrumentID != nil && *r.InstrumentID == setting.InstrumentID &&
			(r.Status == "err" || (r.Leverage != nil && *r.Leverage == setting.Leverage &&
				r.Cross != nil && *r.Cross == setting.Cross))
	case "autoCancel":
		if r.Deadline == nil {
			return !httpReceipt
		}
		return *r.Deadline == op.autoCancelTime
	default:
		return true
	}
}

func sameTradeDecimal(actual, expected string) bool {
	if actual == expected {
		return true
	}
	value, err := parseTradeDecimal(actual)
	if err != nil {
		return false
	}
	want, err := parseTradeDecimal(expected)
	return err == nil && value.Equal(want)
}
