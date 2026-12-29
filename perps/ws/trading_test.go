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
	defer client.Close()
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
			peer.waitForClose()
		})
	}))
	defer server.Close()
	c := ws.New(ws.WithHost(server.URL), ws.WithAckTimeout(100*time.Millisecond), ws.WithAutoReconnect(false))
	defer c.Close()
	noError(t, c.Connect(t.Context()))
	var out perps.TradeReceipt
	err = c.SubmitTrade(t.Context(), trade, &out)
	if !errors.Is(err, perps.ErrTradeResultUnknown) || !errors.Is(err, context.DeadlineExceeded) || out.Results != nil {
		t.Fatalf("expected an unknown result after ACK timeout, got %+v, %v", out, err)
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
	defer client.Close()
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
