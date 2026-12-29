package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/perps"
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
	body, err := trade.MarshalJSON()
	if err != nil {
		return err
	}
	if err := c.lockSubscriptions(ctx); err != nil {
		return err
	}
	defer c.unlockSubscriptions()
	if err := trade.Validate(); err != nil {
		return err
	}

	c.mu.Lock()
	socket := c.socket
	c.mu.Unlock()
	if socket == nil || socket.ctx.Err() != nil {
		return ErrNotConnected
	}
	frame := tradePost{body: body}
	data, attempted, err := socket.exchange(ctx, "trade", c.ackTimeout, &frame.id, &frame)
	if err != nil {
		if attempted {
			return fmt.Errorf("%w: %w", perps.ErrTradeResultUnknown, err)
		}
		return err
	}
	var receipt perps.TradeReceipt
	if err := trade.DecodeReceipt(data, &receipt); err != nil {
		// Keep error classification when a venue message needs credential redaction.
		if redacted := socket.redactError(err); redacted != err {
			if rejection, ok := errors.AsType[*perps.TradeRejection](err); ok {
				redacted = &perps.TradeRejection{Code: socket.redact(rejection.Code)}
			}
			if errors.Is(err, perps.ErrTradeResultUnknown) {
				return fmt.Errorf("%w: %w", perps.ErrTradeResultUnknown, redacted)
			}
			return redacted
		}
		return err
	}
	if socket.secret != "" {
		for i := range receipt.Results {
			receipt.Results[i].Error = socket.redact(receipt.Results[i].Error)
		}
	}
	*out = receipt
	return nil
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
