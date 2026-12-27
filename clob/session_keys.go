package clob

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

// SessionKeyScope identifies a venue scope granted to a Deposit Wallet Session Key.
type SessionKeyScope string

const (
	SessionKeyScopeCLOB      SessionKeyScope = "CLOB"
	SessionKeyScopeCombosRFQ SessionKeyScope = "COMBOSRFQ"
	SessionKeyScopeAll       SessionKeyScope = "ALL"

	// SessionKeyDefaultTTL follows the unified TypeScript SDK (4,315 hours).
	// The session key guide describes a nominal 180-day validity window.
	SessionKeyDefaultTTL = 4315 * time.Hour
)

const sessionKeyABIJSON = `[
  {"type":"function","name":"authorizeSessionSigner","stateMutability":"nonpayable","inputs":[{"name":"sessionSigner","type":"address"},{"name":"validUntil","type":"uint256"}],"outputs":[]},
  {"type":"function","name":"revokeSessionSigner","stateMutability":"nonpayable","inputs":[{"name":"sessionSigner","type":"address"}],"outputs":[]}
]`

var sessionKeyABI = mustParseComboABI(sessionKeyABIJSON)

// SessionSigner describes an active, non-revoked session key on a Deposit Wallet.
type SessionSigner struct {
	Address    string            `json:"address"`
	Scopes     []SessionKeyScope `json:"scopes"`
	ValidUntil Int64             `json:"valid_until"`
}

// SessionSignersResponse is returned by GET /v1/user/session-signers.
type SessionSignersResponse struct {
	Wallet  string          `json:"wallet"`
	Signers []SessionSigner `json:"signers"`
}

// AuthorizeSessionSignerArgs configures signing and submitting a Session Key authorization.
type AuthorizeSessionSignerArgs struct {
	// DepositWallet is the Deposit Wallet address. Required.
	DepositWallet string
	// SessionSigner is the EOA address of the Session Key to authorize. Required.
	SessionSigner string
	// Scopes specifies trading venue scopes (e.g. CLOB, COMBOSRFQ) or ALL by itself.
	// Defaults to [SessionKeyScopeAll] when empty.
	Scopes []SessionKeyScope
	// ValidUntil is the Unix timestamp in seconds (must be ~180 days from now).
	// If empty, defaults to now + SessionKeyDefaultTTL.
	ValidUntil string
	// Nonce is the WALLET nonce. If empty, fetched via the configured relayer client.
	Nonce string
	// Deadline is the Unix timestamp in seconds after which the batch expires (at least 10s ahead). Required.
	Deadline string
}

// RevokeSessionSignerArgs configures signing and submitting a Session Key revocation.
type RevokeSessionSignerArgs struct {
	// DepositWallet is the Deposit Wallet address. Required.
	DepositWallet string
	// SessionSigner is the EOA address of the Session Key to revoke. Required.
	SessionSigner string
	// Nonce is the WALLET nonce. If empty, fetched via the configured relayer client.
	Nonce string
	// Deadline is the Unix timestamp in seconds after which the batch expires (at least 10s ahead). Required.
	Deadline string
}

// RelayerSessionKeyClient is the relayer capability used by Session Key helpers.
type RelayerSessionKeyClient interface {
	GetAccountTransactionParams(context.Context, *relayer.NonceResponse, relayer.NonceType) error
	AuthorizeSessionSigner(context.Context, string, *relayer.AuthorizeSessionSignerRequest, *relayer.SessionSignerOperationResponse) error
	RevokeSessionSigner(context.Context, string, *relayer.RevokeSessionSignerRequest, *relayer.SessionSignerOperationResponse) error
}

// GetSessionSigners lists active, unexpired, non-revoked Session Keys for the caller's Deposit Wallet
// via GET /v1/user/session-signers. Requires the wallet owner and L2 auth.
func (c *Client) GetSessionSigners(ctx context.Context, out *SessionSignersResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if c.sessionSigner || c.Signer() == nil {
		return errors.New("polymarket: listing session signers requires the deposit wallet owner")
	}
	var response SessionSignersResponse
	if err := c.do(ctx, http.MethodGet, "/v1/user/session-signers", nil, nil, 2, polyhttp.Fresh(&response)); err != nil {
		return err
	}
	wallet, err := validateNonZeroAddress("session signers wallet", response.Wallet)
	if err != nil {
		return err
	}
	if err := c.checkOwnerWallet(wallet); err != nil {
		return err
	}
	if response.Signers == nil {
		return errors.New("polymarket: missing session signers")
	}
	*out = response
	return nil
}

// EncodeAuthorizeSessionSignerCalldata encodes authorizeSessionSigner(address,uint256).
func EncodeAuthorizeSessionSignerCalldata(sessionSigner common.Address, validUntil *big.Int) ([]byte, error) {
	if sessionSigner == (common.Address{}) {
		return nil, errors.New("polymarket: session signer address is required")
	}
	if err := validateBigIntRequired("validUntil", validUntil); err != nil {
		return nil, err
	}
	return sessionKeyABI.Pack("authorizeSessionSigner", sessionSigner, validUntil)
}

// EncodeRevokeSessionSignerCalldata encodes revokeSessionSigner(address).
func EncodeRevokeSessionSignerCalldata(sessionSigner common.Address) ([]byte, error) {
	if sessionSigner == (common.Address{}) {
		return nil, errors.New("polymarket: session signer address is required")
	}
	return sessionKeyABI.Pack("revokeSessionSigner", sessionSigner)
}

// BuildAuthorizeSessionSignerRequest encodes authorizeSessionSigner, signs the Deposit Wallet
// EIP-712 Batch typed data with the owner signer, and writes the relayer payload into out.
func (c *Client) BuildAuthorizeSessionSignerRequest(ctx context.Context, args *AuthorizeSessionSignerArgs, out *relayer.AuthorizeSessionSignerRequest) error {
	if out == nil {
		return ErrNilOutput
	}
	if args == nil {
		return errors.New("polymarket: authorize session signer args is nil")
	}
	if c.auth.Signer == nil || c.sessionSigner {
		return errors.New("polymarket: owner signer is required")
	}
	if c.auth.ChainID <= 0 {
		return errors.New("polymarket: chain id is required")
	}

	depositWallet, err := validateNonZeroAddress("deposit wallet", args.DepositWallet)
	if err != nil {
		return err
	}
	sessionSigner, err := validateNonZeroAddress("session signer", args.SessionSigner)
	if err != nil {
		return err
	}

	scopes, err := normalizeSessionKeyScopes(args.Scopes)
	if err != nil {
		return err
	}

	validUntilStr := strings.TrimSpace(args.ValidUntil)
	if validUntilStr == "" {
		validUntilStr = strconv.FormatInt(time.Now().Add(SessionKeyDefaultTTL).Unix(), 10)
	}
	validUntil, err := parseUint256Big("validUntil", validUntilStr)
	now := time.Now()
	if err != nil || !validUntil.IsInt64() || validUntil.Int64() <= now.Unix() || validUntil.Int64() > now.Add(180*24*time.Hour).Unix() {
		return errors.New("polymarket: validUntil must be a future Unix timestamp within 180 days")
	}

	deadline := strings.TrimSpace(args.Deadline)
	if err := validateSessionDeadline(deadline); err != nil {
		return err
	}

	nonce, err := c.resolveSessionKeyWalletNonce(ctx, args.Nonce)
	if err != nil {
		return err
	}

	calldata, err := EncodeAuthorizeSessionSignerCalldata(sessionSigner, validUntil)
	if err != nil {
		return err
	}
	sig, err := c.signSessionKeyBatch(depositWallet, nonce, deadline, calldata)
	if err != nil {
		return err
	}

	*out = relayer.AuthorizeSessionSignerRequest{
		WalletAddress:        depositWallet.Hex(),
		SessionSignerAddress: sessionSigner.Hex(),
		Scopes:               scopes,
		ValidUntil:           validUntilStr,
		Nonce:                nonce,
		Deadline:             deadline,
		Signature:            sig,
	}
	return nil
}

// BuildRevokeSessionSignerRequest encodes revokeSessionSigner, signs the Deposit Wallet
// EIP-712 Batch typed data with the owner signer, and writes the relayer payload into out.
func (c *Client) BuildRevokeSessionSignerRequest(ctx context.Context, args *RevokeSessionSignerArgs, out *relayer.RevokeSessionSignerRequest) error {
	if out == nil {
		return ErrNilOutput
	}
	if args == nil {
		return errors.New("polymarket: revoke session signer args is nil")
	}
	if c.auth.Signer == nil || c.sessionSigner {
		return errors.New("polymarket: owner signer is required")
	}
	if c.auth.ChainID <= 0 {
		return errors.New("polymarket: chain id is required")
	}

	depositWallet, err := validateNonZeroAddress("deposit wallet", args.DepositWallet)
	if err != nil {
		return err
	}
	sessionSigner, err := validateNonZeroAddress("session signer", args.SessionSigner)
	if err != nil {
		return err
	}

	deadline := strings.TrimSpace(args.Deadline)
	if err := validateSessionDeadline(deadline); err != nil {
		return err
	}

	nonce, err := c.resolveSessionKeyWalletNonce(ctx, args.Nonce)
	if err != nil {
		return err
	}

	calldata, err := EncodeRevokeSessionSignerCalldata(sessionSigner)
	if err != nil {
		return err
	}
	sig, err := c.signSessionKeyBatch(depositWallet, nonce, deadline, calldata)
	if err != nil {
		return err
	}

	*out = relayer.RevokeSessionSignerRequest{
		WalletAddress:        depositWallet.Hex(),
		SessionSignerAddress: sessionSigner.Hex(),
		Nonce:                nonce,
		Deadline:             deadline,
		Signature:            sig,
	}
	return nil
}

// AuthorizeSessionSigner builds, signs, and submits a Session Key authorization through the configured relayer.
func (c *Client) AuthorizeSessionSigner(ctx context.Context, idempotencyKey string, args *AuthorizeSessionSignerArgs, out *relayer.SessionSignerOperationResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	rc, ok := c.relayerClient.(RelayerSessionKeyClient)
	if !ok || rc == nil {
		return errors.New("polymarket: relayer client with session-signer support is required")
	}
	var req relayer.AuthorizeSessionSignerRequest
	if err := c.BuildAuthorizeSessionSignerRequest(ctx, args, &req); err != nil {
		return err
	}
	return rc.AuthorizeSessionSigner(ctx, idempotencyKey, &req, out)
}

// RevokeSessionSigner builds, signs, and submits a Session Key revocation through the configured relayer.
func (c *Client) RevokeSessionSigner(ctx context.Context, idempotencyKey string, args *RevokeSessionSignerArgs, out *relayer.SessionSignerOperationResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	rc, ok := c.relayerClient.(RelayerSessionKeyClient)
	if !ok || rc == nil {
		return errors.New("polymarket: relayer client with session-signer support is required")
	}
	var req relayer.RevokeSessionSignerRequest
	if err := c.BuildRevokeSessionSignerRequest(ctx, args, &req); err != nil {
		return err
	}
	return rc.RevokeSessionSigner(ctx, idempotencyKey, &req, out)
}

func validateSessionDeadline(value string) error {
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds < time.Now().Unix()+10 {
		return errors.New("polymarket: session deadline must be at least 10 seconds in the future")
	}
	return nil
}

func (c *Client) signSessionKeyBatch(depositWallet common.Address, nonce, deadline string, calldata []byte) (string, error) {
	// A remote nonce lookup may have consumed the remaining deadline margin.
	if err := validateSessionDeadline(deadline); err != nil {
		return "", err
	}
	calls := []relayer.DepositWalletCall{
		{
			Target: depositWallet.Hex(),
			Value:  "0",
			Data:   hexutil.Encode(calldata),
		},
	}
	typedData, err := BuildDepositWalletBatchTypedData(c.auth.ChainID, depositWallet.Hex(), nonce, deadline, calls)
	if err != nil {
		return "", err
	}
	sig, err := polyauth.SignTypedData(c.auth.Signer, &typedData)
	if err != nil {
		return "", fmt.Errorf("polymarket: sign session key batch: %w", err)
	}
	return sig, nil
}

func (c *Client) resolveSessionKeyWalletNonce(ctx context.Context, explicit string) (string, error) {
	nonce := strings.TrimSpace(explicit)
	if nonce != "" {
		if _, err := parseUint256Big("nonce", nonce); err != nil {
			return "", err
		}
		return nonce, nil
	}
	owner := c.auth.Signer.Address().Hex()
	if rc, ok := c.relayerClient.(RelayerSessionKeyClient); ok && rc != nil {
		out := relayer.NonceResponse{Address: owner}
		if err := rc.GetAccountTransactionParams(ctx, &out, relayer.NonceTypeWallet); err != nil {
			return "", err
		}
		if out.Nonce.String() == "" {
			return "", errors.New("polymarket: relayer returned empty WALLET nonce")
		}
		return out.Nonce.String(), nil
	}
	return c.fetchDepositWalletBatchNonce(ctx, owner)
}

func validateNonZeroAddress(label, raw string) (common.Address, error) {
	trimmed := strings.TrimSpace(raw)
	if !common.IsHexAddress(trimmed) {
		return common.Address{}, fmt.Errorf("polymarket: %s must be a valid hex address", label)
	}
	addr := common.HexToAddress(trimmed)
	if addr == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: %s must not be zero", label)
	}
	return addr, nil
}

func normalizeSessionKeyScopes(scopes []SessionKeyScope) ([]string, error) {
	if len(scopes) == 0 {
		return []string{string(SessionKeyScopeAll)}, nil
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	hasAll := false
	for _, s := range scopes {
		trimmed := strings.TrimSpace(string(s))
		if trimmed == "" {
			return nil, errors.New("polymarket: session key scope must not be empty")
		}
		// Normalize known scopes to canonical uppercase while preserving unknown
		// server-defined scopes for forward compatibility (matching ts-sdk).
		switch strings.ToUpper(trimmed) {
		case string(SessionKeyScopeAll):
			trimmed = string(SessionKeyScopeAll)
			hasAll = true
		case string(SessionKeyScopeCLOB):
			trimmed = string(SessionKeyScopeCLOB)
		case string(SessionKeyScopeCombosRFQ):
			trimmed = string(SessionKeyScopeCombosRFQ)
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if hasAll && len(out) > 1 {
		return nil, errors.New("polymarket: scope ALL cannot be combined with other scopes")
	}
	return out, nil
}
