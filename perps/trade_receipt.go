package perps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrTradeResultUnknown means the operation may have applied. Reconcile
// account state before issuing another signed operation.
var ErrTradeResultUnknown = errors.New("perps: trade result is unknown")

// TradeRejection describes a command-level rejection received as a trade ACK.
type TradeRejection struct{ Code string }

func (e *TradeRejection) Error() string { return "perps: trade rejected: " + e.Code }

// TradeReceipt contains one ACK per submitted item in request order, or one
// result for a non-batch command. A create ACK only confirms queue entry.
type TradeReceipt struct {
	Results []TradeResult `json:"results,omitempty"`
}

// TradeResult is a command ACK. Check Status on each batch item. OutcomeUnknown
// flags an individual result that could not be confirmed by the venue.
type TradeResult struct {
	Status         string        `json:"status,omitempty"`
	Error          string        `json:"error,omitempty"`
	OutcomeUnknown bool          `json:"-"`
	OrderID        *uint64       `json:"oid,omitempty"`
	ClientOrderID  string        `json:"coid,omitempty"`
	Builder        *BuilderTerms `json:"builder,omitempty"`
	Order          *OrderUpdate  `json:"order,omitempty"`
	Timestamp      *int64        `json:"ts,omitempty"`
	InstrumentID   *InstrumentID `json:"instrument_id,omitempty"`
	Leverage       *uint32       `json:"leverage,omitempty"`
	Cross          *bool         `json:"cross,omitempty"`
	Deadline       *int64        `json:"deadline,omitempty"`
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

// DecodeReceipt validates and decodes the ACK body shared by HTTP and WS.
// It leaves out untouched if the receipt is unavailable or cannot be matched.
func (t *SignedTrade) DecodeReceipt(data []byte, out *TradeReceipt) error {
	if out == nil {
		return ErrNilOutput
	}
	if t == nil || len(t.payload) == 0 {
		return errors.New("perps: prepared trade is required")
	}
	var results []TradeResult
	data = bytes.TrimSpace(data)
	isArray := bytes.HasPrefix(data, []byte("["))
	if isArray {
		if err := json.Unmarshal(data, &results); err != nil {
			return fmt.Errorf("%w: decode batch acknowledgement: %w", ErrTradeResultUnknown, err)
		}
	} else {
		var result TradeResult
		if err := json.Unmarshal(data, &result); err != nil {
			return fmt.Errorf("%w: decode acknowledgement: %w", ErrTradeResultUnknown, err)
		}
		results = []TradeResult{result}
	}

	op := t.operation
	expected := 1
	if op.batch {
		expected = len(op.identity)
	}
	if len(results) == 1 && results[0].Status == "err" && results[0].Error != "" {
		result := results[0]
		// Batch errors without row identity are whole-command rejections
		// when the server returned fewer results than were submitted.
		if !op.batch || !isArray || (expected != 1 && !result.hasIdentity()) || result.wholeRequestError() {
			err := &TradeRejection{Code: result.Error}
			if indeterminateTradeError(result.Error) {
				return fmt.Errorf("%w: %w", ErrTradeResultUnknown, err)
			}
			return err
		}
	}
	if op.batch && !isArray {
		return fmt.Errorf("%w: expected an array of trade acknowledgements", ErrTradeResultUnknown)
	}
	if len(results) != expected {
		return fmt.Errorf("%w: got %d acknowledgements for %d trade items", ErrTradeResultUnknown, len(results), expected)
	}
	for i := range results {
		row := &results[i]
		switch {
		case row.Status == "err" && row.Error != "":
			row.OutcomeUnknown = indeterminateTradeError(row.Error)
		case row.Status == "ok":
		default:
			return fmt.Errorf("%w: invalid trade acknowledgement at index %d", ErrTradeResultUnknown, i)
		}
		var identity tradeIdentity
		if len(op.identity) > i {
			identity = op.identity[i]
		}
		if !row.matches(op.name, identity) {
			return fmt.Errorf("%w: mismatched trade acknowledgement at index %d", ErrTradeResultUnknown, i)
		}
	}
	*out = TradeReceipt{Results: results}
	return nil
}

func (r TradeResult) hasIdentity() bool {
	return r.OrderID != nil || r.ClientOrderID != "" || r.Order != nil || r.InstrumentID != nil
}

func (r TradeResult) wholeRequestError() bool {
	if r.hasIdentity() {
		return false
	}
	switch r.Error {
	case "invalid_request", "unauthorized", "not_found", "message_rate_limited", "read_only_key",
		"rate_limited", "signature_already_used", "service_unavailable", "invalid signature":
		return true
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

func (r TradeResult) matches(name string, id tradeIdentity) bool {
	if id.clientOrderID != "" && r.ClientOrderID != "" && r.ClientOrderID != id.clientOrderID {
		return false
	}
	switch name {
	case "createOrders":
		return r.Status == "err" || r.OrderID != nil
	case "cancelOrdersCOID":
		return r.Status == "err" || r.OrderID != nil || r.ClientOrderID == id.clientOrderID
	case "cancelOrders":
		if r.OrderID == nil {
			return r.Status == "err"
		}
		return *r.OrderID == id.orderID
	case "modifyOrders", "modifyOrdersCOID":
		if r.Status == "err" {
			return name != "modifyOrders" || r.OrderID == nil || *r.OrderID == id.orderID
		}
		if r.Order == nil || r.Order.Status == "" {
			return false
		}
		if name == "modifyOrders" {
			return r.Order.OrderID == id.orderID
		}
		// Modify acknowledgements are ordered by request row, and the
		// returned order's client ID is optional.
		return r.Order.ClientOrderID == "" || r.Order.ClientOrderID == id.clientOrderID
	case "updateLeverages":
		return r.InstrumentID != nil && *r.InstrumentID == id.instrumentID &&
			(r.Status == "err" || (r.Leverage != nil && r.Cross != nil))
	case "updateLeverage":
		// Older WebSocket gateways acknowledge without echoing the setting.
		return r.InstrumentID == nil || (*r.InstrumentID == id.instrumentID && r.Leverage != nil && r.Cross != nil)
	default:
		return true
	}
}
