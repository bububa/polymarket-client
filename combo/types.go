package combo

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bububa/polymarket-client/clob"
	pmtypes "github.com/bububa/polymarket-client/shared"
)

// Decimal is the shared exact decimal JSON type.
type Decimal = pmtypes.Decimal

const (
	DefaultHost = "https://combos-rfq-api.polymarket.com"
	ZeroBytes32 = clob.ZeroBytes32
)

type RFQID string
type QuoteID string
type RequestorPublicID string
type ComboConditionID string

type Direction string

const (
	DirectionBuy  Direction = "BUY"
	DirectionSell Direction = "SELL"
)

type Side string

const (
	SideYes Side = "YES"
	SideNo  Side = "NO"
)

type RFQStatus string

const (
	RFQStatusCreated                     RFQStatus = "CREATED"
	RFQStatusCollectingQuotes            RFQStatus = "COLLECTING_QUOTES"
	RFQStatusAwaitingRequesterAcceptance RFQStatus = "AWAITING_REQUESTER_ACCEPTANCE"
	RFQStatusAwaitingMakerConfirmation   RFQStatus = "AWAITING_MAKER_CONFIRMATION"
	RFQStatusExecuting                   RFQStatus = "EXECUTING"
	RFQStatusFilled                      RFQStatus = "FILLED"
	RFQStatusFailed                      RFQStatus = "FAILED"
	RFQStatusExpired                     RFQStatus = "EXPIRED"
	RFQStatusCanceled                    RFQStatus = "CANCELED"
	RFQStatusRejected                    RFQStatus = "REJECTED"
)

type RequestedSizeUnit string

const (
	RequestedSizeNotional RequestedSizeUnit = "notional"
	RequestedSizeShares   RequestedSizeUnit = "shares"
)

type ConfirmationDecision string

const (
	ConfirmationConfirm  ConfirmationDecision = "CONFIRM"
	ConfirmationDecline  ConfirmationDecision = "DECLINE"
	ConfirmationTimedOut ConfirmationDecision = "TIMED_OUT"
)

type ExecutionStatus string

const (
	ExecutionMatched   ExecutionStatus = "MATCHED"
	ExecutionMined     ExecutionStatus = "MINED"
	ExecutionConfirmed ExecutionStatus = "CONFIRMED"
	ExecutionRetrying  ExecutionStatus = "RETRYING"
	ExecutionFailed    ExecutionStatus = "FAILED"
)

func (s ExecutionStatus) Terminal() bool { return s == ExecutionConfirmed || s == ExecutionFailed }

type QuoteSource string

const (
	QuoteSourceCollateral QuoteSource = "collateral"
	QuoteSourceInventory  QuoteSource = "inventory"
)

type Identity struct {
	SignerAddress string             `json:"signer_address"`
	MakerAddress  string             `json:"maker_address"`
	SignatureType clob.SignatureType `json:"signature_type"`
}

type MarketParams struct {
	Limit   int
	Cursor  string
	Exclude []string
}

type MarketPage struct {
	Markets    []Market       `json:"markets"`
	NextCursor pmtypes.String `json:"next_cursor"`
}

type Market struct {
	ID          pmtypes.String  `json:"id"`
	ConditionID string          `json:"condition_id"`
	Slug        string          `json:"slug"`
	Title       string          `json:"title"`
	Yes         MarketOutcome   `json:"yes"`
	No          MarketOutcome   `json:"no"`
	Image       string          `json:"image"`
	Volume      pmtypes.Float64 `json:"volume"`
	Tags        []string        `json:"tags"`
	Pending     bool            `json:"pending,omitempty"`
}

type MarketOutcome struct {
	Label      string
	PositionID pmtypes.String
	Price      pmtypes.String
}

func (m *Market) UnmarshalJSON(data []byte) error {
	var wire struct {
		ID            pmtypes.String   `json:"id"`
		ConditionID   string           `json:"condition_id"`
		PositionIDs   []pmtypes.String `json:"position_ids"`
		Slug          string           `json:"slug"`
		Title         string           `json:"title"`
		Outcomes      []string         `json:"outcomes"`
		OutcomePrices []pmtypes.String `json:"outcome_prices"`
		Image         string           `json:"image"`
		Volume        pmtypes.Float64  `json:"volume"`
		Tags          []string         `json:"tags"`
		Pending       bool             `json:"pending"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if len(wire.Outcomes) != 2 || len(wire.PositionIDs) != 2 || len(wire.OutcomePrices) != 2 {
		return fmt.Errorf("combo: market %s is not binary", wire.ID)
	}
	*m = Market{
		ID: wire.ID, ConditionID: wire.ConditionID, Slug: wire.Slug, Title: wire.Title,
		Yes:   MarketOutcome{Label: wire.Outcomes[0], PositionID: wire.PositionIDs[0], Price: wire.OutcomePrices[0]},
		No:    MarketOutcome{Label: wire.Outcomes[1], PositionID: wire.PositionIDs[1], Price: wire.OutcomePrices[1]},
		Image: wire.Image, Volume: wire.Volume, Tags: wire.Tags, Pending: wire.Pending,
	}
	return nil
}

type RequestedSize struct {
	Unit    RequestedSizeUnit `json:"unit"`
	ValueE6 pmtypes.String    `json:"value_e6"`
}

type QuoteRequest struct {
	RFQID              RFQID             `json:"rfq_id"`
	RequestorPublicID  RequestorPublicID `json:"requestor_public_id"`
	LegPositionIDs     []pmtypes.String  `json:"leg_position_ids"`
	ConditionID        ComboConditionID  `json:"condition_id"`
	YesPositionID      pmtypes.String    `json:"yes_position_id"`
	NoPositionID       pmtypes.String    `json:"no_position_id"`
	Direction          Direction         `json:"direction"`
	Side               Side              `json:"side"`
	RequestedSize      RequestedSize     `json:"requested_size"`
	SubmissionDeadline pmtypes.Int64     `json:"submission_deadline"`
}

type SignedOrder struct {
	Salt          pmtypes.String     `json:"salt"`
	Maker         string             `json:"maker"`
	Signer        string             `json:"signer"`
	TokenID       pmtypes.String     `json:"tokenId"`
	MakerAmount   pmtypes.String     `json:"makerAmount"`
	TakerAmount   pmtypes.String     `json:"takerAmount"`
	Side          int                `json:"side"`
	SignatureType clob.SignatureType `json:"signatureType"`
	Timestamp     pmtypes.String     `json:"timestamp"`
	Expiration    pmtypes.String     `json:"expiration,omitempty"`
	Metadata      string             `json:"metadata,omitempty"`
	Builder       string             `json:"builder,omitempty"`
	Signature     string             `json:"signature"`
}

type SubmitQuoteRequest struct {
	QuoteID QuoteID `json:"quote_id"`
	RFQID   RFQID   `json:"rfq_id"`
	Identity
	PriceE6     pmtypes.String `json:"price_e6"`
	SizeE6      pmtypes.String `json:"size_e6"`
	ValidUntil  int64          `json:"valid_until,omitempty"`
	SignedOrder SignedOrder    `json:"signed_order"`
}

// Quote represents a stored maker quote returned inside an ExecutionHandoff.
type Quote struct {
	QuoteID     QuoteID `json:"quote_id"`
	RFQID       RFQID   `json:"rfq_id"`
	AuthAddress string  `json:"auth_address,omitempty"`
	Identity
	PriceE6     pmtypes.String `json:"price_e6"`
	SizeE6      pmtypes.String `json:"size_e6"`
	ValidUntil  pmtypes.Int64  `json:"valid_until,omitempty"`
	SignedOrder SignedOrder    `json:"signed_order"`
	ReceivedAt  pmtypes.Int64  `json:"received_at,omitempty"`
}

type CancelQuoteRequest struct {
	RFQID   RFQID   `json:"rfq_id"`
	QuoteID QuoteID `json:"quote_id"`
	Identity
}

type LastLookRequest struct {
	RFQID   RFQID   `json:"rfq_id"`
	QuoteID QuoteID `json:"quote_id"`
	Identity
	Decision ConfirmationDecision `json:"decision"`
}

// RFQRequest is the RFQ request as stored by the combinatorial RFQ engine.
type RFQRequest struct {
	RFQID             RFQID              `json:"rfq_id"`
	AuthAddress       string             `json:"auth_address,omitempty"`
	SignerAddress     string             `json:"signer_address,omitempty"`
	MakerAddress      string             `json:"maker_address,omitempty"`
	SignatureType     clob.SignatureType `json:"signature_type,omitempty"`
	RequestorPublicID RequestorPublicID  `json:"requestor_public_id,omitempty"`
	LegPositionIDs    []pmtypes.String   `json:"leg_position_ids"`
	ConditionID       ComboConditionID   `json:"condition_id,omitempty"`
	YesPositionID     pmtypes.String     `json:"yes_position_id,omitempty"`
	NoPositionID      pmtypes.String     `json:"no_position_id,omitempty"`
	Direction         Direction          `json:"direction"`
	Side              Side               `json:"side"`
	RequestedSize     *RequestedSize     `json:"requested_size,omitempty"`
	CreatedAt         pmtypes.Int64      `json:"created_at,omitempty"`
}

// FillAllocation describes the accepted fill size and price for one maker quote.
type FillAllocation struct {
	MakerQuoteID  QuoteID        `json:"maker_quote_id"`
	SignerAddress string         `json:"signer_address"`
	MakerAddress  string         `json:"maker_address"`
	SizeE6        pmtypes.String `json:"size_e6"`
	PriceE6       pmtypes.String `json:"price_e6"`
	ReceivedAt    pmtypes.Int64  `json:"received_at,omitempty"`
}

// FillBundle is the selected executable bundle of maker allocations.
type FillBundle struct {
	RequestedSharesE6   pmtypes.String   `json:"requested_shares_e6"`
	RequestedNotionalE6 pmtypes.String   `json:"requested_notional_e6,omitempty"`
	BlendedPriceE6      pmtypes.String   `json:"blended_price_e6"`
	Allocations         []FillAllocation `json:"allocations"`
}

// MakerConfirmationSnapshot records one maker's last-look confirmation status.
type MakerConfirmationSnapshot struct {
	QuoteID       QuoteID              `json:"quote_id"`
	SignerAddress string               `json:"signer_address"`
	MakerAddress  string               `json:"maker_address"`
	Decision      ConfirmationDecision `json:"decision,omitempty"`
	Reason        string               `json:"reason,omitempty"`
	RespondedAt   pmtypes.Int64        `json:"responded_at,omitempty"`
}

// RFQSnapshot is a point-in-time view of an RFQ and its competition/confirmation windows.
type RFQSnapshot struct {
	Request               RFQRequest                  `json:"request"`
	Status                RFQStatus                   `json:"status"`
	CompetitionStartedAt  pmtypes.Int64               `json:"competition_started_at,omitempty"`
	CompetitionEndsAt     pmtypes.Int64               `json:"competition_ends_at,omitempty"`
	ConfirmationStartedAt pmtypes.Int64               `json:"confirmation_started_at,omitempty"`
	ConfirmationEndsAt    pmtypes.Int64               `json:"confirmation_ends_at,omitempty"`
	QuoteID               QuoteID                     `json:"quote_id,omitempty"`
	Bundle                *FillBundle                 `json:"bundle,omitempty"`
	MakerConfirmations    []MakerConfirmationSnapshot `json:"maker_confirmations,omitempty"`
}

// RequesterAcceptance records the requester's signed acceptance of a selected quote.
type RequesterAcceptance struct {
	RFQID         RFQID              `json:"rfq_id"`
	QuoteID       QuoteID            `json:"quote_id"`
	AuthAddress   string             `json:"auth_address,omitempty"`
	SignerAddress string             `json:"signer_address,omitempty"`
	MakerAddress  string             `json:"maker_address,omitempty"`
	SignatureType clob.SignatureType `json:"signature_type,omitempty"`
	SignedOrder   SignedOrder        `json:"signed_order"`
	AcceptedAt    pmtypes.Int64      `json:"accepted_at,omitempty"`
}

// WalletAssetDelta describes a reserved asset balance delta for onchain execution.
type WalletAssetDelta struct {
	Asset   string         `json:"asset"`
	AssetID string         `json:"asset_id"`
	Amount  pmtypes.String `json:"amount"`
}

// WalletReservation describes a wallet balance reservation for execution.
type WalletReservation struct {
	ActionID    string             `json:"action_id"`
	User        string             `json:"user"`
	WalletNonce pmtypes.Int64      `json:"wallet_nonce"`
	Deltas      []WalletAssetDelta `json:"deltas"`
}

// ExecutionHandoff is produced when a confirmed RFQ is ready for onchain execution.
type ExecutionHandoff struct {
	ExecutionID         string              `json:"execution_id"`
	Request             RFQRequest          `json:"request"`
	QuoteID             QuoteID             `json:"quote_id"`
	Bundle              FillBundle          `json:"bundle"`
	RequesterAcceptance RequesterAcceptance `json:"requester_acceptance"`
	MakerQuotes         []Quote             `json:"maker_quotes"`
	Reservations        []WalletReservation `json:"reservations,omitempty"`
	ReadyAt             pmtypes.Int64       `json:"ready_at,omitempty"`
}

// MakerConfirmationResult is returned by POST /v1/maker/confirmations.
type MakerConfirmationResult struct {
	Snapshot  *RFQSnapshot      `json:"snapshot,omitempty"`
	Execution *ExecutionHandoff `json:"execution,omitempty"`
}

func NormalizeConditionID(value string) (ComboConditionID, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	if len(v) == 66 && strings.HasPrefix(v, "0x03") && (strings.HasSuffix(v, "00") || strings.HasSuffix(v, "01")) {
		v = v[:64]
	}
	if len(v) != 64 || !strings.HasPrefix(v, "0x03") {
		return "", fmt.Errorf("combo: invalid condition id %q", value)
	}
	for _, ch := range v[2:] {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return "", fmt.Errorf("combo: invalid condition id %q", value)
		}
	}
	return ComboConditionID(v), nil
}
