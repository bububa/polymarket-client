package clob

import (
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

var ratOne = big.NewRat(1, 1)

// validatePriceTicks checks that price is an exact multiple of the given tick size.
// An empty manual tick skips validation. Other values must be supported ticks.
func validatePriceTicks(price, tickSize string) error {
	if tickSize == "" || price == "" {
		return nil
	}
	p, err := parseRat(price, "price")
	if err != nil {
		return err
	}
	_, err = parseAndValidateTickSize(p, price, tickSize)
	return err
}

func parseAndValidateTickSize(p *big.Rat, priceRaw, tickSize string) (*big.Rat, error) {
	if tickSize == "" || p == nil {
		return nil, nil
	}
	t, err := parseRat(tickSize, "tickSize")
	if err != nil {
		return nil, err
	}
	if t.Sign() <= 0 {
		return nil, fmt.Errorf("polymarket: tickSize must be positive, got %q", tickSize)
	}
	if _, ok := roundingConfigForTickRat(t); !ok {
		return nil, fmt.Errorf("polymarket: unsupported tickSize %q", tickSize)
	}
	maxPrice := new(big.Rat).Sub(ratOne, t)
	if p.Cmp(t) < 0 || p.Cmp(maxPrice) > 0 {
		return nil, fmt.Errorf("polymarket: price %q must be between %s and %s for tick size %q", priceRaw, t.FloatString(4), maxPrice.FloatString(4), tickSize)
	}
	if !isExactMultiple(p, t) {
		return nil, fmt.Errorf("polymarket: price %q is not aligned to tick size %q", priceRaw, tickSize)
	}
	return t, nil
}

func isExactMultiple(p, t *big.Rat) bool {
	div := new(big.Rat).Quo(p, t)
	return div.IsInt()
}

// ValidateBytes32Hex checks that v is empty or a valid 0x-prefixed bytes32 hex string.
func ValidateBytes32Hex(name, v string) error {
	if v == "" {
		return nil
	}
	if !strings.HasPrefix(v, "0x") && !strings.HasPrefix(v, "0X") {
		return fmt.Errorf("polymarket: %s must be 0x-prefixed hex, got %q", name, v)
	}
	hex := v[2:]
	if len(hex) != 64 {
		return fmt.Errorf("polymarket: %s must be 64 hex chars (bytes32), got %d chars", name, len(hex))
	}
	for _, c := range hex {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return fmt.Errorf("polymarket: %s contains invalid hex char %q", name, c)
		}
	}
	return nil
}

func ValidateHexAddress(name, value string, allowEmpty bool) error {
	if value == "" {
		if allowEmpty {
			return nil
		}
		return fmt.Errorf("polymarket: %s is required", name)
	}

	if !common.IsHexAddress(value) {
		return fmt.Errorf("polymarket: %s must be a valid hex address", name)
	}

	return nil
}

func validateUint256String(name string, value String, required bool, positive bool) error {
	if value == "" {
		if required {
			return fmt.Errorf("polymarket: %s is required", name)
		}
		return nil
	}

	n, ok := new(big.Int).SetString(string(value), 10)
	if !ok {
		return fmt.Errorf("polymarket: %s must be a base-10 integer", name)
	}
	if n.Sign() < 0 {
		return fmt.Errorf("polymarket: %s must be non-negative", name)
	}
	if positive && n.Sign() == 0 {
		return fmt.Errorf("polymarket: %s must be positive", name)
	}

	if n.BitLen() > 256 {
		return fmt.Errorf("polymarket: %s overflows uint256", name)
	}

	return nil
}

func validateOrderFields(order *SignedOrder) error {
	if err := validateUint256String("tokenId", order.TokenID, true, false); err != nil {
		return err
	}
	if err := validateUint256String("makerAmount", order.MakerAmount, true, true); err != nil {
		return err
	}
	if err := validateUint256String("takerAmount", order.TakerAmount, true, true); err != nil {
		return err
	}
	if order.Side != Buy && order.Side != Sell {
		return fmt.Errorf("polymarket: invalid side %q", order.Side)
	}
	switch order.SignatureType {
	case SignatureTypeEOA, SignatureTypeProxy, SignatureTypeGnosisSafe, SignatureTypePoly1271:
	default:
		return fmt.Errorf("polymarket: invalid signatureType %d", order.SignatureType)
	}
	return nil
}

func (c *Client) checkSessionWallet(wallet common.Address) error {
	if c.sessionWallet == nil {
		return nil
	}
	if *c.sessionWallet == (common.Address{}) || wallet != *c.sessionWallet {
		return fmt.Errorf("polymarket: wallet does not match the configured session wallet")
	}
	return nil
}

func (c *Client) validateOrderSubmission(req *PostOrderRequest) error {
	if err := req.validate(); err != nil {
		return err
	}
	if !c.sessionSigner {
		return nil
	}
	if req.Order.SignatureType != SignatureTypePoly1271 {
		return fmt.Errorf("polymarket: session order requires POLY_1271")
	}
	return c.checkSessionWallet(common.HexToAddress(req.Order.Maker))
}

func (req *PostOrderRequest) validate() error {
	if strings.TrimSpace(req.Owner) == "" {
		return fmt.Errorf("polymarket: order owner is required")
	}
	switch req.OrderType {
	case GTC, GTD, FOK, FAK:
	default:
		return fmt.Errorf("polymarket: invalid order type %q", req.OrderType)
	}
	if err := validatePostOnly(req.OrderType, req.PostOnly); err != nil {
		return err
	}
	order := &req.Order
	if err := validateOrderFields(order); err != nil {
		return err
	}
	if err := ValidateHexAddress("maker", order.Maker, false); err != nil {
		return err
	}
	if err := ValidateHexAddress("signer", order.Signer, false); err != nil {
		return err
	}
	if order.SignatureType == SignatureTypePoly1271 && !equalAddress(order.Maker, order.Signer) {
		return fmt.Errorf("polymarket: POLY_1271 maker and signer must match")
	}
	if strings.TrimSpace(order.Signature) == "" || order.Metadata == "" || order.Builder == "" {
		return fmt.Errorf("polymarket: signed order requires signature, metadata and builder")
	}
	if err := ValidateBytes32Hex("metadata", order.Metadata); err != nil {
		return err
	}
	if err := ValidateBytes32Hex("builder", order.Builder); err != nil {
		return err
	}
	if err := validateUint256String("timestamp", order.Timestamp, true, true); err != nil {
		return err
	}
	if order.Salt < 0 || int64(order.Salt) > MaxSafeOrderSalt {
		return fmt.Errorf("polymarket: invalid order salt")
	}
	return validateExpiration(req.OrderType, order, time.Now)
}
