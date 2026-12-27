package clob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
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

// UnmarshalJSON checks required fields before assigning an active signer.
func (s *SessionSigner) UnmarshalJSON(data []byte) error {
	var row struct {
		Address    string            `json:"address"`
		Scopes     []SessionKeyScope `json:"scopes"`
		ValidUntil json.Number       `json:"valid_until"`
	}
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	if _, err := validateNonZeroAddress("session signer", row.Address); err != nil {
		return err
	}
	if len(row.Scopes) == 0 {
		return errors.New("polymarket: missing signer scopes")
	}
	for _, scope := range row.Scopes {
		if strings.TrimSpace(string(scope)) == "" {
			return errors.New("polymarket: empty signer scope")
		}
	}
	until, err := row.ValidUntil.Int64()
	if err != nil || until < 0 {
		return errors.New("polymarket: missing or invalid signer valid_until")
	}
	*s = SessionSigner{Address: row.Address, Scopes: row.Scopes, ValidUntil: Int64(until)}
	return nil
}

// SessionSignersResponse is returned by GET /v1/user/session-signers.
type SessionSignersResponse struct {
	Wallet  string          `json:"wallet"`
	Signers []SessionSigner `json:"signers"`
}

// AuthorizeSessionSignerArgs configures signing and submitting a Session Key authorization.
type AuthorizeSessionSignerArgs struct {
	// WaitForReady waits for account confirmation and exact registry membership.
	WaitForReady bool
	// DepositWallet is the Deposit Wallet address. Required.
	DepositWallet string
	// SessionSigner is the EOA address of the Session Key to authorize. Required.
	SessionSigner string
	// Scopes specifies trading venue scopes (e.g. CLOB, COMBOSRFQ) or ALL by itself.
	// Only nil defaults to [SessionKeyScopeAll]. An empty list is invalid.
	Scopes []SessionKeyScope
	// ValidUntil is a future Unix timestamp within 180 days.
	// If empty, defaults to now + SessionKeyDefaultTTL.
	ValidUntil string
	// Nonce is the WALLET nonce. If empty, fetched via the configured relayer client.
	Nonce string
	// Deadline is the Unix timestamp in seconds after which the batch expires (at least 10s ahead). Required.
	Deadline string
}

// RevokeSessionSignerArgs configures signing and submitting a Session Key revocation.
type RevokeSessionSignerArgs struct {
	// WaitForReady waits until the signer disappears from the active registry.
	WaitForReady bool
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
	if err := c.checkOwnerWallet(depositWallet); err != nil {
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
		ValidUntil:           validUntil.String(),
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
	if err := c.checkOwnerWallet(depositWallet); err != nil {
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
	waiter, canWait := rc.(interface {
		WaitAccountTransaction(context.Context, time.Duration, *relayer.AccountTransactionStatus) error
	})
	if args != nil && args.WaitForReady && (!canWait || c.auth.Credentials == nil) {
		return errors.New("polymarket: waiting for authorization requires L2 credentials and an account transaction waiter")
	}
	var req relayer.AuthorizeSessionSignerRequest
	if err := c.BuildAuthorizeSessionSignerRequest(ctx, args, &req); err != nil {
		return err
	}
	var result relayer.SessionSignerOperationResponse
	if err := rc.AuthorizeSessionSigner(ctx, idempotencyKey, &req, &result); err != nil {
		return err
	}
	if err := sessionOperationResult(result, out, result.ValidateAuthorization()); err != nil || !args.WaitForReady {
		return err
	}
	tx := relayer.AccountTransactionStatus{TransactionID: result.TransactionID, TransactionHash: result.TransactionHash}
	if err := waiter.WaitAccountTransaction(ctx, 0, &tx); err != nil {
		return err
	}
	out.TransactionHash = tx.TransactionHash
	return c.waitSessionRegistry(ctx, req.WalletAddress, req.SessionSignerAddress, &req)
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
	if args != nil && args.WaitForReady && c.auth.Credentials == nil {
		return errors.New("polymarket: waiting for revocation requires L2 credentials")
	}
	var req relayer.RevokeSessionSignerRequest
	if err := c.BuildRevokeSessionSignerRequest(ctx, args, &req); err != nil {
		return err
	}
	var result relayer.SessionSignerOperationResponse
	if err := rc.RevokeSessionSigner(ctx, idempotencyKey, &req, &result); err != nil {
		return err
	}
	if err := sessionOperationResult(result, out, result.ValidateRevocation()); err != nil || !args.WaitForReady {
		return err
	}
	return c.waitSessionRegistry(ctx, req.WalletAddress, req.SessionSignerAddress, nil)
}

// A nil authorization means we are waiting for removal. Never resubmit
// a mutation when its registry entry has not caught up yet.
func (c *Client) waitSessionRegistry(ctx context.Context, wallet, address string, auth *relayer.AuthorizeSessionSignerRequest) error {
	var expected []string
	if auth != nil {
		expected = slices.Clone(auth.Scopes)
		slices.Sort(expected)
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 200*time.Second)
		defer cancel()
	}
	for {
		var active SessionSignersResponse
		if err := c.GetSessionSigners(ctx, &active); err != nil {
			return err
		}
		if !strings.EqualFold(active.Wallet, wallet) {
			return errors.New("polymarket: registry returned a different deposit wallet")
		}
		found := false
		for _, row := range active.Signers {
			if !strings.EqualFold(address, row.Address) {
				continue
			}
			found = true
			if auth == nil || strconv.FormatInt(int64(row.ValidUntil), 10) != auth.ValidUntil {
				continue
			}
			scopes, err := normalizeSessionKeyScopes(row.Scopes)
			if err != nil {
				return err
			}
			slices.Sort(scopes)
			if slices.Equal(expected, scopes) {
				return nil
			}
		}
		if auth == nil && !found {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func sessionOperationResult(result relayer.SessionSignerOperationResponse, out *relayer.SessionSignerOperationResponse, validationErr error) error {
	if validationErr != nil {
		return validationErr
	}
	*out = result
	switch result.Status {
	case "FAILED", "SUPERSEDED", "REPAIR_REQUIRED":
		return fmt.Errorf("polymarket: session signer transaction %s ended in %s", result.TransactionID, result.Status)
	}
	return nil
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
	if scopes != nil && len(scopes) == 0 {
		return nil, errors.New("polymarket: session key scopes must not be empty")
	}
	if scopes == nil {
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
