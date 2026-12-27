package bridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/internal/polyhttp"
)

const DefaultHost = "https://bridge.polymarket.com"

// ErrNilOutput is returned when a caller passes a nil output pointer.
var ErrNilOutput = errors.New("bridge: output pointer is nil")

type Client struct {
	host        string
	http        *polyhttp.Client
	builderCode string
}

// Config configures a Bridge API client.
type Config struct {
	Host       string
	HTTPClient *http.Client
	UserAgent  string
	// BuilderCode is an optional bytes32 hex code (0x followed by 64 hex chars)
	// sent as the X-Builder-Code header on POST /deposit and POST /withdraw.
	BuilderCode string
}

// New creates a Bridge API client.
func New(config Config) *Client {
	host := strings.TrimSpace(config.Host)
	if host == "" {
		host = DefaultHost
	}
	if config.HTTPClient == nil {
		config.HTTPClient = polyhttp.NewDefaultHTTPClient()
	}
	if config.UserAgent == "" {
		config.UserAgent = "polymarket-client-go/bridge"
	}
	return &Client{
		host:        host,
		http:        &polyhttp.Client{BaseURL: host, HTTPClient: config.HTTPClient, UserAgent: config.UserAgent},
		builderCode: strings.TrimSpace(config.BuilderCode),
	}
}

// Host returns the configured Bridge API host.
func (c *Client) Host() string { return c.host }

// GetSupportedAssets lists all assets supported by the Polymarket bridge.
func (c *Client) GetSupportedAssets(ctx context.Context, out *SupportedAssetsResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	return c.http.GetJSON(ctx, "/supported-assets", nil, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// CreateDepositAddress generates deposit addresses for the given wallet address
// to bridge assets into the Polymarket ecosystem.
// Optional builderCode overrides Config.BuilderCode for the X-Builder-Code header.
func (c *Client) CreateDepositAddress(ctx context.Context, address string, out *DepositResponse, builderCode ...string) error {
	if out == nil {
		return ErrNilOutput
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return errors.New("bridge: address is required")
	}
	headers, err := c.builderHeaders(builderCode...)
	if err != nil {
		return err
	}
	return c.http.PostJSONWithHeaders(ctx, "/deposit", &DepositRequest{Address: address}, headers, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetStatus checks the current bridging status for a given bridge address.
// Optional params configure cursor pagination (limit, cursor, paginate).
func (c *Client) GetStatus(ctx context.Context, address string, out *StatusResponse, params ...StatusParams) error {
	if out == nil {
		return ErrNilOutput
	}
	trimmed := strings.TrimSpace(address)
	if trimmed == "" {
		return errors.New("bridge: address is required")
	}
	var q url.Values
	if len(params) > 0 {
		p := &params[0]
		if p.Limit < 0 || p.Limit > 100 {
			return errors.New("bridge: limit must be between 1 and 100")
		}
		if p.Paginate != nil && !*p.Paginate {
			return errors.New("bridge: paginate only supports true when specified")
		}
		q = url.Values{}
		if p.Limit > 0 {
			q.Set("limit", strconv.Itoa(p.Limit))
		}
		if p.Cursor != "" {
			q.Set("cursor", p.Cursor)
		}
		if p.Paginate != nil && *p.Paginate {
			q.Set("paginate", "true")
		}
		if len(q) == 0 {
			q = nil
		}
	}
	return c.http.GetJSON(ctx, "/status/"+url.PathEscape(trimmed), q, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// GetQuote returns an estimated quote for bridging a specified amount of an asset.
func (c *Client) GetQuote(ctx context.Context, req *QuoteRequest, out *QuoteResponse) error {
	if req == nil {
		return errors.New("bridge: quote request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	trimmed := *req
	trimmed.FromAmountBaseUnit = strings.TrimSpace(trimmed.FromAmountBaseUnit)
	if trimmed.FromAmountBaseUnit == "" {
		return errors.New("bridge: fromAmountBaseUnit is required")
	}
	if trimmed.FromChainID <= 0 || trimmed.ToChainID <= 0 {
		return errors.New("bridge: fromChainId and toChainId must be positive")
	}
	trimmed.FromTokenAddress = strings.TrimSpace(trimmed.FromTokenAddress)
	trimmed.ToTokenAddress = strings.TrimSpace(trimmed.ToTokenAddress)
	if trimmed.FromTokenAddress == "" || trimmed.ToTokenAddress == "" {
		return errors.New("bridge: fromTokenAddress and toTokenAddress are required")
	}
	trimmed.RecipientAddress = strings.TrimSpace(trimmed.RecipientAddress)
	if trimmed.RecipientAddress == "" {
		return errors.New("bridge: recipientAddress is required")
	}
	return c.http.PostJSON(ctx, "/quote", &trimmed, polyhttp.AuthNone, polyhttp.Fresh(out))
}

// Withdraw initiates a withdrawal (bridge-out) request for the specified asset and amount.
// Optional builderCode overrides Config.BuilderCode for the X-Builder-Code header.
func (c *Client) Withdraw(ctx context.Context, req *WithdrawRequest, out *WithdrawResponse, builderCode ...string) error {
	if req == nil {
		return errors.New("bridge: withdraw request is nil")
	}
	if out == nil {
		return ErrNilOutput
	}
	trimmed := *req
	trimmed.Address = strings.TrimSpace(trimmed.Address)
	if trimmed.Address == "" {
		return errors.New("bridge: address is required")
	}
	if trimmed.ToChainID <= 0 {
		return errors.New("bridge: toChainId must be positive")
	}
	trimmed.ToTokenAddress = strings.TrimSpace(trimmed.ToTokenAddress)
	if trimmed.ToTokenAddress == "" {
		return errors.New("bridge: toTokenAddress is required")
	}
	trimmed.RecipientAddr = strings.TrimSpace(trimmed.RecipientAddr)
	if trimmed.RecipientAddr == "" {
		return errors.New("bridge: recipientAddr is required")
	}
	headers, err := c.builderHeaders(builderCode...)
	if err != nil {
		return err
	}
	return c.http.PostJSONWithHeaders(ctx, "/withdraw", &trimmed, headers, polyhttp.AuthNone, polyhttp.Fresh(out))
}

func (c *Client) builderHeaders(override ...string) (map[string]string, error) {
	code := c.builderCode
	if len(override) > 0 && strings.TrimSpace(override[0]) != "" {
		code = strings.TrimSpace(override[0])
	}
	if code == "" {
		return nil, nil
	}
	if !isBytes32Hex(code) {
		return nil, fmt.Errorf("bridge: X-Builder-Code must be 0x-prefixed 64-hex bytes32, got %q", code)
	}
	return map[string]string{"X-Builder-Code": code}, nil
}

func isBytes32Hex(v string) bool {
	if len(v) != 66 || !strings.HasPrefix(v, "0x") {
		return false
	}
	for i := 2; i < len(v); i++ {
		ch := v[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}
