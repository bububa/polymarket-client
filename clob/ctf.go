package clob

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"

	"github.com/bububa/polymarket-client/relayer"
)

// BuildSplitPositionTx writes the destination and calldata for splitPosition into out.
func (c *Client) BuildSplitPositionTx(req *SplitPositionRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil split position request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}

	collateralToken, err := c.NormalizeCollateralToken(req.CollateralToken)
	if err != nil {
		return err
	}

	if err := validateHashRequired("condition id", req.ConditionID); err != nil {
		return err
	}
	if err := validateBigIntSliceRequired("partition", req.Partition); err != nil {
		return err
	}
	if err := validateBigIntRequired("amount", req.Amount); err != nil {
		return err
	}

	data, err := ctfABI.Pack("splitPosition", collateralToken, req.ParentCollectionID, req.ConditionID, req.Partition, req.Amount)
	if err != nil {
		return fmt.Errorf("ctf: pack splitPosition: %w", err)
	}
	to, err := c.contractAddress(func(cc ContractConfig) common.Address {
		if req.NegRisk {
			return cc.NegRiskCTFCollateralAdapter
		}
		return cc.CTFCollateralAdapter
	})
	if err != nil {
		return err
	}
	*out = CTFTransaction{To: to, Data: data}
	return nil
}

// BuildMergePositionsTx writes the destination and calldata for mergePositions into out.
func (c *Client) BuildMergePositionsTx(req *MergePositionsRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil merge position request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}

	collateralToken, err := c.NormalizeCollateralToken(req.CollateralToken)
	if err != nil {
		return err
	}

	if err := validateHashRequired("condition id", req.ConditionID); err != nil {
		return err
	}
	if err := validateBigIntSliceRequired("partition", req.Partition); err != nil {
		return err
	}
	if err := validateBigIntRequired("amount", req.Amount); err != nil {
		return err
	}

	data, err := ctfABI.Pack("mergePositions", collateralToken, req.ParentCollectionID, req.ConditionID, req.Partition, req.Amount)
	if err != nil {
		return fmt.Errorf("ctf: pack mergePositions: %w", err)
	}
	to, err := c.contractAddress(func(cc ContractConfig) common.Address {
		if req.NegRisk {
			return cc.NegRiskCTFCollateralAdapter
		}
		return cc.CTFCollateralAdapter
	})
	if err != nil {
		return err
	}
	*out = CTFTransaction{To: to, Data: data}
	return nil
}

// BuildRedeemPositionsTx writes the destination and calldata for redeemPositions into out.
func (c *Client) BuildRedeemPositionsTx(req *RedeemPositionsRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil redeem position request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}

	collateralToken, err := c.NormalizeCollateralToken(req.CollateralToken)
	if err != nil {
		return err
	}

	if err := validateHashRequired("condition id", req.ConditionID); err != nil {
		return err
	}
	if err := validateBigIntSliceRequired("index sets", req.IndexSets); err != nil {
		return err
	}

	data, err := ctfABI.Pack("redeemPositions", collateralToken, req.ParentCollectionID, req.ConditionID, req.IndexSets)
	if err != nil {
		return fmt.Errorf("ctf: pack redeemPositions: %w", err)
	}
	to, err := c.contractAddress(func(cc ContractConfig) common.Address { return cc.CTFCollateralAdapter })
	if err != nil {
		return err
	}
	*out = CTFTransaction{To: to, Data: data}
	return nil
}

// BuildRedeemNegRiskTx writes the destination and calldata for V2 neg-risk
// redemption through the NegRiskCTFCollateralAdapter.
//
// It uses the CTF-compatible redeemPositions(address,bytes32,bytes32,uint256[])
// adapter interface. RedeemNegRiskRequest.Amounts is ignored on this V2 path.
func (c *Client) BuildRedeemNegRiskTx(req *RedeemNegRiskRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil neg-risk redeem request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateHashRequired("condition id", req.ConditionID); err != nil {
		return err
	}

	cc, err := Contracts(c.auth.ChainID)
	if err != nil {
		return err
	}

	data, err := ctfABI.Pack(
		"redeemPositions",
		cc.Collateral,
		common.Hash{},
		req.ConditionID,
		BinaryPartition(),
	)
	if err != nil {
		return fmt.Errorf("ctf: pack neg-risk redeemPositions: %w", err)
	}
	*out = CTFTransaction{To: cc.NegRiskCTFCollateralAdapter, Data: data}
	return nil
}

// BuildConvertPositionsTx writes the destination and calldata for a V2 neg-risk
// collateral adapter convertPositions call into out. The V2 adapter delegates
// to the legacy NegRiskAdapter and wraps collateral output back into pUSD.
func (c *Client) BuildConvertPositionsTx(req *ConvertPositionsRequest, out *CTFTransaction) error {
	if req == nil {
		return errors.New("polymarket: nil convert positions request")
	}
	if err := validateCTFTransactionOutput(out); err != nil {
		return err
	}
	if err := validateHashRequired("market id", req.MarketID); err != nil {
		return err
	}
	if err := validateBigIntRequired("index set", req.IndexSet); err != nil {
		return err
	}
	if err := validateBigIntRequired("amount", req.Amount); err != nil {
		return err
	}

	data, err := negRiskABI.Pack("convertPositions", req.MarketID, req.IndexSet, req.Amount)
	if err != nil {
		return fmt.Errorf("ctf: pack neg-risk convertPositions: %w", err)
	}
	to, err := c.contractAddress(func(cc ContractConfig) common.Address { return cc.NegRiskCTFCollateralAdapter })
	if err != nil {
		return err
	}
	*out = CTFTransaction{To: to, Data: data}
	return nil
}

// SplitPosition submits a splitPosition transaction and writes its receipt into out.
func (c *Client) SplitPosition(ctx context.Context, req *SplitPositionRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildSplitPositionTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// MergePositions submits a mergePositions transaction and writes its receipt into out.
func (c *Client) MergePositions(ctx context.Context, req *MergePositionsRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildMergePositionsTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// RedeemPositions submits a redeemPositions transaction and writes its receipt into out.
func (c *Client) RedeemPositions(ctx context.Context, req *RedeemPositionsRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildRedeemPositionsTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// RedeemNegRisk submits a neg-risk adapter redemption transaction and writes its receipt into out.
func (c *Client) RedeemNegRisk(ctx context.Context, req *RedeemNegRiskRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildRedeemNegRiskTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// ConvertPositions submits a V2 neg-risk collateral adapter convertPositions
// transaction and writes its receipt into out.
func (c *Client) ConvertPositions(ctx context.Context, req *ConvertPositionsRequest, out *TxReceipt) error {
	var tx CTFTransaction
	if err := c.BuildConvertPositionsTx(req, &tx); err != nil {
		return err
	}
	return c.sendCTFTxAndWait(ctx, &tx, out)
}

// SubmitCTFRelayerTransaction submits built CTF calldata through the configured relayer.
func (c *Client) SubmitCTFRelayerTransaction(ctx context.Context, tx *CTFTransaction, req *RelayerCTFRequest, out *relayer.SubmitTransactionResponse) error {
	if tx == nil {
		return errors.New("polymarket: nil CTF transaction")
	}
	if req == nil {
		return errors.New("polymarket: nil relayer CTF request")
	}
	if strings.TrimSpace(req.ProxyWallet) == "" {
		return errors.New("polymarket: proxy wallet is required")
	}
	if !common.IsHexAddress(req.ProxyWallet) {
		return fmt.Errorf("polymarket: proxy wallet must be a valid hex address")
	}
	to := strings.TrimSpace(req.To)
	if to == "" {
		to = tx.To.Hex()
	}
	data := strings.TrimSpace(req.Data)
	if data == "" {
		data = hexutil.Encode(tx.Data)
	}
	return c.SubmitRelayerTransaction(ctx, &relayer.SubmitTransactionRequest{
		From:            req.From,
		To:              to,
		ProxyWallet:     req.ProxyWallet,
		Data:            data,
		Nonce:           req.Nonce,
		Signature:       req.Signature,
		SignatureParams: req.SignatureParams,
		Type:            req.Type,
		Metadata:        req.Metadata,
		Value:           req.Value,
	}, out)
}

// ConditionID computes the CTF condition ID for oracle, question ID, and slot count.
func ConditionID(oracle common.Address, questionID common.Hash, outcomeSlotCount uint) common.Hash {
	buf := make([]byte, 0, 84)
	buf = append(buf, oracle.Bytes()...)
	buf = append(buf, questionID.Bytes()...)
	n := new(big.Int).SetUint64(uint64(outcomeSlotCount))
	slot := make([]byte, 32)
	n.FillBytes(slot)
	buf = append(buf, slot...)
	return crypto.Keccak256Hash(buf)
}

var (
	// bn254FieldPrime is the alt_bn128 base field modulus P used by Gnosis CTHelpers.getCollectionId.
	bn254FieldPrime, _ = new(big.Int).SetString("21888242871839275222246405745257275088696311157297823662689037894645226208583", 10)
	// bn254SqrtExp = (P + 1) / 4 (valid since P ≡ 3 mod 4).
	bn254SqrtExp = new(big.Int).Rsh(new(big.Int).Add(bn254FieldPrime, big.NewInt(1)), 2)
	bn254CurveB  = big.NewInt(3)
	bn254Bit254  = new(big.Int).Lsh(big.NewInt(1), 254)
	bn254Mask254 = new(big.Int).Sub(bn254Bit254, big.NewInt(1))
)

// CollectionID computes the Gnosis CTF collection ID for a condition and index set
// using the exact alt_bn128 curve algorithm from CTHelpers.getCollectionId.
// Returns the zero hash if indexSet is nil, non-positive, or exceeds uint256.
func CollectionID(parentCollectionID common.Hash, conditionID common.Hash, indexSet *big.Int) common.Hash {
	if indexSet == nil || indexSet.Sign() <= 0 || indexSet.BitLen() > 256 {
		return common.Hash{}
	}
	inner := make([]byte, 64)
	copy(inner[:32], conditionID.Bytes())
	indexSet.FillBytes(inner[32:64])
	initVal := new(big.Int).SetBytes(crypto.Keccak256(inner))
	odd := initVal.Bit(255) == 1

	one := big.NewInt(1)
	x1 := new(big.Int).Set(initVal)
	var y1 *big.Int
	for {
		x1.Add(x1, one)
		x1.Mod(x1, bn254FieldPrime)
		yy := bn254RHS(x1)
		cand := new(big.Int).Exp(yy, bn254SqrtExp, bn254FieldPrime)
		check := new(big.Int).Mul(cand, cand)
		check.Mod(check, bn254FieldPrime)
		if check.Cmp(yy) == 0 {
			y1 = cand
			break
		}
	}
	if (odd && y1.Bit(0) == 0) || (!odd && y1.Bit(0) == 1) {
		y1.Sub(bn254FieldPrime, y1)
	}

	parentInt := new(big.Int).SetBytes(parentCollectionID.Bytes())
	if parentInt.Sign() != 0 {
		odd2 := parentInt.Bit(254) == 1
		x2 := new(big.Int).And(parentInt, bn254Mask254)
		yy2 := bn254RHS(x2)
		y2 := new(big.Int).Exp(yy2, bn254SqrtExp, bn254FieldPrime)
		check2 := new(big.Int).Mul(y2, y2)
		check2.Mod(check2, bn254FieldPrime)
		if check2.Cmp(yy2) != 0 {
			return common.Hash{}
		}
		if (odd2 && y2.Bit(0) == 0) || (!odd2 && y2.Bit(0) == 1) {
			y2.Sub(bn254FieldPrime, y2)
		}
		x1, y1 = bn254AddAffine(x1, y1, x2, y2)
		if x1 == nil {
			return common.Hash{}
		}
	}

	out := new(big.Int).Set(x1)
	if y1.Bit(0) == 1 {
		out.Xor(out, bn254Bit254)
	}
	var res [32]byte
	out.FillBytes(res[:])
	return common.BytesToHash(res[:])
}

func bn254RHS(x *big.Int) *big.Int {
	x2 := new(big.Int).Mul(x, x)
	x2.Mod(x2, bn254FieldPrime)
	x3 := new(big.Int).Mul(x2, x)
	x3.Mod(x3, bn254FieldPrime)
	x3.Add(x3, bn254CurveB)
	x3.Mod(x3, bn254FieldPrime)
	return x3
}

func bn254AddAffine(x1, y1, x2, y2 *big.Int) (*big.Int, *big.Int) {
	if x1.Cmp(x2) == 0 {
		sumY := new(big.Int).Add(y1, y2)
		sumY.Mod(sumY, bn254FieldPrime)
		if sumY.Sign() == 0 {
			return nil, nil // point at infinity
		}
		// Point doubling: lambda = (3 * x1^2) / (2 * y1) mod P
		num := new(big.Int).Mul(x1, x1)
		num.Mod(num, bn254FieldPrime)
		num.Mul(num, bn254CurveB)
		num.Mod(num, bn254FieldPrime)
		den := new(big.Int).Lsh(y1, 1)
		den.Mod(den, bn254FieldPrime)
		inv := new(big.Int).ModInverse(den, bn254FieldPrime)
		if inv == nil {
			return nil, nil
		}
		lambda := new(big.Int).Mul(num, inv)
		lambda.Mod(lambda, bn254FieldPrime)
		return bn254FinishAdd(x1, y1, x2, lambda)
	}
	// Distinct points: lambda = (y2 - y1) / (x2 - x1) mod P
	num := new(big.Int).Sub(y2, y1)
	num.Mod(num, bn254FieldPrime)
	den := new(big.Int).Sub(x2, x1)
	den.Mod(den, bn254FieldPrime)
	inv := new(big.Int).ModInverse(den, bn254FieldPrime)
	if inv == nil {
		return nil, nil
	}
	lambda := new(big.Int).Mul(num, inv)
	lambda.Mod(lambda, bn254FieldPrime)
	return bn254FinishAdd(x1, y1, x2, lambda)
}

func bn254FinishAdd(x1, y1, x2, lambda *big.Int) (*big.Int, *big.Int) {
	x3 := new(big.Int).Mul(lambda, lambda)
	x3.Sub(x3, x1)
	x3.Sub(x3, x2)
	x3.Mod(x3, bn254FieldPrime)

	y3 := new(big.Int).Sub(x1, x3)
	y3.Mul(y3, lambda)
	y3.Sub(y3, y1)
	y3.Mod(y3, bn254FieldPrime)
	return x3, y3
}

// PositionID computes the CTF ERC1155 position ID for a collateral token and collection.
func PositionID(collateralToken common.Address, collectionID common.Hash) *big.Int {
	buf := make([]byte, 0, 52)
	buf = append(buf, collateralToken.Bytes()...)
	buf = append(buf, collectionID.Bytes()...)
	h := crypto.Keccak256Hash(buf)
	return new(big.Int).SetBytes(h.Bytes())
}

func (c *Client) contractAddress(field func(ContractConfig) common.Address) (common.Address, error) {
	config, err := Contracts(c.auth.ChainID)
	if err != nil {
		return common.Address{}, err
	}
	return field(config), nil
}

func (c *Client) sendCTFTxAndWait(ctx context.Context, txRequest *CTFTransaction, out *TxReceipt) error {
	if out == nil {
		return errors.New("ctf: receipt output is required")
	}
	if txRequest == nil {
		return errors.New("ctf: transaction request is required")
	}
	if c.auth.Signer == nil {
		return errors.New("ctf: signer is required")
	}
	if c.rpcURL == "" {
		return errors.New("ctf: rpc url is required")
	}
	ec, err := ethclient.DialContext(ctx, c.rpcURL)
	if err != nil {
		return fmt.Errorf("ctf: dial rpc: %w", err)
	}
	defer ec.Close()

	key := c.auth.Signer.PrivateKey()
	from := crypto.PubkeyToAddress(key.PublicKey)
	nonce, err := ec.PendingNonceAt(ctx, from)
	if err != nil {
		return fmt.Errorf("ctf: get nonce: %w", err)
	}

	chainID := big.NewInt(c.auth.ChainID)
	gasTipCap, err := ec.SuggestGasTipCap(ctx)
	if err != nil {
		return fmt.Errorf("ctf: suggest gas tip cap: %w", err)
	}
	head, err := ec.HeaderByNumber(ctx, nil)
	if err != nil {
		return fmt.Errorf("ctf: get latest header: %w", err)
	}
	var gasFeeCap *big.Int
	if head != nil && head.BaseFee != nil {
		gasFeeCap = new(big.Int).Add(gasTipCap, new(big.Int).Mul(head.BaseFee, big.NewInt(2)))
	} else {
		gasPrice, gpErr := ec.SuggestGasPrice(ctx)
		if gpErr != nil {
			return fmt.Errorf("ctf: suggest gas price: %w", gpErr)
		}
		gasFeeCap = gasPrice
	}
	msg := ethereum.CallMsg{From: from, To: &txRequest.To, Data: txRequest.Data, GasFeeCap: gasFeeCap, GasTipCap: gasTipCap}
	gasLimit, err := ec.EstimateGas(ctx, msg)
	if err != nil {
		return fmt.Errorf("ctf: estimate gas: %w", err)
	}
	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     nonce,
		GasFeeCap: gasFeeCap,
		GasTipCap: gasTipCap,
		Gas:       gasLimit,
		To:        &txRequest.To,
		Value:     big.NewInt(0),
		Data:      txRequest.Data,
	})
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(chainID), key)
	if err != nil {
		return fmt.Errorf("ctf: sign tx: %w", err)
	}
	if err := ec.SendTransaction(ctx, signed); err != nil {
		return fmt.Errorf("ctf: send tx: %w", err)
	}
	receipt, err := waitForReceipt(ctx, ec, signed.Hash())
	if err != nil {
		return err
	}
	if receipt.Status == types.ReceiptStatusFailed {
		return fmt.Errorf("ctf: transaction %s reverted", signed.Hash().Hex())
	}
	var blockNumber uint64
	if receipt.BlockNumber != nil {
		blockNumber = receipt.BlockNumber.Uint64()
	}
	*out = TxReceipt{Hash: receipt.TxHash, BlockNumber: blockNumber}
	return nil
}

func waitForReceipt(ctx context.Context, ec *ethclient.Client, txHash common.Hash) (*types.Receipt, error) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("ctf: waiting for receipt %s: %w", txHash.Hex(), ctx.Err())
		case <-ticker.C:
			receipt, err := ec.TransactionReceipt(ctx, txHash)
			if err == nil {
				return receipt, nil
			}
			if !errors.Is(err, ethereum.NotFound) {
				return nil, fmt.Errorf("ctf: get receipt %s: %w", txHash.Hex(), err)
			}
		}
	}
}

func validateCTFTransactionOutput(out *CTFTransaction) error {
	if out == nil {
		return errors.New("polymarket: nil CTF transaction output")
	}
	return nil
}

func validateHashRequired(name string, h common.Hash) error {
	if h == (common.Hash{}) {
		return fmt.Errorf("polymarket: %s is required", name)
	}
	return nil
}

func validateBigIntRequired(name string, v *big.Int) error {
	if v == nil {
		return fmt.Errorf("polymarket: %s is required", name)
	}
	if v.Sign() <= 0 {
		return fmt.Errorf("polymarket: %s must be positive", name)
	}
	if v.BitLen() > 256 {
		return fmt.Errorf("polymarket: %s overflows uint256", name)
	}
	return nil
}

func validateBigIntSliceRequired(name string, values []*big.Int) error {
	if len(values) == 0 {
		return fmt.Errorf("polymarket: %s is required", name)
	}
	for i, v := range values {
		if v == nil {
			return fmt.Errorf("polymarket: %s[%d] is required", name, i)
		}
		if v.Sign() <= 0 {
			return fmt.Errorf("polymarket: %s[%d] must be positive", name, i)
		}
		if v.BitLen() > 256 {
			return fmt.Errorf("polymarket: %s[%d] overflows uint256", name, i)
		}
	}
	return nil
}
