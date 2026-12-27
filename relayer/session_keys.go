package relayer

import (
	"context"
	"errors"
	"github.com/bububa/polymarket-client/internal/polyhttp"
	"net/http"
	"net/url"
	"strings"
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

// GetAccountTransaction fetches the status of an account transaction via
// GET /v1/account/transactions/{transaction_id}.
func (c *Client) GetAccountTransaction(ctx context.Context, transactionID string, out *AccountTransactionStatus) error {
	if out == nil {
		return ErrNilOutput
	}
	transactionID = strings.TrimSpace(transactionID)
	if transactionID == "" {
		return errMissingIdentifier
	}
	return c.do(ctx, http.MethodGet, "/v1/account/transactions/"+url.PathEscape(transactionID), nil, nil, polyhttp.Fresh(out))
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
	return c.doWithHeaders(ctx, http.MethodPost, "/v1/session-signers/authorizations", nil, req, map[string]string{
		"Idempotency-Key": key,
	}, polyhttp.Fresh(out))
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
	return c.doWithHeaders(ctx, http.MethodPost, "/v1/session-signers/revocations", nil, req, map[string]string{
		"Idempotency-Key": key,
	}, polyhttp.Fresh(out))
}
