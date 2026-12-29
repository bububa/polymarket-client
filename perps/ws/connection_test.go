package ws

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bububa/polymarket-client/perps"
	"github.com/bububa/polymarket-client/perps/internal/submission"
)

func TestReplayOverflowWhileReconnectMarkerWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := New(WithEventBuffer(1))
		socket := newConnection(t.Context(), nil, 1, true)
		defer socket.cancel(nil)

		client.events <- TradesEvent{}
		go func() { _ = client.serve(socket) }()
		synctest.Wait() // The reconnect marker is waiting for space in Events.

		for range defaultBuffer + 1 {
			if err := socket.queueEvent(TradesEvent{}); err != nil {
				t.Fatal(err)
			}
		}
		<-client.Events() // Discard the event from the previous connection.
		marker, ok := (<-client.Events()).(ResyncEvent)
		if !ok || marker.Reason != "" {
			t.Fatalf("expected ordinary reconnect marker, got %+v", marker)
		}
		if err := <-client.Errors(); !errors.Is(err, ErrEventBufferFull) {
			t.Fatalf("expected replay overflow diagnostic, got %v", err)
		}
		if err := socket.queueEvent(BookEvent{EventMeta: EventMeta{Sequence: 42}}); err != nil {
			t.Fatal(err)
		}
		marker, ok = (<-client.Events()).(ResyncEvent)
		if !ok || marker.Reason != ResyncBufferOverflow || marker.Channel != "" {
			t.Fatalf("expected replay overflow marker before live events, got %+v", marker)
		}
		event, ok := (<-client.Events()).(BookEvent)
		if !ok || event.Sequence != 42 {
			t.Fatalf("expected fresh book event after overflow marker, got %+v", event)
		}
	})
}

func TestQueuedTradeStopsAtRetryDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		socket := newConnection(t.Context(), nil, 1, false)
		defer socket.cancel(nil)
		for range cap(socket.ordinaryTrades) {
			release, err := socket.reserveTradeSlot(t.Context(), false)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
		}
		signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		trade, err := perps.PrepareTrade(t.Context(), perps.CancelOrders{1}, &perps.TradeOptions{Signer: signer})
		if err != nil {
			t.Fatal(err)
		}
		body, err := trade.WebSocketPayload()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		ctx = submission.WithDeadline(ctx, time.Now().Add(200*time.Millisecond))
		err = (&Client{}).submitTrade(ctx, socket, trade, body, new(perps.TradeReceipt))
		if !errors.Is(err, submission.ErrDeadline) || errors.Is(err, perps.ErrTradeResultUnknown) || socket.lastID != 0 ||
			len(socket.trades) != cap(socket.ordinaryTrades) {
			t.Fatalf("queued retry: err = %v, last request ID = %d, occupied slots = %d", err, socket.lastID, len(socket.trades))
		}
	})
}

func TestTradeWaitingForWriterStopsAtRetryDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		socket := newConnection(t.Context(), nil, 1, false)
		defer socket.cancel(nil)
		socket.writer <- struct{}{}
		defer func() { <-socket.writer }()

		release, err := socket.reserveTradeSlot(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(200 * time.Millisecond)
		ctx := submission.WithDeadline(t.Context(), deadline)
		request := struct {
			ID uint64 `json:"id,omitempty"`
		}{}
		_, attempted, err := socket.exchange(ctx, "trade", time.Second, &request.ID, &request, release)
		if attempted || !errors.Is(err, submission.ErrDeadline) || !time.Now().Equal(deadline) {
			t.Fatalf("queued trade: attempted = %t, err = %v, time = %s", attempted, err, time.Now())
		}
		if socket.ctx.Err() != nil || len(socket.pending) != 0 || len(socket.trades) != 0 || len(socket.ordinaryTrades) != 0 {
			t.Fatalf("queued trade left pending state: socket = %v, requests = %d, slots = %d/%d",
				socket.ctx.Err(), len(socket.pending), len(socket.trades), len(socket.ordinaryTrades))
		}
	})
}
