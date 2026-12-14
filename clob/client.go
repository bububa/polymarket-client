package clob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
)

var errMissingIdentifier = errors.New("polymarket: missing identifier on output value")

type Client struct {
	host                 string
	geoblock             string
	rpcURL               string
	httpClient           *http.Client
	auth                 Auth
	readonlyAPIKey       string
	readonlyAddress      string
	userAgent            string
	relayerClient        RelayerSubmitter
	defaultSignatureType *SignatureType
	rateLimitHandler     func(RateLimitInfo)
}

// RateLimitInfo holds Poly-RateLimit-* metadata extracted from CLOB HTTP responses.
type RateLimitInfo struct {
	Remaining *int
	Reset     *int64
	Tier      string
	Warning   string
}

// RelayerSubmitter is the relayer capability used by CLOB CTF helpers.
type RelayerSubmitter interface {
	SubmitTransaction(context.Context, *relayer.SubmitTransactionRequest, *relayer.SubmitTransactionResponse) error
}

type RelayerNonceGetter interface {
	GetNonce(context.Context, *relayer.NonceResponse, ...relayer.NonceType) error
}

// RelayerAccountParamsGetter is the modern /v1/account/transactions/params
// nonce/relay-address lookup capability implemented by *relayer.Client.
type RelayerAccountParamsGetter interface {
	GetAccountTransactionParams(context.Context, *relayer.NonceResponse, relayer.NonceType) error
}

type ProxyRelayerBuilder interface {
	ProxySubmitTransactionRequest(
		context.Context,
		*polyauth.Signer,
		*relayer.ProxySubmitTransactionArgs,
		*relayer.SubmitTransactionRequest,
	) error
}

type SafeRelayerBuilder interface {
	SafeSubmitTransactionRequest(
		context.Context,
		*polyauth.Signer,
		*relayer.SafeSubmitTransactionArgs,
		*relayer.SubmitTransactionRequest,
	) error
}

// Option customizes a CLOB client created by NewClient.
type Option func(*Client)

// WithHTTPClient sets the HTTP client used for REST requests.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.httpClient = h
		}
	}
}

// WithCredentials sets Polymarket API credentials for L2-authenticated requests.
func WithCredentials(creds Credentials) Option {
	return func(c *Client) { c.auth.Credentials = &creds }
}

// WithSigner sets the signer used for L1 and L2 authenticated requests.
func WithSigner(signer *polyauth.Signer) Option {
	return func(c *Client) { c.auth.Signer = signer }
}

// WithChainID sets the EVM chain ID used for auth signatures and CTF transactions.
func WithChainID(chainID int64) Option {
	return func(c *Client) { c.auth.ChainID = chainID }
}

// WithServerTime makes authenticated requests use the CLOB server timestamp.
func WithServerTime(enabled bool) Option {
	return func(c *Client) { c.auth.UseServerTime = enabled }
}

// WithGeoblockHost sets the host used by geoblock-related requests.
func WithGeoblockHost(host string) Option {
	return func(c *Client) { c.geoblock = strings.TrimRight(host, "/") }
}

// WithRPCURL sets the Polygon JSON-RPC endpoint used by on-chain CTF helpers.
func WithRPCURL(rpcURL string) Option {
	return func(c *Client) { c.rpcURL = rpcURL }
}

// WithRelayerSubmitter sets the relayer used by SubmitRelayerTransaction helpers.
func WithRelayerSubmitter(submitter RelayerSubmitter) Option {
	return func(c *Client) { c.relayerClient = submitter }
}

// WithRelayerClient sets the Polymarket Relayer API client used by CTF helpers.
func WithRelayerClient(client *relayer.Client) Option {
	return WithRelayerSubmitter(client)
}

func WithDefaultSignatureType(signatureType SignatureType) Option {
	return func(c *Client) {
		c.defaultSignatureType = &signatureType
	}
}

// WithReadonlyAPIKey configures POLY_READONLY_API_KEY and optional POLY_ADDRESS
// for endpoints that accept readonly API key auth (such as GET /data/wallet-open-orders).
func WithReadonlyAPIKey(apiKey, address string) Option {
	return func(c *Client) {
		c.readonlyAPIKey = strings.TrimSpace(apiKey)
		c.readonlyAddress = strings.TrimSpace(address)
	}
}

// WithRateLimitHandler registers an optional callback invoked whenever a CLOB HTTP
// response includes Poly-RateLimit-* headers.
func WithRateLimitHandler(fn func(RateLimitInfo)) Option {
	return func(c *Client) {
		c.rateLimitHandler = fn
	}
}

// NewClient creates a CLOB client for host.
func NewClient(host string, opts ...Option) *Client {
	if host == "" {
		host = MainnetHost
	}
	c := &Client{
		host:       strings.TrimRight(host, "/"),
		geoblock:   "https://polymarket.com",
		rpcURL:     "https://polygon-rpc.com",
		httpClient: polyhttp.NewDefaultHTTPClient(),
		userAgent:  "polymarket-client-go/clob",
		auth:       Auth{ChainID: PolygonChainID},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) Host() string { return c.host }

func (c *Client) Signer() *polyauth.Signer  { return c.auth.Signer }
func (c *Client) Credentials() *Credentials { return c.auth.Credentials }

// SubmitRelayerTransaction submits a pre-signed transaction through the configured relayer.
func (c *Client) SubmitRelayerTransaction(ctx context.Context, req *relayer.SubmitTransactionRequest, out *relayer.SubmitTransactionResponse) error {
	if c.relayerClient == nil {
		return errors.New("polymarket: relayer client is not configured")
	}
	return c.relayerClient.SubmitTransaction(ctx, req, out)
}

// APIError is an alias of polyhttp.APIError so errors.As(err, &apiErr) matches
// non-2xx HTTP responses uniformly across clob, data, gamma, bridge, relayer, and combo.
type APIError = polyhttp.APIError

// GetOk performs a health check against the CLOB API.
// Returns a simple pong response string.
func (c *Client) GetOk(ctx context.Context) (string, error) {
	var out string
	err := c.do(ctx, http.MethodGet, "/ok", nil, nil, 0, &out)
	return out, err
}

// GetVersion returns the current CLOB API version.
func (c *Client) GetVersion(ctx context.Context) (int, error) {
	var out int
	err := c.do(ctx, http.MethodGet, "/version", nil, nil, 0, &out)
	return out, err
}

// GetServerTime returns the CLOB server's current Unix timestamp.
// Useful for clock synchronization when UseServerTime is enabled.
func (c *Client) GetServerTime(ctx context.Context) (int64, error) {
	var raw any
	if err := c.do(ctx, http.MethodGet, "/time", nil, nil, 0, &raw); err != nil {
		return 0, err
	}
	return scalarInt64(raw)
}

// GetGeoblock checks geographic trading restrictions for the requesting IP via GET /api/geoblock.
func (c *Client) GetGeoblock(ctx context.Context, out *GeoblockResponse) error {
	if out == nil {
		return errors.New("polymarket: geoblock output is nil")
	}
	return c.doFullURL(ctx, http.MethodGet, c.geoblock+"/api/geoblock", "/api/geoblock", nil, nil, 0, out)
}

// GetRateLimitTier returns the trading rate limit tier currently assigned to the authenticated signer.
// Requires L2 auth.
func (c *Client) GetRateLimitTier(ctx context.Context, out *RateLimitTierResponse) error {
	if out == nil {
		return errors.New("polymarket: rate limit tier output is nil")
	}
	return c.do(ctx, http.MethodGet, "/v1/user/rate-limit-tier", nil, nil, 2, out)
}

// GetSamplingSimplifiedMarkets retrieves a paginated list of sampled simplified markets.
func (c *Client) GetSamplingSimplifiedMarkets(ctx context.Context, cursor string, out *Page[SimplifiedMarket]) error {
	return c.getPage(ctx, "/sampling-simplified-markets", cursor, out)
}

// GetSamplingMarkets retrieves a paginated list of sampled markets with full details.
func (c *Client) GetSamplingMarkets(ctx context.Context, cursor string, out *Page[Market]) error {
	return c.getPage(ctx, "/sampling-markets", cursor, out)
}

// GetSimplifiedMarkets retrieves all markets in simplified format, paginated.
func (c *Client) GetSimplifiedMarkets(ctx context.Context, cursor string, out *Page[SimplifiedMarket]) error {
	return c.getPage(ctx, "/simplified-markets", cursor, out)
}

// GetMarketByToken fetches market data by token ID instead of condition ID.
// The out parameter must have either PrimaryTokenID or SecondaryTokenID set.
func (c *Client) GetMarketByToken(ctx context.Context, out *MarketByToken) error {
	if out == nil || (out.PrimaryTokenID == "" && out.SecondaryTokenID == "") {
		return errMissingIdentifier
	}
	tokenID := out.PrimaryTokenID.String()
	if tokenID == "" {
		tokenID = out.SecondaryTokenID.String()
	}
	return c.do(ctx, http.MethodGet, "/markets-by-token/"+url.PathEscape(tokenID), nil, nil, 0, out)
}

// GetClobMarketInfo fetches CLOB-specific metadata for a market by condition ID.
// The out parameter must have ConditionID set.
func (c *Client) GetClobMarketInfo(ctx context.Context, out *ClobMarketInfo) error {
	if out == nil || out.ConditionID == "" {
		return errMissingIdentifier
	}
	return c.do(ctx, http.MethodGet, "/clob-markets/"+url.PathEscape(out.ConditionID), nil, nil, 0, out)
}

// GetOrderBook fetches the order book for a single token.
// The out parameter must have AssetID set.
func (c *Client) GetOrderBook(ctx context.Context, out *OrderBookSummary) error {
	if out == nil || out.AssetID == "" {
		return errMissingIdentifier
	}
	q := url.Values{"token_id": []string{out.AssetID.String()}}
	return c.do(ctx, http.MethodGet, "/book", q, nil, 0, out)
}

// GetOrderBooks fetches order books for multiple tokens in a single batch POST request.
func (c *Client) GetOrderBooks(ctx context.Context, books []BookParams) ([]OrderBookSummary, error) {
	var out []OrderBookSummary
	return out, c.do(ctx, http.MethodPost, "/books", nil, books, 0, &out)
}

// GetOrderBooksByQuery fetches order books for multiple tokens via GET /books?token_ids=...
func (c *Client) GetOrderBooksByQuery(ctx context.Context, tokenIDs []string) ([]OrderBookSummary, error) {
	if len(tokenIDs) == 0 {
		return nil, errors.New("polymarket: at least one token_id is required")
	}
	var out []OrderBookSummary
	q := url.Values{"token_ids": []string{strings.Join(tokenIDs, ",")}}
	return out, c.do(ctx, http.MethodGet, "/books", q, nil, 0, &out)
}

// GetMidpoint calculates the midpoint price for a single token.
func (c *Client) GetMidpoint(ctx context.Context, tokenID string, out *MidpointResponse) error {
	return c.do(ctx, http.MethodGet, "/midpoint", url.Values{"token_id": []string{tokenID}}, nil, 0, out)
}

// GetMidpoints calculates midpoint prices for multiple tokens in a batch POST request.
func (c *Client) GetMidpoints(ctx context.Context, books []BookParams) (map[string]Float64, error) {
	var out map[string]Float64
	return out, c.do(ctx, http.MethodPost, "/midpoints", nil, books, 0, &out)
}

// GetMidpointsByQuery calculates midpoint prices for multiple tokens via GET /midpoints?token_ids=...
func (c *Client) GetMidpointsByQuery(ctx context.Context, tokenIDs []string) (map[string]Float64, error) {
	if len(tokenIDs) == 0 {
		return nil, errors.New("polymarket: at least one token_id is required")
	}
	var out map[string]Float64
	q := url.Values{"token_ids": []string{strings.Join(tokenIDs, ",")}}
	return out, c.do(ctx, http.MethodGet, "/midpoints", q, nil, 0, &out)
}

// GetPrice returns the best market price for a specific token and side (buy/sell).
func (c *Client) GetPrice(ctx context.Context, tokenID string, side Side, out *PriceResponse) error {
	return c.do(ctx, http.MethodGet, "/price", url.Values{"token_id": []string{tokenID}, "side": []string{string(side)}}, nil, 0, out)
}

// GetPrices returns market prices for multiple tokens and sides in a batch POST request.
func (c *Client) GetPrices(ctx context.Context, books []BookParams) (map[string]map[Side]Float64, error) {
	var out map[string]map[Side]Float64
	return out, c.do(ctx, http.MethodPost, "/prices", nil, books, 0, &out)
}

// GetPricesByQuery returns market prices for multiple tokens and sides via GET /prices?token_ids=...&sides=...
func (c *Client) GetPricesByQuery(ctx context.Context, tokenIDs []string, sides []Side) (map[string]map[Side]Float64, error) {
	if len(tokenIDs) == 0 {
		return nil, errors.New("polymarket: at least one token_id is required")
	}
	if len(sides) == 0 {
		return nil, errors.New("polymarket: sides are required for GET /prices")
	}
	if len(sides) != len(tokenIDs) {
		return nil, fmt.Errorf("polymarket: sides length (%d) must match tokenIDs length (%d)", len(sides), len(tokenIDs))
	}
	sideStrings := make([]string, len(sides))
	for i, s := range sides {
		sideStrings[i] = string(s)
	}
	q := url.Values{
		"token_ids": []string{strings.Join(tokenIDs, ",")},
		"sides":     []string{strings.Join(sideStrings, ",")},
	}
	var out map[string]map[Side]Float64
	return out, c.do(ctx, http.MethodGet, "/prices", q, nil, 0, &out)
}

// GetSpread returns the bid-ask spread for a single token.
func (c *Client) GetSpread(ctx context.Context, tokenID string, out *SpreadResponse) error {
	return c.do(ctx, http.MethodGet, "/spread", url.Values{"token_id": []string{tokenID}}, nil, 0, out)
}

// GetSpreads returns bid-ask spreads for multiple tokens in a batch.
func (c *Client) GetSpreads(ctx context.Context, books []BookParams) (map[string]Float64, error) {
	var out map[string]Float64
	return out, c.do(ctx, http.MethodPost, "/spreads", nil, books, 0, &out)
}

// GetLastTradePrice returns the most recent trade price for a single token.
func (c *Client) GetLastTradePrice(ctx context.Context, tokenID string, out *LastTradePriceResponse) error {
	return c.do(ctx, http.MethodGet, "/last-trade-price", url.Values{"token_id": []string{tokenID}}, nil, 0, out)
}

// GetLastTradesPrices returns the most recent trade prices for multiple tokens in a batch POST request (max 500).
func (c *Client) GetLastTradesPrices(ctx context.Context, books []BookParams) ([]LastTradesPricesResponse, error) {
	if len(books) > MaxBatchLastTradePrices {
		return nil, fmt.Errorf("polymarket: last-trades-prices supports at most %d tokens, got %d", MaxBatchLastTradePrices, len(books))
	}
	var out []LastTradesPricesResponse
	return out, c.do(ctx, http.MethodPost, "/last-trades-prices", nil, books, 0, &out)
}

// GetLastTradesPricesByQuery returns the most recent trade prices for multiple tokens via GET /last-trades-prices?token_ids=... (max 500).
func (c *Client) GetLastTradesPricesByQuery(ctx context.Context, tokenIDs []string) ([]LastTradesPricesResponse, error) {
	if len(tokenIDs) == 0 {
		return nil, errors.New("polymarket: at least one token_id is required")
	}
	if len(tokenIDs) > MaxBatchLastTradePrices {
		return nil, fmt.Errorf("polymarket: last-trades-prices supports at most %d tokens, got %d", MaxBatchLastTradePrices, len(tokenIDs))
	}
	var out []LastTradesPricesResponse
	q := url.Values{"token_ids": []string{strings.Join(tokenIDs, ",")}}
	return out, c.do(ctx, http.MethodGet, "/last-trades-prices", q, nil, 0, &out)
}

// GetTickSize returns the minimum price increment for a single token.
func (c *Client) GetTickSize(ctx context.Context, tokenID string, out *TickSizeResponse) error {
	return c.do(ctx, http.MethodGet, "/tick-size", url.Values{"token_id": []string{tokenID}}, nil, 0, out)
}

// GetTickSizeByTokenID returns the minimum price increment for a token by its ID.
func (c *Client) GetTickSizeByTokenID(ctx context.Context, tokenID string, out *TickSizeResponse) error {
	return c.do(ctx, http.MethodGet, "/tick-size/"+url.PathEscape(tokenID), nil, nil, 0, out)
}

// GetNegRisk returns whether a token has negative risk configuration.
func (c *Client) GetNegRisk(ctx context.Context, tokenID string, out *NegRiskResponse) error {
	return c.do(ctx, http.MethodGet, "/neg-risk", url.Values{"token_id": []string{tokenID}}, nil, 0, out)
}

// GetNegRiskByTokenID returns whether a token has negative risk configuration using path parameter.
func (c *Client) GetNegRiskByTokenID(ctx context.Context, tokenID string, out *NegRiskResponse) error {
	return c.do(ctx, http.MethodGet, "/neg-risk/"+url.PathEscape(tokenID), nil, nil, 0, out)
}

// GetFeeRate returns the trading fee rate for a single token.
func (c *Client) GetFeeRate(ctx context.Context, tokenID string, out *FeeRateResponse) error {
	return c.do(ctx, http.MethodGet, "/fee-rate", url.Values{"token_id": []string{tokenID}}, nil, 0, out)
}

// GetFeeRateByTokenID returns the trading fee rate for a token by its ID.
func (c *Client) GetFeeRateByTokenID(ctx context.Context, tokenID string, out *FeeRateResponse) error {
	return c.do(ctx, http.MethodGet, "/fee-rate/"+url.PathEscape(tokenID), nil, nil, 0, out)
}

// GetBatchPricesHistory retrieves historical price data for multiple tokens in a batch request (1 to 20 markets).
func (c *Client) GetBatchPricesHistory(ctx context.Context, params BatchPriceHistoryParams, out *BatchPriceHistoryResponse) error {
	if len(params.Markets) == 0 {
		return errors.New("polymarket: at least one market asset ID is required")
	}
	if len(params.Markets) > MaxBatchPriceHistoryMarkets {
		return fmt.Errorf("polymarket: POST /batch-prices-history supports at most %d markets, got %d", MaxBatchPriceHistoryMarkets, len(params.Markets))
	}
	return c.do(ctx, http.MethodPost, "/batch-prices-history", nil, params, 0, out)
}

// GetCurrentRebates returns the current rebate rates for the authenticated user.
func (c *Client) GetCurrentRebates(ctx context.Context, params RebateParams) ([]Rebate, error) {
	var out []Rebate
	return out, c.do(ctx, http.MethodGet, "/rebates/current", values(params), nil, 0, &out)
}

// CreateAPIKey generates a new L2 API key pair for the authenticated user.
// Requires L1 auth (wallet-signed). The nonce is a unique timestamp-based identifier.
func (c *Client) CreateAPIKey(ctx context.Context, nonce int64, out *Credentials) error {
	return c.do(ctx, http.MethodPost, "/auth/api-key", nil, nil, 1, out, nonce)
}

// DeriveAPIKey derives an existing API key's credentials from a nonce.
// Requires L1 auth (wallet-signed).
func (c *Client) DeriveAPIKey(ctx context.Context, nonce int64, out *Credentials) error {
	return c.do(ctx, http.MethodGet, "/auth/derive-api-key", nil, nil, 1, out, nonce)
}

// GetAPIKeys lists all active API key UUIDs for the authenticated user.
// Requires L2 auth.
func (c *Client) GetAPIKeys(ctx context.Context) ([]string, error) {
	var out apiKeysResponse
	return out.APIKeys, c.do(ctx, http.MethodGet, "/auth/api-keys", nil, nil, 2, &out)
}

// DeleteAPIKey revokes the currently active API key.
// Requires L2 auth.
func (c *Client) DeleteAPIKey(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/auth/api-key", nil, nil, 2, nil)
}

// GetClosedOnlyMode returns whether the user's account is in closed-only (restricted) mode.
// Requires L2 auth.
func (c *Client) GetClosedOnlyMode(ctx context.Context, out *BanStatus) error {
	return c.do(ctx, http.MethodGet, "/auth/ban-status/closed-only", nil, nil, 2, out)
}

// ErrOrderNotFound is returned by GetOrder when the CLOB API responds with HTTP 200 null.
var ErrOrderNotFound = errors.New("polymarket: order not found")

// GetOrder fetches a single order by its ID.
// The out parameter must have ID set. Requires L2 auth.
func (c *Client) GetOrder(ctx context.Context, out *OpenOrder) error {
	if out == nil || out.ID == "" {
		return errMissingIdentifier
	}
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/data/order/"+url.PathEscape(out.ID), nil, nil, 2, &raw); err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ErrOrderNotFound
	}
	return json.Unmarshal(trimmed, out)
}

// GetOpenOrders returns open orders for the current page only.
// Use GetOpenOrdersPage when you need next_cursor pagination metadata.
// Requires L2 auth.
func (c *Client) GetOpenOrders(ctx context.Context, params OpenOrderParams) ([]OpenOrder, error) {
	page, err := c.GetOpenOrdersPage(ctx, params)
	if err != nil {
		return nil, err
	}
	return page.Data, nil
}

// GetOpenOrdersPage returns open orders with next_cursor pagination metadata.
// When filtering by AssetID, Market (condition ID) must also be provided.
// Requires L2 auth.
func (c *Client) GetOpenOrdersPage(ctx context.Context, params OpenOrderParams) (*Page[OpenOrder], error) {
	if strings.TrimSpace(params.AssetID) != "" && strings.TrimSpace(params.Market) == "" {
		return nil, errors.New("polymarket: asset_id filter requires market (condition ID)")
	}
	var out openOrdersResponse
	if err := c.do(ctx, http.MethodGet, "/data/orders", values(params), nil, 2, &out); err != nil {
		return nil, err
	}

	return &Page[OpenOrder]{
		Data:       out.Orders,
		Limit:      out.Limit,
		Count:      out.Count,
		NextCursor: out.NextCursor,
	}, nil
}

// GetWalletOpenOrders lists every live order on the caller's Deposit Wallet across all
// signers and API keys via GET /data/wallet-open-orders.
// Authenticates with L2 headers, or POLY_READONLY_API_KEY + POLY_ADDRESS when configured.
func (c *Client) GetWalletOpenOrders(ctx context.Context, params WalletOpenOrderParams, out *WalletOpenOrdersPage) error {
	if out == nil {
		return errors.New("polymarket: wallet open orders output is nil")
	}
	if len(params.SessionKeys) > MaxWalletOpenOrderSessionKeys {
		return fmt.Errorf("polymarket: session_keys supports at most %d addresses, got %d", MaxWalletOpenOrderSessionKeys, len(params.SessionKeys))
	}
	q := url.Values{}
	if params.Market != "" {
		q.Set("market", params.Market)
	}
	if params.AssetID != "" {
		q.Set("asset_id", params.AssetID)
	}
	if len(params.SessionKeys) > 0 {
		q.Set("session_keys", strings.Join(params.SessionKeys, ","))
	}
	if params.Cursor != "" {
		q.Set("cursor", params.Cursor)
	}
	authLevel := 2
	if c.auth.Credentials == nil && c.readonlyAPIKey != "" {
		authLevel = authLevelReadonly
	}
	return c.do(ctx, http.MethodGet, "/data/wallet-open-orders", q, nil, authLevel, out)
}

const (
	initialCursor = "MA=="
	endCursor     = "LTE="
)

// GetTrades lists trade history for the authenticated user across pages.
// Authenticates with L2 headers, or POLY_READONLY_API_KEY + POLY_ADDRESS when configured.
func (c *Client) GetTrades(ctx context.Context, params TradeParams) ([]Trade, error) {
	var trades []Trade
	cursor := params.NextCursor
	if cursor == "" {
		cursor = initialCursor
	}
	seenCursors := make(map[string]struct{})
	for cursor != "" && cursor != endCursor {
		if _, dup := seenCursors[cursor]; dup {
			break
		}
		seenCursors[cursor] = struct{}{}
		params.NextCursor = cursor
		page, err := c.GetTradesPage(ctx, params)
		if err != nil {
			return nil, err
		}
		trades = append(trades, page.Data...)
		if page.NextCursor == "" || page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	return trades, nil
}

// GetTradesPage returns one trade-history page with next_cursor metadata.
// Authenticates with L2 headers, or POLY_READONLY_API_KEY + POLY_ADDRESS when configured.
func (c *Client) GetTradesPage(ctx context.Context, params TradeParams) (*Page[Trade], error) {
	authLevel := 2
	if c.auth.Credentials == nil && c.readonlyAPIKey != "" {
		authLevel = authLevelReadonly
	}
	var out tradesResponse
	if err := c.do(ctx, http.MethodGet, "/data/trades", values(params), nil, authLevel, &out); err != nil {
		return nil, err
	}
	return &Page[Trade]{
		Data:       out.Trades,
		Limit:      out.Limit,
		Count:      out.Count,
		NextCursor: out.NextCursor,
	}, nil
}

// PostOrder submits a single order to the order book.
// Requires L2 auth.
func (c *Client) PostOrder(ctx context.Context, req PostOrderRequest, out *PostOrderResponse) error {
	return c.do(ctx, http.MethodPost, "/order", nil, req, 2, out)
}

// PostOrders submits multiple orders in a single batch request (1 to 15 orders).
// Set PostOnly and DeferExec directly on each PostOrderRequest item.
// Requires L2 auth.
func (c *Client) PostOrders(ctx context.Context, reqs []PostOrderRequest) ([]PostOrderResponse, error) {
	if len(reqs) == 0 {
		return nil, errors.New("polymarket: at least one order is required")
	}
	if len(reqs) > MaxBatchOrders {
		return nil, fmt.Errorf("polymarket: POST /orders supports at most %d orders, got %d", MaxBatchOrders, len(reqs))
	}
	var out []PostOrderResponse
	return out, c.do(ctx, http.MethodPost, "/orders", nil, reqs, 2, &out)
}

// CancelOrder cancels a single order by its ID.
// Requires L2 auth.
func (c *Client) CancelOrder(ctx context.Context, orderID string, out *CancelOrdersResponse) error {
	return c.do(ctx, http.MethodDelete, "/order", nil, map[string]string{"orderID": orderID}, 2, out)
}

// CancelOrders cancels multiple orders by their IDs (1 to 1000 orders).
// Requires L2 auth.
func (c *Client) CancelOrders(ctx context.Context, orderIDs []string, out *CancelOrdersResponse) error {
	if len(orderIDs) == 0 {
		return errors.New("polymarket: at least one order ID is required")
	}
	if len(orderIDs) > MaxBatchCancelOrders {
		return fmt.Errorf("polymarket: DELETE /orders supports at most %d order IDs, got %d", MaxBatchCancelOrders, len(orderIDs))
	}
	return c.do(ctx, http.MethodDelete, "/orders", nil, orderIDs, 2, out)
}

// CancelAll cancels all open orders for the authenticated user.
// Requires L2 auth.
func (c *Client) CancelAll(ctx context.Context, out *CancelOrdersResponse) error {
	return c.do(ctx, http.MethodDelete, "/cancel-all", nil, nil, 2, out)
}

// CancelWalletOrders cancels orders on the caller's Deposit Wallet across all API keys,
// including orders placed by expired session signers. Only the Deposit Wallet Owner may call this.
// Set exactly one of req.OrderIDs (1..1000) or req.All (true).
// Requires L2 auth.
func (c *Client) CancelWalletOrders(ctx context.Context, req CancelWalletOrdersRequest, out *CancelOrdersResponse) error {
	hasIDs := len(req.OrderIDs) > 0
	if hasIDs == req.All {
		return errors.New("polymarket: cancel-wallet-orders requires setting exactly one of order_ids or all=true")
	}
	if len(req.OrderIDs) > MaxWalletCancelOrders {
		return fmt.Errorf("polymarket: DELETE /cancel-wallet-orders supports at most %d order IDs, got %d", MaxWalletCancelOrders, len(req.OrderIDs))
	}
	return c.do(ctx, http.MethodDelete, "/cancel-wallet-orders", nil, req, 2, out)
}

// CancelMarketOrders cancels all open orders for a specific market or side.
// Requires L2 auth.
func (c *Client) CancelMarketOrders(ctx context.Context, params OrderMarketCancelParams, out *CancelOrdersResponse) error {
	return c.do(ctx, http.MethodDelete, "/cancel-market-orders", nil, params, 2, out)
}

// GetNotifications fetches unread notifications for the authenticated user.
// Requires L2 auth and signature_type (0=EOA, 1=POLY_PROXY, 2=POLY_GNOSIS_SAFE, 3=POLY_1271).
func (c *Client) GetNotifications(ctx context.Context, signatureType SignatureType) ([]Notification, error) {
	var out []Notification
	q := url.Values{"signature_type": []string{strconv.Itoa(int(signatureType))}}
	return out, c.do(ctx, http.MethodGet, "/notifications", q, nil, 2, &out)
}

// DropNotifications marks notifications as read by their IDs (comma-separated).
// Requires L2 auth.
func (c *Client) DropNotifications(ctx context.Context, params DropNotificationParams) error {
	q := url.Values{}
	if len(params.IDs) > 0 {
		q.Set("ids", strings.Join(params.IDs, ","))
	}
	if params.SignatureType != nil {
		q.Set("signature_type", strconv.Itoa(int(*params.SignatureType)))
	}
	return c.do(ctx, http.MethodDelete, "/notifications", q, nil, 2, nil)
}

// GetBalanceAllowance checks the user's token balance and allowance for trading.
// Requires L2 auth.
func (c *Client) GetBalanceAllowance(ctx context.Context, params BalanceAllowanceParams, out *BalanceAllowanceResponse) error {
	return c.do(ctx, http.MethodGet, "/balance-allowance", values(params), nil, 2, out)
}

// UpdateBalanceAllowance refreshes the CLOB balance and allowance cache from Polygon
// via GET /balance-allowance/update with query parameters.
// Supports AssetCollateral, AssetConditional (CTF v1), and AssetConditionalV2 (Protocol V2).
// Requires L2 auth.
func (c *Client) UpdateBalanceAllowance(ctx context.Context, params BalanceAllowanceParams, out *BalanceAllowanceResponse) error {
	if params.AssetType == "" {
		return fmt.Errorf("polymarket: asset_type is required")
	}
	switch params.AssetType {
	case AssetCollateral:
	case AssetConditional, AssetConditionalV2:
		if strings.TrimSpace(params.TokenID) == "" {
			return fmt.Errorf("polymarket: token_id is required for %s balance allowance update", params.AssetType)
		}
	default:
		return fmt.Errorf("polymarket: unsupported asset_type %q", params.AssetType)
	}

	return c.do(ctx, http.MethodGet, "/balance-allowance/update", values(params), nil, 2, out)
}

// IsOrderScoring checks whether a specific order is currently being scored by the matching engine.
// Requires L2 auth.
func (c *Client) IsOrderScoring(ctx context.Context, orderID string, out *OrderScoring) error {
	return c.do(ctx, http.MethodGet, "/order-scoring", url.Values{"order_id": []string{orderID}}, nil, 2, out)
}

// AreOrdersScoring checks scoring status for multiple orders in a batch POST request.
// Requires L2 auth.
func (c *Client) AreOrdersScoring(ctx context.Context, orderIDs []string) (map[string]bool, error) {
	var out map[string]bool
	return out, c.do(ctx, http.MethodPost, "/orders-scoring", nil, orderIDs, 2, &out)
}

// AreOrdersScoringByQuery checks scoring status for multiple orders via GET /orders-scoring?order_ids=...
// Encodes order_ids as repeated form query parameters per OpenAPI (style: form, explode: true).
// Requires L2 auth.
func (c *Client) AreOrdersScoringByQuery(ctx context.Context, orderIDs []string) (map[string]bool, error) {
	if len(orderIDs) == 0 {
		return nil, errors.New("polymarket: at least one order ID is required")
	}
	var out map[string]bool
	q := url.Values{"order_ids": orderIDs}
	return out, c.do(ctx, http.MethodGet, "/orders-scoring", q, nil, 2, &out)
}

// SendHeartbeat sends one modern order heartbeat with a rotating heartbeat_id to POST /v1/heartbeats.
//
// WARNING: The first accepted send arms automatic timeout cancellation for ALL open orders
// owned by the authenticated API key across markets and processes. Keep sending accepted
// heartbeats every 5 seconds; after 10 seconds without an accepted send, a best-effort
// cancel-all is queued. No disarm operation exists.
//
// Pass an empty heartbeatID on the initial call and retain out.HeartbeatID for each
// subsequent call. Serialize sends per API key. If the server returns HTTP 400 with
// "Invalid Heartbeat ID", inspect (*APIError).ExpectedHeartbeatID and retry with that ID.
// Requires L2 auth.
func (c *Client) SendHeartbeat(ctx context.Context, heartbeatID string, out *HeartbeatResponse) error {
	return c.do(ctx, http.MethodPost, "/v1/heartbeats", nil, HeartbeatRequest{HeartbeatID: heartbeatID}, 2, out)
}

// GetEarningsForUserForDay returns the user's reward earnings for a specific date.
// Requires L2 auth.
func (c *Client) GetEarningsForUserForDay(ctx context.Context, date string, signatureType SignatureType, cursor string, out *Page[UserEarning]) error {
	return c.GetEarningsForUserForDayWithParams(ctx, UserRewardsParams{
		Date:          date,
		SignatureType: signatureType,
		NextCursor:    cursor,
	}, out)
}

// GetEarningsForUserForDayWithParams returns reward earnings for a specific date.
// Requires L2 auth.
func (c *Client) GetEarningsForUserForDayWithParams(ctx context.Context, params UserRewardsParams, out *Page[UserEarning]) error {
	return c.do(ctx, http.MethodGet, "/rewards/user", values(params), nil, 2, out)
}

// GetTotalEarningsForUserForDay returns the user's total reward earnings for a specific date.
// The endpoint returns totals grouped by reward asset. This legacy helper
// preserves the single-output signature by summing all rows into Earnings using
// earnings * asset_rate, and leaves AssetAddress empty when multiple assets are
// present. Use GetTotalEarningsForUserForDayWithParams for per-asset rows.
// Requires L2 auth.
func (c *Client) GetTotalEarningsForUserForDay(ctx context.Context, date string, signatureType SignatureType, out *UserEarning) error {
	var rows []TotalUserEarning
	if err := c.GetTotalEarningsForUserForDayWithParams(ctx, UserRewardsParams{
		Date:          date,
		SignatureType: signatureType,
	}, &rows); err != nil {
		return err
	}
	if out == nil || len(rows) == 0 {
		return nil
	}
	out.Date = rows[0].Date
	out.MakerAddress = rows[0].MakerAddress
	out.Earnings = 0
	out.AssetRate = 1
	out.AssetAddress = rows[0].AssetAddress
	if len(rows) > 1 {
		out.AssetAddress = ""
	}
	for _, row := range rows {
		out.Earnings += row.Earnings * row.AssetRate
	}
	return nil
}

// GetTotalEarningsForUserForDayWithParams returns total reward earnings grouped by reward asset.
// Requires L2 auth.
func (c *Client) GetTotalEarningsForUserForDayWithParams(ctx context.Context, params UserRewardsParams, out *[]TotalUserEarning) error {
	return c.do(ctx, http.MethodGet, "/rewards/user/total", values(params), nil, 2, out)
}

// GetRewardPercentages returns the reward percentage multiplier for each market.
// Requires L2 auth.
func (c *Client) GetRewardPercentages(ctx context.Context, signatureType SignatureType) (map[string]Float64, error) {
	return c.GetRewardPercentagesWithParams(ctx, UserRewardsParams{SignatureType: signatureType})
}

// GetRewardPercentagesWithParams returns the reward percentage multiplier for each market.
// Requires L2 auth.
func (c *Client) GetRewardPercentagesWithParams(ctx context.Context, params UserRewardsParams) (map[string]Float64, error) {
	var out map[string]Float64
	return out, c.do(ctx, http.MethodGet, "/rewards/user/percentages", values(params), nil, 2, &out)
}

// GetUserEarningsAndMarketsConfig returns the user's earnings combined with market reward configuration.
// If signatureType is non-zero (or params.SignatureType is zero), signatureType is used;
// otherwise params.SignatureType is preserved. Requires L2 auth.
func (c *Client) GetUserEarningsAndMarketsConfig(ctx context.Context, params EarningsParams, signatureType SignatureType, out *Page[UserRewardsEarning]) error {
	q := values(params)
	effectiveSigType := signatureType
	if signatureType == SignatureTypeEOA && params.SignatureType != SignatureTypeEOA {
		effectiveSigType = params.SignatureType
	}
	q.Set("signature_type", strconv.Itoa(int(effectiveSigType)))
	return c.do(ctx, http.MethodGet, "/rewards/user/markets", q, nil, 2, out)
}

// GetCurrentRewards retrieves active reward campaigns for markets, paginated.
// No authentication required.
func (c *Client) GetCurrentRewards(ctx context.Context, cursor string, out *Page[CurrentReward]) error {
	return c.getPage(ctx, "/rewards/markets/current", cursor, out)
}

// GetCurrentRewardsWithParams retrieves active reward campaigns for markets, paginated.
// No authentication required.
func (c *Client) GetCurrentRewardsWithParams(ctx context.Context, params CurrentRewardsParams, out *Page[CurrentReward]) error {
	return c.do(ctx, http.MethodGet, "/rewards/markets/current", values(params), nil, 0, out)
}

// GetRewardsMarketsMulti retrieves multiple reward markets with market stats, paginated.
// No authentication required.
func (c *Client) GetRewardsMarketsMulti(ctx context.Context, params RewardsMarketsMultiParams, out *Page[MarketReward]) error {
	return c.do(ctx, http.MethodGet, "/rewards/markets/multi", values(params), nil, 0, out)
}

// GetRewardsForMarket retrieves reward information for a specific market by condition ID.
// No authentication required.
func (c *Client) GetRewardsForMarket(ctx context.Context, conditionID, cursor string, out *Page[MarketReward]) error {
	return c.GetRewardsForMarketWithParams(ctx, conditionID, RewardsMarketParams{NextCursor: cursor}, out)
}

// GetRewardsForMarketWithParams retrieves reward information for a specific market by condition ID.
// No authentication required.
func (c *Client) GetRewardsForMarketWithParams(ctx context.Context, conditionID string, params RewardsMarketParams, out *Page[MarketReward]) error {
	return c.do(ctx, http.MethodGet, "/rewards/markets/"+url.PathEscape(conditionID), values(params), nil, 0, out)
}

// CreateBuilderAPIKey generates an API key for builder/developer applications.
// Requires L2 auth.
func (c *Client) CreateBuilderAPIKey(ctx context.Context, out *Credentials) error {
	return c.do(ctx, http.MethodPost, "/auth/builder-api-key", nil, nil, 2, out)
}

// GetBuilderAPIKeys lists all active builder API keys.
// Requires L2 auth.
func (c *Client) GetBuilderAPIKeys(ctx context.Context) ([]BuilderAPIKey, error) {
	var out []BuilderAPIKey
	return out, c.do(ctx, http.MethodGet, "/auth/builder-api-key", nil, nil, 2, &out)
}

// RevokeBuilderAPIKey revokes the active builder API key.
// Requires L2 auth.
func (c *Client) RevokeBuilderAPIKey(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/auth/builder-api-key", nil, nil, 2, nil)
}

// GetBuilderFees fetches builder maker and taker fee rates via GET /fees/builder-fees/{builderCode}.
// No authentication required.
func (c *Client) GetBuilderFees(ctx context.Context, builderCode string, out *BuilderFeeRates) error {
	code := strings.TrimSpace(builderCode)
	if code == "" || strings.EqualFold(code, ZeroBytes32) {
		return errors.New("polymarket: builder code is required and cannot be zero")
	}
	if out == nil {
		return errMissingIdentifier
	}
	return c.do(ctx, http.MethodGet, "/fees/builder-fees/"+url.PathEscape(code), nil, nil, 0, out)
}

// GetBuilderTrades retrieves trade history for a builder's attribution code, paginated.
// No authentication required (matches official clob-client-v2 and ts-sdk).
func (c *Client) GetBuilderTrades(ctx context.Context, params BuilderTradeParams, out *Page[BuilderTrade]) error {
	code := strings.TrimSpace(params.BuilderCode)
	if code == "" || strings.EqualFold(code, ZeroBytes32) {
		return errors.New("polymarket: builder_code is required and cannot be zero")
	}
	return c.do(ctx, http.MethodGet, "/builder/trades", values(params), nil, 0, out)
}

// CreateReadonlyAPIKey generates a read-only API key for market data access.
// Requires L2 auth.
func (c *Client) CreateReadonlyAPIKey(ctx context.Context, out *ReadonlyAPIKey) error {
	return c.do(ctx, http.MethodPost, "/auth/readonly-api-key", nil, nil, 2, out)
}

// GetReadonlyAPIKeys lists all active read-only API key strings.
// Accepts both {"readonlyApiKeys": [...]} and bare [...] JSON responses.
// Requires L2 auth.
func (c *Client) GetReadonlyAPIKeys(ctx context.Context) ([]string, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/auth/readonly-api-keys", nil, nil, 2, &raw); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var bare []string
	if err := json.Unmarshal(trimmed, &bare); err == nil {
		return bare, nil
	}
	var wrapped struct {
		ReadonlyAPIKeys []string `json:"readonlyApiKeys"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err != nil {
		return nil, err
	}
	return wrapped.ReadonlyAPIKeys, nil
}

// DeleteReadonlyAPIKey revokes a read-only API key by its key string.
// Requires L2 auth.
func (c *Client) DeleteReadonlyAPIKey(ctx context.Context, key string) error {
	return c.do(ctx, http.MethodDelete, "/auth/readonly-api-key", nil, map[string]string{"key": key}, 2, nil)
}

// GetMarketTradesEvents retrieves live activity for a market by condition ID.
// Official SDKs name this getMarketTradesEvents; the current REST response can
// be market metadata instead of a trade-event array.
// No authentication required.
func (c *Client) GetMarketTradesEvents(ctx context.Context, conditionID string) (*MarketLiveActivity, error) {
	var out MarketLiveActivity
	return &out, c.do(ctx, http.MethodGet, "/markets/live-activity/"+url.PathEscape(conditionID), nil, nil, 0, &out)
}

// GetMarketsLiveActivity retrieves live activity metadata for multiple markets
// via POST /markets/live-activity. No authentication required.
func (c *Client) GetMarketsLiveActivity(ctx context.Context, conditionIDs []string) ([]MarketLiveActivity, error) {
	if len(conditionIDs) == 0 {
		return nil, errors.New("polymarket: at least one condition ID is required")
	}
	var out []MarketLiveActivity
	return out, c.do(ctx, http.MethodPost, "/markets/live-activity", nil, conditionIDs, 0, &out)
}

func (c *Client) getPage(ctx context.Context, path, cursor string, out any) error {
	q := url.Values{}
	if cursor != "" {
		q.Set("next_cursor", cursor)
	}
	return c.do(ctx, http.MethodGet, path, q, nil, 0, out)
}

const authLevelReadonly = 3

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, authLevel int, out any, nonceOpt ...int64) error {
	return c.doFullURL(ctx, method, c.host+path, path, query, body, authLevel, out, nonceOpt...)
}

func (c *Client) doFullURL(ctx context.Context, method, baseURL, path string, query url.Values, body any, authLevel int, out any, nonceOpt ...int64) error {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	fullURL := baseURL
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	var r io.Reader
	if len(bodyBytes) > 0 {
		r = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, r)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := c.addAuthHeaders(ctx, req, method, path, bodyBytes, authLevel, nonceOpt...); err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	if c.rateLimitHandler != nil {
		if info, ok := parseRateLimitHeaders(resp.Header); ok {
			c.rateLimitHandler(info)
		}
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return polyhttp.NewAPIError(resp, data, bodyBytes)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if p, ok := out.(*string); ok {
		trimmed := bytes.TrimSpace(data)
		var decoded string
		if err := json.Unmarshal(trimmed, &decoded); err == nil {
			*p = decoded
			return nil
		}
		*p = string(trimmed)
		return nil
	}
	return json.Unmarshal(data, out)
}

func parseRateLimitHeaders(h http.Header) (RateLimitInfo, bool) {
	var info RateLimitInfo
	var seen bool
	if raw := strings.TrimSpace(h.Get("Poly-RateLimit-Remaining")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			info.Remaining = &v
			seen = true
		}
	}
	if raw := strings.TrimSpace(h.Get("Poly-RateLimit-Reset")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v >= 0 {
			info.Reset = &v
			seen = true
		}
	}
	if tier := strings.TrimSpace(h.Get("Poly-RateLimit-Tier")); tier != "" {
		info.Tier = tier
		seen = true
	}
	if warn := strings.TrimSpace(h.Get("Poly-RateLimit-Warning")); warn != "" {
		info.Warning = warn
		if strings.EqualFold(warn, "true") {
			seen = true
		}
	}
	return info, seen
}

func (c *Client) addAuthHeaders(ctx context.Context, req *http.Request, method, path string, body []byte, level int, nonceOpt ...int64) error {
	if level == 0 {
		return nil
	}
	if level == authLevelReadonly {
		if c.readonlyAPIKey == "" {
			return errors.New("polymarket: readonly api key is required")
		}
		addr := c.readonlyAddress
		if addr == "" && c.auth.Signer != nil {
			addr = c.auth.Signer.Address().Hex()
		}
		if addr == "" {
			return errors.New("polymarket: address or signer is required for readonly authenticated request")
		}
		req.Header.Set("POLY_READONLY_API_KEY", c.readonlyAPIKey)
		req.Header.Set("POLY_ADDRESS", addr)
		return nil
	}
	if c.auth.Signer == nil {
		return errors.New("polymarket: signer is required for authenticated request")
	}
	ts := nowUnix()
	if c.auth.UseServerTime {
		serverTS, err := c.GetServerTime(ctx)
		if err != nil {
			return err
		}
		ts = serverTS
	}
	if level == 1 {
		nonce := int64(0)
		if len(nonceOpt) > 0 {
			nonce = nonceOpt[0]
		}
		headers, err := polyauth.L1Headers(c.auth.Signer, c.auth.ChainID, ts, nonce)
		if err != nil {
			return err
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		return nil
	}
	if c.auth.Credentials == nil {
		return errors.New("polymarket: api credentials are required for level 2 authenticated request")
	}
	secret, err := polyauth.DecodeAPISecret(c.auth.Credentials.Secret)
	if err != nil {
		return err
	}
	headers, err := polyauth.L2Headers(c.auth.Signer, c.auth.Credentials.Key, secret, c.auth.Credentials.Passphrase, ts, method, path, body)
	if err != nil {
		return err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return nil
}

func (c *Client) ResolveSignatureType(signatureType *SignatureType) SignatureType {
	if signatureType != nil {
		return *signatureType
	}
	if c != nil && c.defaultSignatureType != nil {
		return *c.defaultSignatureType
	}
	return SignatureTypeEOA
}

func (c *Client) defaultCollateralToken() (common.Address, error) {
	return c.contractAddress(func(cc ContractConfig) common.Address { return cc.Collateral })
}

func (c *Client) NormalizeCollateralToken(collateral common.Address) (common.Address, error) {
	if collateral != (common.Address{}) {
		return collateral, nil
	}

	defaultCollateral, err := c.defaultCollateralToken()
	if err != nil {
		return common.Address{}, err
	}
	if defaultCollateral == (common.Address{}) {
		return common.Address{}, fmt.Errorf("polymarket: collateral token is not configured for chain %d", c.auth.ChainID)
	}
	return defaultCollateral, nil
}

func values(v any) url.Values {
	q := url.Values{}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return q
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return q
	}
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		name := sf.Tag.Get("url")
		if name == "-" {
			continue
		}
		if name == "" {
			name = sf.Name
		}
		parts := strings.Split(name, ",")
		key := parts[0]
		omitempty := len(parts) > 1 && parts[1] == "omitempty"
		fv := rv.Field(i)
		if omitempty && fv.IsZero() {
			continue
		}
		switch fv.Kind() {
		case reflect.Slice:
			for j := 0; j < fv.Len(); j++ {
				q.Add(key, fmt.Sprint(fv.Index(j).Interface()))
			}
		default:
			q.Set(key, fmt.Sprint(fv.Interface()))
		}
	}
	return q
}

func scalarInt64(v any) (int64, error) {
	switch x := v.(type) {
	case float64:
		return int64(x), nil
	case string:
		return strconv.ParseInt(x, 10, 64)
	case map[string]any:
		for _, k := range []string{"time", "timestamp"} {
			if y, ok := x[k]; ok {
				return scalarInt64(y)
			}
		}
	}
	return 0, fmt.Errorf("polymarket: cannot parse server time from %T", v)
}
