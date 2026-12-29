package ws_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/perps"
	"github.com/bububa/polymarket-client/perps/ws"
	"github.com/coder/websocket/wsjson"
)

func TestTradeAcknowledgementAndOrderEvents(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	credentials := perps.Credentials{Proxy: signer.Address().Hex(), Secret: "mock-trade-secret"}
	const clientID = "aabbccddeeff00112233445566778899"
	trade, err := perps.PrepareTrade(t.Context(), &perps.CreateOrders{Orders: []perps.CreateOrder{
		{Quantity: "1", TimeInForce: perps.IOC, ClientOrderID: clientID},
		{Quantity: "2", TimeInForce: perps.FOK},
	}}, &perps.TradeOptions{Signer: signer})
	noError(t, err)
	payload, err := trade.MarshalJSON()
	noError(t, err)
	var want map[string]json.RawMessage
	noError(t, json.Unmarshal(payload, &want))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(peer socketPeer) {
			auth, ok := peer.expect("post")
			if !ok || auth.Op.Type != "auth" {
				t.Error("expected auth before trading")
				return
			}
			peer.ack(auth, `{"status":"ok"}`)
			sub, ok := peer.expect("sub", "orders")
			if !ok {
				return
			}
			peer.ack(sub, `[{"status":"ok"}]`)
			var frame map[string]json.RawMessage
			if err := wsjson.Read(peer.ctx, peer.conn, &frame); err != nil {
				t.Error(err)
				return
			}
			var id uint64
			if err := json.Unmarshal(frame["id"], &id); err != nil || id == 0 || id == sub.ID || string(frame["req"]) != `"post"` {
				t.Errorf("invalid WS trade request: %s, %v", frame, err)
				return
			}
			delete(frame, "id")
			delete(frame, "req")
			if !reflect.DeepEqual(frame, want) {
				t.Error("WS changed prepared signed fields")
			}
			peer.send(`{"ch":"orders","ts":10,"sq":1,"data":{"oid":9,"coid":"` + clientID + `","status":"open"}}`)
			peer.ack(request{ID: id + 1}, `{"status":"err","error":"unrelated"}`)
			peer.ack(request{ID: id}, `[{"status":"ok","oid":9,"coid":"`+clientID+`"},{"status":"err","error":"insufficient_margin"}]`)
			peer.send(`{"ch":"orders","ts":11,"sq":2,"data":{"oid":9,"coid":"` + clientID + `","status":"filled"}}`)
			peer.send(`{"ch":"orders","ts":12,"sq":3,"data":{"oid":10,"status":"armed","tpsl":{"kind":"sl","scope":"position","trp":"99","trail_bps":200,"act":"105","trail_anchor":"102.5","trail_active":true}}}`)
			peer.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL), ws.WithCredentials(credentials))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	_, err = client.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicOrders})
	noError(t, err)
	var receipt perps.TradeReceipt
	noError(t, client.SubmitTrade(t.Context(), trade, &receipt))
	if len(receipt.Results) != 2 || receipt.Results[0].ClientOrderID != clientID ||
		receipt.Results[1].Error != "insufficient_margin" {
		t.Fatalf("trade receipt = %+v", receipt)
	}
	for _, status := range []string{"open", "filled"} {
		if event, ok := nextEvent(t, client).(ws.OrderEvent); !ok || event.Order.Status != status {
			t.Fatalf("want order status %s, got %+v", status, event)
		}
	}
	event, ok := nextEvent(t, client).(ws.OrderEvent)
	trailing := event.Order.TPSL
	if !ok || trailing == nil || trailing.TrailingBPS == nil || *trailing.TrailingBPS != 200 ||
		trailing.ActivationPrice != "105" || trailing.TrailingAnchor != "102.5" ||
		trailing.TrailingActive == nil || !*trailing.TrailingActive {
		t.Fatalf("trailing order event = %+v", event)
	}
}

func TestCancelOrdersWithRetryByClientID(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	const id = "aabbccddeeff00112233445566778899"
	const other = "00bbccddeeff00112233445566778899"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(peer socketPeer) {
			for _, step := range []struct {
				ids []string
				ack string
			}{
				{ids: []string{id, other}, ack: `[{"status":"err","coid":"` + id + `","error":"order_in_flight"},{"status":"ok","oid":2,"coid":"` + other + `"}]`},
				{ids: []string{id}, ack: `[{"status":"ok","oid":1,"coid":"` + id + `"}]`},
			} {
				var frame struct {
					request
					Operation struct {
						Type string   `json:"type,omitempty"`
						Args []string `json:"args,omitempty"`
					} `json:"op,omitzero"`
				}
				if err := wsjson.Read(peer.ctx, peer.conn, &frame); err != nil {
					t.Error(err)
					return
				}
				if frame.Request != "post" || frame.Operation.Type != "cancelOrdersCOID" || !reflect.DeepEqual(frame.Operation.Args, step.ids) {
					t.Errorf("cancel frame = %+v; want %v", frame, step.ids)
					return
				}
				peer.ack(frame.request, step.ack)
			}
			peer.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL), ws.WithAutoReconnect(false))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	var out perps.TradeReceipt
	noError(t, perps.CancelOrdersWithRetry(t.Context(), client.SubmitTrade, perps.CancelOrdersByClientID{id, other},
		&perps.CancelRetryOptions{TradeOptions: perps.TradeOptions{Signer: signer}}, &out))
	if len(out.Results) != 2 || out.Results[0].Status != "ok" || out.Results[1].Status != "ok" ||
		out.Results[0].ClientOrderID != id || out.Results[1].ClientOrderID != other {
		t.Fatalf("cancellation receipts = %+v", out)
	}
}

func TestTradeAckTimeout(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	trade, err := perps.PrepareTrade(t.Context(), &perps.SetAutoCancel{}, &perps.TradeOptions{Signer: signer})
	noError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(peer socketPeer) {
			req, ok := peer.expect("post")
			if !ok || req.Op.Type != "autoCancel" {
				t.Error("expected auto-cancel command")
				return
			}
			cancelAll, ok := peer.expect("post")
			if !ok || cancelAll.Op.Type != "cancelAll" {
				t.Error("expected cancel-all after the timeout")
				return
			}
			peer.ack(req, `{"status":"err","error":"unrelated"}`)
			peer.ack(cancelAll, `{"status":"ok"}`)
			peer.waitForClose()
		})
	}))
	defer server.Close()
	c := ws.New(ws.WithHost(server.URL), ws.WithAckTimeout(100*time.Millisecond), ws.WithAutoReconnect(false))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	var out perps.TradeReceipt
	err = c.SubmitTrade(t.Context(), trade, &out)
	if !errors.Is(err, perps.ErrTradeResultUnknown) || !errors.Is(err, context.DeadlineExceeded) || out.Results != nil {
		t.Fatalf("expected an unknown result after ACK timeout, got %+v, %v", out, err)
	}
	cancelAll, err := perps.PrepareTrade(t.Context(), &perps.CancelAllOrders{}, &perps.TradeOptions{Signer: signer})
	noError(t, err)
	noError(t, c.SubmitTrade(t.Context(), cancelAll, &out))
}

func TestTradeAckTimeoutReconnectsDespiteHeartbeats(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	opts := &perps.TradeOptions{Signer: signer}
	trade, err := perps.PrepareTrade(t.Context(), &perps.UpdateMargin{Amount: "-1"}, opts)
	noError(t, err)
	cancelAll, err := perps.PrepareTrade(t.Context(), &perps.CancelAllOrders{}, opts)
	noError(t, err)
	var connections atomic.Int32
	var pongAfterTrade atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connections.Add(1)
		accept(t, w, r, func(peer socketPeer) {
			receivedTrade := false
			for {
				var req request
				if err := wsjson.Read(peer.ctx, peer.conn, &req); err != nil {
					return
				}
				switch {
				case req.Op.Type == "ping":
					const pong = `{"id":0,"data":{"status":"ok","ts":1,"sq":1}}`
					if err := wsjson.Write(peer.ctx, peer.conn, json.RawMessage(pong)); err != nil {
						return
					}
					if n == 1 && receivedTrade {
						pongAfterTrade.Store(true)
					}
				case n == 1 && !receivedTrade && req.Op.Type == "updateMargin":
					receivedTrade = true // Keep the socket alive without acknowledging the trade.
				case n == 2 && req.Op.Type == "cancelAll":
					peer.ack(req, `{"status":"ok"}`)
				default:
					t.Errorf("unexpected command on connection %d: %+v", n, req)
					return
				}
			}
		})
	}))
	defer server.Close()
	c := ws.New(ws.WithHost(server.URL), ws.WithAckTimeout(150*time.Millisecond), ws.WithHeartbeatInterval(10*time.Millisecond))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	var out perps.TradeReceipt
	err = c.SubmitTrade(t.Context(), trade, &out)
	if !errors.Is(err, perps.ErrTradeResultUnknown) || !errors.Is(err, context.DeadlineExceeded) || out.Results != nil {
		t.Fatalf("missing trade acknowledgement: %+v, %v", out, err)
	}
	if err := nextError(t, c); !errors.Is(err, context.DeadlineExceeded) || !pongAfterTrade.Load() {
		t.Fatalf("expected recovery from lost trade acknowledgement despite heartbeats: %v", err)
	}
	event := nextEvent(t, c)
	if _, ok := event.(ws.ResyncEvent); !ok {
		t.Fatalf("expected a resync after reconnect, got %+v", event)
	}
	noError(t, c.SubmitTrade(t.Context(), cancelAll, &out))
	if connections.Load() != 2 || len(out.Results) != 1 || out.Results[0].Status != "ok" {
		t.Fatalf("cancel-all after reconnect: %+v, connections = %d", out, connections.Load())
	}
}

func TestCancelAllBypassesPendingTradesAfterCallerCancellation(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	const pendingTrades = 15
	firstReceived := make(chan struct{})
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(peer socketPeer) {
			requests := make([]request, 0, pendingTrades)
			for i := range pendingTrades {
				post, ok := peer.expect("post")
				if !ok || post.Op.Type != "createOrders" {
					t.Error("expected create request")
					return
				}
				requests = append(requests, post)
				if i == 0 {
					close(firstReceived)
				}
			}
			close(started)
			cancelAll, ok := peer.expect("post")
			if !ok || cancelAll.Op.Type != "cancelAll" {
				t.Error("cancel-all must be sent before the create acknowledgements")
				return
			}
			peer.ack(cancelAll, `{"status":"ok"}`)
			peer.ack(requests[0], `[{"status":"ok","oid":41}]`)
			next, ok := peer.expect("post")
			if !ok || next.Op.Type != "createOrders" {
				t.Error("expected another create after the late acknowledgement")
				return
			}
			peer.ack(next, `[{"status":"ok","oid":43}]`)
			for i := len(requests) - 1; i > 0; i-- {
				peer.ack(requests[i], `[{"status":"ok","oid":42}]`)
			}
			peer.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL), ws.WithAutoReconnect(false), ws.WithAckTimeout(4*time.Second))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	options := &perps.TradeOptions{Signer: signer}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	first, stopFirst := context.WithCancel(ctx)
	defer stopFirst()
	firstTrade, err := perps.PrepareTrade(ctx, &perps.CreateOrders{
		Orders: []perps.CreateOrder{{Quantity: "1", TimeInForce: perps.IOC}},
	}, options)
	noError(t, err)
	firstResult := make(chan error, 1)
	go func() {
		var out perps.TradeReceipt
		firstResult <- client.SubmitTrade(first, firstTrade, &out)
	}()
	select {
	case <-firstReceived:
		stopFirst()
	case <-ctx.Done():
		t.Fatal("gateway did not receive the first trade")
	}
	if err := <-firstResult; !errors.Is(err, context.Canceled) || !errors.Is(err, perps.ErrTradeResultUnknown) {
		t.Fatalf("canceled trade = %v", err)
	}
	results := make(chan error, pendingTrades-1)
	for range pendingTrades - 1 {
		trade, err := perps.PrepareTrade(t.Context(), &perps.CreateOrders{
			Orders: []perps.CreateOrder{{Quantity: "1", TimeInForce: perps.IOC}},
		}, options)
		noError(t, err)
		go func() {
			var out perps.TradeReceipt
			err := client.SubmitTrade(ctx, trade, &out)
			if err == nil && (len(out.Results) != 1 || out.Results[0].OrderID == nil || *out.Results[0].OrderID != 42) {
				err = errors.New("create received the wrong acknowledgement")
			}
			results <- err
		}()
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("normal commands did not reach the gateway concurrently")
	}
	extra, err := perps.PrepareTrade(ctx, &perps.CreateOrders{
		Orders: []perps.CreateOrder{{Quantity: "2", TimeInForce: perps.IOC}},
	}, options)
	noError(t, err)
	blocked, stopBlocked := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stopBlocked()
	var out perps.TradeReceipt
	if err := client.SubmitTrade(blocked, extra, &out); !errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, perps.ErrTradeResultUnknown) {
		t.Fatalf("ordinary trade should expire before sending: %v", err)
	}
	trade, err := perps.PrepareTrade(ctx, &perps.CancelAllOrders{}, options)
	noError(t, err)
	noError(t, client.SubmitTrade(ctx, trade, &out))
	if len(out.Results) != 1 || out.Results[0].OrderID != nil {
		t.Fatalf("cancel-all receipt = %+v", out)
	}
	noError(t, client.SubmitTrade(ctx, extra, &out))
	if len(out.Results) != 1 || out.Results[0].OrderID == nil || *out.Results[0].OrderID != 43 {
		t.Fatalf("create after late acknowledgement = %+v", out)
	}
	for range pendingTrades - 1 {
		select {
		case err := <-results:
			noError(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestTradeDisconnectDoesNotReplay(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	trade, err := perps.PrepareTrade(t.Context(), &perps.UpdateMargin{Amount: "-1"}, &perps.TradeOptions{Signer: signer})
	noError(t, err)
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connections.Add(1)
		accept(t, w, r, func(peer socketPeer) {
			sub, ok := peer.expect("sub", "book::0")
			if !ok {
				return
			}
			peer.ack(sub, `[{"status":"ok"}]`)
			switch n {
			case 1:
				post, ok := peer.expect("post")
				if !ok || post.Op.Type != "updateMargin" {
					t.Error("expected updateMargin on the first connection")
				}
				// The command was read, but no ACK was sent.
			case 2:
				peer.send(bookFrame)
				peer.waitForClose()
			default:
				t.Errorf("unexpected connection %d", n)
			}
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL))
	defer func() { _ = client.Close() }()
	var receipt perps.TradeReceipt
	if err := client.SubmitTrade(t.Context(), trade, &receipt); !errors.Is(err, ws.ErrNotConnected) ||
		errors.Is(err, perps.ErrTradeResultUnknown) {
		t.Fatalf("trade before connect: %v", err)
	}
	noError(t, client.Connect(t.Context()))
	id := perps.InstrumentID(0)
	_, err = client.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicBook, InstrumentID: &id})
	noError(t, err)
	if err := client.SubmitTrade(t.Context(), trade, &receipt); !errors.Is(err, perps.ErrTradeResultUnknown) || receipt.Results != nil {
		t.Fatalf("trade without ACK: %+v, %v", receipt, err)
	}
	if _, ok := nextEvent(t, client).(ws.ResyncEvent); !ok {
		t.Fatal("expected a resync after reconnect")
	}
	if _, ok := nextEvent(t, client).(ws.BookEvent); !ok {
		t.Fatal("expected restored subscription to receive events")
	}
}

func TestCancelOnDisconnectRearmsAfterRateLimit(t *testing.T) {
	t.Parallel()
	signer, err := perps.ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	noError(t, err)
	var connections atomic.Int32
	firstDropped := make(chan struct{})
	signatures := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connections.Add(1)
		accept(t, w, r, func(peer socketPeer) {
			auth, ok := peer.expect("post")
			if !ok || auth.Op.Type != "auth" {
				t.Error("expected auth before arming")
				return
			}
			peer.ack(auth, `{"status":"ok"}`)
			var post struct {
				ID uint64 `json:"id,omitempty"`
				Op struct {
					Type string `json:"type,omitempty"`
					Args struct {
						Scope string `json:"scope,omitempty"`
					} `json:"args,omitzero"`
				} `json:"op,omitzero"`
				Signature string `json:"sig,omitempty"`
			}
			if err := wsjson.Read(peer.ctx, peer.conn, &post); err != nil {
				t.Error(err)
				return
			}
			if post.ID == 0 || post.Op.Type != "cancelOnDisconnect" || post.Op.Args.Scope != "session" || post.Signature == "" {
				t.Errorf("arm request = %+v", post)
				return
			}
			signatures <- post.Signature
			if n == 2 {
				peer.ack(request{ID: post.ID}, `{"status":"err","error":"action_rate_limited"}`)
				peer.waitForClose()
				return
			}
			peer.ack(request{ID: post.ID}, `{"status":"ok"}`)
			if n == 1 {
				select {
				case <-firstDropped:
				case <-peer.ctx.Done():
				}
				return
			}
			peer.waitForClose()
		})
	}))
	defer server.Close()
	credentials := perps.Credentials{Proxy: signer.Address().Hex(), Secret: "fixture"}
	client := ws.New(ws.WithHost(server.URL), ws.WithCredentials(credentials),
		ws.WithCancelOnDisconnect(perps.CancelOnDisconnectSession, signer))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	initial := <-signatures
	close(firstDropped)
	_ = nextError(t, client) // Initial connection loss.
	err = nextError(t, client)
	if rejection, ok := errors.AsType[*perps.TradeRejection](err); !ok || rejection.Code != "action_rate_limited" {
		t.Fatalf("expected re-arm rate limit, got %v", err)
	}
	if _, ok := nextEvent(t, client).(ws.ResyncEvent); !ok {
		t.Fatal("expected reconnect after re-arming cancel-on-disconnect")
	}
	limited, recovered := <-signatures, <-signatures
	if limited == initial || recovered == limited || recovered == initial || connections.Load() != 3 || !client.IsConnected() {
		t.Fatal("expected third connection with a freshly signed command after the rate limit")
	}
}
