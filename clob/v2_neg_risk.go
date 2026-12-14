package clob

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/bububa/polymarket-client/relayer"
)

const v2NegRiskRouterABIJSON = `[
  {"type":"function","name":"convert","stateMutability":"nonpayable","inputs":[{"name":"eventId","type":"bytes29"},{"name":"conditionIndex","type":"uint16"},{"name":"amount","type":"uint256"}],"outputs":[]},
  {"type":"function","name":"horizontalSplit","stateMutability":"nonpayable","inputs":[{"name":"eventId","type":"bytes29"},{"name":"amount","type":"uint256"}],"outputs":[]},
  {"type":"function","name":"horizontalMerge","stateMutability":"nonpayable","inputs":[{"name":"eventId","type":"bytes29"},{"name":"amount","type":"uint256"}],"outputs":[]}
]`

var v2NegRiskRouterABI = mustParseComboABI(v2NegRiskRouterABIJSON)

// V2ConvertRequest specifies inputs for Protocol V2 Router.convert(bytes29 eventId, uint16 conditionIndex, uint256 amount).
// Set either ConditionID (deriving eventId and conditionIndex automatically) or ProtocolEventID + ConditionIndex.
type V2ConvertRequest struct {
	// ConditionID is a Protocol V2 neg-risk condition ID (bytes31 or zero-padded bytes32).
	// When set, ProtocolEventID must be empty and eventId/conditionIndex are derived from ConditionID.
	ConditionID string
	// ProtocolEventID is a Protocol V2 neg-risk event ID (bytes29 or zero-padded bytes32).
	ProtocolEventID string
	// ConditionIndex is the 0-based condition index (up to event arity, inclusive of synthetic Other).
	// Used when ProtocolEventID is provided directly.
	ConditionIndex uint16
	// Amount is the positive share amount in six-decimal base units (1_000_000 = 1 unit).
	Amount *big.Int
}

// V2HorizontalSplitRequest specifies inputs for Protocol V2 Router.horizontalSplit(bytes29 eventId, uint256 amount).
// Set either ConditionID (any condition in the neg-risk event) or ProtocolEventID.
type V2HorizontalSplitRequest struct {
	// ConditionID is any Protocol V2 neg-risk condition ID belonging to the event.
	ConditionID string
	// ProtocolEventID is the Protocol V2 neg-risk event ID (bytes29 or zero-padded bytes32).
	ProtocolEventID string
	// Amount is the positive pUSD amount in six-decimal base units (1_000_000 = 1 unit).
	Amount *big.Int
}

// V2HorizontalMergeRequest specifies inputs for Protocol V2 Router.horizontalMerge(bytes29 eventId, uint256 amount).
// Set either ConditionID (any condition in the neg-risk event) or ProtocolEventID.
type V2HorizontalMergeRequest struct {
	// ConditionID is any Protocol V2 neg-risk condition ID belonging to the event.
	ConditionID string
	// ProtocolEventID is the Protocol V2 neg-risk event ID (bytes29 or zero-padded bytes32).
	ProtocolEventID string
	// Amount is the positive YES share amount per condition in six-decimal base units (1_000_000 = 1 unit).
	Amount *big.Int
}

// NormalizeV2NegRiskEventID parses a Protocol V2 neg-risk event ID into a Solidity bytes29
// value and returns its encoded event arity (number of real conditions, >= 2).
// It accepts either 29-byte hex (0x + 58 hex chars) or 32-byte zero-padded hex (0x + 64 hex chars
// whose final 3 bytes are 0x000000), requiring module byte 0x02 and zero reserved bytes [19:27].
func NormalizeV2NegRiskEventID(raw string) ([29]byte, uint16, error) {
	var out [29]byte
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out, 0, errors.New("polymarket: protocol v2 neg-risk event id is required")
	}
	if !strings.HasPrefix(trimmed, "0x") && !strings.HasPrefix(trimmed, "0X") {
		return out, 0, fmt.Errorf("polymarket: protocol v2 neg-risk event id %q must be 0x-prefixed hex", raw)
	}
	decoded, err := hex.DecodeString(trimmed[2:])
	if err != nil {
		return out, 0, fmt.Errorf("polymarket: invalid protocol v2 neg-risk event id %q: %w", raw, err)
	}
	switch len(decoded) {
	case 29:
		copy(out[:], decoded)
	case 32:
		if decoded[29] != 0 || decoded[30] != 0 || decoded[31] != 0 {
			return out, 0, fmt.Errorf("polymarket: padded bytes32 protocol v2 neg-risk event id %q must end in three zero bytes", raw)
		}
		copy(out[:], decoded[:29])
	default:
		return out, 0, fmt.Errorf("polymarket: protocol v2 neg-risk event id %q must be 29 or 32 bytes, got %d", raw, len(decoded))
	}
	return validateV2NegRiskEventIDBytes(out, raw)
}

func validateV2NegRiskEventIDBytes(eventID [29]byte, raw string) ([29]byte, uint16, error) {
	if eventID[0] != 0x02 {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 neg-risk event id %q must have module prefix 0x02", raw)
	}
	for i := 19; i < 27; i++ {
		if eventID[i] != 0 {
			return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 neg-risk event id %q reserved bits must be zero", raw)
		}
	}
	arity := binary.BigEndian.Uint16(eventID[17:19])
	if arity < 2 {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 neg-risk event id %q must encode at least two real conditions, got %d", raw, arity)
	}
	return eventID, arity, nil
}

// ParseV2NegRiskConditionID parses a Protocol V2 neg-risk condition ID (bytes31 or
// zero-padded bytes32) into its 29-byte protocol event ID and 16-bit condition index,
// validating module prefix 0x02, zero reserved bits, arity >= 2, and conditionIndex <= arity.
func ParseV2NegRiskConditionID(raw string) ([29]byte, uint16, error) {
	cond, err := NormalizeV2ConditionID(raw)
	if err != nil {
		return [29]byte{}, 0, err
	}
	var eventID [29]byte
	copy(eventID[:], cond[:29])
	eventID, arity, err := validateV2NegRiskEventIDBytes(eventID, raw)
	if err != nil {
		return [29]byte{}, 0, err
	}
	condIndex := binary.BigEndian.Uint16(cond[29:31])
	if condIndex > arity {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 neg-risk condition index %d exceeds event arity %d", condIndex, arity)
	}
	return eventID, condIndex, nil
}

func resolveV2NegRiskEventID(conditionID, protocolEventID string) ([29]byte, error) {
	hasCond := strings.TrimSpace(conditionID) != ""
	hasEvent := strings.TrimSpace(protocolEventID) != ""
	if hasCond && hasEvent {
		return [29]byte{}, errors.New("polymarket: provide either conditionID or protocolEventID, not both")
	}
	if !hasCond && !hasEvent {
		return [29]byte{}, errors.New("polymarket: conditionID or protocolEventID is required")
	}
	if hasCond {
		eventID, _, err := ParseV2NegRiskConditionID(conditionID)
		return eventID, err
	}
	eventID, _, err := NormalizeV2NegRiskEventID(protocolEventID)
	return eventID, err
}

func validateV2PositiveUint256(name string, v *big.Int) error {
	if err := validateBigIntRequired(name, v); err != nil {
		return err
	}
	if v.Cmp(uint256Max) > 0 {
		return fmt.Errorf("polymarket: %s exceeds uint256 range", name)
	}
	return nil
}

// BuildV2ConvertTx builds Protocol V2 Router.convert(bytes29 eventId, uint16 conditionIndex, uint256 amount).
func (c *Client) BuildV2ConvertTx(req *V2ConvertRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 convert request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateV2PositiveUint256("amount", req.Amount); err != nil {
		return err
	}

	hasCond := strings.TrimSpace(req.ConditionID) != ""
	hasEvent := strings.TrimSpace(req.ProtocolEventID) != ""
	if hasCond && hasEvent {
		return errors.New("polymarket: provide either conditionID or protocolEventID, not both")
	}
	if !hasCond && !hasEvent {
		return errors.New("polymarket: conditionID or protocolEventID is required")
	}

	var (
		eventID   [29]byte
		condIndex uint16
		err       error
	)
	if hasCond {
		eventID, condIndex, err = ParseV2NegRiskConditionID(req.ConditionID)
		if err != nil {
			return err
		}
	} else {
		var arity uint16
		eventID, arity, err = NormalizeV2NegRiskEventID(req.ProtocolEventID)
		if err != nil {
			return err
		}
		if req.ConditionIndex > arity {
			return fmt.Errorf("polymarket: protocol v2 neg-risk condition index %d exceeds event arity %d", req.ConditionIndex, arity)
		}
		condIndex = req.ConditionIndex
	}

	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := v2NegRiskRouterABI.Pack("convert", eventID, condIndex, req.Amount)
	if err != nil {
		return fmt.Errorf("v2: pack convert: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// BuildV2HorizontalSplitTx builds Protocol V2 Router.horizontalSplit(bytes29 eventId, uint256 amount).
func (c *Client) BuildV2HorizontalSplitTx(req *V2HorizontalSplitRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 horizontal split request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateV2PositiveUint256("amount", req.Amount); err != nil {
		return err
	}
	eventID, err := resolveV2NegRiskEventID(req.ConditionID, req.ProtocolEventID)
	if err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := v2NegRiskRouterABI.Pack("horizontalSplit", eventID, req.Amount)
	if err != nil {
		return fmt.Errorf("v2: pack horizontalSplit: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// BuildV2HorizontalMergeTx builds Protocol V2 Router.horizontalMerge(bytes29 eventId, uint256 amount).
func (c *Client) BuildV2HorizontalMergeTx(req *V2HorizontalMergeRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 horizontal merge request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateV2PositiveUint256("amount", req.Amount); err != nil {
		return err
	}
	eventID, err := resolveV2NegRiskEventID(req.ConditionID, req.ProtocolEventID)
	if err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := v2NegRiskRouterABI.Pack("horizontalMerge", eventID, req.Amount)
	if err != nil {
		return fmt.Errorf("v2: pack horizontalMerge: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// V2Convert executes Protocol V2 Router.convert via direct RPC.
func (c *Client) V2Convert(ctx context.Context, req *V2ConvertRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2ConvertTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2HorizontalSplit executes Protocol V2 Router.horizontalSplit via direct RPC.
func (c *Client) V2HorizontalSplit(ctx context.Context, req *V2HorizontalSplitRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2HorizontalSplitTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2HorizontalMerge executes Protocol V2 Router.horizontalMerge via direct RPC.
func (c *Client) V2HorizontalMerge(ctx context.Context, req *V2HorizontalMergeRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2HorizontalMergeTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2ConvertRelayer submits Protocol V2 Router.convert via SAFE/PROXY relayer.
func (c *Client) V2ConvertRelayer(ctx context.Context, req *V2ConvertRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2ConvertTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2HorizontalSplitRelayer submits Protocol V2 Router.horizontalSplit via SAFE/PROXY relayer.
func (c *Client) V2HorizontalSplitRelayer(ctx context.Context, req *V2HorizontalSplitRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2HorizontalSplitTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2HorizontalMergeRelayer submits Protocol V2 Router.horizontalMerge via SAFE/PROXY relayer.
func (c *Client) V2HorizontalMergeRelayer(ctx context.Context, req *V2HorizontalMergeRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2HorizontalMergeTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2ConvertWithDepositWallet submits Protocol V2 Router.convert via a Deposit Wallet WALLET batch.
func (c *Client) V2ConvertWithDepositWallet(ctx context.Context, req *V2ConvertRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2ConvertTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}

// V2HorizontalSplitWithDepositWallet submits Protocol V2 Router.horizontalSplit via a Deposit Wallet WALLET batch.
func (c *Client) V2HorizontalSplitWithDepositWallet(ctx context.Context, req *V2HorizontalSplitRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2HorizontalSplitTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}

// V2HorizontalMergeWithDepositWallet submits Protocol V2 Router.horizontalMerge via a Deposit Wallet WALLET batch.
func (c *Client) V2HorizontalMergeWithDepositWallet(ctx context.Context, req *V2HorizontalMergeRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2HorizontalMergeTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}
