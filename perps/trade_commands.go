package perps

import (
	"errors"
	"fmt"
	"net/http"
)

const (
	tradeOrdersPath     = "/v1/trade/orders"
	tradeOrdersCOIDPath = "/v1/trade/orders-coid"
	maxLeverageUpdates  = 100
)

func (p *CreateOrders) tradeCommand(now int64) (tradeOperation, error) {
	op := tradeOperation{name: "createOrders", method: http.MethodPost, path: tradeOrdersPath, deadline: true, batch: true}
	if p == nil {
		return op, errors.New("missing create orders parameters")
	}
	err := p.encode(now, &op)
	return op, err
}

func (ids CancelOrders) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "cancelOrders", method: http.MethodDelete, path: tradeOrdersPath, deadline: true, batch: true}
	if len(ids) == 0 {
		return op, errors.New("missing order IDs")
	}
	op.args = ids
	op.positional = make([]any, 0, len(ids))
	op.identity = make([]tradeIdentity, 0, len(ids))
	for _, id := range ids {
		op.positional = append(op.positional, id)
		op.identity = append(op.identity, tradeIdentity{orderID: id})
	}
	return op, nil
}

func (ids CancelOrdersByClientID) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "cancelOrdersCOID", method: http.MethodDelete, path: tradeOrdersCOIDPath, deadline: true, batch: true}
	if len(ids) == 0 {
		return op, errors.New("missing client order IDs")
	}
	op.args = ids
	op.positional = make([]any, 0, len(ids))
	op.identity = make([]tradeIdentity, 0, len(ids))
	for _, id := range ids {
		if !clientOrderID.MatchString(id) {
			return op, errors.New("invalid client order ID")
		}
		op.positional = append(op.positional, id)
		op.identity = append(op.identity, tradeIdentity{clientOrderID: id})
	}
	return op, nil
}

func (orders ModifyOrders) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "modifyOrders", method: http.MethodPatch, path: tradeOrdersPath, deadline: true, batch: true}
	if len(orders) == 0 {
		return op, errors.New("missing order amendments")
	}
	wire := make([]map[string]any, 0, len(orders))
	for i, row := range orders {
		if err := orderAmounts(row.Price, row.Quantity, true, false); err != nil {
			return op, fmt.Errorf("amendment %d: %w", i, err)
		}
		wire = append(wire, map[string]any{"oid": row.OrderID, "p": row.Price, "qty": row.Quantity})
		op.positional = append(op.positional, []any{row.OrderID, row.Price, row.Quantity})
		op.identity = append(op.identity, tradeIdentity{orderID: row.OrderID, price: row.Price, quantity: row.Quantity})
	}
	op.args = wire
	return op, nil
}

func (orders ModifyOrdersByClientID) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "modifyOrdersCOID", method: http.MethodPatch, path: tradeOrdersCOIDPath, deadline: true, batch: true}
	if len(orders) == 0 {
		return op, errors.New("missing client order amendments")
	}
	wire := make([]map[string]any, 0, len(orders))
	for i, row := range orders {
		if !clientOrderID.MatchString(row.ClientOrderID) {
			return op, fmt.Errorf("amendment %d: invalid client order ID", i)
		}
		if err := orderAmounts(row.Price, row.Quantity, true, false); err != nil {
			return op, fmt.Errorf("amendment %d: %w", i, err)
		}
		wire = append(wire, map[string]any{"coid": row.ClientOrderID, "p": row.Price, "qty": row.Quantity})
		op.positional = append(op.positional, []any{row.ClientOrderID, row.Price, row.Quantity})
		op.identity = append(op.identity, tradeIdentity{clientOrderID: row.ClientOrderID, price: row.Price, quantity: row.Quantity})
	}
	op.args = wire
	return op, nil
}

func (p *CancelAllOrders) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "cancelAll", method: http.MethodDelete, path: tradeOrdersPath + "/all", deadline: true}
	if p == nil {
		return op, errors.New("missing cancel-all parameters")
	}
	args := make(map[string]any)
	if p.InstrumentID != nil {
		args["iid"] = *p.InstrumentID
		op.positional = []any{uint64(*p.InstrumentID)}
	}
	op.args = args
	return op, nil
}

func (p *SetAutoCancel) tradeCommand(now int64) (tradeOperation, error) {
	op := tradeOperation{name: "autoCancel", method: http.MethodPatch, path: "/v1/trade/auto-cancel", deadline: true}
	if p == nil || (p.Deadline != 0 && p.Deadline < now+5000) {
		return op, errors.New("auto-cancel deadline must be zero or at least five seconds in the future")
	}
	op.autoCancelTime = p.Deadline
	op.args = map[string]any{"time": op.autoCancelTime}
	op.positional = []any{uint64(op.autoCancelTime)}
	return op, nil
}

// CancelOnDisconnectScope selects which orders the venue cancels when the socket disconnects.
type CancelOnDisconnectScope string

const (
	CancelOnDisconnectOff     CancelOnDisconnectScope = "off"
	CancelOnDisconnectSession CancelOnDisconnectScope = "session"
	CancelOnDisconnectAccount CancelOnDisconnectScope = "account"
)

// SetCancelOnDisconnect changes the preference on one authenticated WebSocket.
// New connections always start off.
type SetCancelOnDisconnect struct {
	Scope CancelOnDisconnectScope
}

func (p *SetCancelOnDisconnect) tradeCommand(int64) (tradeOperation, error) {
	if p == nil {
		return tradeOperation{}, errors.New("cancel-on-disconnect scope is required")
	}
	switch p.Scope {
	case CancelOnDisconnectOff, CancelOnDisconnectSession, CancelOnDisconnectAccount:
	default:
		return tradeOperation{}, errors.New("invalid cancel-on-disconnect scope")
	}
	scope := string(p.Scope)
	return tradeOperation{
		name: "cancelOnDisconnect", args: map[string]string{"scope": scope}, positional: []any{scope},
	}, nil
}

func (p *UpdateLeverage) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "updateLeverage", method: http.MethodPatch, path: "/v1/trade/leverage"}
	if p == nil || p.Leverage == 0 {
		return op, errors.New("leverage must be positive")
	}
	op.args, op.positional = p.encode()
	op.identity = []tradeIdentity{{leverage: *p}}
	return op, nil
}

func (p UpdateLeverage) encode() (map[string]any, []any) {
	return map[string]any{"iid": p.InstrumentID, "lev": p.Leverage, "cross": p.Cross},
		[]any{uint64(p.InstrumentID), uint64(p.Leverage), p.Cross}
}

func (p UpdateLeverages) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "updateLeverages", method: http.MethodPatch, path: "/v1/trade/leverage/batch", batch: true}
	if len(p) == 0 || len(p) > maxLeverageUpdates {
		return op, fmt.Errorf("leverage batch requires between 1 and %d items", maxLeverageUpdates)
	}
	wire := make([]map[string]any, 0, len(p))
	seen := make(map[InstrumentID]struct{}, len(p))
	for _, item := range p {
		if _, exists := seen[item.InstrumentID]; exists || item.Leverage == 0 {
			return op, errors.New("leverage batch requires unique instruments and positive leverage")
		}
		seen[item.InstrumentID] = struct{}{}
		args, values := item.encode()
		wire = append(wire, args)
		op.positional = append(op.positional, values)
		op.identity = append(op.identity, tradeIdentity{leverage: item})
	}
	op.args = wire
	return op, nil
}

func (p *UpdateMargin) tradeCommand(int64) (tradeOperation, error) {
	op := tradeOperation{name: "updateMargin", method: http.MethodPatch, path: "/v1/trade/margin"}
	if p == nil {
		return op, errors.New("missing margin parameters")
	}
	amount, err := parseTradeDecimal(p.Amount)
	if err != nil || amount.IsZero() {
		return op, errors.New("margin adjustment must be a nonzero decimal")
	}
	op.args = map[string]any{"iid": p.InstrumentID, "amt": p.Amount}
	op.positional = []any{uint64(p.InstrumentID), p.Amount}
	return op, nil
}
