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
	return computeOrderAmountsRat(p, price, size, side)
}

func computeOrderAmountsRat(p *big.Rat, priceRaw, size string, side Side) (makerAmount, takerAmount string, err error) {
	s, err := parseRat(size, "size")
	if err != nil {
		return "", "", err
	}

	if side != Buy && side != Sell {
		return "", "", fmt.Errorf("polymarket: invalid side %q", side)
	}
	if p.Sign() < 0 {
		return "", "", fmt.Errorf("polymarket: price must be >= 0, got %v", priceRaw)
	}
	if s.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: size must be > 0, got %v", size)
	}

	monetary := new(big.Rat).Mul(p, s)
	monetaryScaled := monetary.Mul(monetary, orderScaleRat)
	sizeScaled := new(big.Rat).Mul(s, orderScaleRat)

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
	sizeQuantum   *big.Int
	amountQuantum *big.Int
}

var (
	bigOne               = big.NewInt(1)
	quantumTenThousand   = big.NewInt(10_000)
	quantumThousand      = big.NewInt(1_000)
	quantumHundred       = big.NewInt(100)
	quantumTen           = big.NewInt(10)
	quantumOne           = big.NewInt(1)
	marketMakerQuantumBI = quantumTenThousand
	marketTakerQuantumBI = quantumHundred
	orderScaleRat        = big.NewRat(orderScale, 1)
	ratTickTenth         = big.NewRat(1, 10)
	ratTickCent          = big.NewRat(1, 100)
	ratTickHalf          = big.NewRat(5, 1000)
	ratTickQuart         = big.NewRat(25, 10000)
	ratTickMilli         = big.NewRat(1, 1000)
	ratTickTenthM        = big.NewRat(1, 10000)
)

func roundingConfigForTickRat(t *big.Rat) (limitRoundingConfig, bool) {
	if t == nil {
		return limitRoundingConfig{}, false
	}
	switch {
	case t.Cmp(ratTickTenth) == 0:
		return limitRoundingConfig{sizeQuantum: quantumTenThousand, amountQuantum: quantumThousand}, true // size 2dp, amount 3dp
	case t.Cmp(ratTickCent) == 0:
		return limitRoundingConfig{sizeQuantum: quantumTenThousand, amountQuantum: quantumHundred}, true // size 2dp, amount 4dp
	case t.Cmp(ratTickHalf) == 0:
		return limitRoundingConfig{sizeQuantum: quantumTenThousand, amountQuantum: quantumTen}, true // size 2dp, amount 5dp
	case t.Cmp(ratTickQuart) == 0:
		return limitRoundingConfig{sizeQuantum: quantumTenThousand, amountQuantum: quantumOne}, true // size 2dp, amount 6dp
	case t.Cmp(ratTickMilli) == 0:
		return limitRoundingConfig{sizeQuantum: quantumTenThousand, amountQuantum: quantumTen}, true // size 2dp, amount 5dp
	case t.Cmp(ratTickTenthM) == 0:
		return limitRoundingConfig{sizeQuantum: quantumTenThousand, amountQuantum: quantumOne}, true // size 2dp, amount 6dp
	default:
		return limitRoundingConfig{}, false
	}
}

func roundingConfigForTickSize(tickSize string) (limitRoundingConfig, bool) {
	if tickSize == "" {
		return limitRoundingConfig{}, false
	}
	t, err := parseRat(tickSize, "tickSize")
	if err != nil {
		return limitRoundingConfig{}, false
	}
	return roundingConfigForTickRat(t)
}

// computeLimitOrderAmounts converts limit-order price and size into makerAmount/takerAmount
// integers at 1e6 scale. When tickSize is one of Polymarket's standard tick sizes, size is
// quantized down to 2 decimals and monetary amount is quantized down according to Polymarket's
// official RoundingConfig (matching ts-sdk and clob-client-v2). When tickSize is empty, it
// falls back to computeOrderAmounts.
func computeLimitOrderAmounts(price, size string, side Side, tickSize string) (makerAmount, takerAmount string, err error) {
	p, err := parseRat(price, "price")
	if err != nil {
		return "", "", err
	}
	var tickRat *big.Rat
	if tickSize != "" {
		if t, parseErr := parseRat(tickSize, "tickSize"); parseErr == nil {
			tickRat = t
		}
	}
	return computeLimitOrderAmountsRat(p, price, size, side, tickRat)
}

func computeLimitOrderAmountsRat(p *big.Rat, priceRaw, size string, side Side, tickRat *big.Rat) (makerAmount, takerAmount string, err error) {
	cfg, ok := roundingConfigForTickRat(tickRat)
	if !ok {
		return computeOrderAmountsRat(p, priceRaw, size, side)
	}
	s, err := parseRat(size, "size")
	if err != nil {
		return "", "", err
	}
	if side != Buy && side != Sell {
		return "", "", fmt.Errorf("polymarket: invalid side %q", side)
	}
	if p.Sign() < 0 {
		return "", "", fmt.Errorf("polymarket: price must be >= 0, got %v", priceRaw)
	}
	if s.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: size must be > 0, got %v", size)
	}

	sizeScaled := new(big.Rat).Mul(s, orderScaleRat)
	sizeInt := truncRatToQuantumBI(sizeScaled, cfg.sizeQuantum)
	actualSize := new(big.Rat).Quo(new(big.Rat).SetInt(sizeInt), orderScaleRat)

	monetaryScaled := actualSize.Mul(actualSize, p)
	monetaryScaled.Mul(monetaryScaled, orderScaleRat)
	amountInt := truncRatToQuantumBI(monetaryScaled, cfg.amountQuantum)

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
// Without a tick we ceil the takerAmount so the implied execution price never worsens the user's worstPrice,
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
	return computeMarketOrderAmountsRat(p, price, amount, side, nil, false)
}

func computeMarketOrderAmountsRat(p *big.Rat, priceRaw, amount string, side Side, tick *big.Rat, bookPrice bool) (makerAmount, takerAmount string, err error) {
	a, err := parseRat(amount, "amount")
	if err != nil {
		return "", "", err
	}

	if side != Buy && side != Sell {
		return "", "", fmt.Errorf("polymarket: invalid side %q", side)
	}
	if p.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: market order price must be > 0, got %v", priceRaw)
	}
	if a.Sign() <= 0 {
		return "", "", fmt.Errorf("polymarket: market order amount must be > 0, got %v", amount)
	}

	amtScaled := new(big.Rat).Mul(a, orderScaleRat)
	makerInt := truncRatToQuantumBI(amtScaled, marketMakerQuantumBI)
	actualMakerAmount := new(big.Rat).Quo(new(big.Rat).SetInt(makerInt), orderScaleRat)

	if side == Buy {
		// makerAmount = USDC (floor), takerAmount = USDC / price
		takerScaled := actualMakerAmount.Quo(actualMakerAmount, p)
		takerScaled.Mul(takerScaled, orderScaleRat)
		if cfg, ok := roundingConfigForTickRat(tick); ok {
			// Round shares down to reach the selected ask. Only an explicit
			// maximum must also exclude the next ask on the finest tick grid.
			shares := truncRatToQuantumBI(takerScaled, cfg.amountQuantum)
			if shares.Sign() == 0 {
				return "", "", fmt.Errorf("polymarket: BUY shares round to zero")
			}
			if !bookPrice {
				nextPrice := new(big.Rat).Add(p, ratTickTenthM)
				nextCost := new(big.Rat).Mul(nextPrice, new(big.Rat).SetInt(shares))
				if nextCost.Cmp(new(big.Rat).SetInt(makerInt)) <= 0 {
					return "", "", fmt.Errorf("polymarket: cannot preserve BUY price limit at this amount and tick size")
				}
			}
			return makerInt.String(), shares.String(), nil
		}
		return makerInt.String(), ceilRatToQuantumBI(takerScaled, marketTakerQuantumBI).String(), nil
	}
	// SELL uses the actual shares offered. Round proceeds up only when
	// required by the tick's amount precision, never below the price floor.
	quantum := marketTakerQuantumBI
	if cfg, ok := roundingConfigForTickRat(tick); ok {
		quantum = cfg.amountQuantum
	}
	takerScaled := actualMakerAmount.Mul(actualMakerAmount, p)
	takerScaled.Mul(takerScaled, orderScaleRat)
	return makerInt.String(), ceilRatToQuantumBI(takerScaled, quantum).String(), nil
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
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	if rem.Sign() > 0 {
		q.Add(q, bigOne)
	}
	return q
}

func truncRatToQuantumBI(r *big.Rat, q *big.Int) *big.Int {
	value := truncRat(r)
	return value.Div(value, q).Mul(value, q)
}

func ceilRatToQuantumBI(r *big.Rat, q *big.Int) *big.Int {
	value := ceilRat(r)
	rem := new(big.Int).Mod(value, q)
	if rem.Sign() == 0 {
		return value
	}
	return value.Add(value, new(big.Int).Sub(q, rem))
}
