package combo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/relayer"
	pmtypes "github.com/bububa/polymarket-client/shared"
	"github.com/ethereum/go-ethereum/common"
)

// DefaultBuilderGatewayHost is the production Combos Builder Gateway RFQ Requester host.
const DefaultBuilderGatewayHost = "https://combos-rfq-gateway-builder.polymarket.com"

// BuilderRFQError is a structured error carried inside builder RFQ responses.
type BuilderRFQError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// BuilderRFQCreateRequest is the request body for POST /v1/builder/rfq/requests.
type BuilderRFQCreateRequest struct {
	Identity
	LegPositionIDs []pmtypes.String `json:"leg_position_ids"`
	Direction      Direction        `json:"direction"`
	Side           Side             `json:"side"`
	RequestedSize  RequestedSize    `json:"requested_size"`
}

// BuilderRFQQuote describes the winning quote returned for a builder RFQ.
type BuilderRFQQuote struct {
	QuoteID         QuoteID        `json:"quote_id"`
	BlendedPriceE6  pmtypes.String `json:"blended_price_e6"`
	MakerAmountE6   pmtypes.String `json:"maker_amount_e6"`
	TakerAmountE6   pmtypes.String `json:"taker_amount_e6"`
	TotalRequiredE6 pmtypes.String `json:"total_required_e6"`
	NetReceiveE6    pmtypes.String `json:"net_receive_e6,omitempty"`
}

// BuilderRFQResponseRequest echoes the resolved request parameters on a quote-ready response.
type BuilderRFQResponseRequest struct {
	RFQID          RFQID            `json:"rfq_id"`
	LegPositionIDs []pmtypes.String `json:"leg_position_ids"`
	ConditionID    ComboConditionID `json:"condition_id"`
	YesPositionID  pmtypes.String   `json:"yes_position_id"`
	NoPositionID   pmtypes.String   `json:"no_position_id"`
	Direction      Direction        `json:"direction"`
	Side           Side             `json:"side"`
	RequestedSize  RequestedSize    `json:"requested_size"`
}

// BuilderRFQCreateResponse is returned by POST /v1/builder/rfq/requests.
// When Status == RFQStatusAwaitingRequesterAcceptance, Request and Quote are populated.
// When Status is a terminal state (FAILED, EXPIRED, CANCELED), Error may be populated.
type BuilderRFQCreateResponse struct {
	RFQID       RFQID                      `json:"rfq_id"`
	Status      RFQStatus                  `json:"status"`
	ExpiresAt   pmtypes.Int64              `json:"expires_at,omitempty"`
	BuilderCode string                     `json:"builder_code,omitempty"`
	Request     *BuilderRFQResponseRequest `json:"request,omitempty"`
	Quote       *BuilderRFQQuote           `json:"quote,omitempty"`
	Error       *BuilderRFQError           `json:"error,omitempty"`
}

// BuilderRFQAcceptRequest is the request body for POST /v1/builder/rfq/requests/{rfqId}/accept.
type BuilderRFQAcceptRequest struct {
	QuoteID     QuoteID     `json:"quote_id"`
	SignedOrder SignedOrder `json:"signed_order"`
}

// BuilderRFQStatusResponse is returned by POST .../accept and GET /v1/builder/rfq/requests/{rfqId}.
// Status may carry either an RFQStatus or an ExecutionStatus value.
type BuilderRFQStatusResponse struct {
	RFQID          RFQID            `json:"rfq_id"`
	Status         string           `json:"status"`
	TakerOrderHash string           `json:"taker_order_hash,omitempty"`
	TxHash         string           `json:"tx_hash,omitempty"`
	Error          *BuilderRFQError `json:"error,omitempty"`
}

// SignTakerOrderOptions overrides optional fields when signing a builder RFQ acceptance order.
type SignTakerOrderOptions struct {
	Metadata      string
	Now           func() time.Time
	SessionSigner bool
}

// BuilderRFQConfig configures a Combos Builder Gateway RFQ Requester client.
type BuilderRFQConfig struct {
	Host               string
	HTTPClient         *http.Client
	UserAgent          string
	Credentials        *clob.Credentials
	BuilderCredentials *relayer.BuilderCredentials
	Signer             *polyauth.Signer
	AuthAddress        string
	Identity           Identity
	ChainID            int64
}

// BuilderRFQClient interacts with Polymarket's Combos Builder Gateway RFQ Requester API.
// Mutating requests (POST) authenticate with both Builder HMAC headers and CLOB L2 headers;
// status reads (GET) authenticate with CLOB L2 headers only (matching official ts-sdk).
type BuilderRFQClient struct {
	host        string
	httpClient  *http.Client
	userAgent   string
	credentials *clob.Credentials
	builder     *relayer.BuilderCredentials
	signer      *polyauth.Signer
	authAddress string
	identity    Identity
	chainID     int64
}

// NewBuilderRFQClient creates a Builder Gateway RFQ Requester client.
func NewBuilderRFQClient(cfg BuilderRFQConfig) *BuilderRFQClient {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = DefaultBuilderGatewayHost
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		// Quote competition and last-look acceptance hold requests up to 30s.
		httpClient = &http.Client{Timeout: 35 * time.Second}
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "polymarket-client-go/combo-builder-rfq"
	}
	chainID := cfg.ChainID
	if chainID == 0 {
		chainID = clob.PolygonChainID
	}
	authAddr := strings.TrimSpace(cfg.AuthAddress)
	if authAddr == "" && cfg.Signer != nil {
		authAddr = cfg.Signer.Address().Hex()
	}
	return &BuilderRFQClient{
		host:        strings.TrimRight(host, "/"),
		httpClient:  httpClient,
		userAgent:   ua,
		credentials: cfg.Credentials,
		builder:     cfg.BuilderCredentials,
		signer:      cfg.Signer,
		authAddress: authAddr,
		identity:    cfg.Identity,
		chainID:     chainID,
	}
}

// Host returns the configured Builder Gateway host.
func (c *BuilderRFQClient) Host() string { return c.host }

// CreateRequest submits a combo RFQ request via POST /v1/builder/rfq/requests.
func (c *BuilderRFQClient) CreateRequest(ctx context.Context, req BuilderRFQCreateRequest, out *BuilderRFQCreateResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	if req.SignerAddress == "" && req.MakerAddress == "" {
		req.Identity = c.identity
	}
	if !common.IsHexAddress(req.SignerAddress) || !common.IsHexAddress(req.MakerAddress) {
		return errors.New("combo: signer and maker addresses must be valid evm addresses")
	}
	if len(req.LegPositionIDs) < 2 || len(req.LegPositionIDs) > 50 {
		return errors.New("combo: leg_position_ids must contain between 2 and 50 legs")
	}
	type parsedLeg struct {
		val *big.Int
		raw pmtypes.String
	}
	legs := make([]parsedLeg, 0, len(req.LegPositionIDs))
	seenLegs := make(map[string]struct{}, len(req.LegPositionIDs))
	for _, leg := range req.LegPositionIDs {
		val, err := parseUint256Field("leg_position_id", leg, true)
		if err != nil {
			return err
		}
		canon := val.String()
		if _, dup := seenLegs[canon]; dup {
			return fmt.Errorf("combo: duplicate leg_position_id %s", canon)
		}
		seenLegs[canon] = struct{}{}
		legs = append(legs, parsedLeg{val: val, raw: pmtypes.String(canon)})
	}
	sort.Slice(legs, func(i, j int) bool { return legs[i].val.Cmp(legs[j].val) < 0 })
	sortedLegs := make([]pmtypes.String, len(legs))
	for i, l := range legs {
		sortedLegs[i] = l.raw
	}
	req.LegPositionIDs = sortedLegs

	if req.Direction != DirectionBuy && req.Direction != DirectionSell {
		return errors.New("combo: direction must be BUY or SELL")
	}
	if req.Side == "" {
		req.Side = SideYes
	}
	if req.Side != SideYes {
		return fmt.Errorf("combo: unsupported combo RFQ side %q (must be YES)", req.Side)
	}
	if req.RequestedSize.Unit == "" {
		if req.Direction == DirectionBuy {
			req.RequestedSize.Unit = RequestedSizeNotional
		} else {
			req.RequestedSize.Unit = RequestedSizeShares
		}
	}
	if req.Direction == DirectionBuy && req.RequestedSize.Unit != RequestedSizeNotional {
		return errors.New("combo: BUY RFQ requests require requested_size.unit=\"notional\"")
	}
	if req.Direction == DirectionSell && req.RequestedSize.Unit != RequestedSizeShares {
		return errors.New("combo: SELL RFQ requests require requested_size.unit=\"shares\"")
	}
	if _, err := parseUint256Field("requested_size.value_e6", req.RequestedSize.ValueE6, true); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/v1/builder/rfq/requests", req, out)
}

// GetStatus polls a builder RFQ status via GET /v1/builder/rfq/requests/{rfqId}.
func (c *BuilderRFQClient) GetStatus(ctx context.Context, rfqID RFQID, out *BuilderRFQStatusResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	id := strings.TrimSpace(string(rfqID))
	if id == "" {
		return errors.New("combo: rfq_id is required")
	}
	return c.do(ctx, http.MethodGet, "/v1/builder/rfq/requests/"+url.PathEscape(id), nil, out)
}

// AcceptQuote accepts a builder RFQ quote via POST /v1/builder/rfq/requests/{rfqId}/accept.
func (c *BuilderRFQClient) AcceptQuote(ctx context.Context, rfqID RFQID, req BuilderRFQAcceptRequest, out *BuilderRFQStatusResponse) error {
	if out == nil {
		return errors.New("combo: output is required")
	}
	id := strings.TrimSpace(string(rfqID))
	if id == "" {
		return errors.New("combo: rfq_id is required")
	}
	if strings.TrimSpace(string(req.QuoteID)) == "" {
		return errors.New("combo: quote_id is required")
	}
	if strings.TrimSpace(req.SignedOrder.Signature) == "" {
		return errors.New("combo: signed_order.signature is required")
	}
	return c.do(ctx, http.MethodPost, "/v1/builder/rfq/requests/"+url.PathEscape(id)+"/accept", req, out)
}

// SignTakerOrder constructs and signs the Exchange V3 taker order needed to accept
// a quote-ready BuilderRFQCreateResponse.
func (c *BuilderRFQClient) SignTakerOrder(quoteResp *BuilderRFQCreateResponse, opts *SignTakerOrderOptions) (SignedOrder, error) {
	if c.signer == nil {
		return SignedOrder{}, errors.New("combo: signer is required")
	}
	if quoteResp == nil || quoteResp.Request == nil || quoteResp.Quote == nil {
		return SignedOrder{}, errors.New("combo: quote-ready response with request and quote is required")
	}
	if err := validateOrderIdentity(c.identity, c.signer); err != nil {
		return SignedOrder{}, err
	}
	contracts, err := clob.Contracts(c.chainID)
	if err != nil {
		return SignedOrder{}, fmt.Errorf("combo: resolve contracts: %w", err)
	}
	if contracts.ComboExchange == (common.Address{}) {
		return SignedOrder{}, fmt.Errorf("combo: combo exchange is not configured for chain id %d", c.chainID)
	}

	tokenID := quoteResp.Request.YesPositionID
	if quoteResp.Request.Side == SideNo {
		tokenID = quoteResp.Request.NoPositionID
	}
	if strings.TrimSpace(string(tokenID)) == "" {
		return SignedOrder{}, errors.New("combo: position id is missing on quote response")
	}

	orderSide := 0
	if quoteResp.Request.Direction == DirectionSell {
		orderSide = 1
	} else if quoteResp.Request.Direction != DirectionBuy {
		return SignedOrder{}, fmt.Errorf("combo: invalid direction %q", quoteResp.Request.Direction)
	}

	builderCode := strings.TrimSpace(quoteResp.BuilderCode)
	if builderCode == "" {
		builderCode = ZeroBytes32
	}
	if err := validateBytes32Field("builder", builderCode); err != nil {
		return SignedOrder{}, err
	}

	metadata := ZeroBytes32
	nowFn := time.Now
	sessionSigner := false
	if opts != nil {
		if strings.TrimSpace(opts.Metadata) != "" {
			metadata = strings.TrimSpace(opts.Metadata)
		}
		if opts.Now != nil {
			nowFn = opts.Now
		}
		sessionSigner = opts.SessionSigner
	}
	if sessionSigner && c.identity.SignatureType != clob.SignatureTypePoly1271 {
		return SignedOrder{}, errors.New("combo: session signer wrapping requires SignatureTypePoly1271")
	}
	if err := validateBytes32Field("metadata", metadata); err != nil {
		return SignedOrder{}, err
	}

	salt, err := randomSalt()
	if err != nil {
		return SignedOrder{}, fmt.Errorf("combo: generate salt: %w", err)
	}

	order := SignedOrder{
		Salt:          pmtypes.String(salt.String()),
		Maker:         c.identity.MakerAddress,
		Signer:        c.identity.SignerAddress,
		TokenID:       tokenID,
		MakerAmount:   quoteResp.Quote.MakerAmountE6,
		TakerAmount:   quoteResp.Quote.TakerAmountE6,
		Side:          orderSide,
		SignatureType: c.identity.SignatureType,
		Timestamp:     pmtypes.String(strconv.FormatInt(nowFn().Unix(), 10)),
		Metadata:      metadata,
		Builder:       builderCode,
	}

	if c.identity.SignatureType == clob.SignatureTypePoly1271 {
		order.Signer = c.identity.MakerAddress
		order.Signature, err = signPoly1271WithSession(c.signer, c.chainID, contracts.ComboExchange, common.HexToAddress(c.identity.MakerAddress), order, sessionSigner)
	} else {
		typed := buildTypedData(c.chainID, contracts.ComboExchange, order)
		order.Signature, err = polyauth.SignTypedData(c.signer, typed)
	}
	if err != nil {
		return SignedOrder{}, fmt.Errorf("combo: sign taker order: %w", err)
	}
	return order, nil
}

func (c *BuilderRFQClient) do(ctx context.Context, method, path string, body any, out any) error {
	if c.credentials == nil {
		return errors.New("combo: CLOB api credentials are required for builder gateway")
	}
	requiresBuilderHeaders := method != http.MethodGet
	if requiresBuilderHeaders && c.builder == nil {
		return errors.New("combo: builder credentials are required for builder gateway mutating requests")
	}
	if !common.IsHexAddress(c.authAddress) {
		return errors.New("combo: authenticated address must be a valid evm address")
	}

	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("combo: marshal builder rfq request: %w", err)
		}
	}
	var reader io.Reader
	if len(payload) > 0 {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.host+path, reader)
	if err != nil {
		return fmt.Errorf("combo: create builder rfq request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	ts := time.Now().Unix()
	if requiresBuilderHeaders {
		builderSig, err := polyauth.HMACSignature(c.builder.Secret, ts, method, path, payload)
		if err != nil {
			return fmt.Errorf("combo: sign builder gateway headers: %w", err)
		}
		req.Header.Set("POLY_BUILDER_API_KEY", c.builder.APIKey)
		req.Header.Set("POLY_BUILDER_TIMESTAMP", strconv.FormatInt(ts, 10))
		req.Header.Set("POLY_BUILDER_PASSPHRASE", c.builder.Passphrase)
		req.Header.Set("POLY_BUILDER_SIGNATURE", builderSig)
	}

	l2Sig, err := clob.BuildHMACSignature(c.credentials.Secret, ts, method, path, payload)
	if err != nil {
		return fmt.Errorf("combo: sign L2 headers: %w", err)
	}
	req.Header.Set("POLY_ADDRESS", c.authAddress)
	req.Header.Set("POLY_API_KEY", c.credentials.Key)
	req.Header.Set("POLY_PASSPHRASE", c.credentials.Passphrase)
	req.Header.Set("POLY_TIMESTAMP", strconv.FormatInt(ts, 10))
	req.Header.Set("POLY_SIGNATURE", l2Sig)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("combo: perform builder rfq request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("combo: read builder rfq response: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return polyhttp.NewAPIError(resp, data, payload)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("combo: decode builder rfq response: %w", err)
	}
	return nil
}
