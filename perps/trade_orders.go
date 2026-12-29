package perps

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"
)

// TimeInForce specifies how an order may rest or execute.
type TimeInForce string

const (
	GTC TimeInForce = "gtc"
	GTD TimeInForce = "gtd"
	IOC TimeInForce = "ioc"
	FOK TimeInForce = "fok"
)

// TPSLGroup describes how take-profit and stop-loss legs are grouped.
type TPSLGroup string

const (
	TPSLOrder    TPSLGroup = "order"
	TPSLPosition TPSLGroup = "position"
)

// TPSLKind distinguishes take-profit and stop-loss triggers.
type TPSLKind string

const (
	TakeProfit TPSLKind = "tp"
	StopLoss   TPSLKind = "sl"
)

// OrderTrigger describes a fixed trigger or a trailing market stop-loss.
// For a fixed trigger, omit the order price for a market exit.
type OrderTrigger struct {
	Kind            TPSLKind
	Price           string
	TrailingBPS     uint32
	ActivationPrice string
}

// CreateOrder describes an order or a grouped TP/SL leg. Prices and quantities
// are plain decimal strings. A position trigger uses a market exit and may
// use Quantity "0" to close the full position.
type CreateOrder struct {
	InstrumentID  InstrumentID
	Buy           bool
	Price         string
	Quantity      string
	TimeInForce   TimeInForce
	PostOnly      bool
	ReduceOnly    bool
	ClientOrderID string
	Trigger       *OrderTrigger
	GTDExpiry     int64
	Builder       *BuilderTerms
}

// CreateOrders enqueues a batch of orders. With Group TPSLOrder, supply the
// parent first, followed by TP/SL legs. With TPSLPosition, supply only exits.
type CreateOrders struct {
	Orders []CreateOrder
	Group  TPSLGroup
}

// CancelOrders cancels orders by exchange ID.
type CancelOrders []uint64

// CancelOrdersByClientID cancels orders by their client order IDs.
type CancelOrdersByClientID []string

// OrderAmendment replaces the price and total quantity of an order.
type OrderAmendment struct {
	OrderID  uint64
	Price    string
	Quantity string
}

// ClientOrderAmendment replaces an order's price and total quantity by client ID.
type ClientOrderAmendment struct {
	ClientOrderID string
	Price         string
	Quantity      string
}

// ModifyOrders modifies orders by exchange order ID.
type ModifyOrders []OrderAmendment

// ModifyOrdersByClientID modifies orders by client order ID.
type ModifyOrdersByClientID []ClientOrderAmendment

// CancelAllOrders cancels orders for one instrument, or all instruments if nil.
type CancelAllOrders struct{ InstrumentID *InstrumentID }

// SetAutoCancel arms the one-shot auto-cancel switch. Deadline is Unix
// milliseconds; zero disarms it.
type SetAutoCancel struct{ Deadline int64 }

// UpdateLeverage sets the leverage and margin mode for one instrument.
type UpdateLeverage struct {
	InstrumentID InstrumentID
	Leverage     uint32
	Cross        bool
}

// UpdateLeverages sets leverage and margin mode for up to 100 unique instruments.
type UpdateLeverages []UpdateLeverage

// UpdateMargin adds or removes isolated margin using a signed decimal delta.
type UpdateMargin struct {
	InstrumentID InstrumentID
	Amount       string
}

var (
	tradeDecimal  = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)
	clientOrderID = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func parseTradeDecimal(value string) (decimal.Decimal, error) {
	if !tradeDecimal.MatchString(value) {
		return decimal.Zero, errors.New("expected a plain decimal string")
	}
	return decimal.NewFromString(value)
}

func orderAmounts(price, quantity string, requirePrice, allowZeroQuantity bool) error {
	if price != "" || requirePrice {
		p, err := parseTradeDecimal(price)
		if err != nil || !p.IsPositive() {
			return errors.New("price must be a positive decimal")
		}
	}
	qty, err := parseTradeDecimal(quantity)
	if err != nil || qty.IsNegative() || (qty.IsZero() && !allowZeroQuantity) {
		return errors.New("invalid order quantity")
	}
	return nil
}

func (p *CreateOrders) encode(now int64, out *tradeOperation) error {
	if p.Group != "" && p.Group != TPSLOrder && p.Group != TPSLPosition {
		return errors.New("invalid TP/SL group")
	}
	if len(p.Orders) == 0 {
		return errors.New("missing orders")
	}
	if p.Group == TPSLOrder && (len(p.Orders) < 2 || len(p.Orders) > 3) {
		return errors.New("a TP/SL bracket requires a parent and one or two trigger legs")
	}
	if p.Group == TPSLPosition && len(p.Orders) > 2 {
		return errors.New("a TP/SL position group accepts at most two trigger legs")
	}
	orders := make([]map[string]any, 0, len(p.Orders))
	rows := make([]any, 0, len(p.Orders))
	out.identity = make([]tradeIdentity, 0, len(p.Orders))
	first := p.Orders[0]
	exitBuy := !first.Buy
	if p.Group == TPSLPosition {
		exitBuy = first.Buy
	}
	var previousTrigger TPSLKind
	for i, order := range p.Orders {
		trigger := p.Group == TPSLPosition || (p.Group == TPSLOrder && i > 0)
		wire, row, err := order.encode(now, trigger, p.Group)
		if err != nil {
			return fmt.Errorf("order %d: %w", i, err)
		}
		if trigger {
			if order.InstrumentID != first.InstrumentID || order.Buy != exitBuy || order.Trigger.Kind == previousTrigger {
				return errors.New("TP/SL legs must share one instrument and exit side, with distinct trigger kinds")
			}
			previousTrigger = order.Trigger.Kind
		}
		orders = append(orders, wire)
		rows = append(rows, row)
		out.identity = append(out.identity, tradeIdentity{clientOrderID: order.ClientOrderID})
	}
	out.args, out.positional, out.group = orders, rows, p.Group
	return nil
}

func (p CreateOrder) encode(now int64, trigger bool, group TPSLGroup) (map[string]any, []any, error) {
	if (p.Trigger != nil) != trigger {
		return nil, nil, errors.New("trigger legs must match the TP/SL group")
	}
	if group == TPSLPosition && p.Price != "" {
		return nil, nil, errors.New("position TP/SL requires a market exit without a limit price")
	}
	if err := orderAmounts(p.Price, p.Quantity, p.TimeInForce == GTC || p.TimeInForce == GTD || p.PostOnly,
		group == TPSLPosition); err != nil {
		return nil, nil, err
	}
	if group == TPSLPosition && !exactTradeDecimal(p.Quantity) {
		return nil, nil, errors.New("position exit quantity must be representable as a fixed-point decimal")
	}
	if p.ClientOrderID != "" && !clientOrderID.MatchString(p.ClientOrderID) {
		return nil, nil, errors.New("invalid client order ID")
	}
	if err := p.validateTimeInForce(now); err != nil {
		return nil, nil, err
	}
	wire := map[string]any{"iid": p.InstrumentID, "buy": p.Buy, "qty": p.Quantity, "po": p.PostOnly}
	row := []any{uint64(p.InstrumentID), p.Buy, nil, p.Quantity, nil, p.PostOnly, nil, nil, nil, nil, nil}
	if p.Price != "" {
		wire["p"], row[2] = p.Price, p.Price
	}
	if p.TimeInForce != "" {
		wire["tif"], row[4] = p.TimeInForce, string(p.TimeInForce)
	}
	if p.ReduceOnly {
		wire["ro"], row[6] = true, true
	}
	if p.ClientOrderID != "" {
		wire["c"], row[7] = p.ClientOrderID, p.ClientOrderID
	}
	if p.Trigger != nil {
		if !p.ReduceOnly || p.PostOnly {
			return nil, nil, errors.New("trigger leg must be reduce-only and cannot be post-only")
		}
		args, values, err := p.Trigger.encode(p.Price == "")
		if err != nil {
			return nil, nil, err
		}
		wire["tr"], row[8] = args, values
	}
	if p.GTDExpiry != 0 {
		wire["gtd_expiry"], row[9] = p.GTDExpiry, uint64(p.GTDExpiry)
	}
	if p.Builder != nil {
		fee, err := parseTradeDecimal(p.Builder.FeeRate)
		if !validAddress(p.Builder.Address) || err != nil || fee.IsNegative() || fee.GreaterThan(builderFeeCap) {
			return nil, nil, errors.New("invalid builder terms")
		}
		wire["builder"], row[10] = *p.Builder, []any{p.Builder.Address, p.Builder.FeeRate}
	}
	return wire, row, nil
}

func (p CreateOrder) validateTimeInForce(now int64) error {
	switch p.TimeInForce {
	case "":
		if p.Trigger == nil {
			return errors.New("time in force is required for regular orders")
		}
	case GTC, GTD:
	case IOC, FOK:
		if p.PostOnly {
			return errors.New("post-only orders require GTC or GTD")
		}
	default:
		return errors.New("invalid time in force")
	}
	if p.TimeInForce == GTD {
		if p.GTDExpiry <= now || p.GTDExpiry > 18_446_744_073_709 {
			return errors.New("GTD requires a future order expiry within the supported range")
		}
	} else if p.GTDExpiry != 0 {
		return errors.New("order expiry requires GTD")
	}
	return nil
}

func (p OrderTrigger) encode(market bool) (map[string]any, []any, error) {
	if p.Kind != TakeProfit && p.Kind != StopLoss {
		return nil, nil, errors.New("invalid TP/SL trigger kind")
	}
	wire := map[string]any{"tpsl": p.Kind}
	row := []any{nil, nil, string(p.Kind), nil, nil}
	if market {
		wire["market"], row[0] = true, true
	}
	if p.TrailingBPS != 0 {
		if p.Kind != StopLoss || !market || p.Price != "" || p.TrailingBPS < 10 || p.TrailingBPS > 2000 {
			return nil, nil, errors.New("invalid trailing stop")
		}
		wire["trail_bps"], row[3] = p.TrailingBPS, uint64(p.TrailingBPS)
		if p.ActivationPrice != "" {
			price, err := parseTradeDecimal(p.ActivationPrice)
			if err != nil || !price.IsPositive() || !exactTradeDecimal(p.ActivationPrice) {
				return nil, nil, errors.New("invalid activation price")
			}
			wire["act"], row[4] = p.ActivationPrice, p.ActivationPrice
		}
		return wire, row, nil
	}
	price, err := parseTradeDecimal(p.Price)
	if err != nil || !price.IsPositive() || p.ActivationPrice != "" {
		return nil, nil, errors.New("invalid fixed trigger price")
	}
	wire["trp"], row[1] = p.Price, p.Price
	return wire, row, nil
}

func exactTradeDecimal(value string) bool {
	amount, err := parseTradeDecimal(value)
	return err == nil && amount.Exponent() >= -28 && amount.Coefficient().BitLen() <= 96
}
