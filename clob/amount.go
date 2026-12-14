package clob

import (
	"fmt"
	"math/big"
)

const orderScale = 1_000_000
const (
	marketMakerQuantum = 10_000 // 0.01 at 1e6 scale.
	marketTakerQuantum = 100    // 0.0001 at 1e6 scale.
)

// computeOrderAmounts converts price and size into makerAmount/takerAmount strings
// at 6-decimal precision (Polymarket CLOB integer format).
//
// BUY:  makerAmount = floor(price x size x 1e6)  (USDC offered)
//
//	takerAmount = floor(size x 1e6)              (tokens wanted)
//	Invariant: makerAmount / takerAmount <= limit price
//
// SELL: makerAmount = floor(size x 1e6)          (tokens offered)
//
//	takerAmount = ceil(price x size x 1e6)       (USDC wanted)
//	Invariant: takerAmount / makerAmount >= limit price
func computeOrderAmounts(price, size string, side Side) (makerAmount, takerAmount string, err error) {
	p, err := parseRat(price, "price")
	if err != nil {
		return "", "", err
	}
	s, err := parseRat(size, "size")
	if err != nil {
		return "", "", err
	}

	if side != Buy && side != Sell {
		return "", "", fmt.Errorf("polymarket: invalid side %q", side)
	}
	if p.Sign() < 0 {
		return "", "", fmt.Errorf("polymarket: price must be >= 0, got %v", price)
	}
	if s.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: size must be > 0, got %v", size)
	}

	monetary := new(big.Rat).Mul(p, s)
	scale := new(big.Int).SetInt64(orderScale)

	monetaryScaled := new(big.Rat).Mul(monetary, new(big.Rat).SetInt(scale))
	sizeScaled := new(big.Rat).Mul(s, new(big.Rat).SetInt(scale))

	makerInt := truncRat(monetaryScaled)
	takerInt := truncRat(sizeScaled)

	if side == Buy {
		return makerInt.String(), takerInt.String(), nil
	}
	// SELL: makerAmount = shares (floor), takerAmount = USDC (ceil → protects limit price)
	takerAmountInt := ceilRat(monetaryScaled)
	return takerInt.String(), takerAmountInt.String(), nil
}

type limitRoundingConfig struct {
	sizeQuantum   int64
	amountQuantum int64
}

func roundingConfigForTickSize(tickSize string) (limitRoundingConfig, bool) {
	if tickSize == "" {
		return limitRoundingConfig{}, false
	}
	t, err := parseRat(tickSize, "tickSize")
	if err != nil {
		return limitRoundingConfig{}, false
	}
	switch {
	case t.Cmp(big.NewRat(1, 10)) == 0:
		return limitRoundingConfig{sizeQuantum: 10_000, amountQuantum: 1_000}, true // size 2dp, amount 3dp
	case t.Cmp(big.NewRat(1, 100)) == 0:
		return limitRoundingConfig{sizeQuantum: 10_000, amountQuantum: 100}, true // size 2dp, amount 4dp
	case t.Cmp(big.NewRat(5, 1000)) == 0:
		return limitRoundingConfig{sizeQuantum: 10_000, amountQuantum: 10}, true // size 2dp, amount 5dp
	case t.Cmp(big.NewRat(25, 10000)) == 0:
		return limitRoundingConfig{sizeQuantum: 10_000, amountQuantum: 1}, true // size 2dp, amount 6dp
	case t.Cmp(big.NewRat(1, 1000)) == 0:
		return limitRoundingConfig{sizeQuantum: 10_000, amountQuantum: 10}, true // size 2dp, amount 5dp
	case t.Cmp(big.NewRat(1, 10000)) == 0:
		return limitRoundingConfig{sizeQuantum: 10_000, amountQuantum: 1}, true // size 2dp, amount 6dp
	default:
		return limitRoundingConfig{}, false
	}
}

// computeLimitOrderAmounts converts limit-order price and size into makerAmount/takerAmount
// integers at 1e6 scale. When tickSize is one of Polymarket's standard tick sizes, size is
// quantized down to 2 decimals and monetary amount is quantized down according to Polymarket's
// official RoundingConfig (matching ts-sdk and clob-client-v2). When tickSize is empty, it
// falls back to computeOrderAmounts.
func computeLimitOrderAmounts(price, size string, side Side, tickSize string) (makerAmount, takerAmount string, err error) {
	cfg, ok := roundingConfigForTickSize(tickSize)
	if !ok {
		return computeOrderAmounts(price, size, side)
	}
	p, err := parseRat(price, "price")
	if err != nil {
		return "", "", err
	}
	s, err := parseRat(size, "size")
	if err != nil {
		return "", "", err
	}
	if side != Buy && side != Sell {
		return "", "", fmt.Errorf("polymarket: invalid side %q", side)
	}
	if p.Sign() < 0 {
		return "", "", fmt.Errorf("polymarket: price must be >= 0, got %v", price)
	}
	if s.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: size must be > 0, got %v", size)
	}

	scaleRat := big.NewRat(orderScale, 1)
	sizeScaled := new(big.Rat).Mul(s, scaleRat)
	sizeInt := truncRatToQuantum(sizeScaled, cfg.sizeQuantum)
	actualSize := new(big.Rat).Quo(new(big.Rat).SetInt(sizeInt), scaleRat)

	monetaryScaled := new(big.Rat).Mul(new(big.Rat).Mul(actualSize, p), scaleRat)
	amountInt := truncRatToQuantum(monetaryScaled, cfg.amountQuantum)

	if side == Buy {
		return amountInt.String(), sizeInt.String(), nil
	}
	return sizeInt.String(), amountInt.String(), nil
}

// computeMarketOrderAmounts computes makerAmount/takerAmount for FOK/FAK market orders.
//
// BUY market order: amount is USDC (pUSD) the user wants to spend.
//
//	makerAmount = floor(amount x 1e6 to 2 decimals)        (USDC offered)
//	takerAmount = ceil(amount / price x 1e6 to 4 decimals) (tokens wanted at worstPrice)
//
// SELL market order: amount is shares the user wants to sell.
//
//	makerAmount = floor(amount x 1e6 to 2 decimals)       (tokens offered)
//	takerAmount = ceil(amount x price x 1e6 to 4 decimals) (USDC wanted)
//
// We ceil the takerAmount so the implied execution price never worsens the user's worstPrice,
// while matching CLOB market-order precision requirements.
//
// py-clob-client-v2 rounds market order amounts using its v2 builder rules.
// This Go client keeps a more conservative worst-price protection for market orders,
// which may produce slightly larger takerAmount for BUY or different takerAmount for SELL.
// As a result, market order signatures are not expected to match py-clob-client-v2
// golden vectors byte-for-byte.
func computeMarketOrderAmounts(price, amount string, side Side) (makerAmount, takerAmount string, err error) {
	p, err := parseRat(price, "price")
	if err != nil {
		return "", "", err
	}
	a, err := parseRat(amount, "amount")
	if err != nil {
		return "", "", err
	}

	if side != Buy && side != Sell {
		return "", "", fmt.Errorf("polymarket: invalid side %q", side)
	}
	if p.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: market order price must be > 0, got %v", price)
	}
	if a.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: market order amount must be > 0, got %v", amount)
	}

	scale := new(big.Int).SetInt64(orderScale)
	amtScaled := new(big.Rat).Mul(a, new(big.Rat).SetInt(scale))

	if side == Buy {
		// makerAmount = USDC (floor), takerAmount = USDC / price (ceil → protects worst price)
		makerInt := truncRatToQuantum(amtScaled, marketMakerQuantum)
		actualMakerAmount := new(big.Rat).Quo(new(big.Rat).SetInt(makerInt), new(big.Rat).SetInt(scale))
		takerAmt := new(big.Rat).Quo(actualMakerAmount, p)
		takerScaled := new(big.Rat).Mul(takerAmt, new(big.Rat).SetInt(scale))
		return makerInt.String(), ceilRatToQuantum(takerScaled, marketTakerQuantum).String(), nil
	}
	// seller: makerAmount = shares (floor), takerAmount = shares x price (ceil → protects worst price)
	makerInt := truncRatToQuantum(amtScaled, marketMakerQuantum)
	actualMakerAmount := new(big.Rat).Quo(new(big.Rat).SetInt(makerInt), new(big.Rat).SetInt(scale))
	takerAmt := new(big.Rat).Mul(actualMakerAmount, p)
	takerScaled := new(big.Rat).Mul(takerAmt, new(big.Rat).SetInt(scale))
	return makerInt.String(), ceilRatToQuantum(takerScaled, marketTakerQuantum).String(), nil
}

func parseRat(s, name string) (*big.Rat, error) {
	r := new(big.Rat)
	if _, ok := r.SetString(s); !ok {
		return nil, fmt.Errorf("polymarket: invalid %s %q", name, s)
	}
	return r, nil
}

func truncRat(r *big.Rat) *big.Int {
	return new(big.Int).Div(r.Num(), r.Denom())
}

func ceilRat(r *big.Rat) *big.Int {
	num := r.Num()
	den := r.Denom()
	q := new(big.Int).Div(num, den)
	rem := new(big.Int).Mod(num, den)
	if rem.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

func truncRatToQuantum(r *big.Rat, quantum int64) *big.Int {
	value := truncRat(r)
	q := big.NewInt(quantum)
	return value.Div(value, q).Mul(value, q)
}

func ceilRatToQuantum(r *big.Rat, quantum int64) *big.Int {
	value := ceilRat(r)
	q := big.NewInt(quantum)
	rem := new(big.Int).Mod(value, q)
	if rem.Sign() == 0 {
		return value
	}
	return value.Add(value, new(big.Int).Sub(q, rem))
}
