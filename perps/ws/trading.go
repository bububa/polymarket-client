package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/perps"
	"github.com/bububa/polymarket-client/perps/internal/submission"
)

// SubmitTrade sends a prepared Perps operation once and waits for the ACK.
// Its order and fill events are delivered independently on Events. Reconnect
// restores subscriptions; trade commands are never replayed.
func (c *Client) SubmitTrade(ctx context.Context, trade *perps.SignedTrade, out *perps.TradeReceipt) error {
	if out == nil {
		return perps.ErrNilOutput
	}
	if err := trade.Validate(); err != nil {
		return err
	}
	if c.credentials != nil {
		if err := c.credentials.Validate(); err != nil {
			return err
		}
		if !strings.EqualFold(c.credentials.Proxy, trade.Proxy().Hex()) {
			return perps.ErrCredentialMismatch
		}
	}
	body, err := trade.WebSocketPayload()
	if err != nil {
		return err
	}
	c.mu.Lock()
	socket := c.socket
	c.mu.Unlock()
	if socket == nil || socket.ctx.Err() != nil {
		if c.ctx.Err() != nil {
			return ErrClosed
		}
		return ErrNotConnected
	}
	return c.submitTrade(ctx, socket, trade, body, out)
}

func (c *Client) submitTrade(
	ctx context.Context, socket *connection, trade *perps.SignedTrade, body []byte, out *perps.TradeReceipt,
) error {
	waitCtx, cancelWait := submission.Waiting(ctx)
	release, err := socket.reserveTradeSlot(waitCtx, trade.IsCancelAll())
	cause := context.Cause(waitCtx)
	cancelWait()
	if err != nil {
		if errors.Is(cause, submission.ErrDeadline) {
			return cause
		}
		return err
	}
	if err := submission.BeforeSend(ctx); err != nil {
		release()
		return err
	}
	if err := trade.Validate(); err != nil {
		release()
		return err
	}
	frame := tradePost{body: body}
	data, attempted, err := socket.exchange(ctx, "trade", c.ackTimeout, &frame.id, &frame, release)
	if err != nil {
		if attempted {
			return fmt.Errorf("%w: %w", perps.ErrTradeResultUnknown, err)
		}
		return err
	}
	var receipt perps.TradeReceipt
	if err := trade.DecodeReceipt(data, &receipt); err != nil {
		if rejection, ok := errors.AsType[*perps.TradeRejection](err); ok && socket.secret != "" {
			redacted := *rejection
			redacted.Code = socket.redact(redacted.Code)
			redacted.Ref = socket.redact(redacted.Ref)
			if errors.Is(err, perps.ErrTradeResultUnknown) {
				return fmt.Errorf("%w: %w", perps.ErrTradeResultUnknown, &redacted)
			}
			return &redacted
		}
		return socket.redactError(err)
	}
	if socket.secret != "" {
		for i := range receipt.Results {
			receipt.Results[i].Error = socket.redact(receipt.Results[i].Error)
			receipt.Results[i].Ref = socket.redact(receipt.Results[i].Ref)
		}
	}
	*out = receipt
	return nil
}

// The smaller ordinary pool leaves one of the gateway's slots for cancel-all.
func (s *connection) reserveTradeSlot(ctx context.Context, cancelAll bool) (func(), error) {
	if !cancelAll {
		if err := s.acquireTradeSlot(ctx, s.ordinaryTrades); err != nil {
			return nil, err
		}
	}
	if err := s.acquireTradeSlot(ctx, s.trades); err != nil {
		if !cancelAll {
			<-s.ordinaryTrades
		}
		return nil, err
	}
	return func() {
		<-s.trades
		if !cancelAll {
			<-s.ordinaryTrades
		}
	}, nil
}

func (s *connection) acquireTradeSlot(ctx context.Context, slots chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return ErrNotConnected
	case slots <- struct{}{}:
		return nil
	}
}

type tradePost struct {
	id   uint64
	body json.RawMessage
}

func (p *tradePost) MarshalJSON() ([]byte, error) {
	// SignedTrade supplies a complete JSON object. Preserve its fields verbatim
	// while adding the WS request header.
	dst := strconv.AppendUint([]byte(`{"req":"post","id":`), p.id, 10)
	dst = append(dst, ',')
	return append(dst, p.body[1:]...), nil
}
