package clob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

var (
	// ErrOrderResultUnknown means the venue did not return a usable placement receipt.
	// Reconcile the affected orders before submitting again.
	ErrOrderResultUnknown = errors.New("polymarket: order placement result unknown")
	// ErrInvalidOrderDetails means placement was accepted but its fill details
	// are inconsistent. The receipt and order ID remain available for reconciliation.
	ErrInvalidOrderDetails = errors.New("polymarket: invalid accepted order details")
	// ErrTradeCursorRepeated indicates an incomplete trade history.
	ErrTradeCursorRepeated = errors.New("polymarket: repeated trade cursor")
	// ErrNilOutput is returned when a caller passes a nil output pointer.
	ErrNilOutput         = errors.New("polymarket: output pointer is nil")
	errMissingIdentifier = errors.New("polymarket: missing identifier on output value")
)

const serverTimeCacheTTL = 60 * time.Second

type Client struct {
	host                 string
	geoblock             string
	rpcURL               string
	httpClient           *http.Client
	poly                 *polyhttp.Client
	auth                 Auth
	decodedSecret        []byte
	secretErr            error
	readonlyAPIKey       string
	readonlyAddress      string
	userAgent            string
	relayerClient        RelayerSubmitter
	builderOrderCreds    *Credentials
	defaultSignatureType *SignatureType
	rateLimitHandler     func(*RateLimitInfo)
	sessionSigner        bool
	sessionWallet        *common.Address

	serverTimeMu     sync.Mutex
	serverTimeOffset int64
	serverTimeAt     time.Time

	rpcMu        sync.Mutex
	rpcClient    *ethclient.Client
	rpcOwned     bool
	rpcClientURL string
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

// WithSessionSigner marks the client signer as a Deposit Wallet session key.
// Orders default to POLY_1271. Client signing and WALLET batches use the session
// wrapper. Owner-only cancellation, authorization and revocation are blocked.
func WithSessionSigner(enabled bool) Option {
	return func(c *Client) {
		c.sessionSigner = enabled
		if !enabled {
			c.sessionWallet = nil
		}
	}
}

// WithSessionWallet binds a session signer to its trusted Deposit Wallet for
// signing, submission and approval checks. Supply it from account configuration.
func WithSessionWallet(wallet common.Address) Option {
	return func(c *Client) {
		c.sessionWallet = &wallet
		c.sessionSigner = true
	}
}

// WithBuilderOrderCredentials opts into Builder HMAC authentication for
// GetOrder, GetOpenOrders and GetOpenOrdersPage only. Other endpoints retain
// their usual authentication. Use a separate client for owner order reads.
func WithBuilderOrderCredentials(creds Credentials) Option {
	return func(c *Client) { c.builderOrderCreds = &creds }
}

// WithCredentials sets Polymarket API credentials for L2-authenticated requests.
func WithCredentials(creds Credentials) Option {
	return func(c *Client) {
		cp := creds
		c.auth.Credentials = &cp
		c.decodedSecret, c.secretErr = polyauth.DecodeAPISecret(cp.Secret)
	}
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

// WithRPCClient configures a pre-dialed *ethclient.Client reused across on-chain
// RPC reads and transactions. The caller retains ownership of the provided client.
func WithRPCClient(ec *ethclient.Client) Option {
	return func(c *Client) {
		if ec != nil {
			c.rpcClient = ec
			c.rpcOwned = false
		}
	}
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
func WithRateLimitHandler(fn func(*RateLimitInfo)) Option {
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
		if opt != nil {
			opt(c)
		}
	}
	if c.sessionSigner && c.defaultSignatureType == nil {
		c.defaultSignatureType = new(SignatureTypePoly1271)
	}
	c.poly = &polyhttp.Client{
		BaseURL:    c.host,
		HTTPClient: c.httpClient,
		UserAgent:  c.userAgent,
		OnResponse: func(resp *http.Response) {
			if c.rateLimitHandler != nil {
				if info, ok := parseRateLimitHeaders(resp.Header); ok {
					c.rateLimitHandler(&info)
				}
			}
		},
	}
	return c
}

// Close releases any internally dialed JSON-RPC client owned by c.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.rpcMu.Lock()
	ec := c.rpcClient
	owned := c.rpcOwned
	c.rpcClient = nil
	c.rpcOwned = false
	c.rpcClientURL = ""
	c.rpcMu.Unlock()
	if ec != nil && owned {
		ec.Close()
	}
	return nil
}

func (c *Client) dialRPC(ctx context.Context) (*ethclient.Client, error) {
	c.rpcMu.Lock()
	defer c.rpcMu.Unlock()
	if c.rpcClient != nil {
		if !c.rpcOwned || c.rpcClientURL == c.rpcURL {
			return c.rpcClient, nil
		}
		c.rpcClient.Close()
		c.rpcClient = nil
		c.rpcOwned = false
		c.rpcClientURL = ""
	}
	if strings.TrimSpace(c.rpcURL) == "" {
		return nil, errors.New("polymarket: rpc url is required")
	}
	ec, err := ethclient.DialContext(ctx, c.rpcURL)
	if err != nil {
		return nil, fmt.Errorf("polymarket: dial rpc: %w", err)
	}
	c.rpcClient = ec
	c.rpcOwned = true
	c.rpcClientURL = c.rpcURL
	return ec, nil
}

func (c *Client) Host() string { return c.host }

func (c *Client) Signer() *polyauth.Signer { return c.auth.Signer }

// Credentials returns a safe copy of the configured API credentials, or nil if unset.
func (c *Client) Credentials() *Credentials {
	if c == nil || c.auth.Credentials == nil {
		return nil
	}
	cp := *c.auth.Credentials
	return &cp
}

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
		return ErrNilOutput
	}
	return c.doFullURL(ctx, http.MethodGet, c.geoblock+"/api/geoblock", "/api/geoblock", nil, nil, 0, polyhttp.Fresh(out))
}

// GetRateLimitTier returns the trading rate limit tier currently assigned to the authenticated signer.
// Requires L2 auth.
func (c *Client) GetRateLimitTier(ctx context.Context, out *RateLimitTierResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/v1/user/rate-limit-tier", nil, nil, 2, polyhttp.Fresh(out))
}

// GetSamplingSimplifiedMarkets retrieves a paginated list of sampled simplified markets.
func (c *Client) GetSamplingSimplifiedMarkets(ctx context.Context, cursor string, out *Page[SimplifiedMarket]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.getPage(ctx, "/sampling-simplified-markets", cursor, polyhttp.Fresh(out))
}

// GetSamplingMarkets retrieves a paginated list of sampled markets with full details.
func (c *Client) GetSamplingMarkets(ctx context.Context, cursor string, out *Page[Market]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.getPage(ctx, "/sampling-markets", cursor, polyhttp.Fresh(out))
}

// GetSimplifiedMarkets retrieves all markets in simplified format, paginated.
func (c *Client) GetSimplifiedMarkets(ctx context.Context, cursor string, out *Page[SimplifiedMarket]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.getPage(ctx, "/simplified-markets", cursor, polyhttp.Fresh(out))
}

// GetMarketByToken fetches market data by token ID instead of condition ID.
// The out parameter must have either PrimaryTokenID or SecondaryTokenID set.
func (c *Client) GetMarketByToken(ctx context.Context, out *MarketByToken) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.PrimaryTokenID == "" && out.SecondaryTokenID == "" {
		return errMissingIdentifier
	}
	seed := MarketByToken{PrimaryTokenID: out.PrimaryTokenID}
	tokenID := out.PrimaryTokenID.String()
	if tokenID == "" {
		tokenID = out.SecondaryTokenID.String()
		seed.SecondaryTokenID = out.SecondaryTokenID
	}
	return c.do(ctx, http.MethodGet, "/markets-by-token/"+url.PathEscape(tokenID), nil, nil, 0, polyhttp.Seeded(out, seed))
}

// GetClobMarketInfo fetches CLOB-specific metadata for a market by condition ID.
// The out parameter must have ConditionID set.
func (c *Client) GetClobMarketInfo(ctx context.Context, out *ClobMarketInfo) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.ConditionID == "" {
		return errMissingIdentifier
	}
	return c.getMarketInfo(ctx, out.ConditionID, polyhttp.Seeded(out, ClobMarketInfo{ConditionID: out.ConditionID}))
}

func (c *Client) getMarketInfo(ctx context.Context, conditionID string, out any) error {
	return c.do(ctx, http.MethodGet, "/clob-markets/"+url.PathEscape(conditionID), nil, nil, 0, out)
}

// GetOrderBook fetches the order book for a single token.
// The out parameter must have AssetID set.
func (c *Client) GetOrderBook(ctx context.Context, out *OrderBookSummary) error {
	if out == nil {
		return ErrNilOutput
	}
	if strings.TrimSpace(string(out.AssetID)) == "" {
		return errMissingIdentifier
	}
	var book OrderBookSummary
	if err := c.getBook(ctx, out.AssetID, &book); err != nil {
		return err
	}
	if book.AssetID != out.AssetID {
		return errors.New("polymarket: missing or mismatched order book asset_id")
	}
	*out = book
	return nil
}

func (c *Client) getBook(ctx context.Context, assetID String, out any) error {
	q := url.Values{"token_id": []string{assetID.String()}}
	return c.do(ctx, http.MethodGet, "/book", q, nil, 0, out)
}

func bookParams(tokenIDs []string) []BookParams {
	books := make([]BookParams, len(tokenIDs))
	for i, id := range tokenIDs {
		books[i].TokenID = id
	}
	return books
}

func validateBookParams(books []BookParams, requireSide bool) error {
	if len(books) == 0 {
		return errors.New("polymarket: at least one token_id is required")
	}
	for i, book := range books {
		if strings.TrimSpace(book.TokenID) == "" {
			return fmt.Errorf("polymarket: missing token_id at index %d", i)
		}
		if (requireSide || book.Side != "") && book.Side != Buy && book.Side != Sell {
			return fmt.Errorf("polymarket: expected BUY or SELL at index %d", i)
		}
	}
	return nil
}

// GetOrderBooks fetches order books for multiple tokens in a single batch POST request.
func (c *Client) GetOrderBooks(ctx context.Context, books []BookParams) ([]OrderBookSummary, error) {
	if err := validateBookParams(books, false); err != nil {
		return nil, err
	}
	var out []OrderBookSummary
	return out, c.do(ctx, http.MethodPost, "/books", nil, books, 0, &out)
}

// GetOrderBooksByQuery uses read-only POST /books because the venue
// rejects the documented GET query parameters.
func (c *Client) GetOrderBooksByQuery(ctx context.Context, tokenIDs []string) ([]OrderBookSummary, error) {
	return c.GetOrderBooks(ctx, bookParams(tokenIDs))
}

// GetMidpoint calculates the midpoint price for a single token.
func (c *Client) GetMidpoint(ctx context.Context, tokenID string, out *MidpointResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/midpoint", url.Values{"token_id": []string{tokenID}}, nil, 0, polyhttp.Fresh(out))
}

// GetMidpoints calculates midpoint prices for multiple tokens in a batch POST request.
func (c *Client) GetMidpoints(ctx context.Context, books []BookParams) (map[string]Float64, error) {
	if err := validateBookParams(books, false); err != nil {
		return nil, err
	}
	var out map[string]Float64
	return out, c.do(ctx, http.MethodPost, "/midpoints", nil, books, 0, &out)
}

// GetMidpointsByQuery uses read-only POST /midpoints because the venue
// rejects the documented GET query parameters.
func (c *Client) GetMidpointsByQuery(ctx context.Context, tokenIDs []string) (map[string]Float64, error) {
	return c.GetMidpoints(ctx, bookParams(tokenIDs))
}

// GetPrice returns the best market price for a specific token and side (buy/sell).
func (c *Client) GetPrice(ctx context.Context, tokenID string, side Side, out *PriceResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if err := validateBookParams([]BookParams{{TokenID: tokenID, Side: side}}, true); err != nil {
		return err
	}
	return c.do(ctx, http.MethodGet, "/price", url.Values{"token_id": []string{tokenID}, "side": []string{string(side)}}, nil, 0, polyhttp.Fresh(out))
}

// GetPrices returns market prices for multiple tokens and sides in a batch POST request.
func (c *Client) GetPrices(ctx context.Context, books []BookParams) (map[string]map[Side]Float64, error) {
	if err := validateBookParams(books, true); err != nil {
		return nil, err
	}
	var out map[string]map[Side]Float64
	return out, c.do(ctx, http.MethodPost, "/prices", nil, books, 0, &out)
}

// GetPricesByQuery uses read-only POST /prices because the venue
// rejects the documented GET query parameters.
func (c *Client) GetPricesByQuery(ctx context.Context, tokenIDs []string, sides []Side) (map[string]map[Side]Float64, error) {
	if len(sides) != len(tokenIDs) {
		return nil, fmt.Errorf("polymarket: sides length (%d) must match tokenIDs length (%d)", len(sides), len(tokenIDs))
	}
	books := bookParams(tokenIDs)
	for i, side := range sides {
		books[i].Side = side
	}
	return c.GetPrices(ctx, books)
}

// GetSpread returns the bid-ask spread for a single token.
func (c *Client) GetSpread(ctx context.Context, tokenID string, out *SpreadResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/spread", url.Values{"token_id": []string{tokenID}}, nil, 0, polyhttp.Fresh(out))
}

// GetSpreads returns bid-ask spreads for multiple tokens in a batch.
func (c *Client) GetSpreads(ctx context.Context, books []BookParams) (map[string]Float64, error) {
	var out map[string]Float64
	return out, c.do(ctx, http.MethodPost, "/spreads", nil, books, 0, &out)
}

// GetLastTradePrice returns the most recent trade price for a single token.
func (c *Client) GetLastTradePrice(ctx context.Context, tokenID string, out *LastTradePriceResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/last-trade-price", url.Values{"token_id": []string{tokenID}}, nil, 0, polyhttp.Fresh(out))
}

// GetLastTradesPrices returns the most recent trade prices for multiple tokens in a batch POST request (max 500).
func (c *Client) GetLastTradesPrices(ctx context.Context, books []BookParams) ([]LastTradesPricesResponse, error) {
	if len(books) > MaxBatchLastTradePrices {
		return nil, fmt.Errorf("polymarket: last-trades-prices supports at most %d tokens, got %d", MaxBatchLastTradePrices, len(books))
	}
	if err := validateBookParams(books, false); err != nil {
		return nil, err
	}
	var out []LastTradesPricesResponse
	return out, c.do(ctx, http.MethodPost, "/last-trades-prices", nil, books, 0, &out)
}

// GetLastTradesPricesByQuery uses read-only POST /last-trades-prices because the venue
// rejects the documented GET query parameters.
func (c *Client) GetLastTradesPricesByQuery(ctx context.Context, tokenIDs []string) ([]LastTradesPricesResponse, error) {
	return c.GetLastTradesPrices(ctx, bookParams(tokenIDs))
}

// GetTickSize returns the minimum price increment for a single token.
func (c *Client) GetTickSize(ctx context.Context, tokenID string, out *TickSizeResponse) error {
	return c.getTickSize(ctx, "/tick-size", url.Values{"token_id": []string{tokenID}}, out)
}

// GetTickSizeByTokenID returns the minimum price increment for a token by its ID.
func (c *Client) GetTickSizeByTokenID(ctx context.Context, tokenID string, out *TickSizeResponse) error {
	return c.getTickSize(ctx, "/tick-size/"+url.PathEscape(tokenID), nil, out)
}

// GetNegRisk returns whether a token has negative risk configuration.
func (c *Client) GetNegRisk(ctx context.Context, tokenID string, out *NegRiskResponse) error {
	return c.getNegRisk(ctx, "/neg-risk", url.Values{"token_id": []string{tokenID}}, out)
}

// GetNegRiskByTokenID returns whether a token has negative risk configuration using path parameter.
func (c *Client) GetNegRiskByTokenID(ctx context.Context, tokenID string, out *NegRiskResponse) error {
	return c.getNegRisk(ctx, "/neg-risk/"+url.PathEscape(tokenID), nil, out)
}

func (c *Client) getTickSize(ctx context.Context, path string, query url.Values, out *TickSizeResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	var tick TickSizeResponse
	if err := c.do(ctx, http.MethodGet, path, query, nil, 0, &tick); err != nil {
		return err
	}
	if _, ok := roundingConfigForTickSize(string(tick.MinimumTickSize)); !ok {
		return fmt.Errorf("polymarket: missing or unsupported minimum_tick_size %q", tick.MinimumTickSize)
	}
	*out = tick
	return nil
}

func (c *Client) getNegRisk(ctx context.Context, path string, query url.Values, out *NegRiskResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	var response struct {
		NegRisk *bool `json:"neg_risk"`
	}
	if err := c.do(ctx, http.MethodGet, path, query, nil, 0, &response); err != nil {
		return err
	}
	if response.NegRisk == nil {
		return errors.New("polymarket: missing neg_risk")
	}
	*out = NegRiskResponse{NegRisk: *response.NegRisk}
	return nil
}

// GetCurrentRebates returns public maker rebates for a calendar date.
func (c *Client) GetCurrentRebates(ctx context.Context, params *RebateParams) ([]Rebate, error) {
	if params == nil || !common.IsHexAddress(params.MakerAddress) || !strings.HasPrefix(params.MakerAddress, "0x") || common.HexToAddress(params.MakerAddress) == (common.Address{}) {
		return nil, errors.New("polymarket: maker_address must be a nonzero EVM address")
	}
	if _, err := time.Parse(time.DateOnly, params.Date); err != nil {
		return nil, fmt.Errorf("polymarket: invalid rebate date: %w", err)
	}
	var out []Rebate
	return out, c.do(ctx, http.MethodGet, "/rebates/current", params.toQuery(), nil, 0, &out)
}

// CreateAPIKey generates a new L2 API key pair for the authenticated user.
// Requires L1 auth (wallet-signed). The nonce is a unique timestamp-based identifier.
func (c *Client) CreateAPIKey(ctx context.Context, nonce int64, out *Credentials) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodPost, "/auth/api-key", nil, nil, 1, polyhttp.Fresh(out), nonce)
}

// DeriveAPIKey derives an existing API key's credentials from a nonce.
// Requires L1 auth (wallet-signed).
func (c *Client) DeriveAPIKey(ctx context.Context, nonce int64, out *Credentials) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/auth/derive-api-key", nil, nil, 1, polyhttp.Fresh(out), nonce)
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
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/auth/ban-status/closed-only", nil, nil, 2, polyhttp.Fresh(out))
}

// ErrOrderNotFound is returned by GetOrder when the CLOB API responds with HTTP 200 null.
var ErrOrderNotFound = errors.New("polymarket: order not found")

// GetOrder fetches a single order by its ID.
// The out parameter must have ID set. Uses L2 or the configured Builder order credentials.
func (c *Client) GetOrder(ctx context.Context, out *OpenOrder) error {
	if out == nil {
		return ErrNilOutput
	}
	if out.ID == "" {
		return errMissingIdentifier
	}
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/data/order/"+url.PathEscape(out.ID), nil, nil, c.orderReadAuthLevel(), &raw); err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return ErrOrderNotFound
	}
	var row orderRow
	if err := json.Unmarshal(trimmed, &row); err != nil {
		return err
	}
	order, err := row.order(false)
	if err != nil {
		return err
	}
	if order.ID != out.ID {
		return fmt.Errorf("polymarket: invalid order response for %q", out.ID)
	}
	*out = order
	return nil
}

// GetOpenOrders returns open orders for the current page only.
// Use GetOpenOrdersPage when you need next_cursor pagination metadata.
// Uses L2 or the configured Builder order credentials.
func (c *Client) GetOpenOrders(ctx context.Context, params *OpenOrderParams) ([]OpenOrder, error) {
	var page Page[OpenOrder]
	if err := c.GetOpenOrdersPage(ctx, params, &page); err != nil {
		return nil, err
	}
	return page.Data, nil
}

// GetOpenOrdersPage returns open orders with next_cursor pagination metadata.
// When filtering by AssetID, Market (condition ID) must also be provided.
// Uses L2 or the configured Builder order credentials.
func (c *Client) GetOpenOrdersPage(ctx context.Context, params *OpenOrderParams, out *Page[OpenOrder]) error {
	if out == nil {
		return ErrNilOutput
	}
	if params != nil && strings.TrimSpace(params.AssetID) != "" && strings.TrimSpace(params.Market) == "" {
		return errors.New("polymarket: asset_id filter requires market (condition ID)")
	}
	raw := accountPage[orderRow]{listKey: "orders"}
	if err := c.do(ctx, http.MethodGet, "/data/orders", params.toQuery(), nil, c.orderReadAuthLevel(), &raw); err != nil {
		return err
	}
	if raw.Data == nil {
		return errors.New("polymarket: missing open orders response")
	}
	orders := make([]OpenOrder, len(raw.Data))
	for i, row := range raw.Data {
		order, err := row.order(false)
		if err != nil {
			return fmt.Errorf("open order %d: %w", i, err)
		}
		if params != nil && ((params.ID != "" && params.ID != order.ID) ||
			(params.Market != "" && !strings.EqualFold(params.Market, order.Market)) ||
			(params.AssetID != "" && params.AssetID != string(order.AssetID))) {
			return fmt.Errorf("polymarket: open order %d does not match filters", i)
		}
		orders[i] = order
	}
	*out = Page[OpenOrder]{
		Data:       orders,
		Limit:      raw.Limit,
		Count:      raw.Count,
		NextCursor: raw.NextCursor,
	}
	return nil
}

// GetWalletOpenOrders lists every live order on the caller's Deposit Wallet across all
// signers and API keys via GET /data/wallet-open-orders.
// Authenticates with L2 headers, or POLY_READONLY_API_KEY + POLY_ADDRESS when configured.
func (c *Client) GetWalletOpenOrders(ctx context.Context, params *WalletOpenOrderParams, out *WalletOpenOrdersPage) error {
	if out == nil {
		return ErrNilOutput
	}
	q := url.Values{}
	if params != nil {
		if params.SessionKeys != nil && len(params.SessionKeys) == 0 {
			return errors.New("polymarket: session_keys cannot be empty")
		}
		if len(params.SessionKeys) > MaxWalletOpenOrderSessionKeys {
			return fmt.Errorf("polymarket: session_keys supports at most %d addresses, got %d", MaxWalletOpenOrderSessionKeys, len(params.SessionKeys))
		}
		if params.Market != "" {
			q.Set("market", params.Market)
		}
		if params.AssetID != "" {
			q.Set("asset_id", params.AssetID)
		}
		for _, address := range params.SessionKeys {
			if !strings.HasPrefix(address, "0x") || !common.IsHexAddress(address) {
				return errors.New("polymarket: session_keys must contain EVM addresses")
			}
		}
		if len(params.SessionKeys) > 0 {
			q.Set("session_keys", strings.Join(params.SessionKeys, ","))
		}
		if params.Cursor != "" {
			q.Set("cursor", params.Cursor)
		}
	}
	authLevel := 2
	if c.auth.Credentials == nil && c.readonlyAPIKey != "" {
		authLevel = authLevelReadonly
	}
	var page struct {
		Data       []orderRow `json:"data"`
		NextCursor *string    `json:"next_cursor"`
	}
	if err := c.do(ctx, http.MethodGet, "/data/wallet-open-orders", q, nil, authLevel, &page); err != nil {
		return err
	}
	if page.Data == nil || page.NextCursor == nil {
		return errors.New("polymarket: incomplete wallet orders page")
	}
	orders := make([]WalletOpenOrder, len(page.Data))
	for i, row := range page.Data {
		order, err := row.order(true)
		if err != nil {
			return fmt.Errorf("wallet order %d: %w", i, err)
		}
		if params != nil {
			if (params.Market != "" && !strings.EqualFold(params.Market, order.Market)) ||
				(params.AssetID != "" && params.AssetID != string(order.AssetID)) ||
				(len(params.SessionKeys) > 0 && !slices.ContainsFunc(params.SessionKeys, func(key string) bool {
					return strings.EqualFold(key, row.SignerAddress)
				})) {
				return fmt.Errorf("polymarket: wallet order %d does not match filters", i)
			}
		}
		orders[i] = WalletOpenOrder{
			ID: order.ID, Status: order.Status, Owner: order.Owner,
			SignerAddress: row.SignerAddress, MakerAddress: order.MakerAddress,
			Market: order.Market, AssetID: order.AssetID, Side: order.Side,
			OriginalSize: order.OriginalSize, SizeMatched: order.SizeMatched, Price: order.Price,
			Outcome: order.Outcome, CreatedAt: order.CreatedAt, Expiration: order.Expiration,
			OrderType: order.OrderType,
		}
	}
	*out = WalletOpenOrdersPage{Data: orders, NextCursor: *page.NextCursor}
	return nil
}

const (
	initialCursor = "MA=="
	endCursor     = "LTE="
)

// GetTrades lists trade history for the authenticated user across pages.
// Authenticates with L2 headers, or POLY_READONLY_API_KEY + POLY_ADDRESS when configured.
func (c *Client) GetTrades(ctx context.Context, params *TradeParams) ([]Trade, error) {
	var localParams TradeParams
	if params != nil {
		localParams = *params
	}
	var trades []Trade
	cursor := localParams.NextCursor
	if cursor == "" {
		cursor = initialCursor
	}
	seenCursors := make(map[string]struct{})
	var page Page[Trade]
	for cursor != "" && cursor != endCursor {
		if _, dup := seenCursors[cursor]; dup {
			return nil, ErrTradeCursorRepeated
		}
		seenCursors[cursor] = struct{}{}
		localParams.NextCursor = cursor
		page = Page[Trade]{}
		if err := c.GetTradesPage(ctx, &localParams, &page); err != nil {
			return nil, err
		}
		trades = append(trades, page.Data...)
		cursor = page.NextCursor
	}
	return trades, nil
}

// GetTradesPage returns one trade-history page with next_cursor metadata.
// Authenticates with L2 headers, or POLY_READONLY_API_KEY + POLY_ADDRESS when configured.
func (c *Client) GetTradesPage(ctx context.Context, params *TradeParams, out *Page[Trade]) error {
	if out == nil {
		return ErrNilOutput
	}
	authLevel := 2
	if c.auth.Credentials == nil && c.readonlyAPIKey != "" {
		authLevel = authLevelReadonly
	}
	if err := params.validate(); err != nil {
		return err
	}
	raw := accountPage[tradeRow]{listKey: "trades"}
	if err := c.do(ctx, http.MethodGet, "/data/trades", params.toQuery(), nil, authLevel, &raw); err != nil {
		return err
	}
	if raw.Data == nil {
		return errors.New("polymarket: missing trades response")
	}
	page := Page[Trade]{Limit: raw.Limit, Count: raw.Count, NextCursor: raw.NextCursor, Data: make([]Trade, len(raw.Data))}
	for i := range raw.Data {
		if err := raw.Data[i].validate(); err != nil {
			return fmt.Errorf("trade %d: %w", i, err)
		}
		trade := raw.Data[i].Trade
		if params != nil && ((params.ID != "" && params.ID != trade.ID) ||
			(params.Market != "" && !strings.EqualFold(params.Market, trade.Market)) ||
			(params.AssetID != "" && params.AssetID != string(trade.AssetID))) {
			return fmt.Errorf("polymarket: trade %d does not match filters", i)
		}
		page.Data[i] = trade
	}
	*out = page
	return nil
}

// PostOrder submits a single order to the order book.
// Requires L2 auth.
func (c *Client) PostOrder(ctx context.Context, req *PostOrderRequest, out *PostOrderResponse) error {
	if req == nil {
		return errors.New("polymarket: post order request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if err := c.validateOrderSubmission(req); err != nil {
		return err
	}
	var raw []byte
	if err := c.do(ctx, http.MethodPost, "/order", nil, req, 2, &raw); err != nil {
		return polyhttp.SubmissionError(err, ErrOrderResultUnknown)
	}
	response, err := decodeOrderReceipt(raw)
	if err == nil || errors.Is(err, ErrInvalidOrderDetails) {
		*out = response
	}
	return err
}

// OrderReceiptError carries an unverified order ID from an unusable receipt.
// Use it only for reconciliation. It does not prove acceptance.
type OrderReceiptError struct {
	OrderID string
	Err     error
}

func (e *OrderReceiptError) Error() string {
	return fmt.Sprintf("%v (reported order ID %q): %v", ErrOrderResultUnknown, e.OrderID, e.Err)
}

func (e *OrderReceiptError) Unwrap() []error {
	return []error{ErrOrderResultUnknown, e.Err}
}

func decodeOrderReceipt(raw []byte) (PostOrderResponse, error) {
	var result PostOrderResponse
	if err := result.decode(raw); err != nil {
		// A malformed amount can stop decoding before orderID is reached.
		var diagnostic struct {
			OrderID string `json:"orderID"`
		}
		if json.Unmarshal(raw, &diagnostic) == nil && strings.TrimSpace(diagnostic.OrderID) != "" {
			return PostOrderResponse{}, &OrderReceiptError{OrderID: diagnostic.OrderID, Err: err}
		}
		return PostOrderResponse{}, fmt.Errorf("%w: %w", ErrOrderResultUnknown, err)
	}
	if result.Success && result.ErrorMsg == "" && !result.IsAccepted() {
		switch result.Status {
		case OrderPostStatusCanceled, OrderPostStatusUnmatched:
		default:
			return PostOrderResponse{}, &OrderReceiptError{OrderID: result.OrderID, Err: errors.New("invalid acceptance status or orderID")}
		}
	}
	if result.IsAccepted() {
		if (result.MakingAmount != nil && result.MakingAmount.IsNegative()) ||
			(result.TakingAmount != nil && result.TakingAmount.IsNegative()) {
			return result, fmt.Errorf("%w: negative amount", ErrInvalidOrderDetails)
		}
		for _, id := range result.TradeIDs {
			if strings.TrimSpace(id) == "" {
				return result, fmt.Errorf("%w: empty trade ID", ErrInvalidOrderDetails)
			}
		}
	}
	return result, nil
}

// PostOrders submits multiple orders in a single batch request (1 to 15 orders).
// With equal counts, undecodable receipts leave holes at their response indices.
// ErrInvalidOrderDetails preserves the affected accepted receipts.
// On a count mismatch the slice is in server order only. Reconcile each order
// before retrying. Do not index the results by request position.
// Set PostOnly and DeferExec directly on each PostOrderRequest item.
// Requires L2 auth.
func (c *Client) PostOrders(ctx context.Context, reqs []PostOrderRequest) ([]PostOrderResponse, error) {
	if len(reqs) == 0 {
		return nil, errors.New("polymarket: at least one order is required")
	}
	if len(reqs) > MaxBatchOrders {
		return nil, fmt.Errorf("polymarket: POST /orders supports at most %d orders, got %d", MaxBatchOrders, len(reqs))
	}
	for i := range reqs {
		if err := c.validateOrderSubmission(&reqs[i]); err != nil {
			return nil, fmt.Errorf("order %d: %w", i, err)
		}
	}
	var raw []byte
	if err := c.do(ctx, http.MethodPost, "/orders", nil, reqs, 2, &raw); err != nil {
		return nil, polyhttp.SubmissionError(err, ErrOrderResultUnknown)
	}
	var receipts []json.RawMessage
	if err := json.Unmarshal(raw, &receipts); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOrderResultUnknown, err)
	}
	var problems []error
	if len(receipts) != len(reqs) {
		problems = append(problems, fmt.Errorf("%w: got %d results for %d orders", ErrOrderResultUnknown, len(receipts), len(reqs)))
	}
	out := make([]PostOrderResponse, len(receipts))
	for i, receipt := range receipts {
		result, err := decodeOrderReceipt(receipt)
		if err != nil {
			problems = append(problems, fmt.Errorf("order %d: %w", i, err))
		}
		out[i] = result
	}
	return out, errors.Join(problems...)
}

// CancelOrder cancels a single order by its ID.
// Requires L2 auth.
func (c *Client) CancelOrder(ctx context.Context, orderID string, out *CancelOrdersResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodDelete, "/order", nil, struct {
		OrderID string `json:"orderID"`
	}{OrderID: orderID}, 2, polyhttp.Fresh(out))
}

// CancelOrders cancels multiple orders by their IDs (1 to 1000 orders).
// Requires L2 auth.
func (c *Client) CancelOrders(ctx context.Context, orderIDs []string, out *CancelOrdersResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if len(orderIDs) == 0 {
		return errors.New("polymarket: at least one order ID is required")
	}
	if len(orderIDs) > MaxBatchCancelOrders {
		return fmt.Errorf("polymarket: DELETE /orders supports at most %d order IDs, got %d", MaxBatchCancelOrders, len(orderIDs))
	}
	return c.do(ctx, http.MethodDelete, "/orders", nil, orderIDs, 2, polyhttp.Fresh(out))
}

// CancelAll cancels all open orders for the authenticated user.
// Requires L2 auth.
func (c *Client) CancelAll(ctx context.Context, out *CancelOrdersResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodDelete, "/cancel-all", nil, nil, 2, polyhttp.Fresh(out))
}

// CancelWalletOrders cancels orders on the caller's Deposit Wallet across all API keys,
// including orders placed by expired session signers. Only the Deposit Wallet Owner may call this.
// Set exactly one of req.OrderIDs (1..1000) or req.All (true).
// Requires L2 auth.
func (c *Client) CancelWalletOrders(ctx context.Context, req *CancelWalletOrdersRequest, out *CancelOrdersResponse) error {
	if req == nil {
		return errors.New("polymarket: cancel wallet orders request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if c.sessionSigner {
		return errors.New("polymarket: wallet-wide cancellation requires the deposit wallet owner")
	}
	if req.OrderIDs != nil && len(req.OrderIDs) == 0 {
		return errors.New("polymarket: order_ids cannot be empty")
	}
	hasIDs := len(req.OrderIDs) > 0
	if hasIDs == req.All {
		return errors.New("polymarket: cancel-wallet-orders requires setting exactly one of order_ids or all=true")
	}
	if len(req.OrderIDs) > MaxWalletCancelOrders {
		return fmt.Errorf("polymarket: DELETE /cancel-wallet-orders supports at most %d order IDs, got %d", MaxWalletCancelOrders, len(req.OrderIDs))
	}
	for _, id := range req.OrderIDs {
		if !strings.HasPrefix(id, "0x") || ValidateBytes32Hex("order_id", id) != nil {
			return errors.New("polymarket: wallet order_ids must be 0x-prefixed 32-byte hashes")
		}
	}
	return c.do(ctx, http.MethodDelete, "/cancel-wallet-orders", nil, req, 2, polyhttp.Fresh(out))
}

// CancelMarketOrders cancels all open orders for a specific market or side.
// Requires L2 auth.
func (c *Client) CancelMarketOrders(ctx context.Context, params *OrderMarketCancelParams, out *CancelOrdersResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil || (strings.TrimSpace(params.Market) == "" && strings.TrimSpace(params.AssetID) == "") {
		return errors.New("polymarket: market or asset_id is required")
	}
	if params.Market != strings.TrimSpace(params.Market) || params.AssetID != strings.TrimSpace(params.AssetID) {
		return errors.New("polymarket: invalid whitespace in cancellation filter")
	}
	return c.do(ctx, http.MethodDelete, "/cancel-market-orders", nil, params, 2, polyhttp.Fresh(out))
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
func (c *Client) DropNotifications(ctx context.Context, params *DropNotificationParams) error {
	if params == nil || len(params.IDs) == 0 {
		return errors.New("polymarket: notification ids are required")
	}
	for _, id := range params.IDs {
		if id == "" || id != strings.TrimSpace(id) || strings.Contains(id, ",") {
			return errors.New("polymarket: invalid notification id")
		}
	}
	q := url.Values{"ids": {strings.Join(params.IDs, ",")}}
	if params.SignatureType != nil || c.defaultSignatureType != nil {
		q.Set("signature_type", strconv.Itoa(int(c.ResolveSignatureType(params.SignatureType))))
	}
	return c.do(ctx, http.MethodDelete, "/notifications", q, nil, 2, nil)
}

func (params *BalanceAllowanceParams) validate() error {
	if params.SignatureType < SignatureTypeEOA || params.SignatureType > SignatureTypePoly1271 {
		return errors.New("polymarket: invalid balance signature_type")
	}
	if params.AssetType == "" {
		return fmt.Errorf("polymarket: asset_type is required")
	}
	switch params.AssetType {
	case AssetCollateral:
	case AssetConditional, AssetConditionalV2:
		if strings.TrimSpace(params.TokenID) == "" {
			return fmt.Errorf("polymarket: token_id is required for %s", params.AssetType)
		}
	default:
		return fmt.Errorf("polymarket: unsupported asset_type %q", params.AssetType)
	}

	return nil
}

// GetBalanceAllowance checks the user's token balance and allowance for trading.
// Requires L2 auth.
func (c *Client) GetBalanceAllowance(ctx context.Context, params *BalanceAllowanceParams, out *BalanceAllowanceResponse) error {
	if params == nil {
		return errors.New("polymarket: balance allowance params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if err := params.validate(); err != nil {
		return err
	}
	return c.do(ctx, http.MethodGet, "/balance-allowance", params.toQuery(), nil, 2, polyhttp.Fresh(out))
}

// UpdateBalanceAllowance refreshes the CLOB balance and allowance cache from Polygon
// via GET /balance-allowance/update with query parameters.
// Supports AssetCollateral, AssetConditional (CTF v1), and AssetConditionalV2 (Protocol V2).
// Requires L2 auth.
func (c *Client) UpdateBalanceAllowance(ctx context.Context, params *BalanceAllowanceParams, out *BalanceAllowanceResponse) error {
	if params == nil {
		return errors.New("polymarket: balance allowance params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	if err := params.validate(); err != nil {
		return err
	}
	return c.do(ctx, http.MethodGet, "/balance-allowance/update", params.toQuery(), nil, 2, polyhttp.Fresh(out))
}

// IsOrderScoring checks whether a specific order is currently being scored by the matching engine.
// Requires L2 auth.
func (c *Client) IsOrderScoring(ctx context.Context, orderID string, out *OrderScoring) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/order-scoring", url.Values{"order_id": []string{orderID}}, nil, 2, polyhttp.Fresh(out))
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
	if out == nil {
		return ErrNilOutput
	}
	var ack HeartbeatResponse
	if err := c.do(ctx, http.MethodPost, "/v1/heartbeats", nil, &HeartbeatRequest{HeartbeatID: heartbeatID}, 2, &ack); err != nil {
		return err
	}
	if strings.TrimSpace(ack.HeartbeatID) == "" {
		return errors.New("polymarket: heartbeat response missing heartbeat_id")
	}
	*out = ack
	return nil
}

// GetEarningsForUserForDay returns the user's reward earnings for a specific date.
// Requires L2 auth.
func (c *Client) GetEarningsForUserForDay(ctx context.Context, date string, signatureType SignatureType, cursor string, out *Page[UserEarning]) error {
	return c.GetEarningsForUserForDayWithParams(ctx, &UserRewardsParams{
		Date:          date,
		SignatureType: signatureType,
		NextCursor:    cursor,
	}, out)
}

// GetEarningsForUserForDayWithParams returns reward earnings for a specific date.
// Requires L2 auth.
func (c *Client) GetEarningsForUserForDayWithParams(ctx context.Context, params *UserRewardsParams, out *Page[UserEarning]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/rewards/user", params.toQuery(), nil, 2, polyhttp.Fresh(out))
}

// GetTotalEarningsForUserForDay returns the user's total reward earnings for a specific date.
// The endpoint returns totals grouped by reward asset. This legacy helper
// preserves the single-output signature by summing all rows into Earnings using
// earnings * asset_rate, and leaves AssetAddress empty when multiple assets are
// present. Use GetTotalEarningsForUserForDayWithParams for per-asset rows.
// Requires L2 auth.
func (c *Client) GetTotalEarningsForUserForDay(ctx context.Context, date string, signatureType SignatureType, out *UserEarning) error {
	if out == nil {
		return ErrNilOutput
	}
	var rows []TotalUserEarning
	if err := c.GetTotalEarningsForUserForDayWithParams(ctx, &UserRewardsParams{
		Date:          date,
		SignatureType: signatureType,
	}, &rows); err != nil {
		return err
	}
	*out = UserEarning{}
	if len(rows) == 0 {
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
func (c *Client) GetTotalEarningsForUserForDayWithParams(ctx context.Context, params *UserRewardsParams, out *[]TotalUserEarning) error {
	if out == nil {
		return ErrNilOutput
	}
	q := params.toQuery()
	q.Del("next_cursor")
	return c.do(ctx, http.MethodGet, "/rewards/user/total", q, nil, 2, polyhttp.Fresh(out))
}

// GetRewardPercentages returns the reward percentage multiplier for each market.
// Requires L2 auth.
func (c *Client) GetRewardPercentages(ctx context.Context, signatureType SignatureType) (map[string]Float64, error) {
	return c.GetRewardPercentagesWithParams(ctx, &UserRewardsParams{SignatureType: signatureType})
}

// GetRewardPercentagesWithParams returns the reward percentage multiplier for each market.
// Requires L2 auth.
func (c *Client) GetRewardPercentagesWithParams(ctx context.Context, params *UserRewardsParams) (map[string]Float64, error) {
	var out map[string]Float64
	q := params.toQuery()
	q.Del("date")
	q.Del("sponsored")
	q.Del("next_cursor")
	return out, c.do(ctx, http.MethodGet, "/rewards/user/percentages", q, nil, 2, &out)
}

// GetUserEarningsAndMarketsConfig returns the user's earnings combined with market reward configuration.
// If signatureType is non-zero (or params.SignatureType is zero), signatureType is used;
// otherwise params.SignatureType is preserved. Requires L2 auth.
func (c *Client) GetUserEarningsAndMarketsConfig(ctx context.Context, params *EarningsParams, signatureType SignatureType, out *Page[UserRewardsEarning]) error {
	if out == nil {
		return ErrNilOutput
	}
	q := params.toQuery()
	effectiveSigType := signatureType
	if params != nil && signatureType == SignatureTypeEOA && params.SignatureType != SignatureTypeEOA {
		effectiveSigType = params.SignatureType
	}
	q.Set("signature_type", strconv.Itoa(int(effectiveSigType)))
	return c.do(ctx, http.MethodGet, "/rewards/user/markets", q, nil, 2, polyhttp.Fresh(out))
}

// GetCurrentRewards retrieves active reward campaigns for markets, paginated.
// No authentication required.
func (c *Client) GetCurrentRewards(ctx context.Context, cursor string, out *Page[CurrentReward]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.getPage(ctx, "/rewards/markets/current", cursor, polyhttp.Fresh(out))
}

// GetCurrentRewardsWithParams retrieves active reward campaigns for markets, paginated.
// No authentication required.
func (c *Client) GetCurrentRewardsWithParams(ctx context.Context, params *CurrentRewardsParams, out *Page[CurrentReward]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/rewards/markets/current", params.toQuery(), nil, 0, polyhttp.Fresh(out))
}

// GetRewardsMarketsMulti retrieves multiple reward markets with market stats, paginated.
// No authentication required.
func (c *Client) GetRewardsMarketsMulti(ctx context.Context, params *RewardsMarketsMultiParams, out *Page[MarketReward]) error {
	if out == nil {
		return ErrNilOutput
	}
	if params != nil && params.MarketID != "" {
		id, err := strconv.ParseUint(params.MarketID, 10, 64)
		if err != nil || id == 0 {
			return errors.New("polymarket: market_id must be a positive integer")
		}
	}
	return c.do(ctx, http.MethodGet, "/rewards/markets/multi", params.toQuery(), nil, 0, polyhttp.Fresh(out))
}

// GetRewardsForMarket retrieves reward information for a specific market by condition ID.
// No authentication required.
func (c *Client) GetRewardsForMarket(ctx context.Context, conditionID, cursor string, out *Page[MarketReward]) error {
	return c.GetRewardsForMarketWithParams(ctx, conditionID, &RewardsMarketParams{NextCursor: cursor}, out)
}

// GetRewardsForMarketWithParams retrieves reward information for a specific market by condition ID.
// No authentication required.
func (c *Client) GetRewardsForMarketWithParams(ctx context.Context, conditionID string, params *RewardsMarketParams, out *Page[MarketReward]) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/rewards/markets/"+url.PathEscape(conditionID), params.toQuery(), nil, 0, polyhttp.Fresh(out))
}

// CreateBuilderAPIKey generates an API key for builder/developer applications.
// Requires L2 auth.
func (c *Client) CreateBuilderAPIKey(ctx context.Context, out *Credentials) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodPost, "/auth/builder-api-key", nil, nil, 2, polyhttp.Fresh(out))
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
		return ErrNilOutput
	}
	return c.getBuilderFees(ctx, code, polyhttp.Fresh(out))
}

func (c *Client) getBuilderFees(ctx context.Context, code string, out any) error {
	return c.do(ctx, http.MethodGet, "/fees/builder-fees/"+url.PathEscape(code), nil, nil, 0, out)
}

// GetBuilderTrades retrieves trade history for a builder's attribution code, paginated.
// No authentication required (matches official clob-client-v2 and ts-sdk).
func (c *Client) GetBuilderTrades(ctx context.Context, params *BuilderTradeParams, out *Page[BuilderTrade]) error {
	if params == nil {
		return errors.New("polymarket: builder trade params are nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	code := strings.TrimSpace(params.BuilderCode)
	if code == "" || strings.EqualFold(code, ZeroBytes32) {
		return errors.New("polymarket: builder_code is required and cannot be zero")
	}
	if err := ValidateBytes32Hex("builder_code", code); err != nil {
		return err
	}
	q := params.toQuery()
	q.Set("builder_code", code)
	return c.do(ctx, http.MethodGet, "/builder/trades", q, nil, 0, polyhttp.Fresh(out))
}

// CreateReadonlyAPIKey generates a read-only API key for market data access.
// Requires L2 auth.
func (c *Client) CreateReadonlyAPIKey(ctx context.Context, out *ReadonlyAPIKey) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodPost, "/auth/readonly-api-key", nil, nil, 2, polyhttp.Fresh(out))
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
	if trimmed[0] == '[' {
		var bare []string
		if err := json.Unmarshal(trimmed, &bare); err != nil {
			return nil, err
		}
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
	return c.do(ctx, http.MethodDelete, "/auth/readonly-api-key", nil, struct {
		Key string `json:"key"`
	}{Key: key}, 2, nil)
}

// GetMarketTradesEvents retrieves live activity for a market by condition ID.
// Official SDKs name this getMarketTradesEvents; the current REST response can
// be market metadata instead of a trade-event array.
// No authentication required.
func (c *Client) GetMarketTradesEvents(ctx context.Context, conditionID string, out *MarketLiveActivity) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.do(ctx, http.MethodGet, "/markets/live-activity/"+url.PathEscape(conditionID), nil, nil, 0, polyhttp.Fresh(out))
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

const (
	authLevelReadonly      = 3
	authLevelBuilderOrders = 4
)

func (c *Client) orderReadAuthLevel() int {
	if c.builderOrderCreds != nil {
		return authLevelBuilderOrders
	}
	return int(polyhttp.AuthL2)
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, authLevel int, out any, nonceOpt ...int64) error {
	return c.doFullURL(ctx, method, c.host+path, path, query, body, authLevel, out, nonceOpt...)
}

func (c *Client) doFullURL(ctx context.Context, method, fullTargetURL, signPath string, query url.Values, body any, authLevel int, out any, nonceOpt ...int64) error {
	var noncePtr *int64
	if len(nonceOpt) > 0 {
		n := nonceOpt[0]
		noncePtr = &n
	}
	hc := polyhttp.Client{
		BaseURL:    c.host,
		HTTPClient: c.httpClient,
		UserAgent:  c.userAgent,
		OnResponse: c.poly.OnResponse,
		WriteHeaders: func(reqCtx context.Context, dst http.Header, m, _ string, reqBody []byte, _ polyhttp.AuthLevel, n *int64) error {
			return c.writeAuthHeaders(reqCtx, dst, m, signPath, reqBody, authLevel, n)
		},
	}
	return hc.DoJSONWithHeaders(ctx, method, fullTargetURL, query, body, nil, polyhttp.AuthLevel(authLevel), noncePtr, out)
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

func (c *Client) currentAuthTimestamp(ctx context.Context) (int64, error) {
	localNow := nowUnix()
	if !c.auth.UseServerTime {
		return localNow, nil
	}
	c.serverTimeMu.Lock()
	if !c.serverTimeAt.IsZero() && time.Since(c.serverTimeAt) < serverTimeCacheTTL {
		offset := c.serverTimeOffset
		c.serverTimeMu.Unlock()
		return localNow + offset, nil
	}
	c.serverTimeMu.Unlock()

	serverTS, err := c.GetServerTime(ctx)
	if err != nil {
		return 0, err
	}
	nowAfter := nowUnix()
	c.serverTimeMu.Lock()
	c.serverTimeOffset = serverTS - nowAfter
	c.serverTimeAt = time.Now()
	c.serverTimeMu.Unlock()
	return serverTS, nil
}

func (c *Client) writeAuthHeaders(ctx context.Context, dst http.Header, method, path string, body []byte, level int, noncePtr *int64) error {
	if level == 0 {
		return nil
	}
	if level == authLevelBuilderOrders {
		creds := c.builderOrderCreds
		if creds == nil || strings.TrimSpace(creds.Key) == "" || strings.TrimSpace(creds.Secret) == "" || strings.TrimSpace(creds.Passphrase) == "" {
			return errors.New("polymarket: incomplete builder order credentials")
		}
		ts, err := c.currentAuthTimestamp(ctx)
		if err != nil {
			return err
		}
		return polyauth.WriteBuilderHeaders(dst, creds.Key, creds.Secret, creds.Passphrase, ts, method, path, body)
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
		dst.Set("POLY_READONLY_API_KEY", c.readonlyAPIKey)
		dst.Set("POLY_ADDRESS", addr)
		return nil
	}
	if c.auth.Signer == nil {
		return errors.New("polymarket: signer is required for authenticated request")
	}
	ts, err := c.currentAuthTimestamp(ctx)
	if err != nil {
		return err
	}
	if level == 1 {
		var nonce int64
		if noncePtr != nil {
			nonce = *noncePtr
		}
		return polyauth.WriteL1Headers(dst, c.auth.Signer, c.auth.ChainID, ts, nonce)
	}
	if c.auth.Credentials == nil {
		return errors.New("polymarket: api credentials are required for level 2 authenticated request")
	}
	secret := c.decodedSecret
	if len(secret) == 0 && c.secretErr != nil {
		return c.secretErr
	}
	if len(secret) == 0 && c.auth.Credentials.Secret != "" {
		decoded, err := polyauth.DecodeAPISecret(c.auth.Credentials.Secret)
		if err != nil {
			return err
		}
		secret = decoded
	}
	return polyauth.WriteL2Headers(dst, c.auth.Signer, c.auth.Credentials.Key, secret, c.auth.Credentials.Passphrase, ts, method, path, body)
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
	return c.contractAddress(func(cc *ContractConfig) common.Address { return cc.Collateral })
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
