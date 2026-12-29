package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestWave3WebSocketEventFieldsAndBatchDecode(t *testing.T) {
	// 1. BookEvent extra metadata fields
	rawBook := `{"event_type":"book","market":"0xm1","asset_id":"101","bids":[{"price":"0.45","size":"10"}],"asks":[{"price":"0.55","size":"20"}],"hash":"0xh","timestamp":"1760000000000","min_order_size":"5","tick_size":"0.01","neg_risk":true,"last_trade_price":"0.50"}`
	ev, err := DecodeEvent([]byte(rawBook))
	if err != nil {
		t.Fatalf("DecodeEvent(book): %v", err)
	}
	book, ok := ev.(*BookEvent)
	if !ok {
		t.Fatalf("expected *BookEvent, got %T", ev)
	}
	if book.MinOrderSize != 5 || book.TickSize != "0.01" || book.NegRisk == nil || !*book.NegRisk || book.LastTradePrice != 0.50 {
		t.Fatalf("unexpected book metadata: %+v", book)
	}

	// 2. NewMarketEvent fee fields
	rawNew := `{"event_type":"new_market","id":"m1","market":"0xm1","assets_ids":["1","2"],"fees_enabled":true,"fee_schedule":{"rate":0.01}}`
	ev2, err := DecodeEvent([]byte(rawNew))
	if err != nil {
		t.Fatalf("DecodeEvent(new_market): %v", err)
	}
	nm, ok := ev2.(*NewMarketEvent)
	if !ok {
		t.Fatalf("expected *NewMarketEvent, got %T", ev2)
	}
	if nm.FeesEnabled == nil || !*nm.FeesEnabled || len(nm.FeeSchedule) == 0 {
		t.Fatalf("unexpected new_market fee fields: %+v", nm)
	}

	// 3. OrderStatus constants & IsCanceled
	if !OrderStatusCanceled.IsCanceled() || !OrderStatus("CANCELED_MARKET_RESOLVED").IsCanceled() || OrderStatusDelayed.IsCanceled() {
		t.Fatal("unexpected IsCanceled behavior")
	}

	// 4. DecodeEvent & DecodeEvents on standard batch price_change payload
	rawBatch := `{"event_type":"price_change","market":"0xm1","timestamp":"1760000000000","price_changes":[{"asset_id":"101","price":"0.48","size":"12","side":"BUY","best_bid":"0.48","best_ask":"0.52"},{"asset_id":"102","price":"0.52","size":"8","side":"SELL"}]}`
	evBatch, err := DecodeEvent([]byte(rawBatch))
	if err != nil {
		t.Fatalf("DecodeEvent(price_change batch): %v", err)
	}
	batch, ok := evBatch.(*PriceChangeBatchEvent)
	if !ok {
		t.Fatalf("expected *PriceChangeBatchEvent, got %T", evBatch)
	}
	if len(batch.PriceChanges) != 2 || batch.PriceChanges[0].AssetID != "101" || batch.PriceChanges[0].Market != "0xm1" || batch.PriceChanges[1].AssetID != "102" {
		t.Fatalf("unexpected batch price_changes: %+v", batch.PriceChanges)
	}

	expanded, err := DecodeEvents([]byte(rawBatch))
	if err != nil {
		t.Fatalf("DecodeEvents: %v", err)
	}
	if len(expanded) != 2 {
		t.Fatalf("DecodeEvents len = %d, want 2", len(expanded))
	}
}

func TestWave3MarketCustomFeatureDisableAndUserAllMarketsSync(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Market channel: subscribe OrderBook + BestBidAsk, then unsubscribe BestBidAsk -> explicit custom_feature_enabled: false
	marketFrames := make(chan map[string]any, 8)
	marketSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			marketFrames <- frame
		}
	}))
	defer marketSrv.Close()

	mc := New(WithHost("ws"+strings.TrimPrefix(marketSrv.URL, "http")), WithHeartbeatInterval(0), WithAutoReconnect(false))
	defer func() { _ = mc.Close() }()
	if err := mc.ConnectMarket(ctx); err != nil {
		t.Fatalf("ConnectMarket: %v", err)
	}
	if err := mc.SubscribeOrderBook(ctx, []string{"asset-a"}); err != nil {
		t.Fatalf("SubscribeOrderBook: %v", err)
	}
	f1 := receiveMarketFrame(t, ctx, marketFrames)
	if _, ok := f1["custom_feature_enabled"]; ok {
		t.Fatalf("initial orderbook frame should omit custom_feature_enabled: %#v", f1)
	}

	if err := mc.SubscribeBestBidAsk(ctx, []string{"asset-a"}); err != nil {
		t.Fatalf("SubscribeBestBidAsk: %v", err)
	}
	f2 := receiveMarketFrame(t, ctx, marketFrames)
	if f2["operation"] != "subscribe" || f2["custom_feature_enabled"] != true {
		t.Fatalf("expected custom enable frame, got %#v", f2)
	}

	if err := mc.UnsubscribeBestBidAsk(ctx, []string{"asset-a"}); err != nil {
		t.Fatalf("UnsubscribeBestBidAsk: %v", err)
	}
	f3 := receiveMarketFrame(t, ctx, marketFrames)
	val, present := f3["custom_feature_enabled"]
	if f3["operation"] != "subscribe" || !present || val != false {
		t.Fatalf("expected explicit custom_feature_enabled=false toggle frame, got %#v", f3)
	}

	// 2. User channel: market-scoped -> all markets sends unsubscribe for prior markets
	userFrames := make(chan map[string]any, 8)
	userSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			userFrames <- frame
		}
	}))
	defer userSrv.Close()

	uc := New(
		WithHost("ws"+strings.TrimPrefix(userSrv.URL, "http")),
		WithCredentials(&clob.Credentials{Key: "k", Secret: "s", Passphrase: "p"}),
		WithHeartbeatInterval(0),
		WithAutoReconnect(false),
	)
	defer func() { _ = uc.Close() }()
	if err := uc.ConnectUser(ctx); err != nil {
		t.Fatalf("ConnectUser: %v", err)
	}
	if err := uc.SubscribeUserEvents(ctx, []string{"0xm1"}); err != nil {
		t.Fatalf("SubscribeUserEvents(0xm1): %v", err)
	}
	_ = receiveMarketFrame(t, ctx, userFrames)

	if err := uc.SubscribeUserEvents(ctx, nil); err != nil {
		t.Fatalf("SubscribeUserEvents(all): %v", err)
	}
	uf2 := receiveMarketFrame(t, ctx, userFrames)
	if uf2["operation"] != "unsubscribe" {
		t.Fatalf("expected unsubscribe of prior markets when switching to all-markets, got %#v", uf2)
	}
	markets, _ := uf2["markets"].([]any)
	if len(markets) != 1 || markets[0] != "0xm1" {
		t.Fatalf("expected markets=[0xm1], got %#v", uf2["markets"])
	}

	// While all-markets is active, adding or removing market-scoped subscriptions must NOT send wire frames.
	if err := uc.SubscribeUserEvents(ctx, []string{"0xm2"}); err != nil {
		t.Fatalf("SubscribeUserEvents(0xm2 while all active): %v", err)
	}
	if err := uc.UnsubscribeUserEvents(ctx, []string{"0xm1"}); err != nil {
		t.Fatalf("UnsubscribeUserEvents(0xm1 while all active): %v", err)
	}
	select {
	case unexpected := <-userFrames:
		t.Fatalf("expected no wire frame while all-markets remains active, got %#v", unexpected)
	case <-time.After(100 * time.Millisecond):
	}

	// Dropping the last all-markets subscription with 0xm2 still tracked must narrow back to [0xm2].
	if err := uc.UnsubscribeUserEvents(ctx, nil); err != nil {
		t.Fatalf("UnsubscribeUserEvents(all): %v", err)
	}
	uf3 := receiveMarketFrame(t, ctx, userFrames)
	if uf3["operation"] != "subscribe" {
		t.Fatalf("expected subscribe to remaining markets when dropping all-markets, got %#v", uf3)
	}
	remaining, _ := uf3["markets"].([]any)
	if len(remaining) != 1 || remaining[0] != "0xm2" {
		t.Fatalf("expected remaining markets=[0xm2], got %#v", uf3["markets"])
	}
}

func TestWave4MarketCustomFeaturePreservedLargeFrameAndOrderTradeDecoding(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. OrderEvent expiration "0" -> IsZero(); non-zero GTD expiration decoded; TradeStatus TRADE_STATUS_* normalized; NewMarketEvent numeric line
	evOrder, err := DecodeEvent([]byte(`{"event_type":"order","id":"o1","expiration":"0","status":"LIVE"}`))
	if err != nil {
		t.Fatalf("DecodeEvent(order): %v", err)
	}
	if !evOrder.(*OrderEvent).Expiration.IsZero() {
		t.Fatalf("expected zero expiration for \"0\", got %v", evOrder.(*OrderEvent).Expiration.Time())
	}
	evOrderGTD, err := DecodeEvent([]byte(`{"event_type":"order","id":"o2","expiration":"1760000000","status":"LIVE"}`))
	if err != nil {
		t.Fatalf("DecodeEvent(order GTD): %v", err)
	}
	if got := evOrderGTD.(*OrderEvent).Expiration.Time(); !got.Equal(time.Unix(1760000000, 0).UTC()) {
		t.Fatalf("GTD order expiration = %v, want %v", got, time.Unix(1760000000, 0).UTC())
	}
	evTrade, err := DecodeEvent([]byte(`{"event_type":"trade","id":"t1","status":"TRADE_STATUS_CONFIRMED"}`))
	if err != nil {
		t.Fatalf("DecodeEvent(trade): %v", err)
	}
	if evTrade.(*TradeEvent).Status != TradeStatusConfirmed {
		t.Fatalf("trade status = %q, want %q", evTrade.(*TradeEvent).Status, TradeStatusConfirmed)
	}
	evNM, err := DecodeEvent([]byte(`{"event_type":"new_market","id":"m1","market":"0xm1","assets_ids":["1"],"line":2.5}`))
	if err != nil {
		t.Fatalf("DecodeEvent(new_market numeric line): %v", err)
	}
	if evNM.(*NewMarketEvent).Line != "2.5" {
		t.Fatalf("new_market line = %q, want 2.5", evNM.(*NewMarketEvent).Line)
	}

	// 2. Host trailing slash trimmed; >32KB snapshot succeeds; subsequent non-custom subscribe carries custom_feature_enabled: true
	frames := make(chan map[string]any, 8)
	bigBook := `{"event_type":"book","market":"0xm1","asset_id":"asset-a","bids":[` + strings.Repeat(`{"price":"0.45","size":"10"},`, 2000) + `{"price":"0.44","size":"10"}],"asks":[]}`
	if len(bigBook) <= 32768 {
		t.Fatalf("test fixture not >32KB: %d", len(bigBook))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(bigBook))
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			frames <- frame
		}
	}))
	defer srv.Close()

	mc := New(WithHost("ws"+strings.TrimPrefix(srv.URL, "http")+"/"), WithHeartbeatInterval(0), WithAutoReconnect(false))
	defer func() { _ = mc.Close() }()
	if strings.Contains(mc.MarketURL(), "//ws/market") {
		t.Fatalf("trailing slash not trimmed in MarketURL: %s", mc.MarketURL())
	}
	if err := mc.ConnectMarket(ctx); err != nil {
		t.Fatalf("ConnectMarket: %v", err)
	}
	select {
	case ev := <-mc.Events():
		book, ok := ev.(*BookEvent)
		if !ok || len(book.Bids) != 2001 {
			t.Fatalf("unexpected large book event: %T len=%d", ev, len(book.Bids))
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for >32KB book snapshot")
	}

	if err := mc.SubscribeBestBidAsk(ctx, []string{"asset-a"}); err != nil {
		t.Fatalf("SubscribeBestBidAsk: %v", err)
	}
	_ = receiveMarketFrame(t, ctx, frames)

	if err := mc.SubscribePrices(ctx, []string{"asset-b"}); err != nil {
		t.Fatalf("SubscribePrices: %v", err)
	}
	f2 := receiveMarketFrame(t, ctx, frames)
	if f2["operation"] != "subscribe" || f2["custom_feature_enabled"] != true {
		t.Fatalf("subsequent non-custom subscribe must preserve custom_feature_enabled=true, got %#v", f2)
	}
}

func TestWave4LifetimeRotationRetriesAfterTransientDialFailure(t *testing.T) {
	var attempts atomic.Int32
	rotated := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 2 {
			// First rotation attempt fails transiently; watchdog must retry and succeed on attempt 3.
			http.Error(w, "temporary unavailable", http.StatusServiceUnavailable)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	mc := New(
		WithHost("ws"+strings.TrimPrefix(srv.URL, "http")),
		WithHeartbeatInterval(0),
		WithAutoReconnect(false),
		WithMaxConnectionLifetime(40*time.Millisecond),
		WithOnReconnected(func() {
			select {
			case rotated <- struct{}{}:
			default:
			}
		}),
	)
	defer func() { _ = mc.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := mc.ConnectMarket(ctx); err != nil {
		t.Fatalf("ConnectMarket: %v", err)
	}
	select {
	case <-rotated:
		if attempts.Load() < 3 {
			t.Fatalf("expected >=3 dial attempts (initial + failed retry + success), got %d", attempts.Load())
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for lifetime rotation retry to succeed (attempts=%d)", attempts.Load())
	}
}

func TestCloseCancelsContextBeforeLifecycleLock(t *testing.T) {
	mc := New(WithHeartbeatInterval(0), WithAutoReconnect(false))
	mc.lifecycleMu.Lock()
	unlocked := make(chan struct{})
	go func() {
		defer close(unlocked)
		<-mc.ctx.Done()
		mc.lifecycleMu.Unlock()
	}()

	done := make(chan error, 1)
	go func() {
		done <- mc.Close()
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(time.Second):
		mc.cancel()
		t.Fatal("Close deadlocked waiting for lifecycleMu before calling cancel()")
	}
	<-unlocked
}

func TestWave5ReconnectReplaysBeforeOnReconnectedAndTrimsPingPong(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var connNum atomic.Int32
	reconnFrames := make(chan map[string]any, 4)
	pongReceived := make(chan string, 2)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connNum.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		if n == 1 {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			// Send whitespace-padded PING and verify client responds with pong.
			_ = conn.Write(r.Context(), websocket.MessageText, []byte("  PING \n"))
			_, msg, err := conn.Read(r.Context())
			if err == nil {
				pongReceived <- string(msg)
			}
			_ = conn.Close(websocket.StatusGoingAway, "bounce")
			return
		}
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			reconnFrames <- frame
		}
	}))
	defer srv.Close()

	reconnected := make(chan struct{}, 2)
	var mc *Client
	mc = New(
		WithHost("ws"+strings.TrimPrefix(srv.URL, "http")),
		WithHeartbeatInterval(0),
		WithAutoReconnect(true),
		WithOnReconnected(func() {
			// Immediately subscribe a second asset from OnReconnected; because connect() replayed
			// asset-1 before firing OnReconnected, this must be sent as operation:"subscribe"
			// (never a duplicate initial frame).
			_ = mc.SubscribeOrderBook(ctx, []string{"asset-2"})
			reconnected <- struct{}{}
		}),
	)
	defer func() { _ = mc.Close() }()

	if err := mc.ConnectMarket(ctx); err != nil {
		t.Fatalf("ConnectMarket: %v", err)
	}
	if err := mc.SubscribeOrderBook(ctx, []string{"asset-1"}); err != nil {
		t.Fatalf("SubscribeOrderBook: %v", err)
	}

	select {
	case got := <-pongReceived:
		if got != "pong" {
			t.Fatalf("pong reply = %q, want %q", got, "pong")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for pong reply to whitespace-padded PING")
	}

	select {
	case <-reconnected:
	case <-ctx.Done():
		t.Fatal("timed out waiting for reconnect")
	}

	f1 := receiveMarketFrame(t, ctx, reconnFrames)
	f2 := receiveMarketFrame(t, ctx, reconnFrames)
	if _, hasOp := f1["operation"]; hasOp {
		t.Fatalf("expected first reconnected frame to be initial replay without operation, got %#v", f1)
	}
	if f2["operation"] != "subscribe" {
		t.Fatalf("expected second frame from OnReconnected to be dynamic subscribe, got %#v", f2)
	}
}

func TestWave6BookSequenceAndTradeMatchTimeMicro(t *testing.T) {
	// 1. BookEvent with epoch + integer seq and empty hash
	rawBookInt := `{"event_type":"book","market":"0xm1","asset_id":"101","bids":[],"asks":[],"hash":"","epoch":"369c632d-0c9e-45a4-b01c-75126912b0cd","seq":7,"timestamp":"1760000000000"}`
	ev, err := DecodeEvent([]byte(rawBookInt))
	if err != nil {
		t.Fatalf("DecodeEvent(book int seq): %v", err)
	}
	book := ev.(*BookEvent)
	seq, ok := book.Sequence()
	if !ok || seq.Epoch != "369c632d-0c9e-45a4-b01c-75126912b0cd" || seq.Value != 7 {
		t.Fatalf("unexpected book sequence: seq=%+v ok=%v", seq, ok)
	}

	// 2. PriceChangeBatchEvent with quoted string seq and malformed seq resilience
	rawBatch := `{"event_type":"price_change","market":"0xm1","timestamp":"1760000000000","price_changes":[{"asset_id":"101","price":"0.48","size":"12","side":"BUY","epoch":"epoch-1","seq":"8"},{"asset_id":"102","price":"0.52","size":"8","side":"SELL","epoch":"epoch-1","seq":-1},{"asset_id":"103","price":"0.53","size":"5","side":"SELL","epoch":123,"seq":1.5}]}`
	evBatch, err := DecodeEvent([]byte(rawBatch))
	if err != nil {
		t.Fatalf("DecodeEvent(price_change seq): %v", err)
	}
	batch := evBatch.(*PriceChangeBatchEvent)
	if len(batch.PriceChanges) != 3 {
		t.Fatalf("len(PriceChanges) = %d, want 3", len(batch.PriceChanges))
	}
	s0, ok0 := batch.PriceChanges[0].Sequence()
	if !ok0 || s0.Epoch != "epoch-1" || s0.Value != 8 {
		t.Fatalf("price_changes[0].Sequence() = %+v, %v", s0, ok0)
	}
	if _, ok1 := batch.PriceChanges[1].Sequence(); ok1 {
		t.Fatal("expected negative seq to be ignored")
	}
	if _, ok2 := batch.PriceChanges[2].Sequence(); ok2 {
		t.Fatal("expected numeric epoch & fractional seq to be ignored")
	}

	// 3. TradeEvent with match_time_micro
	rawTrade := `{"event_type":"trade","id":"tr-1","market":"0xm1","asset_id":"101","price":"0.50","size":"10","side":"BUY","status":"MATCHED","match_time":"1710000000","match_time_micro":"1710000000123456"}`
	evTrade, err := DecodeEvent([]byte(rawTrade))
	if err != nil {
		t.Fatalf("DecodeEvent(trade): %v", err)
	}
	tr := evTrade.(*TradeEvent)
	want := time.UnixMicro(1710000000123456).UTC()
	if !tr.MatchedAt().Equal(want) {
		t.Fatalf("TradeEvent.MatchedAt() = %v, want %v", tr.MatchedAt(), want)
	}
}
