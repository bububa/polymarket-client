// Package submission carries a deadline for handing a retry to the transport.
package submission

import (
	"context"
	"errors"
	"time"
)

type deadlineKey struct{}

// ErrDeadline means the retry ran out of time before being submitted.
var ErrDeadline = errors.New("perps: retry submission deadline reached")

// WithDeadline sets the submission deadline without limiting the ACK wait.
func WithDeadline(ctx context.Context, deadline time.Time) context.Context {
	return context.WithValue(ctx, deadlineKey{}, deadline)
}

// BeforeSend checks the caller and submission deadlines at the transport boundary.
func BeforeSend(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Value(deadlineKey{}).(time.Time); ok && !time.Now().Before(deadline) {
		return ErrDeadline
	}
	return nil
}

// Waiting bounds a pre-submission wait, such as signing or acquiring a WS slot.
func Waiting(ctx context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Value(deadlineKey{}).(time.Time); ok {
		return context.WithDeadlineCause(ctx, deadline, ErrDeadline)
	}
	return ctx, func() {}
}
