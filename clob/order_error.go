package clob

import "strings"

// OrderResponseErrorCode classifies a placement receipt locally. HTTP errors
// have their own APIError.Code and do not produce a placement receipt.
type OrderResponseErrorCode string

const (
	OrderErrorNone           OrderResponseErrorCode = ""
	OrderErrorUnmatched      OrderResponseErrorCode = "unmatched"
	OrderErrorMarketNotReady OrderResponseErrorCode = "market_not_ready"
	// OrderErrorInsufficientBalance covers both balance and allowance failures.
	// The venue reports them together. The code string follows the Python SDK.
	OrderErrorInsufficientBalance OrderResponseErrorCode = "not_enough_balance"
	OrderErrorInvalidNonce        OrderResponseErrorCode = "invalid_nonce"
	OrderErrorInvalidExpiration   OrderResponseErrorCode = "invalid_expiration"
	OrderErrorPostOnlyWouldCross  OrderResponseErrorCode = "post_only_would_cross"
	OrderErrorPostOnlyMode        OrderResponseErrorCode = "post_only_mode"
	OrderErrorFOKNotFilled        OrderResponseErrorCode = "fok_not_filled"
	OrderErrorFAKNotFilled        OrderResponseErrorCode = "fak_not_filled"
	OrderErrorCanceled            OrderResponseErrorCode = "canceled"
	OrderErrorUnknown             OrderResponseErrorCode = "unknown"
)

// ErrorCode returns OrderErrorNone for an accepted order, or the inferred
// rejection reason. Check the submission error first. A nil or unrecognized
// receipt returns OrderErrorUnknown. The original status and message are unchanged.
func (r *PostOrderResponse) ErrorCode() OrderResponseErrorCode {
	if r == nil {
		return OrderErrorUnknown
	}
	if r.IsAccepted() {
		return OrderErrorNone
	}

	// Both official SDKs prioritize unmatched over the message, but prefer
	// a specific message over the generic canceled status.
	status := strings.ToLower(strings.TrimSpace(r.Status))
	if status == OrderPostStatusUnmatched {
		return OrderErrorUnmatched
	}
	message := r.ErrorMsg
	switch message {
	case "the market is not yet ready to process new orders":
		return OrderErrorMarketNotReady
	case "invalid nonce":
		return OrderErrorInvalidNonce
	case "invalid expiration":
		return OrderErrorInvalidExpiration
	case "invalid post-only order: order crosses book":
		return OrderErrorPostOnlyWouldCross
	case "post-only mode: only post-only orders and cancels are allowed":
		return OrderErrorPostOnlyMode
	case "order couldn't be fully filled. FOK orders are fully filled or killed.":
		return OrderErrorFOKNotFilled
	case "no orders found to match with FAK order. FAK orders are partially filled or killed if no match is found.":
		return OrderErrorFAKNotFilled
	}
	if strings.Contains(message, "not enough balance / allowance") {
		return OrderErrorInsufficientBalance
	}
	if status == OrderPostStatusCanceled {
		return OrderErrorCanceled
	}
	return OrderErrorUnknown
}
