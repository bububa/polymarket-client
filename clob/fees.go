package clob

import (
	"errors"
	"math"
)

const (
	// BuilderFeesBpsDivisor converts builder fee basis points to a decimal fraction.
	BuilderFeesBpsDivisor = 10000.0
	minFeeSlippagePct     = 1.0
	maxFeeSlippagePct     = 100.0
)

// ValidateFeeSlippage validates that feeSlippage is either 0 or between 1 and 100 (inclusive),
// matching official clob-client-v2/src/fees/index.ts.
func ValidateFeeSlippage(feeSlippage float64) error {
	if math.IsNaN(feeSlippage) || math.IsInf(feeSlippage, 0) ||
		feeSlippage < 0 || feeSlippage > maxFeeSlippagePct ||
		(feeSlippage > 0 && feeSlippage < minFeeSlippagePct) {
		return errors.New("polymarket: feeSlippage must be 0 or a percentage between 1 and 100")
	}
	return nil
}

// AdjustBuyAmountForFees reduces a BUY order's USDC spend amount so that amount + platformFee + builderFee
// fits within userUSDCBalance, matching official clob-client-v2/src/fees/index.ts.
func AdjustBuyAmountForFees(
	amount float64,
	price float64,
	userUSDCBalance float64,
	feeRate float64,
	feeExponent float64,
	builderTakerFeeRate float64,
	feeSlippage float64,
) (float64, error) {
	if err := ValidateFeeSlippage(feeSlippage); err != nil {
		return 0, err
	}
	if price <= 0 || price >= 1 {
		return 0, errors.New("polymarket: price must be between 0 and 1 exclusive")
	}
	platformFeeRate := feeRate * math.Pow(price*(1-price), feeExponent)
	effectivePlatformFeeRate := platformFeeRate * (1 + feeSlippage/100)
	feeBaseAmount := math.Min(amount, userUSDCBalance)
	platformFee := (feeBaseAmount / price) * effectivePlatformFeeRate
	builderFee := feeBaseAmount * builderTakerFeeRate
	totalCost := amount + platformFee + builderFee

	if userUSDCBalance <= totalCost {
		return math.Max(userUSDCBalance-platformFee-builderFee, 0), nil
	}
	return amount, nil
}
