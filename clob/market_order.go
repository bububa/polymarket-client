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
func (fees *MarketBuyFees) budgetedAmount(args *MarketOrderArgsV2, tick string) (string, error) {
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
	principal, err := fees.principal(amount, budget, price, tick, args.ConservativeBudget)
	if err != nil {
		return "", err
	}
	return principal.String(), nil
}

func (fees *MarketBuyFees) costPerShare(price decimal.Decimal) (decimal.Decimal, error) {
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
	return price.Mul(one.Add(fees.BuilderTakerRate)).Add(fees.Rate.Mul(curve)), nil
}

// Round the aggregate platform fee once. Builder fees have their own rate
// and are not subject to the platform's five-place rounding rule.
func (fees *MarketBuyFees) estimatedFees(principal, spent decimal.Decimal) decimal.Decimal {
	builder := principal.Mul(fees.BuilderTakerRate)
	platform := spent.Sub(principal).Sub(builder)
	if platform.LessThan(decimal.New(1, -5)) {
		return builder
	}
	return platform.Round(5).Add(builder)
}

// For exponent <= 1 the platform fee per dollar decreases with price,
// so the lowest tick is the most expensive. For exponent > 1,
// (p*(1-p))^exponent <= p, hence the rate itself is an upper bound.
func (fees *MarketBuyFees) principal(amount, budget, price decimal.Decimal, tick string, conservative bool) (decimal.Decimal, error) {
	if conservative {
		if tick == "" {
			return decimal.Zero, errors.New("polymarket: conservative budget requires tick size")
		}
		if err := validatePriceTicks(tick, tick); err != nil {
			return decimal.Zero, err
		}
		var err error
		price, err = positiveDecimal("tick size", tick)
		if err != nil {
			return decimal.Zero, err
		}
	}
	cost, err := fees.costPerShare(price)
	if err != nil {
		return decimal.Zero, err
	}
	if conservative && fees.Exponent.GreaterThan(decimal.NewFromInt(1)) {
		cost = price.Mul(decimal.NewFromInt(1).Add(fees.BuilderTakerRate).Add(fees.Rate))
	}
	principal, _ := budget.Mul(price).QuoRem(cost, 2)
	principal = decimal.Min(amount.Truncate(2), principal)
	spent := principal.Mul(cost).DivRound(price, 32)
	if principal.Add(fees.estimatedFees(principal, spent)).GreaterThan(budget) {
		principal = principal.Sub(decimal.New(1, -2))
	}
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

// MarketOrderPreview describes one snapshot. Check CanBuildExplicit before
// reusing Order as an explicit limit with no second fee adjustment.
type MarketOrderPreview struct {
	Order MarketOrderArgsV2
	// CanBuildExplicit means Order passes the explicit price and amount checks
	// at this snapshot's tick size. It does not predict fills or signing success.
	CanBuildExplicit bool
	// RequestedPrice walks the original amount without a budget cap. Empty
	// when raw depth is insufficient or invalid beyond the executable amount.
	RequestedPrice string
	// MakerAmount and TakerAmount are the unsigned, six-decimal wire integers.
	MakerAmount String
	TakerAmount String
	// MinOrderSize is the required book minimum in shares.
	MinOrderSize *Decimal
	// Partial indicates insufficient depth for the entire FAK amount.
	Partial bool
	// Only populated for a BUY with MaxSpend. For partial fills these
	// estimates cover visible liquidity only.
	EstimatedFees  *Decimal
	EstimatedTotal *Decimal
}

// EstimateMarketPrice returns only the executable depth price. Use
// PreviewMarketOrder to retain the principal when applying a BUY budget.
func (c *Client) EstimateMarketPrice(ctx context.Context, args *MarketOrderArgsV2, orderType OrderType) (string, error) {
	var preview MarketOrderPreview
	if err := c.PreviewMarketOrder(ctx, args, orderType, &preview); err != nil {
		return "", err
	}
	return preview.Order.Price, nil
}

// PreviewMarketOrder requests public depth without signing or submitting.
// Empty orderType selects FOK. An explicit price is never silently replaced.
// Rebuilding Order enforces explicit price protection and can still fail if
// the selected price cannot be represented safely or the market changes.
func (c *Client) PreviewMarketOrder(ctx context.Context, args *MarketOrderArgsV2, orderType OrderType, out *MarketOrderPreview) error {
	if out == nil {
		return ErrNilOutput
	}
	if args == nil || args.Price != "" {
		return errors.New("polymarket: estimation requires market order arguments without a price")
	}
	if orderType == "" {
		orderType = FOK
	}
	request := *args
	request.AutoPrice = true
	resolved, opts, err := NewOrderBuilder(c).resolveMarketOrder(ctx, request, orderType)
	if err != nil {
		return err
	}
	maker, taker, err := resolved.marketOrderAmounts(&opts)
	if err != nil {
		return err
	}
	book := resolved.depth
	preview := MarketOrderPreview{
		MakerAmount:  String(maker),
		TakerAmount:  String(taker),
		Partial:      book.quote.partial,
		MinOrderSize: (*Decimal)(book.MinOrderSize),
	}
	requested, err := positiveDecimal("amount", args.Amount)
	if err != nil {
		return err
	}
	raw, err := book.walk(args.Side, requested, orderType, decimal.Zero, nil)
	if err == nil {
		preview.RequestedPrice = raw.price
	}
	if opts.BuyFees != nil {
		preview.EstimatedFees = &Decimal{Decimal: book.quote.fees}
		preview.EstimatedTotal = &Decimal{Decimal: book.quote.total}
	}
	// Never export the automatic pricing flag that relaxes the BUY grid check.
	resolved.AutoPrice = false
	resolved.depth = nil
	preview.Order = resolved
	_, _, explicitErr := resolved.marketOrderAmounts(&opts)
	preview.CanBuildExplicit = explicitErr == nil
	*out = preview
	return nil
}

func (args *MarketOrderArgsV2) marketOrderAmounts(createOpts *CreateOrderOptions) (string, string, error) {
	priceRat, err := parseAndValidatePrice(args.Price, true)
	if err != nil {
		return "", "", err
	}
	tickRat, err := parseAndValidateTickSize(priceRat, args.Price, createOpts.TickSize)
	if err != nil {
		return "", "", err
	}

	amount := args.Amount
	if args.ConservativeBudget && args.MaxSpend == "" {
		return "", "", errors.New("polymarket: conservative budget requires maxSpend")
	}
	if args.MaxSpend != "" {
		if args.Side != Buy {
			return "", "", fmt.Errorf("polymarket: maxSpend is only valid for market BUY")
		}
		amount, err = createOpts.BuyFees.budgetedAmount(args, createOpts.TickSize)
		if err != nil {
			return "", "", err
		}
	}
	makerAmount, takerAmount, err := computeMarketOrderAmountsRat(priceRat, args.Price, amount, args.Side, tickRat, args.depth != nil)
	if err != nil {
		return "", "", err
	}

	if args.depth != nil {
		shares := makerAmount
		if args.Side == Buy {
			shares = takerAmount
		}
		units, err := decimal.NewFromString(shares)
		if err != nil {
			return "", "", err
		}
		minimum := (*Decimal)(args.depth.MinOrderSize)
		if units.Shift(-6).LessThan(minimum.Decimal) {
			return "", "", fmt.Errorf("polymarket: market order below min_order_size %s shares", minimum)
		}
	}
	return makerAmount, takerAmount, nil
}

func (b *OrderBuilder) resolveMarketOrder(ctx context.Context, args MarketOrderArgsV2, orderType OrderType) (MarketOrderArgsV2, CreateOrderOptions, error) {
	var opts CreateOrderOptions
	if orderType != FOK && orderType != FAK {
		return args, opts, errors.New("polymarket: expected FOK or FAK")
	}
	if args.Side != Buy && args.Side != Sell || args.TokenID == "" {
		return args, opts, errors.New("polymarket: market order requires a token and BUY or SELL")
	}
	if args.ConservativeBudget && args.MaxSpend == "" {
		return args, opts, errors.New("polymarket: conservative budget requires maxSpend")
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
		args.depth = &book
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
		if book.MinOrderSize == nil || !book.MinOrderSize.IsPositive() {
			return args, opts, errors.New("polymarket: missing or invalid min_order_size")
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
	if args.depth != nil {
		if args.ConservativeBudget {
			var err error
			amount, err = opts.BuyFees.principal(amount, budget, decimal.Zero, opts.TickSize, true)
			if err != nil {
				return args, opts, err
			}
		}
		levels := book.levels(args.Side)
		slices.SortFunc(levels, func(a, b depthLevel) int {
			if args.Side == Sell {
				return b.Price.Cmp(a.Price)
			}
			return a.Price.Cmp(b.Price)
		})
		quote, err := book.walk(args.Side, amount, orderType, budget, opts.BuyFees)
		if err != nil {
			return args, opts, err
		}
		// Rounding the aggregate fee can push a cent-sized principal just
		// past the budget. Rewalk once so the selected level also matches.
		if opts.BuyFees != nil && quote.total.GreaterThan(budget) {
			amount = quote.amount.Sub(decimal.New(1, -2))
			if !amount.IsPositive() {
				return args, opts, errors.New("polymarket: budgeted BUY amount rounds to zero")
			}
			quote, err = book.walk(args.Side, amount, orderType, budget, opts.BuyFees)
			if err != nil {
				return args, opts, err
			}
			if quote.total.GreaterThan(budget) {
				return args, opts, errors.New("polymarket: rounded total exceeds maxSpend")
			}
		}
		book.quote = quote
		args.Price = quote.price
		args.Amount = quote.amount.String()
		// The private copy already accounts for the cost of each consumed level.
		args.MaxSpend = ""
		args.ConservativeBudget = false
	}
	return args, opts, nil
}

// Decode the levels and fee inputs used for signing directly as decimals.
// Public market-data models keep their existing Float64 API.
type depthLevel struct {
	Price decimal.Decimal `json:"price"`
	Size  decimal.Decimal `json:"size"`
}

type depthQuote struct {
	price   string
	amount  decimal.Decimal
	partial bool
	fees    decimal.Decimal
	total   decimal.Decimal
}

type marketDepth struct {
	quote        depthQuote
	MinOrderSize *orderDecimal `json:"min_order_size"`
	Version      string        `json:"version,omitempty"`
	Market       string        `json:"market"`
	AssetID      String        `json:"asset_id"`
	TickSize     TickSize      `json:"tick_size"`
	NegRisk      *bool         `json:"neg_risk"`
	Asks         []depthLevel  `json:"asks"`
	Bids         []depthLevel  `json:"bids"`
}

func (book *marketDepth) levels(side Side) []depthLevel {
	if side == Sell {
		return book.Bids
	}
	return book.Asks
}

var errInsufficientDepth = errors.New("polymarket: insufficient market liquidity")

// walk assumes best prices first. Only the executable walk supplies fees.
func (book *marketDepth) walk(side Side, amount decimal.Decimal, orderType OrderType, budget decimal.Decimal, fees *MarketBuyFees) (depthQuote, error) {
	levels := book.levels(side)
	available, spent := decimal.Zero, decimal.Zero
	required := amount
	for _, level := range levels {
		if !level.Price.IsPositive() || !level.Price.LessThan(decimal.NewFromInt(1)) || !level.Size.IsPositive() {
			return depthQuote{}, errors.New("polymarket: invalid order book level")
		}
		if err := validatePriceTicks(level.Price.String(), string(book.TickSize)); err != nil {
			return depthQuote{}, err
		}
		quantity := level.Size
		if side == Buy {
			quantity = quantity.Mul(level.Price)
		}
		if fees != nil {
			cost, err := fees.costPerShare(level.Price)
			if err != nil {
				return depthQuote{}, err
			}
			// The prefix may contain fractions of a cent. Round only after
			// adding the affordable portion of the current level.
			numerator := available.Mul(cost).Add(budget.Sub(spent).Mul(level.Price))
			affordable, _ := numerator.QuoRem(cost, 2)
			required = decimal.Min(amount, affordable)
			if !required.IsPositive() {
				return depthQuote{}, errors.New("polymarket: budgeted BUY amount rounds to zero")
			}
			if available.Add(quantity).GreaterThanOrEqual(required) {
				// Include all cheaper levels, then only the final fraction needed.
				last := required.Sub(available).Mul(cost).DivRound(level.Price, 32)
				estimated := fees.estimatedFees(required, spent.Add(last))
				return depthQuote{price: level.Price.String(), amount: required, total: required.Add(estimated), fees: estimated}, nil
			}
			spent = spent.Add(level.Size.Mul(cost))
		}
		available = available.Add(quantity)
		if available.GreaterThanOrEqual(required) {
			return depthQuote{price: level.Price.String(), amount: required}, nil
		}
	}
	if orderType == FAK && len(levels) > 0 {
		quote := depthQuote{price: levels[len(levels)-1].Price.String(), amount: required, partial: true}
		if fees != nil {
			quote.fees = fees.estimatedFees(available, spent)
			quote.total = available.Add(quote.fees)
		}
		return quote, nil
	}
	return depthQuote{}, errInsufficientDepth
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
