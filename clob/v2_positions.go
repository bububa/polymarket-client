package clob

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/ethclient"
)

const v2PositionManagerABIJSON = `[
  {"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"name":"account","type":"address"},{"name":"id","type":"uint256"}],"outputs":[{"name":"balance","type":"uint256"}]},
  {"type":"function","name":"balanceOfBatch","stateMutability":"view","inputs":[{"name":"accounts","type":"address[]"},{"name":"ids","type":"uint256[]"}],"outputs":[{"name":"balances","type":"uint256[]"}]},
  {"type":"function","name":"getPayout","stateMutability":"view","inputs":[{"name":"positionId","type":"uint256"},{"name":"amount","type":"uint256"}],"outputs":[{"name":"payout","type":"uint256"}]}
]`

var v2PositionManagerABI = mustParseComboABI(v2PositionManagerABIJSON)

// V2SplitPositionRequest specifies inputs for Router.split(bytes31 conditionId, uint256 amount).
type V2SplitPositionRequest struct {
	// ConditionID is a 31-byte Protocol V2 condition ID (64-char hex or zero-byte-padded 66-char hex).
	ConditionID string
	// Amount is in six-decimal base units (1_000_000 = 1 pUSD / 1 share).
	Amount *big.Int
}

// V2MergePositionsRequest specifies inputs for Router.merge(bytes31 conditionId, uint256 amount).
type V2MergePositionsRequest struct {
	// ConditionID is a 31-byte Protocol V2 condition ID (64-char hex or zero-byte-padded 66-char hex).
	ConditionID string
	// Amount is in six-decimal base units (1_000_000 = 1 share of each outcome).
	Amount *big.Int
}

// V2RedeemPositionRequest specifies inputs for Router.redeem(bytes31 conditionId, uint256 outcomeIndex, uint256 amount).
type V2RedeemPositionRequest struct {
	// ConditionID is a 31-byte Protocol V2 condition ID (64-char hex or zero-byte-padded 66-char hex).
	ConditionID string
	// OutcomeIndex is 0 for YES or 1 for NO.
	OutcomeIndex uint8
	// Amount is the explicit share amount in six-decimal base units.
	Amount *big.Int
}

// NormalizeV2ConditionID parses a Protocol V2 condition ID into a Solidity bytes31 value.
// It accepts either a 31-byte hex string (0x + 62 hex chars) or a 32-byte padded hex string
// (0x + 64 hex chars) whose final byte MUST be 0x00.
func NormalizeV2ConditionID(raw string) ([31]byte, error) {
	var out [31]byte
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out, errors.New("polymarket: protocol v2 condition id is required")
	}
	if !strings.HasPrefix(trimmed, "0x") && !strings.HasPrefix(trimmed, "0X") {
		return out, fmt.Errorf("polymarket: protocol v2 condition id %q must be 0x-prefixed hex", raw)
	}
	decoded, err := hex.DecodeString(trimmed[2:])
	if err != nil {
		return out, fmt.Errorf("polymarket: invalid protocol v2 condition id %q: %w", raw, err)
	}
	switch len(decoded) {
	case 31:
		copy(out[:], decoded)
	case 32:
		if decoded[31] != 0 {
			return out, fmt.Errorf("polymarket: padded bytes32 protocol v2 condition id %q must have zero final byte", raw)
		}
		copy(out[:], decoded[:31])
	default:
		return out, fmt.Errorf("polymarket: protocol v2 condition id %q must be 31 or 32 bytes, got %d", raw, len(decoded))
	}
	var zero [31]byte
	if out == zero {
		return out, errors.New("polymarket: protocol v2 condition id must not be zero")
	}
	return out, nil
}

func (c *Client) v2Contracts() (ContractConfig, error) {
	contracts, err := Contracts(c.auth.ChainID)
	if err != nil {
		return ContractConfig{}, err
	}
	if contracts.Router == (common.Address{}) || contracts.PositionManager == (common.Address{}) || contracts.ExchangeV3 == (common.Address{}) || contracts.Collateral == (common.Address{}) {
		return ContractConfig{}, fmt.Errorf("polymarket: protocol v2 contracts are not configured for chain %d", c.auth.ChainID)
	}
	return contracts, nil
}

// MaxApprovalAmount returns a copy of MAX_UINT256 (2^256 - 1).
// Starting December 29, 2026, Polymarket Protocol V2 requires maximum pUSD
// approvals on ExchangeV3 and Router; pass MaxApprovalAmount() to
// BuildV2ApproveExchangeCollateralTx / BuildV2ApproveRouterCollateralTx.
func MaxApprovalAmount() *big.Int {
	return new(big.Int).Set(uint256Max)
}

// BuildV2ApproveRouterCollateralTx builds pUSD.approve(Router, amount) for Protocol V2 splits.
// Pass MaxApprovalAmount() (MAX_UINT256) to satisfy the Dec 29, 2026 maximum-allowance rule.
func (c *Client) BuildV2ApproveRouterCollateralTx(amount *big.Int, out *CTFTransaction) error {
	return c.buildV2CollateralApprovalTx(amount, func(cc ContractConfig) common.Address { return cc.Router }, out)
}

// BuildV2ApproveExchangeCollateralTx builds pUSD.approve(ExchangeV3, amount) for Protocol V2 BUY orders.
// Pass MaxApprovalAmount() (MAX_UINT256) to satisfy the Dec 29, 2026 maximum-allowance rule.
func (c *Client) BuildV2ApproveExchangeCollateralTx(amount *big.Int, out *CTFTransaction) error {
	return c.buildV2CollateralApprovalTx(amount, func(cc ContractConfig) common.Address { return cc.ExchangeV3 }, out)
}

func (c *Client) buildV2CollateralApprovalTx(amount *big.Int, spenderFn func(ContractConfig) common.Address, out *CTFTransaction) error {
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if amount == nil {
		return errors.New("polymarket: amount is required")
	}
	if amount.Sign() < 0 || amount.Cmp(uint256Max) > 0 {
		return errors.New("polymarket: amount must be a non-negative uint256")
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := comboApprovalABI.Pack("approve", spenderFn(contracts), amount)
	if err != nil {
		return fmt.Errorf("v2: pack approve: %w", err)
	}
	*out = CTFTransaction{To: contracts.Collateral, Data: data}
	return nil
}

// BuildV2ApproveRouterPositionsTx builds PositionManager.setApprovalForAll(Router, approved) for merges/redeems.
func (c *Client) BuildV2ApproveRouterPositionsTx(approved bool, out *CTFTransaction) error {
	return c.buildV2PositionApprovalTx(approved, func(cc ContractConfig) common.Address { return cc.Router }, out)
}

// BuildV2ApproveExchangePositionsTx builds PositionManager.setApprovalForAll(ExchangeV3, approved) for V2 SELL orders.
func (c *Client) BuildV2ApproveExchangePositionsTx(approved bool, out *CTFTransaction) error {
	return c.buildV2PositionApprovalTx(approved, func(cc ContractConfig) common.Address { return cc.ExchangeV3 }, out)
}

// BuildV2ApproveAutoRedeemerTx builds PositionManager.setApprovalForAll(AutoRedeemer, approved).
func (c *Client) BuildV2ApproveAutoRedeemerTx(approved bool, out *CTFTransaction) error {
	return c.buildV2PositionApprovalTx(approved, func(cc ContractConfig) common.Address { return cc.AutoRedeemer }, out)
}

func (c *Client) buildV2PositionApprovalTx(approved bool, operatorFn func(ContractConfig) common.Address, out *CTFTransaction) error {
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	operator := operatorFn(contracts)
	if operator == (common.Address{}) {
		return fmt.Errorf("polymarket: operator contract is not configured for chain %d", c.auth.ChainID)
	}
	data, err := comboApprovalABI.Pack("setApprovalForAll", operator, approved)
	if err != nil {
		return fmt.Errorf("v2: pack setApprovalForAll: %w", err)
	}
	*out = CTFTransaction{To: contracts.PositionManager, Data: data}
	return nil
}

// BuildV2SplitPositionTx builds Router.split(bytes31 conditionId, uint256 amount).
func (c *Client) BuildV2SplitPositionTx(req *V2SplitPositionRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 split position request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	conditionID, err := NormalizeV2ConditionID(req.ConditionID)
	if err != nil {
		return err
	}
	if err := validateBigIntRequired("amount", req.Amount); err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := comboABI.Pack("split", conditionID, req.Amount)
	if err != nil {
		return fmt.Errorf("v2: pack split: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// BuildV2MergePositionsTx builds Router.merge(bytes31 conditionId, uint256 amount).
func (c *Client) BuildV2MergePositionsTx(req *V2MergePositionsRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 merge positions request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	conditionID, err := NormalizeV2ConditionID(req.ConditionID)
	if err != nil {
		return err
	}
	if err := validateBigIntRequired("amount", req.Amount); err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := comboABI.Pack("merge", conditionID, req.Amount)
	if err != nil {
		return fmt.Errorf("v2: pack merge: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// BuildV2RedeemPositionTx builds Router.redeem(bytes31 conditionId, uint256 outcomeIndex, uint256 amount).
func (c *Client) BuildV2RedeemPositionTx(req *V2RedeemPositionRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 redeem position request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	conditionID, err := NormalizeV2ConditionID(req.ConditionID)
	if err != nil {
		return err
	}
	if req.OutcomeIndex > 1 {
		return fmt.Errorf("polymarket: v2 outcome index must be 0 or 1, got %d", req.OutcomeIndex)
	}
	if err := validateBigIntRequired("amount", req.Amount); err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := comboABI.Pack("redeem", conditionID, new(big.Int).SetUint64(uint64(req.OutcomeIndex)), req.Amount)
	if err != nil {
		return fmt.Errorf("v2: pack redeem: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// V2SplitPosition executes a Protocol V2 Router.split via direct RPC.
func (c *Client) V2SplitPosition(ctx context.Context, req *V2SplitPositionRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2SplitPositionTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2MergePositions executes a Protocol V2 Router.merge via direct RPC.
func (c *Client) V2MergePositions(ctx context.Context, req *V2MergePositionsRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2MergePositionsTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2RedeemPosition executes a Protocol V2 Router.redeem via direct RPC.
func (c *Client) V2RedeemPosition(ctx context.Context, req *V2RedeemPositionRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2RedeemPositionTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2SplitPositionRelayer submits a Protocol V2 Router.split via SAFE/PROXY relayer.
func (c *Client) V2SplitPositionRelayer(ctx context.Context, req *V2SplitPositionRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2SplitPositionTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2MergePositionsRelayer submits a Protocol V2 Router.merge via SAFE/PROXY relayer.
func (c *Client) V2MergePositionsRelayer(ctx context.Context, req *V2MergePositionsRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2MergePositionsTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2RedeemPositionRelayer submits a Protocol V2 Router.redeem via SAFE/PROXY relayer.
func (c *Client) V2RedeemPositionRelayer(ctx context.Context, req *V2RedeemPositionRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2RedeemPositionTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2SplitPositionWithDepositWallet submits a Protocol V2 Router.split via a Deposit Wallet WALLET batch.
func (c *Client) V2SplitPositionWithDepositWallet(ctx context.Context, req *V2SplitPositionRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2SplitPositionTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}

// V2MergePositionsWithDepositWallet submits a Protocol V2 Router.merge via a Deposit Wallet WALLET batch.
func (c *Client) V2MergePositionsWithDepositWallet(ctx context.Context, req *V2MergePositionsRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2MergePositionsTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}

// V2RedeemPositionWithDepositWallet submits a Protocol V2 Router.redeem via a Deposit Wallet WALLET batch.
func (c *Client) V2RedeemPositionWithDepositWallet(ctx context.Context, req *V2RedeemPositionRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2RedeemPositionTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}

// V2PositionBalance reads PositionManager.balanceOf(owner, positionID).
func (c *Client) V2PositionBalance(ctx context.Context, owner common.Address, positionID string) (*big.Int, error) {
	if owner == (common.Address{}) {
		return nil, errors.New("polymarket: v2 position owner is required")
	}
	posID, err := parseUint256Big("positionId", positionID)
	if err != nil {
		return nil, err
	}
	data, err := v2PositionManagerABI.Pack("balanceOf", owner, posID)
	if err != nil {
		return nil, fmt.Errorf("v2: pack balanceOf: %w", err)
	}
	values, err := c.callV2PositionManager(ctx, data, "balanceOf")
	if err != nil {
		return nil, err
	}
	if len(values) != 1 {
		return nil, errors.New("v2: malformed balanceOf result")
	}
	bal, ok := values[0].(*big.Int)
	if !ok || bal == nil {
		return nil, errors.New("v2: malformed balanceOf result")
	}
	return new(big.Int).Set(bal), nil
}

// V2PositionBalanceBatch reads PositionManager.balanceOfBatch(owners, positionIDs).
func (c *Client) V2PositionBalanceBatch(ctx context.Context, owners []common.Address, positionIDs []string) ([]*big.Int, error) {
	if len(owners) == 0 || len(owners) != len(positionIDs) {
		return nil, errors.New("polymarket: owners and positionIDs must be non-empty and have equal length")
	}
	ids := make([]*big.Int, len(positionIDs))
	for i, raw := range positionIDs {
		if owners[i] == (common.Address{}) {
			return nil, fmt.Errorf("polymarket: owners[%d] must not be zero", i)
		}
		id, err := parseUint256Big("positionId", raw)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	data, err := v2PositionManagerABI.Pack("balanceOfBatch", owners, ids)
	if err != nil {
		return nil, fmt.Errorf("v2: pack balanceOfBatch: %w", err)
	}
	values, err := c.callV2PositionManager(ctx, data, "balanceOfBatch")
	if err != nil {
		return nil, err
	}
	if len(values) != 1 {
		return nil, errors.New("v2: malformed balanceOfBatch result")
	}
	bals, ok := values[0].([]*big.Int)
	if !ok || len(bals) != len(ids) {
		return nil, errors.New("v2: malformed balanceOfBatch result")
	}
	out := make([]*big.Int, len(bals))
	for i, b := range bals {
		if b == nil {
			return nil, errors.New("v2: malformed balanceOfBatch result")
		}
		out[i] = new(big.Int).Set(b)
	}
	return out, nil
}

// V2GetPayout reads PositionManager.getPayout(positionId, amount), returning the pUSD payout in base units.
// Note: unresolved positions may revert on-chain; zero is a valid losing payout.
func (c *Client) V2GetPayout(ctx context.Context, positionID string, amount *big.Int) (*big.Int, error) {
	posID, err := parseUint256Big("positionId", positionID)
	if err != nil {
		return nil, err
	}
	if err := validateBigIntRequired("amount", amount); err != nil {
		return nil, err
	}
	data, err := v2PositionManagerABI.Pack("getPayout", posID, amount)
	if err != nil {
		return nil, fmt.Errorf("v2: pack getPayout: %w", err)
	}
	values, err := c.callV2PositionManager(ctx, data, "getPayout")
	if err != nil {
		return nil, err
	}
	if len(values) != 1 {
		return nil, errors.New("v2: malformed getPayout result")
	}
	payout, ok := values[0].(*big.Int)
	if !ok || payout == nil {
		return nil, errors.New("v2: malformed getPayout result")
	}
	return new(big.Int).Set(payout), nil
}

func (c *Client) callV2PositionManager(ctx context.Context, data []byte, method string) ([]any, error) {
	if c.rpcURL == "" {
		return nil, errors.New("v2: rpc url is required")
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return nil, err
	}
	ec, err := ethclient.DialContext(ctx, c.rpcURL)
	if err != nil {
		return nil, fmt.Errorf("v2: dial rpc: %w", err)
	}
	defer ec.Close()
	result, err := ec.CallContract(ctx, ethereum.CallMsg{To: &contracts.PositionManager, Data: data}, nil)
	if err != nil {
		return nil, fmt.Errorf("v2: call %s: %w", method, err)
	}
	values, err := v2PositionManagerABI.Unpack(method, result)
	if err != nil {
		return nil, fmt.Errorf("v2: unpack %s: %w", method, err)
	}
	return values, nil
}

// V2CalldataHex is a small helper to verify non-empty encoded calls in tests or batch wrappers.
func v2CallFromTx(tx CTFTransaction) relayer.DepositWalletCall {
	return relayer.DepositWalletCall{
		Target: tx.To.Hex(),
		Value:  "0",
		Data:   hexutil.Encode(tx.Data),
	}
}
