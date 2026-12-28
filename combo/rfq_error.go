package combo

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/bububa/polymarket-client/internal/polyhttp"
)

// ErrRemoteBuilderSigning identifies a failed callback or invalid returned
// headers. The client has not submitted this request to the gateway.
var ErrRemoteBuilderSigning = errors.New("combo: remote builder signing failed")

// RFQValidationError identifies a received but unusable quote. The ID is
// supplied by the gateway and can be used for reconciliation, never signing.
type RFQValidationError struct {
	RFQID RFQID
	Field string
	Err   error
}

func (e *RFQValidationError) Error() string {
	return fmt.Sprintf("combo: invalid RFQ %q field %s: %v", e.RFQID, e.Field, e.Err)
}

func (e *RFQValidationError) Unwrap() error { return e.Err }

func (r *BuilderRFQCreateResponse) invalid(field string, err error) error {
	return &RFQValidationError{RFQID: r.RFQID, Field: field, Err: err}
}

// RFQFailureReason is a derived SDK category. The zero value means no known
// failure. Consult the original status and error for the gateway details.
type RFQFailureReason string

const (
	RFQNoQuotes                RFQFailureReason = "NO_QUOTES"
	RFQSizeTooLarge            RFQFailureReason = "SIZE_TOO_LARGE"
	RFQMakerDeclined           RFQFailureReason = "MAKER_DECLINED"
	RFQAcceptanceWindowExpired RFQFailureReason = "ACCEPTANCE_WINDOW_EXPIRED"
	RFQExecutionFailed         RFQFailureReason = "EXECUTION_FAILED"
)

func rfqReason(code string) RFQFailureReason {
	switch code {
	case "EXPIRED_RFQ", "ACCEPTANCE_WINDOW_EXPIRED":
		return RFQAcceptanceWindowExpired
	case "MAKER_DECLINED", "EXECUTION_FAILED", "NO_QUOTES", "SIZE_TOO_LARGE":
		return RFQFailureReason(code)
	}
	return ""
}

// FailureReason classifies a terminal quote request without changing Error.
func (r *BuilderRFQCreateResponse) FailureReason() RFQFailureReason {
	if r == nil || r.Error == nil {
		return ""
	}
	switch r.Status {
	case RFQStatusFailed, RFQStatusExpired, RFQStatusCanceled, RFQStatusRejected:
		return rfqReason(r.Error.Code)
	}
	return ""
}

// FailureReason classifies a terminal acceptance or execution failure.
// AWAITING_MAKER_CONFIRMATION and other pending statuses have no reason.
func (r *BuilderRFQStatusResponse) FailureReason() RFQFailureReason {
	if r == nil {
		return ""
	}
	switch RFQStatus(r.Status) {
	case RFQStatusExpired:
		return RFQAcceptanceWindowExpired
	case RFQStatusFailed, RFQStatusCanceled, RFQStatusRejected:
		if r.Error != nil {
			if reason := rfqReason(r.Error.Code); reason != "" {
				return reason
			}
		}
		return RFQExecutionFailed
	}
	return ""
}

// RFQFailureReasonFromError extracts recognized gateway codes from HTTP errors.
// Local signing errors and ambiguous submissions have no business result.
func RFQFailureReasonFromError(err error) RFQFailureReason {
	code, _ := rfqHTTPCode(err)
	return rfqReason(code)
}

// RFQRejectionCode classifies gateway request rejections separately from
// terminal execution outcomes. The empty value means no HTTP rejection.
type RFQRejectionCode string

const (
	RFQRejectionInvalidJSON                          RFQRejectionCode = "INVALID_JSON"
	RFQRejectionInvalidMessage                       RFQRejectionCode = "INVALID_MESSAGE"
	RFQRejectionInvalidRole                          RFQRejectionCode = "INVALID_ROLE"
	RFQRejectionUnauthorizedRole                     RFQRejectionCode = "UNAUTHORIZED_ROLE"
	RFQRejectionUnauthenticated                      RFQRejectionCode = "UNAUTHENTICATED"
	RFQRejectionAddressMismatch                      RFQRejectionCode = "ADDRESS_MISMATCH"
	RFQRejectionInvalidRFQ                           RFQRejectionCode = "INVALID_RFQ"
	RFQRejectionContradictoryLegs                    RFQRejectionCode = "CONTRADICTORY_LEGS"
	RFQRejectionLegMetadataUnavailable               RFQRejectionCode = "LEG_METADATA_UNAVAILABLE"
	RFQRejectionInvalidAcceptance                    RFQRejectionCode = "INVALID_ACCEPTANCE"
	RFQRejectionInvalidQuote                         RFQRejectionCode = "INVALID_QUOTE"
	RFQRejectionInvalidSignature                     RFQRejectionCode = "INVALID_SIGNATURE"
	RFQRejectionInvalidIdentity                      RFQRejectionCode = "INVALID_IDENTITY"
	RFQRejectionUnknownRFQ                           RFQRejectionCode = "UNKNOWN_RFQ"
	RFQRejectionExpiredRFQ                           RFQRejectionCode = "EXPIRED_RFQ"
	RFQRejectionInvalidRFQState                      RFQRejectionCode = "INVALID_RFQ_STATE"
	RFQRejectionQuoteMismatch                        RFQRejectionCode = "QUOTE_MISMATCH"
	RFQRejectionSubmissionWindowClosed               RFQRejectionCode = "SUBMISSION_WINDOW_CLOSED"
	RFQRejectionServiceUnavailable                   RFQRejectionCode = "SERVICE_UNAVAILABLE"
	RFQRejectionPreExecutionBalanceReservationFailed RFQRejectionCode = "PRE_EXECUTION_BALANCE_RESERVATION_FAILED"
	RFQRejectionBalanceValidationFailed              RFQRejectionCode = "BALANCE_VALIDATION_FAILED"
	RFQRejectionAllowanceValidationFailed            RFQRejectionCode = "ALLOWANCE_VALIDATION_FAILED"
	RFQRejectionTradeSubmissionFailed                RFQRejectionCode = "TRADE_SUBMISSION_FAILED"
	RFQRejectionRequestFailed                        RFQRejectionCode = "REQUEST_FAILED"
)

// RFQRejectionCodeFromError preserves the original APIError for callers.
// Unknown gateway codes map to REQUEST_FAILED, as in the unified SDK.
func RFQRejectionCodeFromError(err error) RFQRejectionCode {
	raw, ok := rfqHTTPCode(err)
	if !ok {
		return ""
	}
	code := RFQRejectionCode(raw)
	switch code {
	case RFQRejectionInvalidJSON, RFQRejectionInvalidMessage,
		RFQRejectionInvalidRole, RFQRejectionUnauthorizedRole,
		RFQRejectionUnauthenticated, RFQRejectionAddressMismatch,
		RFQRejectionInvalidRFQ, RFQRejectionContradictoryLegs,
		RFQRejectionLegMetadataUnavailable, RFQRejectionInvalidAcceptance,
		RFQRejectionInvalidQuote, RFQRejectionInvalidSignature,
		RFQRejectionInvalidIdentity, RFQRejectionUnknownRFQ,
		RFQRejectionExpiredRFQ, RFQRejectionInvalidRFQState,
		RFQRejectionQuoteMismatch, RFQRejectionSubmissionWindowClosed,
		RFQRejectionServiceUnavailable, RFQRejectionPreExecutionBalanceReservationFailed,
		RFQRejectionBalanceValidationFailed, RFQRejectionAllowanceValidationFailed,
		RFQRejectionTradeSubmissionFailed, RFQRejectionRequestFailed:
		return code
	default:
		return RFQRejectionRequestFailed
	}
}

func rfqHTTPCode(err error) (string, bool) {
	var api *polyhttp.APIError
	if errors.Is(err, ErrRFQResultUnknown) || errors.Is(err, ErrRemoteBuilderSigning) || !errors.As(err, &api) || api == nil {
		return "", false
	}
	if api.Code != "" {
		return api.Code, true
	}
	var body struct {
		Error *BuilderRFQError `json:"error"`
	}
	if json.Unmarshal(api.Body, &body) == nil && body.Error != nil {
		return body.Error.Code, true
	}
	return "", true
}
