package clob

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

// MarketBuyFees uses fractional rates (25 basis points = 0.0025).
type MarketBuyFees struct {
	Rate             decimal.Decimal
	Exponent         decimal.Decimal
	BuilderTakerRate decimal.Decimal
}

// budgetedAmount solves for the principal at the selected price. Keep price
// in both numerator and denominator to avoid rounding the effective fee per
// share. Only truncate at the maker's cent quantum.
func (fees *MarketBuyFees) budgetedAmount(args *MarketOrderArgsV2) (string, error) {
	amount, err := positiveDecimal("amount", args.Amount)
	if err != nil {
		return "", err
	}
	budget, err := positiveDecimal("maxSpend", args.MaxSpend)
	if err != nil {
		return "", err
	}
	price, err := positiveDecimal("price", args.Price)
	if err != nil {
		return "", err
	}
	principal, err := fees.principal(amount, budget, price)
	if err != nil {
		return "", err
	}
	return principal.String(), nil
}

// Use the same fee calculation for each candidate ask and the final order.
func (fees *MarketBuyFees) principal(amount, budget, price decimal.Decimal) (decimal.Decimal, error) {
	if fees == nil {
		return decimal.Zero, errors.New("polymarket: maxSpend requires buy fee details")
	}
	if fees.Rate.IsNegative() || fees.Exponent.IsNegative() || fees.BuilderTakerRate.IsNegative() {
		return decimal.Zero, errors.New("polymarket: negative market fee parameter")
	}
	one := decimal.NewFromInt(1)
	curve := one
	if !fees.Exponent.IsZero() && !fees.Rate.IsZero() {
		var err error
		curve, err = price.Mul(one.Sub(price)).PowWithPrecision(fees.Exponent, 32)
		if err != nil {
			return decimal.Zero, fmt.Errorf("polymarket: fee curve: %w", err)
		}
	}
	cost := price.Mul(one.Add(fees.BuilderTakerRate)).Add(fees.Rate.Mul(curve))
	principal, _ := budget.Mul(price).QuoRem(cost, 2)
	principal = decimal.Min(amount.Truncate(2), principal)
	if !principal.IsPositive() {
		return decimal.Zero, errors.New("polymarket: budgeted BUY amount rounds to zero")
	}
	return principal, nil
}

func positiveDecimal(name, raw string) (decimal.Decimal, error) {
	value, err := decimal.NewFromString(raw)
	if err != nil || !value.IsPositive() {
		return decimal.Zero, fmt.Errorf("polymarket: %s must be a positive decimal", name)
	}
	return value, nil
}

func (b *OrderBuilder) resolveMarketOrder(ctx context.Context, args MarketOrderArgsV2, orderType OrderType) (MarketOrderArgsV2, CreateOrderOptions, error) {
	var opts CreateOrderOptions
	if orderType != FOK && orderType != FAK {
		return args, opts, errors.New("polymarket: expected FOK or FAK")
	}
	if args.Side != Buy && args.Side != Sell || args.TokenID == "" {
		return args, opts, errors.New("polymarket: market order requires a token and BUY or SELL")
	}
	var budget decimal.Decimal
	if args.MaxSpend != "" {
		if args.Side != Buy {
			return args, opts, errors.New("polymarket: maxSpend is only valid for market BUY")
		}
		var err error
		budget, err = positiveDecimal("maxSpend", args.MaxSpend)
		if err != nil {
			return args, opts, err
		}
		if err := ValidateBytes32Hex("builder", args.BuilderCode); err != nil {
			return args, opts, err
		}
	}
	var book marketDepth
	var amount decimal.Decimal
	if args.Price == "" {
		if !args.AutoPrice {
			return args, opts, errors.New("polymarket: price must not be empty unless AutoPrice is enabled")
		}
		args.priceEstimated = true
		var err error
		amount, err = positiveDecimal("amount", args.Amount)
		if err != nil {
			return args, opts, err
		}
		// Both shares offered and collateral spent use a 0.01 maker quantum.
		amount = amount.Truncate(2)
		if amount.IsZero() {
			return args, opts, errors.New("polymarket: market amount rounds to zero")
		}
		if err := b.client.getBook(ctx, String(args.TokenID), &book); err != nil {
			return args, opts, err
		}
		if book.AssetID != String(args.TokenID) || book.TickSize == "" || book.NegRisk == nil {
			return args, opts, errors.New("polymarket: incomplete or mismatched order book")
		}
		opts.TickSize = string(book.TickSize)
		opts.ProtocolV2 = IsV2PositionID(args.TokenID)
		expectedVersion := "v1"
		if opts.ProtocolV2 {
			expectedVersion = "v2"
		}
		if book.Version != "" && book.Version != expectedVersion {
			return args, opts, errors.New("polymarket: order book version conflicts with token protocol")
		}
		opts.NegRisk = *book.NegRisk && !opts.ProtocolV2
	} else {
		var market GetMarketOptionsResponse
		if err := b.GetMarketOptions(ctx, args.TokenID, &market); err != nil {
			return args, opts, err
		}
		opts.TickSize, opts.NegRisk, opts.ProtocolV2 = market.TickSize, market.NegRisk, market.ProtocolV2
	}
	if args.MaxSpend != "" {
		fees, err := b.client.marketBuyFees(ctx, args.TokenID, book.Market, args.BuilderCode)
		if err != nil {
			return args, opts, err
		}
		opts.BuyFees = &fees
	}
	if args.priceEstimated {
		price, err := book.price(args.Side, amount, orderType, budget, opts.BuyFees)
		if err != nil {
			return args, opts, err
		}
		args.Price = price
	}
	return args, opts, nil
}

// Decode the levels and fee inputs used for signing directly as decimals.
// Public market-data models keep their existing Float64 API.
type depthLevel struct {
	Price decimal.Decimal `json:"price"`
	Size  decimal.Decimal `json:"size"`
}

type marketDepth struct {
	Version  string       `json:"version,omitempty"`
	Market   string       `json:"market"`
	AssetID  String       `json:"asset_id"`
	TickSize TickSize     `json:"tick_size"`
	NegRisk  *bool        `json:"neg_risk"`
	Asks     []depthLevel `json:"asks"`
	Bids     []depthLevel `json:"bids"`
}

func (book *marketDepth) price(side Side, amount decimal.Decimal, orderType OrderType, budget decimal.Decimal, fees *MarketBuyFees) (string, error) {
	levels := book.Asks
	if side == Sell {
		levels = book.Bids
	}
	slices.SortFunc(levels, func(a, b depthLevel) int {
		if side == Sell {
			return b.Price.Cmp(a.Price)
		}
		return a.Price.Cmp(b.Price)
	})
	available := decimal.Zero
	for _, level := range levels {
		if !level.Price.IsPositive() || !level.Price.LessThan(decimal.NewFromInt(1)) || !level.Size.IsPositive() {
			return "", errors.New("polymarket: invalid order book level")
		}
		quantity := level.Size
		if side == Buy {
			quantity = quantity.Mul(level.Price)
		}
		available = available.Add(quantity)
		required := amount
		if fees != nil {
			var err error
			required, err = fees.principal(amount, budget, level.Price)
			if err != nil {
				return "", err
			}
		}
		if available.GreaterThanOrEqual(required) {
			return level.Price.String(), nil
		}
	}
	if orderType == FAK && len(levels) > 0 {
		return levels[len(levels)-1].Price.String(), nil
	}
	return "", errors.New("polymarket: insufficient market liquidity")
}

func (c *Client) marketBuyFees(ctx context.Context, tokenID, condition, code string) (MarketBuyFees, error) {
	var fees MarketBuyFees
	if condition == "" {
		mapping := MarketByToken{PrimaryTokenID: String(tokenID)}
		if err := c.GetMarketByToken(ctx, &mapping); err != nil {
			return fees, err
		}
		condition = mapping.ConditionID
		if condition == "" {
			return fees, errors.New("polymarket: missing market condition for BUY fees")
		}
	}
	var market struct {
		ConditionID string            `json:"c"`
		Tokens      []ClobMarketToken `json:"t"`
		Fee         *struct {
			Rate     *decimal.Decimal `json:"r"`
			Exponent *decimal.Decimal `json:"e"`
		} `json:"fd"`
	}
	if err := c.getMarketInfo(ctx, condition, &market); err != nil {
		return fees, err
	}
	if (market.ConditionID != "" && !strings.EqualFold(market.ConditionID, condition)) || !slices.ContainsFunc(market.Tokens, func(t ClobMarketToken) bool { return t.TokenID == String(tokenID) }) {
		return fees, errors.New("polymarket: market fee response does not identify requested token")
	}
	if market.Fee != nil {
		if market.Fee.Rate == nil || market.Fee.Exponent == nil {
			return fees, errors.New("polymarket: incomplete fee curve")
		}
		fees.Rate = *market.Fee.Rate
		fees.Exponent = *market.Fee.Exponent
	}
	if code != "" && !strings.EqualFold(code, ZeroBytes32) {
		var builder struct {
			TakerBPS *decimal.Decimal `json:"builder_taker_fee_rate_bps"`
		}
		if err := c.getBuilderFees(ctx, code, &builder); err != nil {
			return fees, err
		}
		if builder.TakerBPS == nil {
			return fees, errors.New("polymarket: missing builder taker rate")
		}
		fees.BuilderTakerRate = builder.TakerBPS.Shift(-4)
	}
	return fees, nil
}
