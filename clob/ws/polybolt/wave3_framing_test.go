package polybolt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestPolyboltControlFrameSplittingAndPacing(t *testing.T) {
	var (
		mu          sync.Mutex
		subFrames   int
		frameTimes  []time.Time
		totalSubbed int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		ctx := r.Context()
		for {
			var frame struct {
				Op            string         `json:"op"`
				RID           string         `json:"rid"`
				Subscriptions []Subscription `json:"subscriptions"`
			}
			if err := wsjson.Read(ctx, conn, &frame); err != nil {
				return
			}
			mu.Lock()
			frameTimes = append(frameTimes, time.Now())
			if frame.Op == "subscribe" {
				subFrames++
				totalSubbed += len(frame.Subscriptions)
			}
			mu.Unlock()
			switch frame.Op {
			case "subscribe":
				for _, sub := range frame.Subscriptions {
					_ = wsjson.Write(ctx, conn, Ack{Op: "subscribed", RID: frame.RID, Channel: sub.Channel, Provider: sub.Filter.Provider})
				}
			case "ping":
				_ = wsjson.Write(ctx, conn, Ack{Op: "pong", RID: frame.RID})
			}
		}
	}))
	defer srv.Close()

	// Use a small MaxControlFrameBytes threshold (250 bytes) and 60ms pacing to exercise both deterministically.
	client := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv.URL, "http"),
		MaxControlFrameBytes: 250,
		ControlFrameInterval: 60 * time.Millisecond,
	})
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	subs := []Subscription{
		CryptoPriceSubscription("btcusd", ProviderBinance),
		CryptoPriceSubscription("ethusd", ProviderBinance),
		CryptoPriceSubscription("solusd", ProviderBinance),
		CryptoPriceSubscription("adausd", ProviderBinance),
		CryptoPriceSubscription("dogeusd", ProviderBinance),
	}
	acks, err := client.Subscribe(ctx, subs...)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if len(acks) != len(subs) {
		t.Fatalf("acks len = %d, want %d", len(acks), len(subs))
	}

	mu.Lock()
	gotSubFrames := subFrames
	gotTotalSubbed := totalSubbed
	times := append([]time.Time(nil), frameTimes...)
	mu.Unlock()

	if gotSubFrames < 2 {
		t.Fatalf("expected subscribe batch to split across >=2 frames, got %d", gotSubFrames)
	}
	if gotTotalSubbed != len(subs) {
		t.Fatalf("total subscribed items = %d, want %d", gotTotalSubbed, len(subs))
	}
	if len(times) >= 2 {
		gap := times[1].Sub(times[0])
		if gap < 45*time.Millisecond {
			t.Fatalf("expected control frame pacing >= 45ms, got %v", gap)
		}
	}

	// Verify splitSubscriptionBatches never exceeds maxBytes when single items fit.
	batches := splitSubscriptionBatches("subscribe", subs, 250)
	for i, batch := range batches {
		raw, _ := json.Marshal(map[string]any{"op": "subscribe", "rid": "sub-1", "subscriptions": batch})
		if len(batch) > 1 && len(raw) > 250 {
			t.Fatalf("batch %d exceeded maxBytes: %d > 250", i, len(raw))
		}
	}
}

func TestValidateSubscriptionRejectsBinanceOffCryptoSpot(t *testing.T) {
	spot := CryptoPriceSubscription("btcusd", ProviderBinance)
	if err := ValidateSubscription(&spot); err != nil {
		t.Fatalf("expected binance on price.crypto to succeed, got %v", err)
	}
	subs := []Subscription{
		CryptoTwapSubscription("btcusd", ProviderBinance),
		EquityPriceSubscription("aapl", ProviderBinance),
		EquityTwapSubscription("aapl", ProviderBinance),
	}
	for i := range subs {
		if err := ValidateSubscription(&subs[i]); err == nil {
			t.Fatalf("expected error for binance on %s", subs[i].Channel)
		}
	}
}

func TestWave4PolyboltReadLimitMixedSubLimitAndUnsubscribeNormalization(t *testing.T) {
	var mu sync.Mutex
	var lastUnsubSymbol string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		// Send a >32KB snapshot envelope immediately to prove SetReadLimit > 32KB.
		largeData := `{"v":1,"channel":"price.crypto","snapshot":true,"payload":{"symbol":"btcusd","padding":"` + strings.Repeat("x", 40_000) + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(largeData))

		for {
			var frame struct {
				Op            string         `json:"op"`
				RID           string         `json:"rid"`
				Subscriptions []Subscription `json:"subscriptions"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			switch frame.Op {
			case "subscribe":
				// Mixed batch: accept first item, return sub_limit on second item.
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "subscribed", RID: frame.RID, Channel: frame.Subscriptions[0].Channel})
				if len(frame.Subscriptions) > 1 {
					_ = wsjson.Write(r.Context(), conn, Ack{Op: "error", RID: frame.RID, Channel: frame.Subscriptions[1].Channel, Code: ErrorCodeSubLimit})
				}
			case "unsubscribe":
				if len(frame.Subscriptions) > 0 {
					mu.Lock()
					lastUnsubSymbol = frame.Subscriptions[0].Filter.Symbol
					mu.Unlock()
				}
				for _, s := range frame.Subscriptions {
					_ = wsjson.Write(r.Context(), conn, Ack{Op: "unsubscribed", RID: frame.RID, Channel: s.Channel})
				}
			case "ping":
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "pong", RID: frame.RID})
			}
		}
	}))
	defer srv.Close()

	noReconnect := false
	client := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv.URL, "http"),
		AutoReconnect:        &noReconnect,
		ControlFrameInterval: -1,
	})
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// Verify >32KB snapshot arrives cleanly.
	select {
	case env := <-client.Events():
		if env.Channel != ChannelPriceCrypto || len(env.Payload) < 40_000 {
			t.Fatalf("unexpected large snapshot: %+v", env)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for >32KB PolyBolt snapshot")
	}

	// Mixed batch: item 0 accepted, item 1 sub_limit -> accepted must be returned AND recorded locally.
	accepted, err := client.Subscribe(ctx,
		Subscription{Channel: ChannelPriceEquity, Filter: Filter{Symbol: "AAPL", Provider: ProviderPyth}},
		Subscription{Channel: ChannelPriceEquity, Filter: Filter{Symbol: "MSFT", Provider: ProviderPyth}},
	)
	if err == nil {
		t.Fatal("expected sub_limit error for second item")
	}
	if len(accepted) != 1 {
		t.Fatalf("expected 1 accepted ack preserved in mixed batch, got %d", len(accepted))
	}

	// Unsubscribe with raw uppercase "AAPL" must send normalized lowercase "aapl" on wire.
	if _, err := client.Unsubscribe(ctx, Subscription{Channel: ChannelPriceEquity, Filter: Filter{Symbol: "AAPL", Provider: ProviderPyth}}); err != nil {
		t.Fatalf("Unsubscribe: %v", err)
	}
	mu.Lock()
	gotSym := lastUnsubSymbol
	mu.Unlock()
	if gotSym != "aapl" {
		t.Fatalf("wire unsubscribe equity symbol = %q, want %q", gotSym, "aapl")
	}

	// Verify PingInterval keepalive prevents StaleTimeout false disconnects on quiet channels.
	var pingCount int
	var pingMu sync.Mutex
	quietSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		for {
			var frame struct {
				Op  string `json:"op"`
				RID string `json:"rid"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame.Op == "ping" {
				pingMu.Lock()
				pingCount++
				pingMu.Unlock()
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "pong", RID: frame.RID})
			}
		}
	}))
	defer quietSrv.Close()

	disconnected := make(chan struct{}, 1)
	quietClient := New(Config{
		URL:                  "ws" + strings.TrimPrefix(quietSrv.URL, "http"),
		AutoReconnect:        &noReconnect,
		ControlFrameInterval: -1,
		StaleTimeout:         120 * time.Millisecond,
		StaleCheckInterval:   30 * time.Millisecond,
		PingInterval:         40 * time.Millisecond,
		OnDisconnected:       func() { disconnected <- struct{}{} },
	})
	defer func() { _ = quietClient.Close() }()
	if err := quietClient.Connect(ctx); err != nil {
		t.Fatalf("quietClient.Connect: %v", err)
	}
	time.Sleep(220 * time.Millisecond)
	select {
	case <-disconnected:
		t.Fatal("quiet PolyBolt client unexpectedly disconnected despite PingInterval keepalive")
	default:
	}
	pingMu.Lock()
	gotPings := pingCount
	pingMu.Unlock()
	if gotPings < 2 {
		t.Fatalf("expected >=2 keepalive pings, got %d", gotPings)
	}
}

func TestWave41PolyboltInflightOverlapMixedBatchAndPermanentReplayEviction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Concurrent same-key reservation overlap must NOT double-count toward MaxSubscriptions.
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		for {
			var frame struct {
				Op            string         `json:"op"`
				RID           string         `json:"rid"`
				Subscriptions []Subscription `json:"subscriptions"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame.Op == "subscribe" {
				for _, s := range frame.Subscriptions {
					_ = wsjson.Write(r.Context(), conn, Ack{Op: "subscribed", RID: frame.RID, Channel: s.Channel})
				}
			}
		}
	}))
	defer srv1.Close()

	noReconnect := false
	c1 := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv1.URL, "http"),
		AutoReconnect:        &noReconnect,
		ControlFrameInterval: -1,
	})
	defer func() { _ = c1.Close() }()
	if err := c1.Connect(ctx); err != nil {
		t.Fatalf("c1.Connect: %v", err)
	}
	// Pre-populate 63 confirmed subs + 1 overlapping key present in both c.subs and c.inflightSubs.
	c1.subsMu.Lock()
	for i := 0; i < MaxSubscriptions-1; i++ {
		sub := CryptoPriceSubscription(fmt.Sprintf("sym%dusd", i), ProviderBinance)
		c1.subs[subscriptionKey(&sub)] = sub
	}
	overlapSub := CryptoPriceSubscription("sym0usd", ProviderBinance)
	c1.inflightSubs[subscriptionKey(&overlapSub)] = 1
	c1.subsMu.Unlock()

	// Adding the 64th distinct key must succeed (63 + 0 inflightOnly + 1 = 64 <= 64).
	if _, err := c1.Subscribe(ctx, CryptoPriceSubscription("sym63usd", ProviderBinance)); err != nil {
		t.Fatalf("expected 64th distinct subscription to succeed despite overlapping inflight key, got %v", err)
	}

	// 2. Mixed batch: item 0 per-item error (4010), item 1 subscribed, item 2 frame-level sub_limit ->
	// BOTH item 0 error and item 2 sub_limit must be preserved alongside accepted item 1.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		for {
			var frame struct {
				Op            string         `json:"op"`
				RID           string         `json:"rid"`
				Subscriptions []Subscription `json:"subscriptions"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame.Op == "subscribe" && len(frame.Subscriptions) == 3 {
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "error", RID: frame.RID, Channel: frame.Subscriptions[0].Channel, Code: ErrorCodeChainlinkKeyRequired, Status: StatusChainlinkKeyRequired})
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "subscribed", RID: frame.RID, Channel: frame.Subscriptions[1].Channel})
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "error", RID: frame.RID, Channel: frame.Subscriptions[2].Channel, Code: ErrorCodeSubLimit})
			}
		}
	}))
	defer srv2.Close()

	c2 := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv2.URL, "http"),
		AutoReconnect:        &noReconnect,
		ControlFrameInterval: -1,
	})
	defer func() { _ = c2.Close() }()
	if err := c2.Connect(ctx); err != nil {
		t.Fatalf("c2.Connect: %v", err)
	}
	accepted, err := c2.Subscribe(ctx,
		CryptoPriceSubscription("btcusd", ProviderBinance),
		CryptoPriceSubscription("ethusd", ProviderBinance),
		CryptoPriceSubscription("solusd", ProviderBinance),
	)
	if len(accepted) != 1 {
		t.Fatalf("mixed batch accepted = %d, want 1", len(accepted))
	}
	if err == nil {
		t.Fatal("expected joined error from mixed batch")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, ErrorCodeChainlinkKeyRequired) || !strings.Contains(errMsg, ErrorCodeSubLimit) {
		t.Fatalf("expected both per-item (%s) and frame-level (%s) errors preserved, got: %v",
			ErrorCodeChainlinkKeyRequired, ErrorCodeSubLimit, err)
	}

	// 3. Permanent per-item error during reconnect replay must evict bad key and emit on Errors()
	// without tearing down the connection.
	var connCount atomic.Int32
	reconnected := make(chan struct{}, 2)
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connCount.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
		for {
			var frame struct {
				Op            string         `json:"op"`
				RID           string         `json:"rid"`
				Subscriptions []Subscription `json:"subscriptions"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame.Op == "subscribe" {
				for _, s := range frame.Subscriptions {
					if n >= 2 && s.Filter.Symbol == "badusd" {
						_ = wsjson.Write(r.Context(), conn, Ack{Op: "error", RID: frame.RID, Channel: s.Channel, Code: ErrorCodeChainlinkNotEntitled, Status: StatusChainlinkNotEntitled, Message: "feed not enabled"})
					} else {
						_ = wsjson.Write(r.Context(), conn, Ack{Op: "subscribed", RID: frame.RID, Channel: s.Channel})
					}
				}
				if n == 1 {
					// Trigger reconnect after initial subscribe succeeds.
					_ = conn.Close(websocket.StatusGoingAway, "force reconnect")
					return
				}
			}
		}
	}))
	defer srv3.Close()

	yesReconnect := true
	c3 := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv3.URL, "http"),
		AutoReconnect:        &yesReconnect,
		ControlFrameInterval: -1,
		OnReconnected: func() {
			select {
			case reconnected <- struct{}{}:
			default:
			}
		},
	})
	c3.backoffFn = func(int) time.Duration { return 20 * time.Millisecond }
	defer func() { _ = c3.Close() }()
	if err := c3.Connect(ctx); err != nil {
		t.Fatalf("c3.Connect: %v", err)
	}
	badSub := CryptoPriceSubscription("badusd", ProviderChainlink)
	goodSub := CryptoPriceSubscription("goodusd", ProviderBinance)
	if _, err := c3.Subscribe(ctx, badSub, goodSub); err != nil {
		t.Fatalf("c3.Subscribe: %v", err)
	}

	select {
	case <-reconnected:
	case <-ctx.Done():
		t.Fatal("timed out waiting for reconnect with permanent per-item eviction")
	}

	// Verify badSub was evicted while goodSub remained tracked.
	c3.subsMu.Lock()
	_, badExists := c3.subs[subscriptionKey(&badSub)]
	_, goodExists := c3.subs[subscriptionKey(&goodSub)]
	c3.subsMu.Unlock()
	if badExists {
		t.Fatal("expected permanently rejected badSub to be evicted from c.subs during replay")
	}
	if !goodExists {
		t.Fatal("expected healthy goodSub to remain tracked after replay")
	}

	// Drain Errors() to confirm chainlink_not_entitled was emitted asynchronously.
	foundDenial := false
	deadline := time.After(500 * time.Millisecond)
	for !foundDenial {
		select {
		case asyncErr := <-c3.Errors():
			var errAck *ErrorAck
			if errors.As(asyncErr, &errAck) && errAck.Code == ErrorCodeChainlinkNotEntitled && errAck.Message == "feed not enabled" && errAck.IsNonClosing() {
				foundDenial = true
			}
		case <-deadline:
			t.Fatal("expected async chainlink_not_entitled ErrorAck on client.Errors()")
		}
	}
	if got := connCount.Load(); got != 2 {
		t.Fatalf("expected exactly 2 connections (no reconnect thrash), got %d", got)
	}
}

func TestWave5PolyboltInitialConnectNoLeakPacingReconnectSetAccessTokenAndReplayJoin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Failed initial Connect (server drops with retryable 4003 during auth) must NOT spawn background reconnectLoop
	// and must NOT send ping frames before auth finishes.
	var dialCount atomic.Int32
	var preAuthPings atomic.Int32
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dialCount.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			var frame struct {
				Op  string `json:"op"`
				RID string `json:"rid"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame.Op == "ping" {
				preAuthPings.Add(1)
			}
			if frame.Op == "auth" {
				// Simulate retryable 4003 drop mid-auth on initial Connect.
				time.Sleep(30 * time.Millisecond)
				_ = conn.Close(CloseServerDraining, "draining")
				return
			}
		}
	}))
	defer srv1.Close()

	yesReconnect := true
	c1 := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv1.URL, "http"),
		AccessToken:          "tok-1",
		AutoReconnect:        &yesReconnect,
		ControlFrameInterval: -1,
		PingInterval:         10 * time.Millisecond,
	})
	c1.backoffFn = func(int) time.Duration { return 10 * time.Millisecond }
	c1.drainingDelayFn = func() time.Duration { return 10 * time.Millisecond }
	defer func() { _ = c1.Close() }()

	if err := c1.Connect(ctx); err == nil {
		t.Fatal("expected initial Connect to fail on mid-auth 4003 close")
	}
	time.Sleep(120 * time.Millisecond)
	if got := dialCount.Load(); got != 1 {
		t.Fatalf("failed initial Connect leaked background reconnects: dialCount=%d, want 1", got)
	}
	if got := preAuthPings.Load(); got != 0 {
		t.Fatalf("pingLoop sent %d pings before Authenticate completed", got)
	}

	// 2. SetAccessToken allows recovering from 1008 CloseTokenExpired while preserving tracked c.subs.
	var replayedOnNewToken atomic.Bool
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		var authedToken string
		for {
			var frame struct {
				Op            string            `json:"op"`
				RID           string            `json:"rid"`
				Auth          map[string]string `json:"auth"`
				Subscriptions []Subscription    `json:"subscriptions"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			switch frame.Op {
			case "auth":
				authedToken = frame.Auth["accessToken"]
				_ = wsjson.Write(r.Context(), conn, Ack{Op: "authed", RID: frame.RID})
			case "subscribe":
				for _, s := range frame.Subscriptions {
					_ = wsjson.Write(r.Context(), conn, Ack{Op: "subscribed", RID: frame.RID, Channel: s.Channel})
				}
				if authedToken == "expired-tok" {
					_ = conn.Close(CloseTokenExpired, "token expired")
					return
				}
				if authedToken == "fresh-tok" && len(frame.Subscriptions) == 1 && frame.Subscriptions[0].Filter.Symbol == "btcusd" {
					replayedOnNewToken.Store(true)
				}
			}
		}
	}))
	defer srv2.Close()

	disconnected := make(chan struct{}, 2)
	c2 := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv2.URL, "http"),
		AccessToken:          "expired-tok",
		AutoReconnect:        &yesReconnect,
		ControlFrameInterval: -1,
		OnDisconnected: func() {
			select {
			case disconnected <- struct{}{}:
			default:
			}
		},
	})
	defer func() { _ = c2.Close() }()
	if err := c2.Connect(ctx); err != nil {
		t.Fatalf("c2.Connect: %v", err)
	}
	if _, err := c2.Subscribe(ctx, CryptoPriceSubscription("btcusd", ProviderBinance)); err != nil {
		t.Fatalf("c2.Subscribe: %v", err)
	}
	select {
	case <-disconnected:
	case <-ctx.Done():
		t.Fatal("timed out waiting for 1008 disconnect")
	}
	if err := c2.SetAccessToken("fresh-tok"); err != nil {
		t.Fatalf("SetAccessToken: %v", err)
	}
	if err := c2.Connect(ctx); err != nil {
		t.Fatalf("c2 reconnect with fresh token: %v", err)
	}
	if !replayedOnNewToken.Load() {
		t.Fatal("expected tracked btcusd subscription to replay after SetAccessToken + Connect")
	}

	// 3. sendAndWait across pacing-sleep reconnect binds pending waiter to the post-sleep socket (no orphaned write).
	var subReceivedOnSecond atomic.Bool
	var srv3Conns atomic.Int32
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := srv3Conns.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			var frame struct {
				Op            string         `json:"op"`
				RID           string         `json:"rid"`
				Subscriptions []Subscription `json:"subscriptions"`
			}
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame.Op == "subscribe" {
				if n >= 2 {
					for _, s := range frame.Subscriptions {
						if s.Filter.Symbol == "ethusd" {
							subReceivedOnSecond.Store(true)
						}
					}
				}
				for _, s := range frame.Subscriptions {
					_ = wsjson.Write(r.Context(), conn, Ack{Op: "subscribed", RID: frame.RID, Channel: s.Channel})
				}
				if n == 1 {
					// Immediately drop conn 1 so the second paced Subscribe sleeps across reconnect.
					_ = conn.Close(websocket.StatusGoingAway, "bounce")
					return
				}
			}
		}
	}))
	defer srv3.Close()

	c3 := New(Config{
		URL:                  "ws" + strings.TrimPrefix(srv3.URL, "http"),
		AutoReconnect:        &yesReconnect,
		ControlFrameInterval: 150 * time.Millisecond,
	})
	c3.backoffFn = func(int) time.Duration { return 10 * time.Millisecond }
	defer func() { _ = c3.Close() }()
	if err := c3.Connect(ctx); err != nil {
		t.Fatalf("c3.Connect: %v", err)
	}
	if _, err := c3.Subscribe(ctx, CryptoPriceSubscription("btcusd", ProviderBinance)); err != nil {
		t.Fatalf("c3 initial Subscribe: %v", err)
	}
	// Second subscribe enters pacing sleep while conn 1 bounces and reconnects to conn 2.
	acks, err := c3.Subscribe(ctx, CryptoPriceSubscription("ethusd", ProviderBinance))
	if err != nil || len(acks) != 1 || !subReceivedOnSecond.Load() {
		t.Fatalf("paced Subscribe across reconnect: acks=%d, receivedOnSecond=%v, err=%v", len(acks), subReceivedOnSecond.Load(), err)
	}
}
