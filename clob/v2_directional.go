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

const (
	// DirectionalInstrumentBucket identifies a range-event bucket condition (0..bucketCount-1).
	DirectionalInstrumentBucket = "bucket"
	// DirectionalInstrumentVoid identifies the range-event void condition (index == bucketCount).
	DirectionalInstrumentVoid = "void"
	// DirectionalInstrumentThreshold identifies a range-event threshold line condition (1..bucketCount-1).
	DirectionalInstrumentThreshold = "threshold"

	directionalModulePrefix   byte   = 0x04
	directionalMaxBucketCount uint16 = 0x7fff
	directionalThresholdFlag  uint16 = 0x8000
	directionalThresholdMask  uint16 = 0x7fff
)

const v2DirectionalRouterABIJSON = `[
  {"type":"function","name":"splitDirectional","stateMutability":"nonpayable","inputs":[{"name":"eventId","type":"bytes29"},{"name":"lowLine","type":"uint256"},{"name":"highLine","type":"uint256"},{"name":"amount","type":"uint256"}],"outputs":[]},
  {"type":"function","name":"mergeDirectional","stateMutability":"nonpayable","inputs":[{"name":"eventId","type":"bytes29"},{"name":"lowLine","type":"uint256"},{"name":"highLine","type":"uint256"},{"name":"amount","type":"uint256"}],"outputs":[]}
]`

var v2DirectionalRouterABI = mustParseComboABI(v2DirectionalRouterABIJSON)

// V2SplitDirectionalRequest specifies inputs for Protocol V2
// Router.splitDirectional(bytes29 eventId, uint256 lowLine, uint256 highLine, uint256 amount).
// Set either ConditionID (any condition belonging to the directional event) or ProtocolEventID.
type V2SplitDirectionalRequest struct {
	// ConditionID is any Protocol V2 directional condition ID belonging to the event (bytes31 or zero-padded bytes32).
	ConditionID string
	// ProtocolEventID is the Protocol V2 directional event ID (bytes29 or zero-padded bytes32).
	ProtocolEventID string
	// LowLine is the lower threshold line index (1 <= LowLine < HighLine < bucketCount).
	LowLine uint16
	// HighLine is the higher threshold line index (1 <= LowLine < HighLine < bucketCount).
	HighLine uint16
	// Amount is the positive share/collateral amount in six-decimal base units (1_000_000 = 1 unit).
	Amount *big.Int
}

// V2MergeDirectionalRequest specifies inputs for Protocol V2
// Router.mergeDirectional(bytes29 eventId, uint256 lowLine, uint256 highLine, uint256 amount).
// Set either ConditionID (any condition belonging to the directional event) or ProtocolEventID.
type V2MergeDirectionalRequest struct {
	// ConditionID is any Protocol V2 directional condition ID belonging to the event (bytes31 or zero-padded bytes32).
	ConditionID string
	// ProtocolEventID is the Protocol V2 directional event ID (bytes29 or zero-padded bytes32).
	ProtocolEventID string
	// LowLine is the lower threshold line index (1 <= LowLine < HighLine < bucketCount).
	LowLine uint16
	// HighLine is the higher threshold line index (1 <= LowLine < HighLine < bucketCount).
	HighLine uint16
	// Amount is the positive share amount in six-decimal base units (1_000_000 = 1 unit).
	Amount *big.Int
}

// NormalizeV2DirectionalEventID parses a Protocol V2 directional event ID into a Solidity
// bytes29 value and returns its encoded bucket count (2..0x7fff).
// It accepts either 29-byte hex (0x + 58 hex chars) or 32-byte zero-padded hex (0x + 64 hex
// chars whose final 3 bytes are 0x000000), requiring module byte 0x04 and zero reserved bytes [19:27].
func NormalizeV2DirectionalEventID(raw string) ([29]byte, uint16, error) {
	var out [29]byte
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out, 0, errors.New("polymarket: protocol v2 directional event id is required")
	}
	if !strings.HasPrefix(trimmed, "0x") && !strings.HasPrefix(trimmed, "0X") {
		return out, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q must be 0x-prefixed hex", raw)
	}
	decoded, err := hex.DecodeString(trimmed[2:])
	if err != nil {
		return out, 0, fmt.Errorf("polymarket: invalid protocol v2 directional event id %q: %w", raw, err)
	}
	switch len(decoded) {
	case 29:
		copy(out[:], decoded)
	case 32:
		if decoded[29] != 0 || decoded[30] != 0 || decoded[31] != 0 {
			return out, 0, fmt.Errorf("polymarket: padded bytes32 protocol v2 directional event id %q must end in three zero bytes", raw)
		}
		copy(out[:], decoded[:29])
	default:
		return out, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q must be 29 or 32 bytes, got %d", raw, len(decoded))
	}
	return validateV2DirectionalEventIDBytes(out, raw)
}

func validateV2DirectionalEventIDBytes(eventID [29]byte, raw string) ([29]byte, uint16, error) {
	if eventID[0] != directionalModulePrefix {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q must have module prefix 0x04", raw)
	}
	for i := 19; i < 27; i++ {
		if eventID[i] != 0 {
			return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q reserved bits must be zero", raw)
		}
	}
	bucketCount := binary.BigEndian.Uint16(eventID[17:19])
	if bucketCount < 2 || bucketCount > directionalMaxBucketCount {
		return [29]byte{}, 0, fmt.Errorf("polymarket: protocol v2 directional event id %q bucket count %d out of range [2, %d]", raw, bucketCount, directionalMaxBucketCount)
	}
	return eventID, bucketCount, nil
}

// ParseV2DirectionalConditionID parses a Protocol V2 directional condition ID (bytes31 or
// zero-padded bytes32) into its 29-byte event ID, bucket count, instrument kind
// ("bucket", "void", or "threshold"), and instrument index.
func ParseV2DirectionalConditionID(raw string) (eventID [29]byte, bucketCount uint16, kind string, index uint16, err error) {
	cond, err := NormalizeV2ConditionID(raw)
	if err != nil {
		return [29]byte{}, 0, "", 0, err
	}
	copy(eventID[:], cond[:29])
	eventID, bucketCount, err = validateV2DirectionalEventIDBytes(eventID, raw)
	if err != nil {
		return [29]byte{}, 0, "", 0, err
	}
	condIndex := binary.BigEndian.Uint16(cond[29:31])
	if (condIndex & directionalThresholdFlag) == 0 {
		if condIndex > bucketCount {
			return [29]byte{}, 0, "", 0, fmt.Errorf("polymarket: protocol v2 directional condition index %d exceeds bucket count %d", condIndex, bucketCount)
		}
		if condIndex == bucketCount {
			return eventID, bucketCount, DirectionalInstrumentVoid, condIndex, nil
		}
		return eventID, bucketCount, DirectionalInstrumentBucket, condIndex, nil
	}
	line := condIndex & directionalThresholdMask
	if line < 1 || line >= bucketCount {
		return [29]byte{}, 0, "", 0, fmt.Errorf("polymarket: protocol v2 directional threshold line %d out of range [1, %d)", line, bucketCount)
	}
	return eventID, bucketCount, DirectionalInstrumentThreshold, line, nil
}

// IsV2DirectionalConditionID reports whether raw is a valid Protocol V2 directional condition ID.
func IsV2DirectionalConditionID(raw string) bool {
	_, _, _, _, err := ParseV2DirectionalConditionID(raw)
	return err == nil
}

func resolveV2DirectionalEventID(conditionID, protocolEventID string) ([29]byte, uint16, error) {
	hasCond := strings.TrimSpace(conditionID) != ""
	hasEvent := strings.TrimSpace(protocolEventID) != ""
	if hasCond && hasEvent {
		return [29]byte{}, 0, errors.New("polymarket: provide either conditionID or protocolEventID, not both")
	}
	if !hasCond && !hasEvent {
		return [29]byte{}, 0, errors.New("polymarket: conditionID or protocolEventID is required")
	}
	if hasCond {
		eventID, bucketCount, _, _, err := ParseV2DirectionalConditionID(conditionID)
		return eventID, bucketCount, err
	}
	return NormalizeV2DirectionalEventID(protocolEventID)
}

func validateV2DirectionalLines(lowLine, highLine, bucketCount uint16) error {
	if lowLine < 1 {
		return fmt.Errorf("polymarket: directional lowLine must be >= 1, got %d", lowLine)
	}
	if lowLine >= highLine {
		return fmt.Errorf("polymarket: directional lowLine (%d) must be strictly less than highLine (%d)", lowLine, highLine)
	}
	if highLine >= bucketCount {
		return fmt.Errorf("polymarket: directional highLine (%d) must be strictly less than bucket count (%d)", highLine, bucketCount)
	}
	return nil
}

// BuildV2SplitDirectionalTx builds Protocol V2 Router.splitDirectional(bytes29 eventId, uint256 lowLine, uint256 highLine, uint256 amount).
func (c *Client) BuildV2SplitDirectionalTx(req *V2SplitDirectionalRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 split directional request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateV2PositiveUint256("amount", req.Amount); err != nil {
		return err
	}
	eventID, bucketCount, err := resolveV2DirectionalEventID(req.ConditionID, req.ProtocolEventID)
	if err != nil {
		return err
	}
	if err := validateV2DirectionalLines(req.LowLine, req.HighLine, bucketCount); err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := v2DirectionalRouterABI.Pack(
		"splitDirectional",
		eventID,
		big.NewInt(int64(req.LowLine)),
		big.NewInt(int64(req.HighLine)),
		req.Amount,
	)
	if err != nil {
		return fmt.Errorf("v2: pack splitDirectional: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// BuildV2MergeDirectionalTx builds Protocol V2 Router.mergeDirectional(bytes29 eventId, uint256 lowLine, uint256 highLine, uint256 amount).
func (c *Client) BuildV2MergeDirectionalTx(req *V2MergeDirectionalRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil v2 merge directional request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateV2PositiveUint256("amount", req.Amount); err != nil {
		return err
	}
	eventID, bucketCount, err := resolveV2DirectionalEventID(req.ConditionID, req.ProtocolEventID)
	if err != nil {
		return err
	}
	if err := validateV2DirectionalLines(req.LowLine, req.HighLine, bucketCount); err != nil {
		return err
	}
	contracts, err := c.v2Contracts()
	if err != nil {
		return err
	}
	data, err := v2DirectionalRouterABI.Pack(
		"mergeDirectional",
		eventID,
		big.NewInt(int64(req.LowLine)),
		big.NewInt(int64(req.HighLine)),
		req.Amount,
	)
	if err != nil {
		return fmt.Errorf("v2: pack mergeDirectional: %w", err)
	}
	*out = CTFTransaction{To: contracts.Router, Data: data}
	return nil
}

// V2SplitDirectional executes Protocol V2 Router.splitDirectional via direct RPC.
func (c *Client) V2SplitDirectional(ctx context.Context, req *V2SplitDirectionalRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2SplitDirectionalTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2MergeDirectional executes Protocol V2 Router.mergeDirectional via direct RPC.
func (c *Client) V2MergeDirectional(ctx context.Context, req *V2MergeDirectionalRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildV2MergeDirectionalTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// V2SplitDirectionalRelayer submits Protocol V2 Router.splitDirectional via SAFE/PROXY relayer.
func (c *Client) V2SplitDirectionalRelayer(ctx context.Context, req *V2SplitDirectionalRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2SplitDirectionalTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2MergeDirectionalRelayer submits Protocol V2 Router.mergeDirectional via SAFE/PROXY relayer.
func (c *Client) V2MergeDirectionalRelayer(ctx context.Context, req *V2MergeDirectionalRequest, relayerReq *CTFRelayerArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2MergeDirectionalTx(req, &tx); err != nil {
		return err
	}
	var submitReq RelayerCTFRequest
	if err := c.BuildCTFRelayerRequest(ctx, &tx, relayerReq, &submitReq); err != nil {
		return err
	}
	return c.SubmitCTFRelayerTransaction(ctx, &tx, &submitReq, out)
}

// V2SplitDirectionalWithDepositWallet submits Protocol V2 Router.splitDirectional via a Deposit Wallet WALLET batch.
func (c *Client) V2SplitDirectionalWithDepositWallet(ctx context.Context, req *V2SplitDirectionalRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2SplitDirectionalTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}

// V2MergeDirectionalWithDepositWallet submits Protocol V2 Router.mergeDirectional via a Deposit Wallet WALLET batch.
func (c *Client) V2MergeDirectionalWithDepositWallet(ctx context.Context, req *V2MergeDirectionalRequest, args *DepositWalletCTFArgs, out *relayer.SubmitTransactionResponse) error {
	var tx CTFTransaction
	if err := c.BuildV2MergeDirectionalTx(req, &tx); err != nil {
		return err
	}
	return c.SubmitCTFDepositWalletTransaction(ctx, &tx, args, out)
}
