package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bububa/polymarket-client/clob"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const (
	withdrawPath         = "/v1/account/withdraw"
	internalTransferPath = "/v1/account/internal-transfer"
)

// ErrCollateralResultUnknown means a signed withdrawal or transfer may have applied.
var ErrCollateralResultUnknown = errors.New("perps: collateral operation result is unknown")

// WithdrawalParams requests pUSD base units from the signing owner's Perps
// account to its Polymarket wallet.
type WithdrawalParams struct {
	Owner  Signer
	Amount *big.Int
	To     string
}

// InternalTransferParams requests decimal pUSD for another Perps account.
type InternalTransferParams struct {
	Signer Signer
	// Account is the source owner. Omit it for owner signing; a trading proxy
	// must specify it and can only transfer within an enabled account group.
	Account string
	To      string
	Amount  string
	Label   string // Optional, unsigned correlation metadata, up to 64 UTF-8 bytes.
}

// SignedCollateral is an immutable, signed withdrawal or internal transfer.
// Keep it for reconciliation and any explicitly authorized replay.
type SignedCollateral struct {
	path    string
	payload json.RawMessage
}

// CollateralReceipt identifies the accepted withdrawal or transfer. Exactly
// one ID is present. An accepted receipt does not confirm settlement.
type CollateralReceipt struct {
	WithdrawalID *uint64 `json:"withdraw_id,omitempty"`
	TransferID   *uint64 `json:"transfer_id,omitempty"`
}

type collateralArgs struct {
	Account string `json:"account,omitempty"`
	Token   string `json:"token,omitempty"`
	Amount  string `json:"amount,omitempty"`
	To      string `json:"to,omitempty"`
}

// PrepareWithdrawal validates and signs a withdrawal without submitting it.
func PrepareWithdrawal(ctx context.Context, params *WithdrawalParams) (*SignedCollateral, error) {
	if params == nil {
		return nil, errors.New("perps: withdrawal params are required")
	}
	salt, err := accountSigningSalt(ctx, params.Owner)
	if err != nil {
		return nil, err
	}
	return prepareWithdrawal(ctx, params, salt, time.Now().Unix())
}

func prepareWithdrawal(
	ctx context.Context, params *WithdrawalParams, salt uint64, timestamp int64,
) (*SignedCollateral, error) {
	if !positiveUint256(params.Amount) || !validAddress(params.To) {
		return nil, errors.New("perps: withdrawal requires a positive uint256 amount and destination wallet")
	}
	args := collateralArgs{
		Account: params.Owner.Address().Hex(), Token: clob.ContractAddressPUSD,
		Amount: params.Amount.String(), To: params.To,
	}
	data := withdrawalTypedData(args, salt, timestamp)
	body := signedAccountBody{
		Operation: signedAccountOperation{Type: "withdraw", Args: args},
		Salt:      &salt, Timestamp: timestamp,
	}
	payload, err := signAccountBody(ctx, params.Owner, &body, &data)
	if err != nil {
		return nil, err
	}
	return &SignedCollateral{path: withdrawPath, payload: payload}, nil
}

func withdrawalTypedData(args collateralArgs, salt uint64, timestamp int64) apitypes.TypedData {
	fields := []apitypes.Type{
		{Name: "account", Type: "address"},
		{Name: "token", Type: "address"},
		{Name: "amount", Type: "uint256"},
		{Name: "fee", Type: "uint256"},
		{Name: "to", Type: "address"},
	}
	message := apitypes.TypedDataMessage{
		"account": args.Account, "token": args.Token, "amount": args.Amount, "fee": "0", "to": args.To,
	}
	data := proxyTypedData(polygonID, "Withdraw", fields, message, salt, timestamp)
	data.Types["EIP712Domain"] = append(data.Types["EIP712Domain"],
		apitypes.Type{Name: "verifyingContract", Type: "address"})
	data.Domain.VerifyingContract = clob.ContractAddressPerpsDeposit
	return data
}

// PrepareInternalTransfer validates and signs a transfer without submitting it.
func PrepareInternalTransfer(ctx context.Context, params *InternalTransferParams) (*SignedCollateral, error) {
	if params == nil {
		return nil, errors.New("perps: internal transfer params are required")
	}
	salt, err := accountSigningSalt(ctx, params.Signer)
	if err != nil {
		return nil, err
	}
	account := params.Account
	if account == "" {
		account = params.Signer.Address().Hex()
	}
	if !validAddress(account) || !validAddress(params.To) || strings.EqualFold(account, params.To) {
		return nil, errors.New("perps: internal transfer requires distinct source and destination accounts")
	}
	amount, err := parseTradeDecimal(params.Amount)
	if err != nil || !amount.IsPositive() {
		return nil, errors.New("perps: internal transfer amount must be a positive decimal")
	}
	if len(params.Label) > 64 || !utf8.ValidString(params.Label) {
		return nil, errors.New("perps: internal transfer label must be at most 64 UTF-8 bytes")
	}
	args := collateralArgs{Account: account, Token: clob.ContractAddressPUSD, Amount: params.Amount, To: params.To}
	body := signedAccountBody{
		Operation: signedAccountOperation{Type: "internalTransfer", Args: args},
		Salt:      &salt, Timestamp: time.Now().UnixMilli(), Label: params.Label,
	}
	payload, err := prepareAccountOp(ctx, params.Signer, &body, []any{args.Account, args.Token, args.Amount, args.To})
	if err != nil {
		return nil, err
	}
	return &SignedCollateral{path: internalTransferPath, payload: payload}, nil
}

// SubmitCollateral sends one signed request. A missing or indeterminate receipt
// leaves out unchanged. The SDK never retries or signs a replacement.
func (c *Client) SubmitCollateral(ctx context.Context, signed *SignedCollateral, out *CollateralReceipt) error {
	if out == nil {
		return ErrNilOutput
	}
	if signed == nil || len(signed.payload) == 0 {
		return errors.New("perps: signed collateral operation is required")
	}
	var result struct {
		operationStatus
		CollateralReceipt
	}
	var raw json.RawMessage
	err := submitAccountWrite(ctx, c, http.MethodPost, signed.path, signed.payload, &raw, ErrCollateralResultUnknown)
	if err != nil {
		if api, ok := errors.AsType[*APIError](err); ok && api.StatusCode == http.StatusServiceUnavailable &&
			api.Code == "address_book_unavailable" {
			return api // The documented address-book check runs before submission.
		}
		return err
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("%w: decode collateral acknowledgement: %w", ErrCollateralResultUnknown, err)
	}
	if rejection := receiptRejection(result.operationStatus); rejection != nil {
		rejection.Body = raw
		if indeterminateAccountRejection(rejection.Code) {
			return fmt.Errorf("%w: %w", ErrCollateralResultUnknown, rejection)
		}
		return rejection
	}
	validWithdrawal := signed.path == withdrawPath && result.WithdrawalID != nil && result.TransferID == nil
	validTransfer := signed.path == internalTransferPath && result.TransferID != nil && result.WithdrawalID == nil
	if result.Status != "ok" || result.Error != "" || (!validWithdrawal && !validTransfer) {
		return fmt.Errorf("%w: invalid collateral acknowledgement", ErrCollateralResultUnknown)
	}
	*out = result.CollateralReceipt
	return nil
}

func positiveUint256(amount *big.Int) bool {
	return amount != nil && amount.Sign() > 0 && amount.BitLen() <= 256
}
