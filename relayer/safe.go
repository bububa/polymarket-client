package relayer

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	ethmath "github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"

	"github.com/bububa/polymarket-client/internal/polyauth"
)

const (
	zeroAddress = "0x0000000000000000000000000000000000000000"

	safeInitCodeHash = "0x2bce2127ff07fb632d16c8347c4ebf501f4841168bed00d9e6ef715ddb6fcecf"
	safeFactoryName  = "Polymarket Contract Proxy Factory"

	safeFactoryPolygon   = "0xaacFeEa03eb1561C4e67d661e40682Bd20E3541b"
	safeMultisendPolygon = "0xA238CBeb142c10Ef7Ad8442C6D1f9E89e07e7761"

	// SafeMultisendCallOnlyPolygon is the Gnosis Safe MultiSendCallOnly contract on
	// Polygon mainnet, used by multi-call Safe batches such as Directional plans.
	SafeMultisendCallOnlyPolygon = "0x40A2aCCbd92BCA938b02010E17A5b8929b49130D"
)

var (
	safeTxTypeHash = crypto.Keccak256Hash([]byte("SafeTx(address to,uint256 value,bytes data,uint8 operation,uint256 safeTxGas,uint256 baseGas,uint256 gasPrice,address gasToken,address refundReceiver,uint256 nonce)"))

	// Gnosis Safe domain used by current Safe contracts.
	safeDomainTypeHash = crypto.Keccak256Hash([]byte("EIP712Domain(uint256 chainId,address verifyingContract)"))

	safeInitCodeHashBytes = common.HexToHash(safeInitCodeHash)

	safeOwnerSaltArgs       abi.Arguments
	safeMultiSendArgs       abi.Arguments
	safeStructHashArgs      abi.Arguments
	safeDomainSeparatorArgs abi.Arguments
)

func init() {
	mustABIType := func(t string) abi.Type {
		typ, err := abi.NewType(t, "", nil)
		if err != nil {
			panic("relayer: invalid ABI type " + t + ": " + err.Error())
		}
		return typ
	}
	uint8T := mustABIType("uint8")
	uint256T := mustABIType("uint256")
	addressT := mustABIType("address")
	bytes32T := mustABIType("bytes32")
	bytesT := mustABIType("bytes")

	safeOwnerSaltArgs = abi.Arguments{{Type: addressT}}
	safeMultiSendArgs = abi.Arguments{{Type: bytesT}}
	safeStructHashArgs = abi.Arguments{
		{Type: bytes32T},
		{Type: addressT},
		{Type: uint256T},
		{Type: bytes32T},
		{Type: uint8T},
		{Type: uint256T},
		{Type: uint256T},
		{Type: uint256T},
		{Type: addressT},
		{Type: addressT},
		{Type: uint256T},
	}
	safeDomainSeparatorArgs = abi.Arguments{
		{Type: bytes32T},
		{Type: uint256T},
		{Type: addressT},
	}
}

// SafeSubmitTransactionRequest builds and signs a SAFE relayer submit request.
func (c *Client) SafeSubmitTransactionRequest(
	ctx context.Context,
	signer *polyauth.Signer,
	req *SafeSubmitTransactionArgs,
	out *SubmitTransactionRequest,
) error {
	if out == nil {
		return errors.New("relayer: nil submit transaction output")
	}
	if signer == nil {
		return errors.New("relayer: signer is required")
	}
	if req == nil {
		return errors.New("relayer: nil safe transaction args")
	}
	if req.ChainID == 0 {
		return errors.New("relayer: chain id is required")
	}
	if len(req.Transactions) == 0 {
		return errors.New("relayer: at least one safe transaction is required")
	}

	from := strings.TrimSpace(req.From)
	if from == "" {
		from = signer.Address().Hex()
	}
	if !common.IsHexAddress(from) {
		return errors.New("relayer: from must be a valid address")
	}
	from = common.HexToAddress(from).Hex()

	safeAddress := strings.TrimSpace(req.ProxyWallet)
	if safeAddress == "" {
		derived, err := DeriveSafeAddress(common.HexToAddress(from), req.ChainID)
		if err != nil {
			return err
		}
		safeAddress = derived.Hex()
	}
	if !common.IsHexAddress(safeAddress) {
		return errors.New("relayer: safe proxy wallet must be a valid address")
	}
	safeAddress = common.HexToAddress(safeAddress).Hex()

	var multisendOverride common.Address
	if trimmed := strings.TrimSpace(req.SafeMultisend); trimmed != "" {
		if !common.IsHexAddress(trimmed) {
			return errors.New("relayer: safeMultisend must be a valid address")
		}
		multisendOverride = common.HexToAddress(trimmed)
	}

	relayPayload := NonceResponse{Address: from}
	if err := c.getExecuteParams(ctx, &relayPayload, NonceTypeSafe); err != nil {
		return err
	}
	if relayPayload.Nonce == "" {
		return errors.New("relayer: empty safe relayer nonce")
	}

	tx, err := aggregateSafeTransactions(req.Transactions, req.ChainID, multisendOverride)
	if err != nil {
		return err
	}

	const (
		safeTxGas = "0"
		baseGas   = "0"
		gasPrice  = "0"
	)

	gasToken := zeroAddress
	refundReceiver := zeroAddress

	structHash, err := createSafeStructHash(
		&tx,
		safeTxGas,
		baseGas,
		gasPrice,
		gasToken,
		refundReceiver,
		relayPayload.Nonce.String(),
	)
	if err != nil {
		return err
	}

	digest, err := createSafeTypedDataDigest(req.ChainID, common.HexToAddress(safeAddress), structHash)
	if err != nil {
		return err
	}

	// Gnosis Safe checkNSignatures treats v=31/32 as eth_sign over EIP-191 TextHash(digest).
	// This matches Polymarket's official builder-relayer-client and ts-sdk byte-for-byte.
	sig, err := crypto.Sign(accounts.TextHash(digest), signer.PrivateKey())
	if err != nil {
		return fmt.Errorf("relayer: sign safe transaction hash: %w", err)
	}

	packedSig, err := packSafeSignature(sig)
	if err != nil {
		return err
	}

	safeValue := strings.TrimSpace(tx.Value)
	if safeValue == "0" {
		safeValue = ""
	}
	*out = SubmitTransactionRequest{
		Type:        NonceTypeSafe,
		From:        from,
		To:          common.HexToAddress(tx.To).Hex(),
		ProxyWallet: safeAddress,
		Data:        normalizeHex(tx.Data),
		Nonce:       relayPayload.Nonce.String(),
		Signature:   packedSig,
		SignatureParams: &SignatureParams{
			GasPrice:       gasPrice,
			Operation:      strconv.Itoa(int(tx.Operation)),
			SafeTxGas:      safeTxGas,
			BaseGas:        baseGas,
			GasToken:       gasToken,
			RefundReceiver: refundReceiver,
		},
		Metadata: req.Metadata,
		Value:    safeValue,
	}
	return nil
}

// SafeCreateSubmitTransactionRequest builds and signs a SAFE-CREATE relayer submit request
// using EIP-712 CreateProxy typed data matching Polymarket's builder-relayer-client.
func SafeCreateSubmitTransactionRequest(
	signer *polyauth.Signer,
	req *SafeCreateSubmitTransactionArgs,
	out *SubmitTransactionRequest,
) error {
	if out == nil {
		return errors.New("relayer: nil submit transaction output")
	}
	if signer == nil {
		return errors.New("relayer: signer is required")
	}
	if req == nil {
		return errors.New("relayer: nil safe create args")
	}
	if req.ChainID <= 0 {
		return errors.New("relayer: chain id is required")
	}

	from := strings.TrimSpace(req.From)
	if from == "" {
		from = signer.Address().Hex()
	}
	if !common.IsHexAddress(from) {
		return errors.New("relayer: from must be a valid address")
	}
	fromAddr := common.HexToAddress(from)

	var safeFactory common.Address
	if trimmed := strings.TrimSpace(req.SafeFactory); trimmed != "" {
		if !common.IsHexAddress(trimmed) {
			return errors.New("relayer: safe factory must be a valid address")
		}
		safeFactory = common.HexToAddress(trimmed)
	} else {
		config, err := relayerContractConfig(req.ChainID)
		if err != nil {
			return err
		}
		safeFactory = config.SafeFactory
	}

	paymentToken := strings.TrimSpace(req.PaymentToken)
	if paymentToken == "" {
		paymentToken = zeroAddress
	}
	if !common.IsHexAddress(paymentToken) {
		return errors.New("relayer: paymentToken must be a valid address")
	}
	paymentTokenAddr := common.HexToAddress(paymentToken)

	paymentReceiver := strings.TrimSpace(req.PaymentReceiver)
	if paymentReceiver == "" {
		paymentReceiver = zeroAddress
	}
	if !common.IsHexAddress(paymentReceiver) {
		return errors.New("relayer: paymentReceiver must be a valid address")
	}
	paymentReceiverAddr := common.HexToAddress(paymentReceiver)

	payment := defaultZero(req.Payment)
	paymentInt, err := parseDecimalUint256("payment", payment)
	if err != nil {
		return err
	}

	typedData := apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": []apitypes.Type{
				{Name: "name", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
			},
			"CreateProxy": []apitypes.Type{
				{Name: "paymentToken", Type: "address"},
				{Name: "payment", Type: "uint256"},
				{Name: "paymentReceiver", Type: "address"},
			},
		},
		PrimaryType: "CreateProxy",
		Domain: apitypes.TypedDataDomain{
			Name:              safeFactoryName,
			ChainId:           ethmath.NewHexOrDecimal256(req.ChainID),
			VerifyingContract: safeFactory.Hex(),
		},
		Message: apitypes.TypedDataMessage{
			"paymentToken":    paymentTokenAddr.Hex(),
			"payment":         paymentInt.String(),
			"paymentReceiver": paymentReceiverAddr.Hex(),
		},
	}

	sig, err := polyauth.SignTypedData(signer, &typedData)
	if err != nil {
		return fmt.Errorf("relayer: sign safe create typed data: %w", err)
	}

	encodedOwner, err := safeOwnerSaltArgs.Pack(fromAddr)
	if err != nil {
		return fmt.Errorf("relayer: encode safe owner salt: %w", err)
	}
	safeAddress := getCreate2Address(safeInitCodeHashBytes, safeFactory, crypto.Keccak256Hash(encodedOwner))

	*out = SubmitTransactionRequest{
		Type:        NonceTypeSafeCreate,
		From:        fromAddr.Hex(),
		To:          safeFactory.Hex(),
		ProxyWallet: safeAddress.Hex(),
		Data:        "0x",
		Signature:   sig,
		SignatureParams: &SignatureParams{
			PaymentToken:    paymentTokenAddr.Hex(),
			Payment:         paymentInt.String(),
			PaymentReceiver: paymentReceiverAddr.Hex(),
		},
		Metadata: req.Metadata,
	}
	return nil
}

// SafeCreateSubmitTransactionRequest builds and signs a SAFE-CREATE relayer submit request.
func (c *Client) SafeCreateSubmitTransactionRequest(
	_ context.Context,
	signer *polyauth.Signer,
	req *SafeCreateSubmitTransactionArgs,
	out *SubmitTransactionRequest,
) error {
	return SafeCreateSubmitTransactionRequest(signer, req, out)
}

// DeploySafe builds, signs, and submits a SAFE-CREATE request through the relayer.
func (c *Client) DeploySafe(
	ctx context.Context,
	signer *polyauth.Signer,
	req *SafeCreateSubmitTransactionArgs,
	out *SubmitTransactionResponse,
) error {
	var submitReq SubmitTransactionRequest
	if err := c.SafeCreateSubmitTransactionRequest(ctx, signer, req, &submitReq); err != nil {
		return err
	}
	return c.SubmitTransaction(ctx, &submitReq, out)
}

func aggregateSafeTransactions(txs []SafeTransaction, chainID int64, multisendOverride common.Address) (SafeTransaction, error) {
	if len(txs) == 0 {
		return SafeTransaction{}, errors.New("relayer: no safe transactions")
	}
	if len(txs) == 1 {
		tx := txs[0]
		if tx.Value == "" {
			tx.Value = "0"
		}
		if tx.Data == "" {
			tx.Data = "0x"
		}
		if !common.IsHexAddress(tx.To) {
			return SafeTransaction{}, errors.New("relayer: safe tx to must be a valid address")
		}
		tx.To = common.HexToAddress(tx.To).Hex()
		tx.Data = normalizeHex(tx.Data)
		return tx, nil
	}

	multisend := multisendOverride
	if multisend == (common.Address{}) {
		config, err := relayerContractConfig(chainID)
		if err != nil {
			return SafeTransaction{}, err
		}
		multisend = config.SafeMultisend
	}
	var out SafeTransaction
	if err := CreateSafeMultiSendTransaction(txs, multisend, &out); err != nil {
		return SafeTransaction{}, err
	}
	return out, nil
}

// CreateSafeMultiSendTransaction writes a Safe DelegateCall transaction to MultiSend into out.
func CreateSafeMultiSendTransaction(txs []SafeTransaction, safeMultisend common.Address, out *SafeTransaction) error {
	if out == nil {
		return ErrNilOutput
	}
	if len(txs) == 0 {
		return errors.New("relayer: no safe transactions")
	}

	encodedTxs := make([]byte, 0, len(txs)*128)
	var wordBuf [32]byte
	for _, tx := range txs {
		if !common.IsHexAddress(tx.To) {
			return errors.New("relayer: safe tx to must be a valid address")
		}

		data, err := hexutil.Decode(normalizeHex(tx.Data))
		if err != nil {
			return fmt.Errorf("relayer: decode safe tx data: %w", err)
		}

		value := tx.Value
		if strings.TrimSpace(value) == "" {
			value = "0"
		}
		valueInt, err := parseDecimalUint256("value", value)
		if err != nil {
			return err
		}

		dataLen := big.NewInt(int64(len(data)))

		encodedTxs = append(encodedTxs, byte(tx.Operation))
		encodedTxs = append(encodedTxs, common.HexToAddress(tx.To).Bytes()...)
		valueInt.FillBytes(wordBuf[:])
		encodedTxs = append(encodedTxs, wordBuf[:]...)
		dataLen.FillBytes(wordBuf[:])
		encodedTxs = append(encodedTxs, wordBuf[:]...)
		encodedTxs = append(encodedTxs, data...)
	}

	payload, err := safeMultiSendArgs.Pack(encodedTxs)
	if err != nil {
		return fmt.Errorf("relayer: encode multisend bytes: %w", err)
	}

	// multiSend(bytes) selector.
	fullData := make([]byte, 4+len(payload))
	fullData[0], fullData[1], fullData[2], fullData[3] = 0x8d, 0x80, 0xff, 0x0a
	copy(fullData[4:], payload)

	*out = SafeTransaction{
		To:        safeMultisend.Hex(),
		Operation: OperationDelegateCall,
		Data:      hexutil.Encode(fullData),
		Value:     "0",
	}
	return nil
}

func createSafeStructHash(
	tx *SafeTransaction,
	safeTxGas string,
	baseGas string,
	gasPrice string,
	gasToken string,
	refundReceiver string,
	nonce string,
) (common.Hash, error) {
	if !common.IsHexAddress(tx.To) {
		return common.Hash{}, errors.New("relayer: safe tx to must be a valid address")
	}

	value, err := parseDecimalUint256("value", defaultZero(tx.Value))
	if err != nil {
		return common.Hash{}, err
	}
	data, err := hexutil.Decode(normalizeHex(tx.Data))
	if err != nil {
		return common.Hash{}, fmt.Errorf("relayer: decode safe tx data: %w", err)
	}
	safeTxGasInt, err := parseDecimalUint256("safeTxGas", safeTxGas)
	if err != nil {
		return common.Hash{}, err
	}
	baseGasInt, err := parseDecimalUint256("baseGas", baseGas)
	if err != nil {
		return common.Hash{}, err
	}
	gasPriceInt, err := parseDecimalUint256("gasPrice", gasPrice)
	if err != nil {
		return common.Hash{}, err
	}
	if !common.IsHexAddress(gasToken) {
		return common.Hash{}, errors.New("relayer: gasToken must be a valid address")
	}
	if !common.IsHexAddress(refundReceiver) {
		return common.Hash{}, errors.New("relayer: refundReceiver must be a valid address")
	}
	nonceInt, err := parseDecimalUint256("nonce", nonce)
	if err != nil {
		return common.Hash{}, err
	}

	encoded, err := safeStructHashArgs.Pack(
		safeTxTypeHash,
		common.HexToAddress(tx.To),
		value,
		crypto.Keccak256Hash(data),
		uint8(tx.Operation),
		safeTxGasInt,
		baseGasInt,
		gasPriceInt,
		common.HexToAddress(gasToken),
		common.HexToAddress(refundReceiver),
		nonceInt,
	)
	if err != nil {
		return common.Hash{}, fmt.Errorf("relayer: encode safe struct hash: %w", err)
	}

	return crypto.Keccak256Hash(encoded), nil
}

func createSafeTypedDataDigest(chainID int64, safe common.Address, structHash common.Hash) ([]byte, error) {
	domainEncoded, err := safeDomainSeparatorArgs.Pack(
		safeDomainTypeHash,
		big.NewInt(chainID),
		safe,
	)
	if err != nil {
		return nil, fmt.Errorf("relayer: encode safe domain separator: %w", err)
	}

	domainSeparator := crypto.Keccak256Hash(domainEncoded)

	var data [2 + 32 + 32]byte
	data[0], data[1] = 0x19, 0x01
	copy(data[2:34], domainSeparator[:])
	copy(data[34:66], structHash[:])

	return crypto.Keccak256(data[:]), nil
}

func packSafeSignature(sig []byte) (string, error) {
	if len(sig) != 65 {
		return "", fmt.Errorf("relayer: invalid signature length %d", len(sig))
	}

	vRaw := sig[64]
	var v byte
	switch vRaw {
	case 0, 1:
		v = vRaw + 31
	case 27, 28:
		v = vRaw + 4
	default:
		return "", fmt.Errorf("relayer: invalid signature v %d", vRaw)
	}

	var out [65]byte
	copy(out[0:64], sig[0:64])
	out[64] = v

	return hexutil.Encode(out[:]), nil
}

func DeriveSafeAddress(owner common.Address, chainID int64) (common.Address, error) {
	config, err := relayerContractConfig(chainID)
	if err != nil {
		return common.Address{}, err
	}

	encoded, err := safeOwnerSaltArgs.Pack(owner)
	if err != nil {
		return common.Address{}, fmt.Errorf("relayer: encode safe owner salt: %w", err)
	}

	salt := crypto.Keccak256Hash(encoded)
	return getCreate2Address(safeInitCodeHashBytes, config.SafeFactory, salt), nil
}

func getCreate2Address(bytecodeHash common.Hash, factory common.Address, salt common.Hash) common.Address {
	var buf [1 + 20 + 32 + 32]byte
	buf[0] = 0xff
	copy(buf[1:21], factory[:])
	copy(buf[21:53], salt[:])
	copy(buf[53:85], bytecodeHash[:])

	return common.BytesToAddress(crypto.Keccak256(buf[:])[12:])
}

type relayerContracts struct {
	SafeFactory   common.Address
	SafeMultisend common.Address
}

func relayerContractConfig(chainID int64) (relayerContracts, error) {
	switch chainID {
	case 137, 80002:
		return relayerContracts{
			SafeFactory:   common.HexToAddress(safeFactoryPolygon),
			SafeMultisend: common.HexToAddress(safeMultisendPolygon),
		}, nil
	default:
		return relayerContracts{}, fmt.Errorf("relayer: unsupported chain id %d", chainID)
	}
}

func normalizeHex(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "0x"
	}
	if strings.HasPrefix(v, "0x") || strings.HasPrefix(v, "0X") {
		return v
	}
	return "0x" + v
}

func defaultZero(v string) string {
	if trimmed := strings.TrimSpace(v); trimmed != "" {
		return trimmed
	}
	return "0"
}
