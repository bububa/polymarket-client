package clob

import (
	"context"
	"fmt"
	"strings"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
)

// OrderApprovalError identifies the exchange and missing or inadequate approval.
// Amount is empty if the venue did not return an entry for the spender.
type OrderApprovalError struct {
	Spender   common.Address
	AssetType AssetType
	Amount    string
}

func (e *OrderApprovalError) Error() string {
	reason := "operator approval required"
	if e.AssetType == AssetCollateral {
		reason = "maximum pUSD allowance required"
	}
	if e.Amount == "" {
		reason = "missing allowance entry"
	}
	return fmt.Sprintf("polymarket: %s for %s spender %s (allowance %q)", reason, e.AssetType, e.Spender.Hex(), e.Amount)
}

// CheckOrderApproval reads the authenticated wallet's exchange approval without
// changing it. Use the same market options and signature type as the order.
// Locally signed orders also retain their signing domain for comparison.
// After JSON transport the caller must supply the original market options.
// Owners are checked against the derived maker. A session signer requires
// WithSessionWallet configured independently of the order.
// BUY requires MAX_UINT256. SELL requires an approved position operator.
// This does not check balances, refresh the cache or submit a transaction.
func (c *Client) CheckOrderApproval(ctx context.Context, order *SignedOrder, opts *CreateOrderOptions) error {
	if order == nil {
		return fmt.Errorf("polymarket: order is required")
	}
	if err := validateUint256String("tokenId", order.TokenID, true, false); err != nil {
		return err
	}
	if err := c.checkApprovalMaker(order, c.sessionSigner || (opts != nil && opts.SessionSigner)); err != nil {
		return err
	}
	contracts, err := Contracts(c.auth.ChainID)
	if err != nil {
		return err
	}
	v2 := opts.usesProtocolV2(order.TokenID.String())
	spender, version := resolveOrderSigningDomain(contracts, signOrderConfig{protocolV2: v2, negRisk: opts != nil && opts.NegRisk})
	if spender == (common.Address{}) {
		return fmt.Errorf("polymarket: exchange is not configured for chain %d", c.auth.ChainID)
	}
	expected := orderDomain{chainID: c.auth.ChainID, exchange: spender, version: version}
	if order.signedDomain != (orderDomain{}) && order.signedDomain != expected {
		return fmt.Errorf("polymarket: approval exchange or domain differs from the signed order")
	}
	params := BalanceAllowanceParams{SignatureType: order.SignatureType}
	switch order.Side {
	case Buy:
		params.AssetType = AssetCollateral
	case Sell:
		params.AssetType = AssetConditional
		if v2 {
			params.AssetType = AssetConditionalV2
		}
		params.TokenID = order.TokenID.String()
	default:
		return fmt.Errorf("polymarket: invalid side %q", order.Side)
	}
	var status BalanceAllowanceResponse
	if err := c.GetBalanceAllowance(ctx, &params, &status); err != nil {
		return err
	}
	missing := &OrderApprovalError{Spender: spender, AssetType: params.AssetType}
	for key, raw := range status.Allowances {
		if !strings.EqualFold(key, spender.Hex()) {
			continue
		}
		amount, err := parseUint256Big("allowance", raw)
		if err != nil {
			return fmt.Errorf("polymarket: spender %s: %w", spender.Hex(), err)
		}
		if (order.Side == Buy && amount.Cmp(uint256Max) == 0) || (order.Side == Sell && amount.Sign() > 0) {
			return nil
		}
		missing.Amount = raw
		break
	}
	return missing
}

// The allowance endpoint identifies the wallet from credentials and signature_type.
func (c *Client) checkApprovalMaker(order *SignedOrder, session bool) error {
	if c.Signer() == nil {
		return fmt.Errorf("polymarket: approval check requires a signer")
	}
	owner := c.Signer().Address()
	if session && order.SignatureType != SignatureTypePoly1271 {
		return fmt.Errorf("polymarket: session order requires POLY_1271")
	}
	if order.SignatureType == SignatureTypeEOA && order.Maker == "" && order.Signature == "" {
		return nil // Unsigned EOA drafts use the client signer.
	}
	maker, err := validateNonZeroAddress("maker", order.Maker)
	if err != nil {
		return err
	}
	var expected common.Address
	switch order.SignatureType {
	case SignatureTypeEOA:
		expected = owner
	case SignatureTypeProxy:
		expected = relayer.DeriveProxyWalletAddress(owner)
	case SignatureTypeGnosisSafe:
		expected, err = relayer.DeriveSafeAddress(owner, c.auth.ChainID)
	case SignatureTypePoly1271:
		if order.Signer != "" && !equalAddress(order.Signer, order.Maker) {
			return fmt.Errorf("polymarket: POLY_1271 maker and signer must match")
		}
		if !session {
			return c.checkOwnerWallet(maker)
		}
		if c.sessionWallet == nil {
			return fmt.Errorf("polymarket: approval check requires WithSessionWallet for a session signer")
		}
		return c.checkSessionWallet(maker)
	default:
		return fmt.Errorf("polymarket: invalid signature type %d", order.SignatureType)
	}
	if err != nil {
		return err
	}
	if maker != expected {
		return fmt.Errorf("polymarket: order maker does not match the authenticated wallet")
	}
	return nil
}

func (c *Client) checkOwnerWallet(wallet common.Address) error {
	beacon, err := c.DeriveBeaconDepositWalletAddress()
	if err != nil || wallet == beacon {
		return err
	}
	legacy, err := c.DeriveUupsDepositWalletAddress()
	if err != nil {
		return err
	}
	if wallet != legacy {
		return fmt.Errorf("polymarket: deposit wallet does not match the authenticated wallet")
	}
	return nil
}
