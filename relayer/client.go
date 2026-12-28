package relayer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/internal/polyhttp"
)

var (
	// ErrSubmissionUnknown means the submit receipt cannot be used to track execution.
	ErrSubmissionUnknown = errors.New("relayer: submission result unknown")
	// ErrNilOutput is returned when a caller passes a nil output pointer.
	ErrNilOutput = errors.New("relayer: output parameter must not be nil")
	// ErrMissingIdentifier is returned when a required ID or address is missing.
	errMissingIdentifier = errors.New("relayer: missing identifier on output value")
	// ErrTransactionNotFound is returned by GetTransaction when the relayer
	// responds with an empty array for the requested transaction ID.
	ErrTransactionNotFound = errors.New("relayer: transaction not found")
)

// DefaultHost is the production Polymarket Relayer API host.
const DefaultHost = "https://relayer-v2.polymarket.com"

// Client is a Polymarket Relayer API client.
type Client struct {
	host        string
	http        *polyhttp.Client
	sessionHTTP *polyhttp.Client
	creds       *Credentials
	builder     *BuilderCredentials
}

// Config configures a Relayer API client.
type Config struct {
	// Host is the Relayer API host.
	Host string
	// HTTPClient is the client used for HTTP requests.
	HTTPClient *http.Client
	// UserAgent sets the User-Agent header.
	UserAgent string
	// Credentials configures Relayer API-key authentication.
	Credentials *Credentials
	// BuilderCredentials configures builder-key authentication.
	BuilderCredentials *BuilderCredentials
}

// New creates a Relayer API client.
func New(config Config) *Client {
	host := strings.TrimRight(strings.TrimSpace(config.Host), "/")
	if host == "" {
		host = DefaultHost
	}
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = polyhttp.NewDefaultHTTPClient()
	}
	userAgent := strings.TrimSpace(config.UserAgent)
	if userAgent == "" {
		userAgent = "polymarket-client-go/relayer"
	}
	c := &Client{
		host:    host,
		creds:   config.Credentials,
		builder: config.BuilderCredentials,
	}
	c.http = &polyhttp.Client{
		BaseURL:      host,
		HTTPClient:   httpClient,
		UserAgent:    userAgent,
		WriteHeaders: c.writeHeaders,
	}
	c.sessionHTTP = c.http
	if config.HTTPClient == nil {
		sessionHTTP := *c.http
		sessionHTTP.HTTPClient = polyhttp.NewLongRequestClient(5 * time.Minute)
		c.sessionHTTP = &sessionHTTP
	}
	return c
}

// Host returns the configured Relayer API host.
func (c *Client) Host() string { return c.host }

// SubmitTransaction submits a signed transaction to the relayer and writes the response into out.
//
// Server-side policy notes:
//   - Only Polymarket-allowlisted contracts and methods are accepted by the relayer (enforced since 2026-11-11).
//   - Direct on-chain withdrawals from a Deposit Wallet without going through the bridge or allowlisted paths
//     are subject to the server-enforced 48-hour waiting period (enforced since 2026-12-07).
func (c *Client) SubmitTransaction(ctx context.Context, req *SubmitTransactionRequest, out *SubmitTransactionResponse) error {
	if req == nil {
		return errors.New("relayer: submit transaction request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	var raw []byte
	if err := c.do(ctx, http.MethodPost, "/submit", nil, req, &raw); err != nil {
		return polyhttp.SubmissionError(err, ErrSubmissionUnknown)
	}
	return out.DecodeReceipt(raw)
}

// DecodeReceipt validates a successful HTTP response from a relayer submission.
// An unusable receipt leaves out unchanged. Reconcile before retrying.
func (out *SubmitTransactionResponse) DecodeReceipt(raw []byte) error {
	if out == nil {
		return ErrNilOutput
	}
	var receipt SubmitTransactionResponse
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return fmt.Errorf("%w: %w", ErrSubmissionUnknown, err)
	}
	if strings.TrimSpace(receipt.TransactionID) == "" || strings.TrimSpace(receipt.State) == "" {
		return fmt.Errorf("%w: missing transactionID or state", ErrSubmissionUnknown)
	}
	*out = receipt
	return nil
}

// GetTransaction writes a relayer transaction by out.TransactionID into out.
func (c *Client) GetTransaction(ctx context.Context, out *Transaction) error {
	if out == nil {
		return ErrNilOutput
	}
	txID := strings.TrimSpace(out.TransactionID)
	if txID == "" {
		return errMissingIdentifier
	}
	var raw json.RawMessage
	q := url.Values{"id": []string{txID}}
	if err := c.do(ctx, http.MethodGet, "/transaction", q, nil, &raw); err != nil {
		return err
	}
	payload := bytes.TrimSpace(raw)
	var rows []Transaction
	if bytes.HasPrefix(payload, []byte("[")) {
		if err := json.Unmarshal(payload, &rows); err != nil {
			return fmt.Errorf("relayer: decode transaction list: %w", err)
		}
		if len(rows) == 0 {
			return fmt.Errorf("%w: %q", ErrTransactionNotFound, txID)
		}
	} else {
		var tx Transaction
		if err := json.Unmarshal(payload, &tx); err != nil {
			return fmt.Errorf("relayer: decode transaction: %w", err)
		}
		rows = []Transaction{tx}
	}
	var match *Transaction
	for i := range rows {
		if rows[i].TransactionID != txID {
			continue
		}
		if match != nil {
			return fmt.Errorf("relayer: duplicate transaction %q", txID)
		}
		match = &rows[i]
	}
	if match == nil {
		return fmt.Errorf("relayer: response does not identify transaction %q", txID)
	}
	*out = *match
	return nil
}

// GetRecentTransactions returns recent transactions owned by the authenticated address.
func (c *Client) GetRecentTransactions(ctx context.Context) ([]Transaction, error) {
	var out []Transaction
	return out, c.do(ctx, http.MethodGet, "/transactions", nil, nil, &out)
}

// GetNonce writes the current relayer nonce for out.Address into out.
func (c *Client) GetNonce(ctx context.Context, out *NonceResponse, nonceType ...NonceType) error {
	if out == nil {
		return ErrNilOutput
	}
	addr := strings.TrimSpace(out.Address)
	if addr == "" {
		return errMissingIdentifier
	}
	q := url.Values{"address": []string{addr}}
	if len(nonceType) > 0 && nonceType[0] != "" {
		q.Set("type", string(nonceType[0]))
	}
	var resp NonceResponse
	if err := c.do(ctx, http.MethodGet, "/nonce", q, nil, &resp); err != nil {
		return err
	}
	*out = resp
	return nil
}

// GetRelayPayload writes the relayer address and nonce for out.Address into out.
func (c *Client) GetRelayPayload(ctx context.Context, out *NonceResponse, nonceType NonceType) error {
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
	if err := c.do(ctx, http.MethodGet, "/relay-payload", q, nil, &resp); err != nil {
		return err
	}
	*out = resp
	return nil
}

// GetRelayerNonce writes the relayer address and nonce for out.Address into out.
func (c *Client) GetRelayerNonce(ctx context.Context, out *NonceResponse, nonceType ...NonceType) error {
	var typ NonceType
	if len(nonceType) > 0 {
		typ = nonceType[0]
	}
	return c.GetRelayPayload(ctx, out, typ)
}

// getExecuteParams prefers the modern /v1/account/transactions/params endpoint
// (matching ts-sdk) and falls back to legacy /relay-payload on HTTP 404/405/501
// (and additionally on HTTP 400 or omitted relay address for legacy PROXY flows).
func (c *Client) getExecuteParams(ctx context.Context, out *NonceResponse, nonceType NonceType) error {
	if out == nil || strings.TrimSpace(out.Address) == "" {
		return errMissingIdentifier
	}
	addr := strings.TrimSpace(out.Address)
	err := c.GetAccountTransactionParams(ctx, out, nonceType)
	if err == nil {
		if nonceType == NonceTypeProxy && strings.TrimSpace(out.Address) == "" {
			*out = NonceResponse{Address: addr}
			return c.GetRelayPayload(ctx, out, nonceType)
		}
		return nil
	}
	var apiErr *polyhttp.APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound ||
		apiErr.StatusCode == http.StatusMethodNotAllowed ||
		apiErr.StatusCode == http.StatusNotImplemented ||
		(nonceType == NonceTypeProxy && apiErr.StatusCode == http.StatusBadRequest)) {
		*out = NonceResponse{Address: addr}
		return c.GetRelayPayload(ctx, out, nonceType)
	}
	return err
}

// IsDeployed writes whether out.Address is deployed into out.
// When walletType is omitted, the relayer defaults to SAFE.
// Supported walletType values are NonceTypeSafe ("SAFE") and NonceTypeWallet ("WALLET").
func (c *Client) IsDeployed(ctx context.Context, out *SafeDeployedResponse, walletType ...NonceType) error {
	if out == nil {
		return ErrNilOutput
	}
	addr := strings.TrimSpace(out.Address)
	if addr == "" {
		return errMissingIdentifier
	}
	q := url.Values{"address": []string{addr}}
	if len(walletType) > 0 && walletType[0] != "" {
		switch walletType[0] {
		case NonceTypeSafe, NonceTypeWallet:
			q.Set("type", string(walletType[0]))
		default:
			return fmt.Errorf("relayer: unsupported deployed wallet type %q (must be SAFE or WALLET)", walletType[0])
		}
	}
	return c.do(ctx, http.MethodGet, "/deployed", q, nil, polyhttp.Seeded(out, SafeDeployedResponse{Address: addr}))
}

// IsSafeDeployed writes whether out.Address is deployed into out.
// Optional walletType accepts NonceTypeSafe (default) or NonceTypeWallet.
func (c *Client) IsSafeDeployed(ctx context.Context, out *SafeDeployedResponse, walletType ...NonceType) error {
	return c.IsDeployed(ctx, out, walletType...)
}

// GetAPIKeys returns all relayer API keys available to the authenticated caller.
func (c *Client) GetAPIKeys(ctx context.Context) ([]APIKey, error) {
	var out []APIKey
	return out, c.do(ctx, http.MethodGet, "/relayer/api/keys", nil, nil, &out)
}

// WaitTransaction polls GetTransaction until the transaction reaches a terminal state
// (STATE_MINED, STATE_CONFIRMED, STATE_FAILED, or STATE_INVALID) or ctx expires,
// writing the final transaction snapshot into out.
// When pollInterval <= 0, defaults to 2 seconds.
func (c *Client) WaitTransaction(ctx context.Context, txID string, pollInterval time.Duration, out *Transaction) error {
	if out == nil {
		return ErrNilOutput
	}
	id := strings.TrimSpace(txID)
	if id == "" {
		return errMissingIdentifier
	}
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	var ticker *time.Ticker
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	for {
		tx := Transaction{TransactionID: id}
		if err := c.GetTransaction(ctx, &tx); err != nil {
			if !errors.Is(err, ErrTransactionNotFound) {
				return err
			}
		} else {
			switch tx.State {
			case StateMined, StateConfirmed:
				*out = tx
				return nil
			case StateFailed, StateInvalid:
				*out = tx
				return fmt.Errorf("relayer: transaction %s ended in terminal state %s", id, tx.State)
			}
		}
		if ticker == nil {
			ticker = time.NewTicker(pollInterval)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *Client) writeHeaders(_ context.Context, dst http.Header, method, path string, body []byte, _ polyhttp.AuthLevel, _ *int64) error {
	if c.creds != nil {
		dst.Set("RELAYER_API_KEY", c.creds.APIKey)
		dst.Set("RELAYER_API_KEY_ADDRESS", c.creds.Address)
	}
	if c.builder != nil && path != "/relayer/api/keys" {
		ts := time.Now().Unix()
		if err := polyauth.WriteBuilderHeaders(dst, c.builder.APIKey, c.builder.Secret, c.builder.Passphrase, ts, method, path, body); err != nil {
			return fmt.Errorf("relayer: sign builder headers: %w", err)
		}
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	return c.doWithHeaders(ctx, method, path, query, body, nil, out)
}

func (c *Client) doWithHeaders(ctx context.Context, method, path string, query url.Values, body any, extraHeaders map[string]string, out any) error {
	return c.http.DoJSONWithHeaders(ctx, method, path, query, body, extraHeaders, polyhttp.AuthNone, nil, out)
}
