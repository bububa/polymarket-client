package relayer

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/internal/polyhttp"
)

// AuthorizeSessionSignerRequest is the request body for POST /v1/session-signers/authorizations.
type AuthorizeSessionSignerRequest struct {
	WalletAddress        string   `json:"walletAddress"`
	SessionSignerAddress string   `json:"sessionSignerAddress"`
	Scopes               []string `json:"scopes"`
	ValidUntil           string   `json:"validUntil"`
	Nonce                string   `json:"nonce"`
	Deadline             string   `json:"deadline"`
	Signature            string   `json:"signature"`
}

// RevokeSessionSignerRequest is the request body for POST /v1/session-signers/revocations.
type RevokeSessionSignerRequest struct {
	WalletAddress        string `json:"walletAddress"`
	SessionSignerAddress string `json:"sessionSignerAddress"`
	Nonce                string `json:"nonce"`
	Deadline             string `json:"deadline"`
	Signature            string `json:"signature"`
}

// SessionSignerOperationResponse is returned by session-signer authorization and revocation endpoints.
type SessionSignerOperationResponse struct {
	OperationID     string `json:"operationId"`
	Status          string `json:"status"`
	TransactionHash string `json:"transactionHash,omitempty"`
	TransactionID   string `json:"transactionId"`
	Fenced          bool   `json:"fenced,omitempty"`
}

// AccountTransactionStatus is returned by GET /v1/account/transactions/{transaction_id}.
type AccountTransactionStatus struct {
	TransactionID   string  `json:"transaction_id"`
	TransactionHash string  `json:"transaction_hash"`
	State           string  `json:"state"`
	ErrorMsg        *string `json:"error_msg"`
}

// GetAccountTransactionParams fetches the relayer address and nonce for a wallet owner
// via GET /v1/account/transactions/params.
func (c *Client) GetAccountTransactionParams(ctx context.Context, out *NonceResponse, nonceType NonceType) error {
	if out == nil {
		return ErrNilOutput
	}
	addr := strings.TrimSpace(out.Address)
	if addr == "" {
		return errMissingIdentifier
	}
	q := url.Values{"address": []string{addr}}
	if nonceType != "" {
		q.Set("type", string(nonceType))
	}
	var resp NonceResponse
	if err := c.do(ctx, http.MethodGet, "/v1/account/transactions/params", q, nil, &resp); err != nil {
		return err
	}
	*out = resp
	return nil
}

func validTransactionHash(hash string) bool {
	if len(hash) != 66 || !strings.HasPrefix(hash, "0x") {
		return false
	}
	_, err := hex.DecodeString(hash[2:])
	return err == nil
}

// GetAccountTransaction fetches the status of an account transaction via
// GET /v1/account/transactions/{transaction_id}.
func (c *Client) GetAccountTransaction(ctx context.Context, transactionID string, out *AccountTransactionStatus) error {
	return c.getAccountTransaction(ctx, transactionID, "", out)
}

func (c *Client) getAccountTransaction(ctx context.Context, transactionID, submittedHash string, out *AccountTransactionStatus) error {
	if out == nil {
		return ErrNilOutput
	}
	transactionID = strings.TrimSpace(transactionID)
	if transactionID == "" {
		return errMissingIdentifier
	}
	var tx AccountTransactionStatus
	if err := c.do(ctx, http.MethodGet, "/v1/account/transactions/"+url.PathEscape(transactionID), nil, nil, &tx); err != nil {
		return err
	}
	if tx.TransactionID != transactionID {
		return fmt.Errorf("relayer: response does not identify account transaction %q", transactionID)
	}
	if tx.State == StateConfirmed && tx.TransactionHash == "" {
		tx.TransactionHash = submittedHash
	}
	if (tx.State == StateConfirmed || tx.TransactionHash != "") && !validTransactionHash(tx.TransactionHash) {
		return errors.New("relayer: invalid or missing account transaction hash")
	}
	switch tx.State {
	case StateNew, StateExecuted, StateMined, StateConfirmed, StateFailed, StateInvalid:
		*out = tx
		return nil
	default:
		return fmt.Errorf("relayer: unexpected account transaction state %q", tx.State)
	}
}

// AuthorizeSessionSigner submits a Deposit Wallet owner-signed session signer authorization
// via POST /v1/session-signers/authorizations.
func (c *Client) AuthorizeSessionSigner(ctx context.Context, idempotencyKey string, req *AuthorizeSessionSignerRequest, out *SessionSignerOperationResponse) error {
	if req == nil {
		return errors.New("relayer: authorize session signer request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return errors.New("relayer: idempotency key is required")
	}
	return c.submitSessionOperation(ctx, "/v1/session-signers/authorizations", key, req, out, SessionSignerOperationResponse.ValidateAuthorization)
}

// RevokeSessionSigner submits a Deposit Wallet owner-signed session signer revocation
// via POST /v1/session-signers/revocations.
func (c *Client) RevokeSessionSigner(ctx context.Context, idempotencyKey string, req *RevokeSessionSignerRequest, out *SessionSignerOperationResponse) error {
	if req == nil {
		return errors.New("relayer: revoke session signer request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return errors.New("relayer: idempotency key is required")
	}
	return c.submitSessionOperation(ctx, "/v1/session-signers/revocations", key, req, out, SessionSignerOperationResponse.ValidateRevocation)
}

// ValidateAuthorization checks the receipt, including responses from custom relayers.
func (r SessionSignerOperationResponse) ValidateAuthorization() error {
	return r.validate("SUBMITTED", "REGISTRY_PENDING", "REGISTERED", "FAILED", "SUPERSEDED", "REPAIR_REQUIRED")
}

// ValidateRevocation checks the receipt, including responses from custom relayers.
func (r SessionSignerOperationResponse) ValidateRevocation() error {
	return r.validate("PENDING", "FENCED", "SWEPT", "CHAIN_SUBMITTED", "CONFIRMED", "FAILED")
}

func (r SessionSignerOperationResponse) validate(statuses ...string) error {
	if strings.TrimSpace(r.TransactionID) == "" || !slices.Contains(statuses, r.Status) || (r.TransactionHash != "" && !validTransactionHash(r.TransactionHash)) {
		return fmt.Errorf("%w: invalid transaction ID, hash or session operation status", ErrSubmissionUnknown)
	}
	return nil
}

func (c *Client) submitSessionOperation(ctx context.Context, path, key string, req any, out *SessionSignerOperationResponse, validate func(SessionSignerOperationResponse) error) error {
	var raw []byte
	headers := map[string]string{"Idempotency-Key": key}
	if err := c.sessionHTTP.DoJSONWithHeaders(ctx, http.MethodPost, path, nil, req, headers, polyhttp.AuthNone, nil, &raw); err != nil {
		return polyhttp.SubmissionError(err, ErrSubmissionUnknown)
	}
	var result SessionSignerOperationResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("%w: %w", ErrSubmissionUnknown, err)
	}
	if err := validate(result); err != nil {
		return err
	}
	*out = result
	return nil
}

// WaitAccountTransaction waits for STATE_CONFIRMED via the account route.
// Seed out.TransactionID and optionally out.TransactionHash from submission.
// A confirmed result needs a usable hash. An unbounded context gets 200s.
func (c *Client) WaitAccountTransaction(ctx context.Context, interval time.Duration, out *AccountTransactionStatus) error {
	if out == nil {
		return ErrNilOutput
	}
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 200*time.Second)
		defer cancel()
	}
	for {
		var tx AccountTransactionStatus
		if err := c.getAccountTransaction(ctx, out.TransactionID, out.TransactionHash, &tx); err != nil {
			return err
		}
		switch tx.State {
		case StateConfirmed:
			*out = tx
			return nil
		case StateFailed, StateInvalid:
			*out = tx
			return fmt.Errorf("relayer: transaction %s ended in %s", tx.TransactionID, tx.State)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
