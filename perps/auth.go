package perps

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/perps/internal/wire"
	"github.com/bububa/polymarket-client/shared"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const (
	proxyHeader   = "Polymarket-Proxy"
	secretHeader  = "Polymarket-Secret"
	proxyPath     = "/v1/account/proxy"
	polygonID     = 137
	proxyLifetime = 7 * 24 * time.Hour
)

var (
	// ErrCredentialsRequired means a private request requires Perps credentials.
	ErrCredentialsRequired = errors.New("perps: proxy credentials are required")
	// ErrCredentialsExpired means the credential's known expiry has passed.
	ErrCredentialsExpired = errors.New("perps: proxy credentials expired")
	// ErrCredentialMismatch means the venue returned a different account or proxy.
	ErrCredentialMismatch = errors.New("perps: credentials do not match account or proxy")
	// ErrProxyResultUnknown means a signed proxy write may have been applied.
	ErrProxyResultUnknown = errors.New("perps: proxy operation result is unknown")
)

// Credentials authorizes private reads and WebSocket subscriptions. Expiry is
// in Unix milliseconds; zero leaves validation of expiry to the venue.
type Credentials struct {
	Proxy  string `json:"proxy,omitempty"`
	Secret string `json:"secret,omitempty"`
	Expiry int64  `json:"expiry,omitzero"`
}

// String redacts the secret from formatted output.
func (c Credentials) String() string { return "perps.Credentials{secret: [redacted]}" }

// GoString redacts the secret from Go-syntax formatted output.
func (c Credentials) GoString() string { return c.String() }

// Validate checks the fields required for private access without contacting the venue.
func (c *Credentials) Validate() error {
	if c == nil || strings.TrimSpace(c.Secret) == "" {
		return ErrCredentialsRequired
	}
	if !validAddress(c.Proxy) {
		return errors.New("perps: invalid proxy address")
	}
	// Older SDK versions could copy a nanosecond expiry into cached credentials.
	if expiry := proxyExpiryMillis(c.Expiry); expiry != 0 && expiry <= time.Now().UnixMilli() {
		return ErrCredentialsExpired
	}
	return nil
}

func proxyExpiryMillis(expiry int64) int64 {
	// Match the official SDKs: values above the largest safe JS integer are nanoseconds.
	const maxSafeInteger = 1<<53 - 1
	if expiry > maxSafeInteger {
		return time.Duration(expiry).Milliseconds()
	}
	return expiry
}

// CredentialInfo lists proxy metadata for an authenticated account. It cannot
// recover a proxy secret.
type CredentialInfo struct {
	Address string     `json:"address,omitempty"`
	Keys    []ProxyKey `json:"keys,omitempty"`
}

// ProxyKey is one proxy returned by the account credentials endpoint. Expiry is in Unix milliseconds.
type ProxyKey struct {
	Proxy  string `json:"proxy,omitempty"`
	Expiry int64  `json:"expiry,omitempty"`
	Label  string `json:"label,omitempty"`
}

// Signer signs Perps EIP-712 requests. CreateProxy requires the account owner
// signer. RevokeProxy supports the owner or the proxy itself when permitted.
type Signer interface {
	Address() common.Address
	SignTypedData(context.Context, *apitypes.TypedData) (string, error)
}

type localSigner struct{ signer *polyauth.Signer }

func (s *localSigner) Address() common.Address { return s.signer.Address() }

func (s *localSigner) SignTypedData(ctx context.Context, data *apitypes.TypedData) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return polyauth.SignTypedData(s.signer, data)
}

// ParsePrivateKey constructs a local Perps signer from a hex-encoded EVM private key.
func ParsePrivateKey(raw string) (Signer, error) {
	signer, err := polyauth.ParsePrivateKey(raw)
	if err != nil {
		return nil, errors.New("perps: invalid signer private key")
	}
	return &localSigner{signer: signer}, nil
}

// CreateProxyParams authorizes a caller-supplied proxy address. The SDK never
// receives the proxy's private key. Zero Expiry uses the SDK's seven-day default.
type CreateProxyParams struct {
	Signer  Signer
	Proxy   string
	Expiry  int64
	Label   string
	Code    string
	ChainID int64 // Zero defaults to Polygon.
}

// RevokeProxyParams identifies a proxy to revoke. The address is used as
// supplied in both the JSON body and the signable operation.
type RevokeProxyParams struct {
	Signer  Signer
	Proxy   string
	ChainID int64 // Zero defaults to Polygon.
}

// GetRegistration checks whether an address already has a Perps account.
func (c *Client) GetRegistration(ctx context.Context, address string) (bool, error) {
	if !validAddress(address) {
		return false, errors.New("perps: invalid account address")
	}
	var out struct {
		Registered *bool `json:"registered,omitempty"`
	}
	if err := getInto(ctx, c, "registered", url.Values{"address": {address}}, &out); err != nil {
		return false, err
	}
	if out.Registered == nil {
		return false, errors.New("perps: missing registration status")
	}
	return *out.Registered, nil
}

// GetCredentials retrieves the configured proxy account's metadata.
func (c *Client) GetCredentials(ctx context.Context, out *CredentialInfo) error {
	if out == nil {
		return ErrNilOutput
	}
	var info struct {
		Address string                        `json:"address,omitempty"`
		Keys    shared.Slice[json.RawMessage] `json:"keys,omitempty"`
	}
	if err := accountGet(ctx, c, "credentials", nil, &info); err != nil {
		return err
	}
	if !validAddress(info.Address) || info.Keys == nil {
		return errors.New("perps: invalid credential metadata")
	}
	keys, err := wire.DecodeRows[ProxyKey](info.Keys, "proxy key", "proxy", "expiry")
	if err != nil {
		return err
	}
	for i := range keys {
		if !validAddress(keys[i].Proxy) {
			return fmt.Errorf("perps: invalid proxy address at index %d", i)
		}
		keys[i].Expiry = proxyExpiryMillis(keys[i].Expiry)
	}
	*out = CredentialInfo{Address: info.Address, Keys: keys}
	return nil
}

// ValidateCredentials verifies the configured proxy against the expected owner
// and returns a copy with the authoritative expiry.
func (c *Client) ValidateCredentials(ctx context.Context, owner string, out *Credentials) error {
	if out == nil {
		return ErrNilOutput
	}
	if !validAddress(owner) {
		return errors.New("perps: invalid account address")
	}
	var info CredentialInfo
	if err := c.GetCredentials(ctx, &info); err != nil {
		return err
	}
	if !strings.EqualFold(info.Address, owner) {
		return ErrCredentialMismatch
	}
	for _, key := range info.Keys {
		if !strings.EqualFold(key.Proxy, c.credentials.Proxy) {
			continue
		}
		if key.Expiry <= time.Now().UnixMilli() {
			return ErrCredentialsExpired
		}
		*out = *c.credentials
		out.Expiry = key.Expiry
		return nil
	}
	return ErrCredentialMismatch
}

// CreateProxy registers a proxy and returns the one-time secret. It does not
// retry a write or substitute the client's configured read credentials.
func (c *Client) CreateProxy(ctx context.Context, params *CreateProxyParams, out *Credentials) error {
	if out == nil {
		return ErrNilOutput
	}
	if params == nil {
		return errors.New("perps: create proxy params are required")
	}
	ts, salt, chainID, err := proxyRequestValues(ctx, params.Signer, params.Proxy, params.ChainID)
	if err != nil {
		return err
	}
	expiry := params.Expiry
	if expiry == 0 {
		expiry = ts + proxyLifetime.Milliseconds()
	}
	if expiry <= ts {
		return ErrCredentialsExpired
	}
	td := createProxyTypedData(chainID, params.Proxy, expiry, salt, ts)
	op := proxyOperation{Type: "createProxy", Args: proxyArguments{
		Owner: params.Signer.Address().Hex(), Proxy: params.Proxy, Expiry: expiry,
	}}
	body := proxyRequest{Operation: op, Salt: &salt, Timestamp: ts, Label: params.Label, Code: params.Code}
	if err := signProxyRequest(ctx, params.Signer, &td, &body); err != nil {
		return err
	}
	var response proxyResponse
	if err := proxyWrite(ctx, c, http.MethodPost, &body, &response); err != nil {
		return err
	}
	if strings.TrimSpace(response.Secret) == "" {
		return fmt.Errorf("%w: create response missing proxy secret", ErrProxyResultUnknown)
	}
	*out = Credentials{Proxy: params.Proxy, Secret: response.Secret, Expiry: expiry}
	return nil
}

// RevokeProxy sends a signed deletion. Closing a WebSocket does not revoke a proxy.
func (c *Client) RevokeProxy(ctx context.Context, params *RevokeProxyParams) error {
	if params == nil {
		return errors.New("perps: revoke proxy params are required")
	}
	ts, salt, chainID, err := proxyRequestValues(ctx, params.Signer, params.Proxy, params.ChainID)
	if err != nil {
		return err
	}
	td := deleteProxyTypedData(chainID, params.Proxy, salt, ts)
	body := proxyRequest{
		Operation: proxyOperation{Type: "deleteProxy", Args: proxyArguments{Proxy: params.Proxy}},
		Salt:      &salt, Timestamp: ts,
	}
	if err := signProxyRequest(ctx, params.Signer, &td, &body); err != nil {
		return err
	}
	return proxyWrite(ctx, c, http.MethodDelete, &body, new(proxyResponse))
}

type proxyArguments struct {
	Owner  string `json:"owner,omitempty"`
	Proxy  string `json:"proxy,omitempty"`
	Expiry int64  `json:"expiry,omitempty"`
}

type proxyOperation struct {
	Type string         `json:"type,omitempty"`
	Args proxyArguments `json:"args,omitzero"`
}

type proxyRequest struct {
	Operation proxyOperation `json:"op,omitzero"`
	Signature string         `json:"sig,omitempty"`
	Salt      *uint32        `json:"salt,omitempty"`
	Timestamp int64          `json:"ts,omitempty"`
	Label     string         `json:"label,omitempty"`
	Code      string         `json:"code,omitempty"`
}

type proxyResponse struct {
	operationStatus
	Secret string `json:"secret,omitempty"`
}

func proxyWrite(ctx context.Context, c *Client, method string, body *proxyRequest, out *proxyResponse) error {
	if err := signedRequest(ctx, c, method, proxyPath, body, out, ErrProxyResultUnknown); err != nil {
		return err
	}
	if rejection := receiptRejection(out.operationStatus); rejection != nil {
		if indeterminateAccountRejection(rejection.Code) {
			return fmt.Errorf("%w: %w", ErrProxyResultUnknown, rejection)
		}
		return rejection
	}
	if out.Status != "ok" || out.Error != "" {
		return fmt.Errorf("%w: invalid proxy operation acknowledgement", ErrProxyResultUnknown)
	}
	return nil
}

func signProxyRequest(ctx context.Context, signer Signer, data *apitypes.TypedData, out *proxyRequest) error {
	signature, err := signer.SignTypedData(ctx, data)
	if err != nil {
		return fmt.Errorf("perps: sign proxy operation: %w", err)
	}
	if signature == "" {
		return errors.New("perps: signer returned an empty signature")
	}
	out.Signature = signature
	return nil
}

func proxyRequestValues(ctx context.Context, signer Signer, address string, chainID int64) (int64, uint32, int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, 0, err
	}
	if signer == nil || signer.Address() == (common.Address{}) {
		return 0, 0, 0, errors.New("perps: proxy operation signer is required")
	}
	if !validAddress(address) || chainID < 0 {
		return 0, 0, 0, errors.New("perps: invalid proxy address or chain id")
	}
	if chainID == 0 {
		chainID = polygonID
	}
	var bytes [4]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return 0, 0, 0, fmt.Errorf("perps: generate proxy operation salt: %w", err)
	}
	return time.Now().UnixMilli(), binary.BigEndian.Uint32(bytes[:]), chainID, nil
}

func validAddress(address string) bool {
	return len(address) == 42 && strings.HasPrefix(address, "0x") &&
		common.IsHexAddress(address) && common.HexToAddress(address) != (common.Address{})
}

func accountGet[T any](ctx context.Context, c *Client, route string, query url.Values, out *T) error {
	return credentialRequest(ctx, c, http.MethodGet, "/v1/account/"+route, query, nil, out)
}

func credentialRequest[T any](
	ctx context.Context, c *Client, method, path string, query url.Values, body any, out *T,
) error {
	if out == nil {
		return ErrNilOutput
	}
	headers, err := c.credentialHeaders()
	if err != nil {
		return err
	}
	err = requestInto(ctx, c.accountHTTP, method, path, query, body, headers, out)
	if api, ok := errors.AsType[*APIError](err); ok {
		return redactAPIError(api, c.credentials.Secret)
	}
	return err
}

func (c *Client) credentialHeaders() (map[string]string, error) {
	if err := c.credentials.Validate(); err != nil {
		return nil, err
	}
	return map[string]string{proxyHeader: c.credentials.Proxy, secretHeader: c.credentials.Secret}, nil
}

func redactAPIError(api *APIError, secret string) *APIError {
	copy := *api
	redact := func(s string) string { return strings.ReplaceAll(s, secret, "[redacted]") }
	copy.Code = redact(copy.Code)
	copy.Message = redact(copy.Message)
	copy.Parameter = redact(copy.Parameter)
	copy.TraceID = redact(copy.TraceID)
	copy.ExpectedHeartbeatID = redact(copy.ExpectedHeartbeatID)
	copy.Body = []byte(redact(string(copy.Body)))
	return &copy
}

func createProxyTypedData(chainID int64, proxy string, expiry int64, salt uint32, ts int64) apitypes.TypedData {
	fields := []apitypes.Type{{Name: "addr", Type: "address"}, {Name: "exp", Type: "uint64"}}
	return proxyTypedData(chainID, "CreateProxy", fields, apitypes.TypedDataMessage{
		"addr": proxy, "exp": fmt.Sprint(expiry),
	}, uint64(salt), ts)
}

func deleteProxyTypedData(chainID int64, proxy string, salt uint32, ts int64) apitypes.TypedData {
	// MessagePack for ["deleteProxy", [proxy]]: fixarray(2), fixstr(11),
	// fixarray(1), str8(42). Proxy addresses are validated before this call.
	compact := append([]byte("\x92\xabdeleteProxy\x91\xd9\x2a"), proxy...)
	fields := []apitypes.Type{{Name: "data", Type: "bytes32"}}
	return proxyTypedData(chainID, "Op", fields, apitypes.TypedDataMessage{
		"data": crypto.Keccak256Hash(compact).Hex(),
	}, uint64(salt), ts)
}

func proxyTypedData(
	chainID int64, primary string, fields []apitypes.Type,
	message apitypes.TypedDataMessage, salt uint64, ts int64,
) apitypes.TypedData {
	message["salt"] = fmt.Sprint(salt)
	message["ts"] = fmt.Sprint(ts)
	return apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
			},
			primary: append(fields, apitypes.Type{Name: "salt", Type: "uint64"}, apitypes.Type{Name: "ts", Type: "uint64"}),
		},
		PrimaryType: primary,
		Domain: apitypes.TypedDataDomain{
			Name: "Polymarket", Version: "1", ChainId: math.NewHexOrDecimal256(chainID),
		},
		Message: message,
	}
}
