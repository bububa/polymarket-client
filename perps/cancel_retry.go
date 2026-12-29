package perps

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/bububa/polymarket-client/perps/internal/submission"
)

// CancelRetryOptions configures signing and retries for CancelOrdersWithRetry.
type CancelRetryOptions struct {
	TradeOptions
	// MaxAttempts includes the initial submission. Zero uses four; one disables retries.
	MaxAttempts int
	// MaxElapsed bounds when retries may be submitted, including signing and
	// transport queueing. Zero uses two seconds. It does not limit ACK waiting.
	MaxElapsed time.Duration
}

// CancelRetryError reports a failed follow-up attempt. Results retain the last
// received outcome for each original request row. Results at PendingIndexes
// describe earlier rejections and do not establish the outcome of the retry.
type CancelRetryError struct {
	Results        []TradeResult
	PendingIndexes []int
	Err            error
}

func (e *CancelRetryError) Error() string { return "perps: retry cancellation: " + e.Err.Error() }

func (e *CancelRetryError) Unwrap() error { return e.Err }

// CancelOrdersWithRetry submits CancelOrders or CancelOrdersByClientID using
// a client's SubmitTrade method. Only identified order_in_flight rejections
// are signed again. Successful and terminal results keep their original order.
// If the retry budget runs out, out retains the final order_in_flight results.
// On error, out is untouched; a CancelRetryError retains any earlier results.
func CancelOrdersWithRetry(
	ctx context.Context,
	submit func(context.Context, *SignedTrade, *TradeReceipt) error,
	command TradeCommand,
	options *CancelRetryOptions,
	out *TradeReceipt,
) error {
	if out == nil {
		return ErrNilOutput
	}
	if submit == nil || options == nil || options.Signer == nil {
		return errors.New("perps: cancellation submitter and proxy signer are required")
	}
	cfg := *options
	if cfg.MaxAttempts < 0 || cfg.MaxElapsed < 0 {
		return errors.New("perps: cancellation retry limits cannot be negative")
	}
	if cfg.MaxAttempts == 0 {
		cfg.MaxAttempts = 4
	}
	if cfg.MaxElapsed == 0 {
		cfg.MaxElapsed = 2 * time.Second
	}
	switch ids := command.(type) {
	case CancelOrders:
		return retryCancelOrders(ctx, submit, ids, &cfg, out)
	case CancelOrdersByClientID:
		return retryCancelOrders(ctx, submit, ids, &cfg, out)
	default:
		return errors.New("perps: cancellation retry requires CancelOrders or CancelOrdersByClientID")
	}
}

func retryCancelOrders[ID string | uint64, Command interface {
	~[]ID
	TradeCommand
}](
	ctx context.Context,
	submit func(context.Context, *SignedTrade, *TradeReceipt) error,
	ids Command,
	options *CancelRetryOptions,
	out *TradeReceipt,
) error {
	ids = slices.Clone(ids)
	batch := slices.Clone(ids)
	pending := make([]int, len(ids))
	for i := range pending {
		pending[i] = i
	}
	results := make([]TradeResult, len(ids))

	deadline := time.Now().Add(options.MaxElapsed)
	if exp := time.UnixMilli(options.ExpiresAt); options.ExpiresAt != 0 && exp.Before(deadline) {
		deadline = exp
	}
	retryCtx := submission.WithDeadline(ctx, deadline)
	delay := 100 * time.Millisecond
	const maxDelay = time.Second
	for attempt := 1; ; attempt++ {
		attemptCtx := ctx
		if attempt > 1 {
			attemptCtx = retryCtx
		}
		receipt, err := submitCancelBatch(attemptCtx, submit, batch, &options.TradeOptions, len(pending))
		if err != nil {
			if attempt == 1 {
				return err
			}
			if errors.Is(err, submission.ErrDeadline) && !errors.Is(err, ErrTradeResultUnknown) {
				break
			}
			return &CancelRetryError{Results: results, PendingIndexes: pending, Err: err}
		}
		retry := pending[:0]
		for i, result := range receipt.Results {
			index := pending[i]
			results[index] = result
			if result.Status == "err" && result.Error == "order_in_flight" &&
				(result.OrderID != nil || result.ClientOrderID != "") && !result.OutcomeUnknown {
				retry = append(retry, index)
			}
		}
		pending = retry
		if len(pending) == 0 || attempt >= options.MaxAttempts {
			break
		}
		wait := min(delay+rand.N(delay), maxDelay)
		if !time.Now().Add(wait).Before(deadline) {
			break
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return &CancelRetryError{Results: results, PendingIndexes: pending, Err: ctx.Err()}
		case <-timer.C:
		}
		if !time.Now().Before(deadline) {
			break
		}
		delay = min(2*delay, maxDelay)
		batch = batch[:0]
		for _, index := range pending {
			batch = append(batch, ids[index])
		}
	}
	*out = TradeReceipt{Results: results}
	return nil
}

func submitCancelBatch(
	ctx context.Context,
	submit func(context.Context, *SignedTrade, *TradeReceipt) error,
	command TradeCommand,
	options *TradeOptions,
	expected int,
) (TradeReceipt, error) {
	if err := submission.BeforeSend(ctx); err != nil {
		return TradeReceipt{}, err
	}
	signCtx, cancel := submission.Waiting(ctx)
	trade, err := PrepareTrade(signCtx, command, options)
	cancel()
	if deadlineErr := submission.BeforeSend(ctx); deadlineErr != nil {
		return TradeReceipt{}, deadlineErr
	}
	if err != nil {
		return TradeReceipt{}, err
	}
	var receipt TradeReceipt
	if err := submit(ctx, trade, &receipt); err != nil {
		return TradeReceipt{}, err
	}
	if len(receipt.Results) != expected {
		return TradeReceipt{}, fmt.Errorf("%w: got %d acknowledgements for %d cancellations",
			ErrTradeResultUnknown, len(receipt.Results), expected)
	}
	return receipt, nil
}
