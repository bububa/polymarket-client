package perps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/shared"
)

// DefaultHost is the production Perps HTTP API URL.
const DefaultHost = "https://api.perpetuals.polymarket.com"

// ErrNilOutput is returned before sending a request with a nil output pointer.
var ErrNilOutput = errors.New("perps: output pointer is nil")

// APIError describes a non-success HTTP response, including Retry-After when supplied.
type APIError = polyhttp.APIError

// Client makes Perps HTTP requests and is safe for concurrent use.
type Client struct {
	http        *polyhttp.Client
	accountHTTP *polyhttp.Client
	credentials *Credentials
}

// Config configures the HTTP client. The zero value uses the production API.
type Config struct {
	Host string
	// HTTPClient supplies the transport settings. Public requests ignore its cookie jar.
	HTTPClient *http.Client
	UserAgent  string
	// Credentials enable private reads. New copies the value; public reads
	// remain anonymous. A new client can be constructed to rotate credentials.
	Credentials *Credentials
	// OnResponse runs before the body is read, including on HTTP errors. It can be
	// called concurrently. It may inspect headers (such as x-pmp-pod) but must
	// not consume or close the body.
	OnResponse func(*http.Response)
}

// New creates a Perps HTTP client without making a network request.
func New(config Config) *Client {
	host := strings.TrimRight(strings.TrimSpace(config.Host), "/")
	if host == "" {
		host = DefaultHost
	}
	if config.HTTPClient == nil {
		config.HTTPClient = polyhttp.NewDefaultHTTPClient()
	}
	if config.UserAgent == "" {
		config.UserAgent = "polymarket-client-go/perps"
	}
	publicHTTP := *config.HTTPClient
	publicHTTP.Jar = nil
	public := &polyhttp.Client{
		BaseURL:    host,
		HTTPClient: &publicHTTP,
		UserAgent:  config.UserAgent,
		OnResponse: config.OnResponse,
	}
	account := *public
	accountHTTP := *config.HTTPClient
	// net/http can forward custom authentication headers on redirects. Signed
	// writes must also stay on the original route, even on a same-host redirect.
	accountHTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	account.HTTPClient = &accountHTTP
	c := &Client{http: public, accountHTTP: &account}
	if config.Credentials != nil {
		credentials := *config.Credentials
		c.credentials = &credentials
	}
	return c
}

// Host returns the configured HTTP API base URL.
func (c *Client) Host() string { return c.http.BaseURL }

// Ping checks whether the Perps HTTP API responds.
func (c *Client) Ping(ctx context.Context) error {
	var out struct {
		Status string `json:"status,omitempty"`
	}
	if err := getInto(ctx, c, "ping", nil, &out); err != nil {
		return err
	}
	if out.Status != "ok" {
		return fmt.Errorf("perps: unexpected ping status %q", out.Status)
	}
	return nil
}

// GetServerTime returns the server's Unix time in milliseconds.
func (c *Client) GetServerTime(ctx context.Context) (int64, error) {
	var out struct {
		Time *int64 `json:"time,omitempty"`
	}
	if err := getInto(ctx, c, "time", nil, &out); err != nil {
		return 0, err
	}
	if out.Time == nil {
		return 0, errors.New("perps: missing server time")
	}
	return *out.Time, nil
}

// getInto commits the response only after a non-null payload decodes successfully.
func getInto[T any](ctx context.Context, c *Client, route string, query url.Values, out *T) error {
	return requestInto(ctx, c.http, http.MethodGet, "/v1/info/"+route, query, nil, nil, out)
}

func requestInto[T any](
	ctx context.Context, client *polyhttp.Client, method, path string,
	query url.Values, body any, headers map[string]string, out *T,
) error {
	if out == nil {
		return ErrNilOutput
	}
	var decoded *T
	if err := client.DoJSONWithHeaders(ctx, method, path, query, body, headers, polyhttp.AuthNone, nil, polyhttp.Fresh(&decoded)); err != nil {
		return err
	}
	if decoded == nil {
		return fmt.Errorf("perps: missing %s response", path)
	}
	*out = *decoded
	return nil
}

func getList[T any](ctx context.Context, c *Client, route string, query url.Values) ([]T, error) {
	var out shared.Slice[T]
	if err := getInto(ctx, c, route, query, &out); err != nil {
		return nil, err
	}
	return out, nil
}
