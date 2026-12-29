package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"

	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/perps/internal/signing"
	"github.com/bububa/polymarket-client/perps/internal/submission"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

// TradeCommand is a supported Perps trading operation. PrepareTrade validates
// the command and derives both its signable tuple and wire representation.
type TradeCommand interface {
	tradeCommand(int64) (tradeOperation, error)
}

// TradeOptions supplies the trading proxy signer and its chain. ExpiresAt is
// an optional Unix millisecond processing deadline for order and auto-cancel commands. It is
// independent of GTD expiry and is capped by the server.
type TradeOptions struct {
	Signer    Signer
	ChainID   int64
	ExpiresAt int64
}

// SignedTrade is a prepared trading request for either transport. It is
// immutable and can be retained to identify the original submission.
type SignedTrade struct {
	operation tradeOperation
	proxy     common.Address
	payload   json.RawMessage
	expiresAt int64
}

// Proxy is the address of the signer of the trading request.
func (t *SignedTrade) Proxy() common.Address { return t.proxy }

// IsCancelAll reports whether the command cancels all orders in its scope.
func (t *SignedTrade) IsCancelAll() bool { return t != nil && t.operation.name == "cancelAll" }

// Validate checks that a trade was prepared and its explicit deadline is still valid.
func (t *SignedTrade) Validate() error {
	if t == nil || len(t.payload) == 0 {
		return errors.New("perps: prepared trade is required")
	}
	if t.expiresAt != 0 && t.expiresAt <= time.Now().UnixMilli() {
		return errors.New("perps: trade deadline expired")
	}
	return nil
}

// MarshalJSON encodes the HTTP signed envelope. To send it through WS, embed
// the signed fields alongside the request ID and req value.
func (t SignedTrade) MarshalJSON() ([]byte, error) {
	if len(t.payload) == 0 {
		return nil, errors.New("perps: prepared trade is required")
	}
	return append([]byte(nil), t.payload...), nil
}

type tradeOperation struct {
	name       string
	method     string
	path       string
	deadline   bool
	batch      bool
	httpOnly   bool
	group      TPSLGroup
	args       any
	positional []any
	identity   []tradeIdentity

	autoCancelTime int64
}

// WebSocketPayload returns the signed envelope for a WebSocket command.
func (t *SignedTrade) WebSocketPayload() ([]byte, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	if t.operation.httpOnly {
		return nil, errors.New("perps: trade command requires HTTP")
	}
	return t.MarshalJSON()
}

type tradeIdentity struct {
	orderID       uint64
	clientOrderID string
	price         string
	quantity      string
	leverage      UpdateLeverage
}

type signedTradeBody struct {
	Operation struct {
		Type  string    `json:"type,omitempty"`
		Args  any       `json:"args,omitempty"`
		Group TPSLGroup `json:"grp,omitempty"`
	} `json:"op,omitzero"`
	Signature string  `json:"sig,omitempty"`
	Salt      *uint32 `json:"salt,omitempty"`
	Timestamp int64   `json:"ts,omitempty"`
	ExpiresAt int64   `json:"exp,omitempty"`
}

// PrepareTrade validates and signs an operation with the supplied proxy
// signer without network I/O. It never submits or retries the operation.
func PrepareTrade(ctx context.Context, command TradeCommand, options *TradeOptions) (*SignedTrade, error) {
	if options == nil || options.Signer == nil || command == nil {
		return nil, errors.New("perps: trade command and proxy signer are required")
	}
	proxy := options.Signer.Address()
	now, salt, chainID, err := proxyRequestValues(ctx, options.Signer, proxy.Hex(), options.ChainID)
	if err != nil {
		return nil, err
	}
	return prepareTrade(ctx, command, options, proxy, now, salt, chainID)
}

func prepareTrade(ctx context.Context, command TradeCommand, options *TradeOptions, proxy common.Address,
	now int64, salt uint32, chainID int64,
) (*SignedTrade, error) {
	op, err := command.tradeCommand(now)
	if err != nil {
		return nil, fmt.Errorf("perps: %w", err)
	}
	if options.ExpiresAt != 0 && (!op.deadline || options.ExpiresAt <= now) {
		return nil, errors.New("perps: invalid deadline for trade command")
	}
	var group any
	if op.group != "" {
		group = string(op.group)
	}
	data, err := signing.Pack([]any{op.name, op.positional, group})
	if err != nil {
		return nil, err
	}
	td := proxyTypedData(chainID, "Op", []apitypes.Type{{Name: "data", Type: "bytes32"}},
		apitypes.TypedDataMessage{"data": crypto.Keccak256Hash(data).Hex()}, uint64(salt), now)
	signature, err := options.Signer.SignTypedData(ctx, &td)
	if err != nil {
		return nil, fmt.Errorf("perps: sign trade: %w", err)
	}
	if signature == "" {
		return nil, errors.New("perps: signer returned an empty signature")
	}
	body := signedTradeBody{Signature: signature, Salt: &salt, Timestamp: now, ExpiresAt: options.ExpiresAt}
	body.Operation.Type, body.Operation.Args, body.Operation.Group = op.name, op.args, op.group
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("perps: encode signed trade: %w", err)
	}
	// Only the encoded payload and receipt schema are needed for submission.
	op.args, op.positional = nil, nil
	return &SignedTrade{operation: op, proxy: proxy, payload: payload, expiresAt: options.ExpiresAt}, nil
}

// SubmitTrade submits an already signed operation once over HTTP. A batch can
// return mixed results. ErrTradeResultUnknown means the request may have applied.
func (c *Client) SubmitTrade(ctx context.Context, trade *SignedTrade, out *TradeReceipt) error {
	if out == nil {
		return ErrNilOutput
	}
	if err := trade.Validate(); err != nil {
		return err
	}
	var raw json.RawMessage
	op := trade.operation
	if op.method == "" {
		return errors.New("perps: trade command requires WebSocket")
	}
	err := signedRequest(ctx, c, op.method, op.path, trade.payload, &raw, ErrTradeResultUnknown)
	if err != nil {
		if api, ok := errors.AsType[*APIError](err); ok {
			response := api.Body
			var batch []json.RawMessage
			if json.Unmarshal(response, &batch) == nil && len(batch) == 1 {
				response = batch[0]
			}
			var result TradeResult
			if json.Unmarshal(response, &result) == nil && result.Status == "err" && result.Error != "" {
				return errors.Join(err, result.rejection())
			}
		}
		return err
	}
	return trade.decodeReceipt(raw, out, true)
}

func signedRequest[T any](ctx context.Context, c *Client, method, path string, body any, out *T, unknown error) error {
	return submitHTTPRequest(ctx, c, method, path, body, nil, out, unknown)
}

func submitHTTPRequest[T any](
	ctx context.Context, c *Client, method, path string, body any, headers map[string]string, out *T, unknown error,
) error {
	return submitHTTP(ctx, c.accountHTTP, unknown, func(ctx context.Context, client *polyhttp.Client) error {
		return requestInto(ctx, client, method, path, nil, body, headers, out)
	})
}

func submitHTTP(
	ctx context.Context, base *polyhttp.Client, unknown error, send func(context.Context, *polyhttp.Client) error,
) error {
	if err := submission.BeforeSend(ctx); err != nil {
		return err
	}
	client := *base
	transport := client.HTTPClient.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	// Custom transports need not invoke httptrace hooks. Track when the
	// prepared request is handed to the HTTP client.
	var attempted bool
	client.BeforeSend = func() { attempted = true }

	var connected atomic.Bool
	_, standard := transport.(*http.Transport)
	if standard {
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
		})
	}
	ctx, httpClient, cleanup := submission.BoundHTTP(ctx, client.HTTPClient)
	client.HTTPClient = httpClient
	defer cleanup()
	var received bool
	client.OnResponse = func(resp *http.Response) {
		received = true
		if base.OnResponse != nil {
			base.OnResponse(resp)
		}
	}
	err := send(ctx, &client)
	if !received && errors.Is(context.Cause(ctx), submission.ErrDeadline) {
		return submission.ErrDeadline
	}
	if err == nil || !attempted {
		return err
	}
	if received {
		if api, ok := errors.AsType[*APIError](err); ok && api.StatusCode < 500 &&
			api.StatusCode != http.StatusRequestTimeout && !tradeSignatureAlreadyUsed(api) {
			return err
		}
	} else if standard && !connected.Load() {
		// An explicit dial failure before the standard transport acquired
		// any connection is a known pre-submission failure.
		if dial, ok := errors.AsType[*net.OpError](err); ok && dial.Op == "dial" {
			return err
		}
	}
	return fmt.Errorf("%w: %w", unknown, err)
}

func tradeSignatureAlreadyUsed(api *APIError) bool {
	const code = "signature_already_used"
	if api.Code == code || api.Message == code {
		return true
	}
	// Batch routes can wrap request-level errors in a singleton array.
	var batch []TradeResult
	return json.Unmarshal(api.Body, &batch) == nil && len(batch) == 1 &&
		batch[0].Status == "err" && batch[0].Error == code && !batch[0].hasIdentity()
}
