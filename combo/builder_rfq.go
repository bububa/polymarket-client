package combo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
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

// ErrRFQResultUnknown indicates an unusable submission receipt. Reconcile
// the request before retrying, since the gateway may have processed it.
var ErrRFQResultUnknown = errors.New("combo: RFQ submission result unknown")

// LegConflict identifies the incompatible positions reported by CONTRADICTORY_LEGS.
type LegConflict struct {
	Legs          []pmtypes.String `json:"legs"`
	ConflictsWith []pmtypes.String `json:"conflicts_with"`
}

// RFQConflict extracts typed details while preserving the original API error.
func RFQConflict(err error) (*LegConflict, bool) {
	var apiErr *polyhttp.APIError
	if !errors.As(err, &apiErr) || apiErr == nil || apiErr.Code != "CONTRADICTORY_LEGS" {
		return nil, false
	}
	var body struct {
		Conflict *LegConflict `json:"conflict"`
	}
	if json.Unmarshal(apiErr.Body, &body) != nil || body.Conflict == nil || len(body.Conflict.Legs) == 0 || len(body.Conflict.ConflictsWith) == 0 {
		return nil, false
	}
	return body.Conflict, true
}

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
	CreatedAt      pmtypes.Int64    `json:"created_at,omitempty"` // Unix milliseconds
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
	binding     *rfqBinding
	RFQID       RFQID                      `json:"rfq_id"`
	Status      RFQStatus                  `json:"status"`
	ExpiresAt   pmtypes.Int64              `json:"expires_at,omitempty"`
	BuilderCode string                     `json:"builder_code,omitempty"`
	Request     *BuilderRFQResponseRequest `json:"request,omitempty"`
	Quote       *BuilderRFQQuote           `json:"quote,omitempty"`
	Error       *BuilderRFQError           `json:"error,omitempty"`
}

// Keep the normalized intent and accepted pricing inputs separate from the
// caller-owned response. Only a response verified by CreateRequest can be signed.
type rfqBinding struct {
	sent        BuilderRFQCreateRequest
	chainID     int64
	id          RFQID
	expiresAt   pmtypes.Int64
	builderCode string
	condition   ComboConditionID
	yes, no     pmtypes.String
	quote       BuilderRFQQuote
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
	http        *polyhttp.Client
	credentials *clob.Credentials
	builder     *relayer.BuilderCredentials
	signer      *polyauth.Signer
	authAddress string
	identity    Identity
	chainID     int64
}

// NewBuilderRFQClient creates a Builder Gateway RFQ Requester client.
func NewBuilderRFQClient(cfg BuilderRFQConfig) *BuilderRFQClient {
	host := strings.TrimRight(strings.TrimSpace(cfg.Host), "/")
	if host == "" {
		host = DefaultBuilderGatewayHost
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		// Quote competition and last-look acceptance hold requests up to 30s.
		httpClient = polyhttp.NewLongRequestClient(35 * time.Second)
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
	c := &BuilderRFQClient{
		host:        host,
		credentials: cfg.Credentials,
		builder:     cfg.BuilderCredentials,
		signer:      cfg.Signer,
		authAddress: authAddr,
		identity:    cfg.Identity,
		chainID:     chainID,
	}
	c.http = &polyhttp.Client{
		BaseURL:      host,
		HTTPClient:   httpClient,
		UserAgent:    ua,
		WriteHeaders: c.writeHeaders,
	}
	return c
}

// Host returns the configured Builder Gateway host.
func (c *BuilderRFQClient) Host() string { return c.host }

// CreateRequest submits a combo RFQ request via POST /v1/builder/rfq/requests.
func (c *BuilderRFQClient) CreateRequest(ctx context.Context, req *BuilderRFQCreateRequest, out *BuilderRFQCreateResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if req == nil {
		return errors.New("combo: builder rfq create request is nil")
	}
	wireReq := *req
	if wireReq.Identity != (Identity{}) && (!strings.EqualFold(wireReq.SignerAddress, c.identity.SignerAddress) ||
		!strings.EqualFold(wireReq.MakerAddress, c.identity.MakerAddress) || wireReq.SignatureType != c.identity.SignatureType) {
		return errors.New("combo: request identity must match the configured trading identity")
	}
	wireReq.Identity = c.identity
	if c.signer != nil {
		if err := validateOrderIdentity(c.identity, c.signer); err != nil {
			return err
		}
	}
	if !common.IsHexAddress(wireReq.SignerAddress) || !common.IsHexAddress(wireReq.MakerAddress) {
		return errors.New("combo: signer and maker addresses must be valid evm addresses")
	}
	if len(wireReq.LegPositionIDs) < 2 || len(wireReq.LegPositionIDs) > 50 {
		return errors.New("combo: leg_position_ids must contain between 2 and 50 legs")
	}
	type parsedLeg struct {
		val *big.Int
		raw pmtypes.String
	}
	legs := make([]parsedLeg, 0, len(wireReq.LegPositionIDs))
	seenLegs := make(map[string]struct{}, len(wireReq.LegPositionIDs))
	for _, leg := range wireReq.LegPositionIDs {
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
	wireReq.LegPositionIDs = sortedLegs

	if wireReq.Direction != DirectionBuy && wireReq.Direction != DirectionSell {
		return errors.New("combo: direction must be BUY or SELL")
	}
	if wireReq.Side == "" {
		wireReq.Side = SideYes
	}
	if wireReq.Side != SideYes {
		return fmt.Errorf("combo: unsupported combo RFQ side %q (must be YES)", wireReq.Side)
	}
	if wireReq.RequestedSize.Unit == "" {
		if wireReq.Direction == DirectionBuy {
			wireReq.RequestedSize.Unit = RequestedSizeNotional
		} else {
			wireReq.RequestedSize.Unit = RequestedSizeShares
		}
	}
	if wireReq.Direction == DirectionBuy && wireReq.RequestedSize.Unit != RequestedSizeNotional {
		return errors.New("combo: BUY RFQ requests require requested_size.unit=\"notional\"")
	}
	if wireReq.Direction == DirectionSell && wireReq.RequestedSize.Unit != RequestedSizeShares {
		return errors.New("combo: SELL RFQ requests require requested_size.unit=\"shares\"")
	}
	size, err := parseUint256Field("requested_size.value_e6", wireReq.RequestedSize.ValueE6, true)
	if err != nil {
		return err
	}
	wireReq.RequestedSize.ValueE6 = pmtypes.String(size.String())
	var raw []byte
	if err := c.http.PostJSON(ctx, "/v1/builder/rfq/requests", &wireReq, polyhttp.AuthL2, &raw); err != nil {
		return polyhttp.SubmissionError(err, ErrRFQResultUnknown)
	}
	var response BuilderRFQCreateResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return fmt.Errorf("%w: %w", ErrRFQResultUnknown, err)
	}
	if err := response.validateEcho(&wireReq); err != nil {
		return fmt.Errorf("%w: %w", ErrRFQResultUnknown, err)
	}
	if response.Quote != nil {
		response.binding = &rfqBinding{
			sent:        wireReq,
			chainID:     c.chainID,
			id:          response.RFQID,
			expiresAt:   response.ExpiresAt,
			builderCode: response.BuilderCode,
			condition:   response.Request.ConditionID,
			yes:         response.Request.YesPositionID,
			no:          response.Request.NoPositionID,
			quote:       *response.Quote,
		}
	}
	*out = response
	return nil
}

func (r *BuilderRFQCreateResponse) validateEcho(sent *BuilderRFQCreateRequest) error {
	if strings.TrimSpace(string(r.RFQID)) == "" {
		return errors.New("combo: missing rfq_id")
	}
	switch r.Status {
	case RFQStatusFailed, RFQStatusExpired, RFQStatusCanceled:
		if r.Quote != nil {
			return errors.New("combo: terminal RFQ response contains a quote")
		}
		return nil
	}
	if err := r.validateReady(); err != nil {
		return err
	}
	echo := r.Request
	if echo.Direction != sent.Direction || echo.Side != sent.Side || !slices.Equal(echo.LegPositionIDs, sent.LegPositionIDs) || echo.RequestedSize != sent.RequestedSize {
		return errors.New("combo: RFQ direction, side, legs or size do not match submitted request")
	}
	// The first quote is untrusted too. Derive both outcomes from the
	// submitted legs before binding the quote or signing its YES token.
	legs := make([]string, len(sent.LegPositionIDs))
	for i, id := range sent.LegPositionIDs {
		legs[i] = string(id)
	}
	expected, err := clob.DeriveComboPositionContext(legs)
	if err != nil {
		return fmt.Errorf("combo: cannot verify RFQ legs: %w", err)
	}
	condition, err := NormalizeConditionID(string(echo.ConditionID))
	if err != nil {
		return err
	}
	if string(condition) != fmt.Sprintf("0x%x", expected.ConditionID[:]) ||
		string(echo.YesPositionID) != expected.PositionIDs[0] ||
		string(echo.NoPositionID) != expected.PositionIDs[1] {
		return errors.New("combo: RFQ condition or outcome IDs do not match submitted legs")
	}
	return nil
}

func (r *BuilderRFQCreateResponse) validateReady() error {
	if r == nil || r.Status != RFQStatusAwaitingRequesterAcceptance || r.Request == nil || r.Quote == nil || r.ExpiresAt <= 0 {
		return errors.New("combo: a quote-ready RFQ with an expiration is required")
	}
	req, q := r.Request, r.Quote
	if strings.TrimSpace(string(r.RFQID)) == "" || req.RFQID != r.RFQID || strings.TrimSpace(string(q.QuoteID)) == "" {
		return errors.New("combo: invalid rfq_id or quote_id")
	}
	if req.Side != SideYes || len(req.LegPositionIDs) < 2 || len(req.LegPositionIDs) > 50 {
		return errors.New("combo: invalid RFQ side or legs")
	}
	var previous *big.Int
	for _, id := range req.LegPositionIDs {
		leg, err := parseUint256Field("leg_position_id", id, true)
		if err != nil {
			return err
		}
		if previous != nil && previous.Cmp(leg) >= 0 {
			return errors.New("combo: expected distinct sorted RFQ legs")
		}
		previous = leg
	}
	if err := validateBytes32Field("builder_code", r.BuilderCode); err != nil {
		return err
	}
	switch req.Direction {
	case DirectionBuy:
		if req.RequestedSize.Unit != RequestedSizeNotional {
			return errors.New("combo: expected BUY notional")
		}
	case DirectionSell:
		if req.RequestedSize.Unit != RequestedSizeShares {
			return errors.New("combo: expected SELL shares")
		}
		if _, err := parseUint256Field("net_receive_e6", q.NetReceiveE6, false); err != nil {
			return err
		}
	default:
		return errors.New("combo: invalid RFQ direction")
	}
	for _, field := range []struct {
		name  string
		value pmtypes.String
	}{
		{"yes_position_id", req.YesPositionID}, {"no_position_id", req.NoPositionID},
		{"blended_price_e6", q.BlendedPriceE6}, {"taker_amount_e6", q.TakerAmountE6},
	} {
		if _, err := parseUint256Field(field.name, field.value, true); err != nil {
			return err
		}
	}
	limit, err := parseUint256Field("requested_size.value_e6", req.RequestedSize.ValueE6, true)
	if err != nil {
		return err
	}
	maker, err := parseUint256Field("maker_amount_e6", q.MakerAmountE6, true)
	if err != nil {
		return err
	}
	total, err := parseUint256Field("total_required_e6", q.TotalRequiredE6, true)
	if err != nil {
		return err
	}
	// BUY pays collateral including fees. SELL offers shares. A smaller fill
	// is fine, but neither the signed offer nor the debit may exceed the cap.
	if maker.Cmp(limit) > 0 || total.Cmp(limit) > 0 || maker.Cmp(total) > 0 {
		return errors.New("combo: quote exceeds requested size or understates required balance")
	}
	return nil
}

func (r *BuilderRFQStatusResponse) validate(id string) error {
	if string(r.RFQID) != id {
		return fmt.Errorf("combo: expected rfq_id %q, got %q", id, r.RFQID)
	}
	if r.TxHash != "" {
		if err := validateBytes32Field("tx_hash", r.TxHash); err != nil {
			return err
		}
	} else if r.Status == string(RFQStatusFilled) || r.Status == string(ExecutionConfirmed) {
		return fmt.Errorf("combo: RFQ %s reached %s without tx_hash", id, r.Status)
	}
	switch RFQStatus(r.Status) {
	case RFQStatusCreated, RFQStatusCollectingQuotes, RFQStatusAwaitingRequesterAcceptance, RFQStatusAwaitingMakerConfirmation,
		RFQStatusExecuting, RFQStatusFilled, RFQStatusFailed, RFQStatusExpired, RFQStatusCanceled, RFQStatusRejected:
		return nil
	}
	switch ExecutionStatus(r.Status) {
	case ExecutionMatched, ExecutionMined, ExecutionConfirmed, ExecutionRetrying:
		return nil
	}
	return fmt.Errorf("combo: invalid RFQ status %q", r.Status)
}

// GetStatus polls a builder RFQ status via GET /v1/builder/rfq/requests/{rfqId}.
func (c *BuilderRFQClient) GetStatus(ctx context.Context, rfqID RFQID, out *BuilderRFQStatusResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	id := strings.TrimSpace(string(rfqID))
	if id == "" {
		return errors.New("combo: rfq_id is required")
	}
	var result BuilderRFQStatusResponse
	if err := c.http.GetJSON(ctx, "/v1/builder/rfq/requests/"+url.PathEscape(id), nil, polyhttp.AuthL2, &result); err != nil {
		return err
	}
	if err := result.validate(id); err != nil {
		return err
	}
	*out = result
	return nil
}

// AcceptQuote accepts a builder RFQ quote via POST /v1/builder/rfq/requests/{rfqId}/accept.
func (c *BuilderRFQClient) AcceptQuote(ctx context.Context, rfqID RFQID, req *BuilderRFQAcceptRequest, out *BuilderRFQStatusResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if req == nil {
		return errors.New("combo: accept quote request is nil")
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
	var raw []byte
	if err := c.http.PostJSON(ctx, "/v1/builder/rfq/requests/"+url.PathEscape(id)+"/accept", req, polyhttp.AuthL2, &raw); err != nil {
		return polyhttp.SubmissionError(err, ErrRFQResultUnknown)
	}
	var result BuilderRFQStatusResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("%w: %w", ErrRFQResultUnknown, err)
	}
	if err := result.validate(id); err != nil {
		return fmt.Errorf("%w: %w", ErrRFQResultUnknown, err)
	}
	*out = result
	return nil
}

// SignTakerOrder constructs and signs the Exchange V3 taker order needed to accept
// the unchanged quote returned by CreateRequest. A serialized and restored
// response lacks its local request binding and cannot be signed.
func (c *BuilderRFQClient) SignTakerOrder(quoteResp *BuilderRFQCreateResponse, opts *SignTakerOrderOptions, out *SignedOrder) error {
	if out == nil {
		return ErrNilOutput
	}
	if c.signer == nil {
		return errors.New("combo: signer is required")
	}
	if quoteResp == nil || quoteResp.binding == nil || quoteResp.Status != RFQStatusAwaitingRequesterAcceptance {
		return errors.New("combo: signing requires a quote-ready response from CreateRequest")
	}
	if err := quoteResp.validateEcho(&quoteResp.binding.sent); err != nil {
		return err
	}
	bound := quoteResp.binding
	if bound.sent.Identity != c.identity || bound.chainID != c.chainID || bound.id != quoteResp.RFQID ||
		bound.expiresAt != quoteResp.ExpiresAt || bound.builderCode != quoteResp.BuilderCode ||
		bound.condition != quoteResp.Request.ConditionID || bound.yes != quoteResp.Request.YesPositionID ||
		bound.no != quoteResp.Request.NoPositionID || bound.quote != *quoteResp.Quote {
		return errors.New("combo: signing requires an unchanged quote from CreateRequest for this wallet and chain")
	}
	if err := validateOrderIdentity(c.identity, c.signer); err != nil {
		return err
	}
	contracts, err := clob.Contracts(c.chainID)
	if err != nil {
		return fmt.Errorf("combo: resolve contracts: %w", err)
	}
	if contracts.ComboExchange == (common.Address{}) {
		return fmt.Errorf("combo: combo exchange is not configured for chain id %d", c.chainID)
	}

	orderSide := 0
	if quoteResp.Request.Direction == DirectionSell {
		orderSide = 1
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
		return errors.New("combo: session signer wrapping requires SignatureTypePoly1271")
	}
	if err := validateBytes32Field("metadata", metadata); err != nil {
		return err
	}

	now := nowFn()
	if now.UnixMilli() >= int64(quoteResp.ExpiresAt) {
		return errors.New("combo: RFQ quote expired")
	}
	salt, err := randomSalt()
	if err != nil {
		return fmt.Errorf("combo: generate salt: %w", err)
	}

	order := SignedOrder{
		Salt:          pmtypes.String(salt.String()),
		Maker:         c.identity.MakerAddress,
		Signer:        c.identity.SignerAddress,
		TokenID:       quoteResp.Request.YesPositionID,
		MakerAmount:   quoteResp.Quote.MakerAmountE6,
		TakerAmount:   quoteResp.Quote.TakerAmountE6,
		Side:          orderSide,
		SignatureType: c.identity.SignatureType,
		Timestamp:     pmtypes.String(strconv.FormatInt(now.Unix(), 10)),
		Metadata:      metadata,
		Builder:       quoteResp.BuilderCode,
	}

	if c.identity.SignatureType == clob.SignatureTypePoly1271 {
		order.Signer = c.identity.MakerAddress
		order.Signature, err = signPoly1271WithSession(c.signer, c.chainID, contracts.ComboExchange, common.HexToAddress(c.identity.MakerAddress), &order, sessionSigner)
	} else {
		typed := buildTypedData(c.chainID, contracts.ComboExchange, &order)
		order.Signature, err = polyauth.SignTypedData(c.signer, &typed)
	}
	if err != nil {
		return fmt.Errorf("combo: sign taker order: %w", err)
	}
	*out = order
	return nil
}

func (c *BuilderRFQClient) writeHeaders(_ context.Context, dst http.Header, method, path string, payload []byte, _ polyhttp.AuthLevel, _ *int64) error {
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

	ts := time.Now().Unix()
	tsStr := strconv.FormatInt(ts, 10)
	if requiresBuilderHeaders {
		if err := polyauth.WriteBuilderHeaders(dst, c.builder.APIKey, c.builder.Secret, c.builder.Passphrase, ts, method, path, payload); err != nil {
			return fmt.Errorf("combo: sign builder gateway headers: %w", err)
		}
	}

	l2Sig, err := clob.BuildHMACSignature(c.credentials.Secret, ts, method, path, payload)
	if err != nil {
		return fmt.Errorf("combo: sign L2 headers: %w", err)
	}
	dst.Set("POLY_ADDRESS", c.authAddress)
	dst.Set("POLY_API_KEY", c.credentials.Key)
	dst.Set("POLY_PASSPHRASE", c.credentials.Passphrase)
	dst.Set("POLY_TIMESTAMP", tsStr)
	dst.Set("POLY_SIGNATURE", l2Sig)
	return nil
}

// WaitForComboFill polls an already accepted RFQ without resubmitting it.
// A zero interval selects one second. Use a context deadline to override the
// default 30-second timeout. Inspect out.Status for the terminal business result.
// On timeout, out retains the last successful read, if any.
func (c *BuilderRFQClient) WaitForComboFill(ctx context.Context, id RFQID, interval time.Duration, out *BuilderRFQStatusResponse) error {
	if out == nil {
		return ErrNilOutput
	}
	if interval < 0 {
		return errors.New("combo: negative polling interval")
	}
	if interval == 0 {
		interval = time.Second
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	id = RFQID(strings.TrimSpace(string(id)))
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var result BuilderRFQStatusResponse
		if err := c.GetStatus(ctx, id, &result); err != nil {
			return err
		}
		*out = result
		switch result.Status {
		case string(RFQStatusFilled), string(ExecutionConfirmed):
			return nil
		case string(RFQStatusFailed), string(RFQStatusExpired), string(RFQStatusCanceled), string(RFQStatusRejected):
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
