package clob

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
)

type OrderArgsV2 struct {
	TokenID       string
	Price         string
	Size          string
	Side          Side
	Expiration    string
	SignatureType *SignatureType

	// Maker is the wallet address that owns/funds the order.
	//
	// EOA:
	//   Maker may be empty, or equal to signer address.
	//
	// POLY_PROXY / POLY_GNOSIS_SAFE:
	//   Maker should be the funder/proxy/safe address associated with the API key.
	//
	// POLY_1271:
	//   Maker must be the deposit wallet address. BuildOrder sets order.Signer to
	//   the same deposit wallet address before signing.
	Maker string

	BuilderCode string
	Metadata    string
}

type MarketOrderArgsV2 struct {
	// AutoPrice opts into book pricing for ForToken methods only when Price is empty.
	// Explicit prices always take precedence. Offline builds require Price.
	AutoPrice      bool
	priceEstimated bool // Only set on a private copy after reading the book.
	// BUY: max price you're willing to pay. SELL: min price you'll accept.
	Price   string
	TokenID string
	Amount  string // BUY: USDC (pUSD) to spend, SELL: shares to sell
	// MaxSpend estimates a BUY budget including platform and builder fees.
	// Leave empty to use Amount directly.
	MaxSpend      string
	Side          Side
	SignatureType *SignatureType

	// Maker is the wallet address that owns/funds the order.
	//
	// EOA:
	//   Maker may be empty, or equal to signer address.
	//
	// POLY_PROXY / POLY_GNOSIS_SAFE:
	//   Maker should be the funder/proxy/safe address associated with the API key.
	//
	// POLY_1271:
	//   Maker must be the deposit wallet address. BuildMarketOrder sets
	//   order.Signer to the same deposit wallet address before signing.
	Maker string

	BuilderCode string
	Metadata    string
}

type CreateOrderOptions struct {
	// BuyFees is required for offline market BUYs with MaxSpend.
	// Supply a zero-valued schedule for a verified fee-free market.
	BuyFees *MarketBuyFees
	// TickSize is the market's minimum price increment (e.g. "0.01").
	// If empty, tick alignment validation is skipped.
	// Use BuildOrderForToken to fetch this automatically from the CLOB API.
	TickSize string
	// NegRisk selects NegRisk CTF Exchange for CTF v1 markets.
	NegRisk bool
	// ProtocolV2 forces ExchangeV3. Structured V2 position IDs select it automatically.
	ProtocolV2 bool
	// SessionSigner wraps Deposit Wallet POLY_1271 signatures in the Session Signer ERC-6492 envelope.
	SessionSigner bool
}

func (opts *CreateOrderOptions) usesProtocolV2(tokenID string) bool {
	return (opts != nil && opts.ProtocolV2) || IsV2PositionID(tokenID)
}

// PostOrderOptions specifies optional submission flags for POST /order.
type PostOrderOptions struct {
	// PostOnly ensures the order rests on the book instead of matching immediately.
	// Only supported for GTC and GTD orders.
	PostOnly *bool
	// DeferExec defers order execution for later processing.
	DeferExec *bool
}

type OrderBuilderOption func(*OrderBuilder)

// WithOrderBuilderSessionSigner sets the default SessionSigner flag used by OrderBuilder
// methods, including *ForToken helpers that auto-fetch market options.
func WithOrderBuilderSessionSigner(enabled bool) OrderBuilderOption {
	return func(b *OrderBuilder) { b.sessionSigner = enabled }
}

type OrderBuilder struct {
	client        *Client
	sessionSigner bool
}

func NewOrderBuilder(client *Client, opts ...OrderBuilderOption) *OrderBuilder {
	b := &OrderBuilder{client: client}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	return b
}

// BuildOrder constructs and signs a V2 order from human-readable arguments into out.
//
// Validations performed:
//   - price range (0 < price < 1 for limit orders)
//   - tickSize alignment (only if opts.TickSize is non-empty)
//   - BuilderCode and Metadata format (must be valid bytes32 hex or empty)
//
// BuildOrder only constructs, validates, and signs orders.
// It does not check balance, allowance, or reserved open order capacity.
func (b *OrderBuilder) BuildOrder(args *OrderArgsV2, opts *CreateOrderOptions, out *SignedOrder) error {
	if args == nil {
		return fmt.Errorf("polymarket: order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	var createOpts CreateOrderOptions
	if opts != nil {
		createOpts = *opts
	}
	priceRat, err := parseAndValidatePrice(args.Price, false)
	if err != nil {
		return err
	}
	tickRat, err := parseAndValidateTickSize(priceRat, args.Price, createOpts.TickSize)
	if err != nil {
		return err
	}

	makerAmount, takerAmount, err := computeLimitOrderAmountsRat(priceRat, args.Price, args.Size, args.Side, tickRat)
	if err != nil {
		return err
	}

	*out = SignedOrder{
		TokenID:       String(args.TokenID),
		MakerAmount:   String(makerAmount),
		TakerAmount:   String(takerAmount),
		Side:          args.Side,
		SignatureType: b.client.ResolveSignatureType(args.SignatureType),
		Maker:         args.Maker,
		Builder:       args.BuilderCode,
		Metadata:      args.Metadata,
		Expiration:    String("0"),
	}

	if args.Expiration != "" {
		out.Expiration = String(args.Expiration)
	}

	applyOrderBuilderSignatureShape(out)

	return b.client.SignOrder(out,
		WithSignOrderNegRisk(createOpts.NegRisk),
		WithSignOrderProtocolV2(createOpts.usesProtocolV2(args.TokenID)),
		WithSignOrderSessionSigner(createOpts.SessionSigner || b.sessionSigner),
	)
}

func (b *OrderBuilder) BuildMarketOrder(args *MarketOrderArgsV2, opts *CreateOrderOptions, out *SignedOrder) error {
	if args == nil {
		return fmt.Errorf("polymarket: market order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	var createOpts CreateOrderOptions
	if opts != nil {
		createOpts = *opts
	}
	priceRat, err := parseAndValidatePrice(args.Price, true)
	if err != nil {
		return err
	}
	tickRat, err := parseAndValidateTickSize(priceRat, args.Price, createOpts.TickSize)
	if err != nil {
		return err
	}

	amount := args.Amount
	if args.MaxSpend != "" {
		if args.Side != Buy {
			return fmt.Errorf("polymarket: maxSpend is only valid for market BUY")
		}
		amount, err = createOpts.BuyFees.budgetedAmount(args)
		if err != nil {
			return err
		}
	}
	makerAmount, takerAmount, err := computeMarketOrderAmountsRat(priceRat, args.Price, amount, args.Side, tickRat, args.priceEstimated)
	if err != nil {
		return err
	}

	*out = SignedOrder{
		TokenID:       String(args.TokenID),
		MakerAmount:   String(makerAmount),
		TakerAmount:   String(takerAmount),
		Side:          args.Side,
		SignatureType: b.client.ResolveSignatureType(args.SignatureType),
		Maker:         args.Maker,
		Expiration:    String("0"),
		Builder:       args.BuilderCode,
		Metadata:      args.Metadata,
	}

	applyOrderBuilderSignatureShape(out)

	return b.client.SignOrder(out,
		WithSignOrderNegRisk(createOpts.NegRisk),
		WithSignOrderProtocolV2(createOpts.usesProtocolV2(args.TokenID)),
		WithSignOrderSessionSigner(createOpts.SessionSigner || b.sessionSigner),
	)
}

func (b *OrderBuilder) CreateAndPostOrder(ctx context.Context, args *OrderArgsV2, opts *CreateOrderOptions, orderType OrderType, postOpts *PostOrderOptions, out *PostOrderResponse) error {
	if args == nil {
		return fmt.Errorf("polymarket: order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	var postOnly, deferExec *bool
	if postOpts != nil {
		postOnly = postOpts.PostOnly
		deferExec = postOpts.DeferExec
	}
	if err := validatePostOnly(orderType, postOnly); err != nil {
		return err
	}
	if err := validateExpirationString(orderType, args.Expiration, time.Now); err != nil {
		return err
	}
	var order SignedOrder
	if err := b.BuildOrder(args, opts, &order); err != nil {
		return err
	}
	cred := b.client.Credentials()
	if cred == nil {
		return fmt.Errorf("polymarket: credentials is required to post order")
	}
	owner := cred.Key
	if owner == "" {
		return fmt.Errorf("polymarket: credentials key is required to post order")
	}

	req := PostOrderRequest{
		Order:     order,
		Owner:     owner,
		OrderType: orderType,
		DeferExec: deferExec,
		PostOnly:  postOnly,
	}
	return b.client.PostOrder(ctx, &req, out)
}

func (b *OrderBuilder) CreateAndPostMarketOrder(ctx context.Context, args *MarketOrderArgsV2, opts *CreateOrderOptions, orderType OrderType, postOpts *PostOrderOptions, out *PostOrderResponse) error {
	if args == nil {
		return fmt.Errorf("polymarket: market order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if orderType != FOK && orderType != FAK {
		return fmt.Errorf("polymarket: market order type must be FOK or FAK, got %s", orderType)
	}
	var postOnly, deferExec *bool
	if postOpts != nil {
		postOnly = postOpts.PostOnly
		deferExec = postOpts.DeferExec
	}
	if err := validatePostOnly(orderType, postOnly); err != nil {
		return err
	}
	var order SignedOrder
	if err := b.BuildMarketOrder(args, opts, &order); err != nil {
		return err
	}
	cred := b.client.Credentials()
	if cred == nil {
		return fmt.Errorf("polymarket: credentials is required to post order")
	}
	owner := cred.Key
	if owner == "" {
		return fmt.Errorf("polymarket: credentials key is required to post order")
	}

	req := PostOrderRequest{
		Order:     order,
		Owner:     owner,
		OrderType: orderType,
		DeferExec: deferExec,
		PostOnly:  postOnly,
	}
	return b.client.PostOrder(ctx, &req, out)
}

var v2ReservedBitsMask = new(big.Int).Lsh(
	new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1)),
	40,
)

// IsV2PositionID classifies whether a decimal uint256 asset identifier belongs
// to the Protocol V2 position-ID namespace based on its reserved bits
// ((id & (((1<<64)-1) << 40)) == 0), matching official Polymarket ts-sdk.
func IsV2PositionID(assetID string) bool {
	n, ok := new(big.Int).SetString(strings.TrimSpace(assetID), 10)
	if !ok || n.Sign() < 0 || n.BitLen() > 256 {
		return false
	}
	return new(big.Int).And(n, v2ReservedBitsMask).Sign() == 0
}

type GetMarketOptionsResponse struct {
	TickSize   string
	NegRisk    bool
	ProtocolV2 bool
}

func (b *OrderBuilder) GetMarketOptions(ctx context.Context, tokenID string, out *GetMarketOptionsResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	var tick TickSizeResponse
	if err := b.client.GetTickSizeByTokenID(ctx, tokenID, &tick); err != nil {
		return fmt.Errorf("polymarket: get tick size: %w", err)
	}
	if IsV2PositionID(tokenID) {
		*out = GetMarketOptionsResponse{
			TickSize:   string(tick.MinimumTickSize),
			NegRisk:    false,
			ProtocolV2: true,
		}
		return nil
	}
	var neg NegRiskResponse
	if err := b.client.GetNegRisk(ctx, tokenID, &neg); err != nil {
		return fmt.Errorf("polymarket: get neg risk: %w", err)
	}
	*out = GetMarketOptionsResponse{
		TickSize:   string(tick.MinimumTickSize),
		NegRisk:    neg.NegRisk,
		ProtocolV2: false,
	}
	return nil
}

func (b *OrderBuilder) BuildOrderForToken(ctx context.Context, args *OrderArgsV2, out *SignedOrder) error {
	if args == nil {
		return fmt.Errorf("polymarket: order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	var opts GetMarketOptionsResponse
	if err := b.GetMarketOptions(ctx, args.TokenID, &opts); err != nil {
		return err
	}
	return b.BuildOrder(args, &CreateOrderOptions{
		TickSize:      opts.TickSize,
		NegRisk:       opts.NegRisk,
		ProtocolV2:    opts.ProtocolV2,
		SessionSigner: b.sessionSigner,
	}, out)
}

// BuildMarketOrderForToken uses FOK depth when AutoPrice is enabled.
func (b *OrderBuilder) BuildMarketOrderForToken(ctx context.Context, args *MarketOrderArgsV2, out *SignedOrder) error {
	return b.BuildMarketOrderForTokenWithType(ctx, args, FOK, out)
}

// BuildMarketOrderForTokenWithType selects FAK or FOK depth without submitting the order.
func (b *OrderBuilder) BuildMarketOrderForTokenWithType(ctx context.Context, args *MarketOrderArgsV2, orderType OrderType, out *SignedOrder) error {
	if args == nil {
		return fmt.Errorf("polymarket: market order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	resolved, opts, err := b.resolveMarketOrder(ctx, *args, orderType)
	if err != nil {
		return err
	}
	return b.BuildMarketOrder(&resolved, &opts, out)
}

// CreateAndPostOrderForToken auto-fetches market options, builds, signs, and posts.
func (b *OrderBuilder) CreateAndPostOrderForToken(ctx context.Context, args *OrderArgsV2, orderType OrderType, postOpts *PostOrderOptions, out *PostOrderResponse) error {
	if args == nil {
		return fmt.Errorf("polymarket: order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	var opts GetMarketOptionsResponse
	if err := b.GetMarketOptions(ctx, args.TokenID, &opts); err != nil {
		return err
	}
	return b.CreateAndPostOrder(ctx, args, &CreateOrderOptions{
		TickSize:      opts.TickSize,
		NegRisk:       opts.NegRisk,
		ProtocolV2:    opts.ProtocolV2,
		SessionSigner: b.sessionSigner,
	}, orderType, postOpts, out)
}

// CreateAndPostMarketOrderForToken auto-fetches market options, builds, signs, and posts a market order.
func (b *OrderBuilder) CreateAndPostMarketOrderForToken(ctx context.Context, args *MarketOrderArgsV2, orderType OrderType, postOpts *PostOrderOptions, out *PostOrderResponse) error {
	if args == nil {
		return fmt.Errorf("polymarket: market order args are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	resolved, opts, err := b.resolveMarketOrder(ctx, *args, orderType)
	if err != nil {
		return err
	}
	return b.CreateAndPostMarketOrder(ctx, &resolved, &opts, orderType, postOpts, out)
}

func validatePostOnly(orderType OrderType, postOnly *bool) error {
	if postOnly != nil && *postOnly && (orderType == FOK || orderType == FAK) {
		return fmt.Errorf("polymarket: postOnly is not compatible with %s; use GTC or GTD", orderType)
	}
	return nil
}

// validateExpiration checks GTD and non-GTD expiration locally to reduce INVALID_ORDER_EXPIRATION rejections.
func validateExpiration(orderType OrderType, order *SignedOrder, nowFn func() time.Time) error {
	if order == nil {
		return nil
	}
	return validateExpirationString(orderType, order.Expiration.String(), nowFn)
}

func validateExpirationString(orderType OrderType, rawExp string, nowFn func() time.Time) error {
	exp := strings.TrimSpace(rawExp)
	if orderType == GTD {
		if exp == "" || exp == "0" {
			return fmt.Errorf("polymarket: GTD orders require a non-zero expiration")
		}
		expInt, err := strconv.ParseInt(exp, 10, 64)
		if err != nil {
			return fmt.Errorf("polymarket: GTD expiration must be a numeric Unix timestamp: %w", err)
		}
		if expInt <= 0 {
			return fmt.Errorf("polymarket: GTD expiration must be a positive Unix timestamp")
		}
		threshold := nowFn().Unix() + MinGTDExpirationSeconds
		if expInt < threshold {
			return fmt.Errorf("polymarket: GTD expiration must be at least %d seconds in the future (got %d, need >= %d)", MinGTDExpirationSeconds, expInt, threshold)
		}
		return nil
	}
	if exp != "" && exp != "0" {
		return fmt.Errorf("polymarket: non-GTD order (%s) must not set a non-zero expiration (got %q)", orderType, exp)
	}
	return nil
}

// parseAndValidatePrice parses price once into *big.Rat and checks that it is in range.
// limitOrder (allowOne=false): 0 < price < 1
// marketOrder (allowOne=true): 0 < price <= 1
func parseAndValidatePrice(price string, allowOne bool) (*big.Rat, error) {
	if price == "" {
		return nil, fmt.Errorf("polymarket: price must not be empty")
	}
	pr, err := parseRat(price, "price")
	if err != nil {
		return nil, err
	}
	if pr.Sign() <= 0 {
		return nil, fmt.Errorf("polymarket: price must be > 0, got %s", price)
	}
	cmp := pr.Cmp(ratOne)
	if cmp >= 0 && !allowOne {
		return nil, fmt.Errorf("polymarket: price must be < 1 for limit orders, got %s", price)
	}
	if cmp > 0 {
		return nil, fmt.Errorf("polymarket: price must be <= 1, got %s", price)
	}
	return pr, nil
}

// validatePriceRange checks that the price is in a valid range for Polymarket binary tokens.
// limitOrder: 0 < price < 1
// marketOrder: 0 < price <= 1 (1.00 is allowed as worstPrice)
func validatePriceRange(price string, allowOne bool) error {
	_, err := parseAndValidatePrice(price, allowOne)
	return err
}

func applyOrderBuilderSignatureShape(order *SignedOrder) {
	if order == nil {
		return
	}
	if order.SignatureType == SignatureTypePoly1271 && order.Maker != "" && order.Signer == "" {
		order.Signer = order.Maker
	}
}
