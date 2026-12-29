package polybolt

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.uber.org/atomic"

	"github.com/bububa/polymarket-client/clob"
)

func TestValidateSubscriptionRules(t *testing.T) {
	valid := []Subscription{
		CryptoPriceSubscription("btcusd", ProviderChainlink),
		CryptoPriceSubscription("ethusd", ProviderBinance),
		EquityPriceSubscription("aapl", ProviderPyth),
		EquityPriceSubscription("AAPL", ProviderPyth),
		EquityPriceSubscription("BRK.B", ProviderPyth),
		EquityPriceSubscription("EUR/USD", ProviderChainlink),
		CryptoTwapSubscription("btcusd", ProviderChainlink),
		EquityTwapSubscription("eurusd", ProviderChainlink),
		PolymarketPriceSubscription("1234567890"),
		EsportsSeriesSubscription("42", ProviderGrid),
		EsportsSeriesSubscription("42"),
	}
	for i := range valid {
		if err := ValidateSubscription(&valid[i]); err != nil {
			t.Fatalf("expected valid subscription %+v, got %v", valid[i], err)
		}
	}

	invalid := []Subscription{
		{Channel: ChannelPriceCrypto, Filter: Filter{Symbol: "btcusdt", Provider: ProviderBinance}},
		{Channel: ChannelPriceCrypto, Filter: Filter{Symbol: "btc/usd", Provider: ProviderChainlink}},
		{Channel: ChannelPriceCrypto, Filter: Filter{Symbol: "BTCUSD", Provider: ProviderChainlink}},
		{Channel: ChannelPriceCrypto, Filter: Filter{Symbol: "btcusd"}},
		{Channel: ChannelPriceCrypto, Filter: Filter{Symbol: "btcusd", Provider: ProviderMassive}},
		{Channel: ChannelPriceCryptoTwap, Filter: Filter{Symbol: "btcusd", WindowSeconds: 30, Provider: ProviderChainlink}},
		{Channel: ChannelPriceEquity, Filter: Filter{Symbol: "aapl$", Provider: ProviderPyth}},
		{Channel: ChannelPriceEquity, Filter: Filter{Symbol: "aapl ", Provider: ProviderPyth}},
		{Channel: ChannelPricePolymarket, Filter: Filter{AssetID: "abc"}},
		{Channel: ChannelEsportsSeries, Filter: Filter{EventID: "012"}},
	}
	for i := range invalid {
		if err := ValidateSubscription(&invalid[i]); err == nil {
			t.Fatalf("expected error for invalid subscription %+v", invalid[i])
		}
	}
}

func TestAuthSubscribeSnapshotAndLiveUpdates(t *testing.T) {
	var sawAuth bool
	var sawChainlinkKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			op, _ := frame["op"].(string)
			rid, _ := frame["rid"].(string)
			switch op {
			case "auth":
				sawAuth = true
				sawChainlinkKey, _ = frame["chainlink_api_key"].(string)
				_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "authed", "rid": rid})
			case "ping":
				_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "pong", "rid": rid})
			case "subscribe":
				subs, _ := frame["subscriptions"].([]any)
				for _, raw := range subs {
					item := raw.(map[string]any)
					ch := item["channel"].(string)
					filter := item["filter"].(map[string]any)
					prov, _ := filter["provider"].(string)
					_ = wsjson.Write(r.Context(), conn, map[string]any{
						"op":       "subscribed",
						"channel":  ch,
						"rid":      rid,
						"provider": prov,
					})
				}
				// Send equity snapshot + live carried-forward closed update
				_ = wsjson.Write(r.Context(), conn, map[string]any{
					"v": 1, "channel": "price.equity", "seq": 1, "ts": 1792526399800, "snapshot": true,
					"payload": map[string]any{
						"symbol": "aapl", "source": "pyth", "market_status": "open",
						"data": []map[string]any{{"timestamp": 1792526399000, "value": 262.71, "full_accuracy_value": "262.71"}},
					},
				})
				_ = wsjson.Write(r.Context(), conn, map[string]any{
					"v": 1, "channel": "price.equity", "seq": 2, "ts": 1792526399800,
					"payload": map[string]any{
						"symbol": "aapl", "value": 262.71, "full_accuracy_value": "262.71",
						"timestamp": 1792526399800, "received_at": 1792526401200,
						"is_carried_forward": true, "source": "pyth", "market_status": "closed",
					},
				})
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client := New(Config{
		URL: wsURL,
		Credentials: &clob.Credentials{
			Key:        "api-key",
			Secret:     "secret",
			Passphrase: "pass",
		},
		ChainlinkAPIKey: "cl-username-123",
	})
	defer func() { _ = client.Close() }()

	if err := client.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !sawAuth || sawChainlinkKey != "cl-username-123" {
		t.Fatalf("auth = %v, chainlink_api_key = %q", sawAuth, sawChainlinkKey)
	}
	if err := client.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}

	acks, err := client.Subscribe(context.Background(),
		CryptoTwapSubscription("btcusd", ProviderChainlink),
		EquityPriceSubscription("aapl", ProviderPyth),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(acks) != 2 || acks[0].Provider != ProviderChainlink || acks[1].Provider != ProviderPyth {
		t.Fatalf("acks = %+v", acks)
	}

	env1 := <-client.Events()
	if !env1.Snapshot || env1.Seq != 1 || env1.Channel != ChannelPriceEquity {
		t.Fatalf("env1 = %+v", env1)
	}
	var snap EquitySnapshot
	if err := env1.DecodeEquitySnapshot(&snap); err != nil {
		t.Fatal(err)
	}
	if snap.Symbol != "aapl" || snap.MarketStatus != MarketStatusOpen || len(snap.Data) != 1 || snap.Data[0].FullAccuracyValue != "262.71" {
		t.Fatalf("snapshot = %+v", snap)
	}

	env2 := <-client.Events()
	var pt EquityPoint
	if err := env2.DecodeEquityPoint(&pt); err != nil {
		t.Fatal(err)
	}
	if pt.MarketStatus != MarketStatusClosed || pt.IsCarriedForward == nil || !*pt.IsCarriedForward || pt.ReceivedAt == nil || *pt.ReceivedAt != 1792526401200 {
		t.Fatalf("live point = %+v", pt)
	}
}

func TestNonClosingErrors4010And4011KeepConnectionOpen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			op, _ := frame["op"].(string)
			rid, _ := frame["rid"].(string)
			switch op {
			case "auth":
				_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "authed", "rid": rid})
			case "subscribe":
				subs := frame["subscriptions"].([]any)
				item := subs[0].(map[string]any)
				ch := item["channel"].(string)
				filter := item["filter"].(map[string]any)
				prov, _ := filter["provider"].(string)
				switch prov {
				case "":
					_ = wsjson.Write(r.Context(), conn, map[string]any{
						"op": "error", "code": ErrorCodeProviderRequired, "status": StatusProviderRequired, "channel": ch, "rid": rid,
					})
				case "chainlink":
					_ = wsjson.Write(r.Context(), conn, map[string]any{
						"op": "error", "code": ErrorCodeChainlinkKeyRequired, "status": StatusChainlinkKeyRequired, "channel": ch, "rid": rid,
					})
				}
			case "ping":
				_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "pong", "rid": rid})
			}
		}
	}))
	defer srv.Close()

	client := New(Config{
		URL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		Credentials: &clob.Credentials{Key: "k", Secret: "s", Passphrase: "p"},
	})
	defer func() { _ = client.Close() }()

	if err := client.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	_, err := client.Subscribe(context.Background(), CryptoPriceSubscription("btcusd", ProviderChainlink))
	var errAck *ErrorAck
	if !errors.As(err, &errAck) || errAck.Code != ErrorCodeChainlinkKeyRequired || errAck.Status != StatusChainlinkKeyRequired || !errAck.IsNonClosing() {
		t.Fatalf("expected 4010 ErrorAck, got %v", err)
	}

	_, err = client.SubscribeRaw(context.Background(), Subscription{Channel: ChannelPriceCrypto, Filter: Filter{Symbol: "btcusd"}})
	if !errors.As(err, &errAck) || errAck.Code != ErrorCodeProviderRequired || errAck.Status != StatusProviderRequired || !errAck.IsNonClosing() {
		t.Fatalf("expected 4011 ErrorAck, got %v", err)
	}

	// Connection must remain open after 4010/4011.
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("expected open connection after non-closing error acks, got %v", err)
	}
}

func TestCloseCode4003ReconnectsAndReplaysWhile4008Stops(t *testing.T) {
	t.Run("4003 draining reconnects and replays", func(t *testing.T) {
		var conns atomic.Int32
		replayed := make(chan Subscription, 2)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := conns.Add(1)
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = conn.CloseNow() }()
			for {
				var frame map[string]any
				if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
					return
				}
				op, _ := frame["op"].(string)
				rid, _ := frame["rid"].(string)
				switch op {
				case "auth":
					_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "authed", "rid": rid})
				case "subscribe":
					raw, _ := json.Marshal(frame["subscriptions"])
					var subs []Subscription
					_ = json.Unmarshal(raw, &subs)
					for _, s := range subs {
						_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "subscribed", "channel": s.Channel, "rid": rid, "provider": s.Filter.Provider})
					}
					if n == 1 {
						_ = conn.Close(CloseServerDraining, "draining")
						return
					}
					for _, s := range subs {
						replayed <- s
					}
				}
			}
		}))
		defer srv.Close()

		reconnected := make(chan struct{}, 2)
		client := New(Config{
			URL:             "ws" + strings.TrimPrefix(srv.URL, "http"),
			Credentials:     &clob.Credentials{Key: "k", Secret: "s", Passphrase: "p"},
			DrainingDelayFn: func() time.Duration { return 10 * time.Millisecond },
			OnReconnected: func() {
				select {
				case reconnected <- struct{}{}:
				default:
				}
			},
		})
		defer func() { _ = client.Close() }()

		if err := client.Connect(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Subscribe(context.Background(), CryptoPriceSubscription("btcusd", ProviderPyth)); err != nil {
			t.Fatal(err)
		}

		select {
		case sub := <-replayed:
			if sub.Channel != ChannelPriceCrypto || sub.Filter.Symbol != "btcusd" || sub.Filter.Provider != ProviderPyth {
				t.Fatalf("replayed = %+v", sub)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for replay after 4003")
		}
		select {
		case <-reconnected:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for OnReconnected")
		}
	})

	t.Run("4008 policy violation does not reconnect", func(t *testing.T) {
		var conns atomic.Int32
		closePolicy := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conns.Add(1)
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = conn.CloseNow() }()
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			if frame["op"] == "auth" {
				if err := wsjson.Write(r.Context(), conn, map[string]any{"op": "authed", "rid": frame["rid"]}); err != nil {
					return
				}
			}
			// Wait until Connect finishes authentication and marks the socket ready.
			// This test exercises a policy close of an established connection.
			select {
			case <-closePolicy:
			case <-t.Context().Done():
				return
			}
			_ = conn.Close(ClosePolicyViolation, "sub_limit")
		}))
		defer srv.Close()

		disconnected := make(chan struct{}, 1)
		client := New(Config{
			URL:                "ws" + strings.TrimPrefix(srv.URL, "http"),
			Credentials:        &clob.Credentials{Key: "k", Secret: "s", Passphrase: "p"},
			ReconnectBackoffFn: func(int) time.Duration { return 10 * time.Millisecond },
			OnDisconnected: func() {
				select {
				case disconnected <- struct{}{}:
				default:
				}
			},
		})
		defer func() { _ = client.Close() }()

		if err := client.Connect(context.Background()); err != nil {
			t.Fatal(err)
		}
		close(closePolicy)
		select {
		case err := <-client.Errors():
			var closeErr *CloseError
			if !errors.As(err, &closeErr) || closeErr.Code != ClosePolicyViolation || closeErr.ShouldReconnect() {
				t.Fatalf("expected 4008 CloseError with ShouldReconnect=false, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for 4008 close error")
		}
		select {
		case <-disconnected:
		case <-time.After(2 * time.Second):
			t.Fatal("expected OnDisconnected after 4008")
		}
		time.Sleep(50 * time.Millisecond)
		if conns.Load() != 1 {
			t.Fatalf("expected no reconnect on 4008, got %d connections", conns.Load())
		}
	})
}

func TestPolyBoltRemediationHardening(t *testing.T) {
	// String-encoded value + CryptoPoint carried-forward fields.
	env := Envelope{
		V:       1,
		Channel: ChannelPriceCrypto,
		Payload: json.RawMessage(`{"symbol":"btcusd","value":"95000.25","full_accuracy_value":"95000.25","timestamp":1765000000000,"source":"chainlink","received_at":1765000000100,"is_carried_forward":true}`),
	}
	var cp CryptoPoint
	err := env.DecodeCryptoPoint(&cp)
	if err != nil || cp.Value != 95000.25 || cp.ReceivedAt == nil || *cp.ReceivedAt != 1765000000100 || cp.IsCarriedForward == nil || !*cp.IsCarriedForward {
		t.Fatalf("DecodeCryptoPoint = %+v, err=%v", cp, err)
	}
	if err := env.DecodeCryptoPoint(nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("DecodeCryptoPoint(nil) = %v, want ErrNilOutput", err)
	}

	// Empty cold-token / null payloads return ErrEmptyPayload.
	var bba BestBidAsk
	if err := (&Envelope{Payload: json.RawMessage(`[]`)}).DecodeBestBidAsk(&bba); !errors.Is(err, ErrEmptyPayload) {
		t.Fatalf("DecodeBestBidAsk([]) = %v, want ErrEmptyPayload", err)
	}
	var esp EsportsSeriesDoc
	if err := (&Envelope{Payload: json.RawMessage(`null`)}).DecodeEsportsSeries(&esp); !errors.Is(err, ErrEmptyPayload) {
		t.Fatalf("DecodeEsportsSeries(null) = %v, want ErrEmptyPayload", err)
	}

	// Normalized subscriptionKey deduplicates leading zeros and equity casing.
	s1 := PolymarketPriceSubscription("000123")
	s2 := PolymarketPriceSubscription("123")
	if subscriptionKey(&s1) != subscriptionKey(&s2) {
		t.Fatal("expected normalized asset_id subscriptionKey to match")
	}
	eq1 := Subscription{Channel: ChannelPriceEquity, Filter: Filter{Symbol: "AAPL", Provider: ProviderPyth}}
	eq2 := EquityPriceSubscription("aapl", ProviderPyth)
	if subscriptionKey(&eq1) != subscriptionKey(&eq2) {
		t.Fatal("expected normalized equity symbol subscriptionKey to match")
	}

	// Frame-level error ack returns immediately on multi-item batch (no 30s hang) + RenewAccessToken works in place.
	renewedTokens := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			var frame map[string]any
			if err := wsjson.Read(r.Context(), conn, &frame); err != nil {
				return
			}
			op, _ := frame["op"].(string)
			rid, _ := frame["rid"].(string)
			switch op {
			case "auth":
				if auth, ok := frame["auth"].(map[string]any); ok {
					if tok, ok := auth["accessToken"].(string); ok {
						renewedTokens <- tok
					}
				}
				_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "authed", "rid": rid})
			case "subscribe":
				// Single frame-level error for a 2-item batch.
				_ = wsjson.Write(r.Context(), conn, map[string]any{"op": "error", "code": ErrorCodeRateLimited, "rid": rid})
			}
		}
	}))
	defer srv.Close()

	client := New(Config{
		URL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		AccessToken: "tok-1",
		AckTimeout:  10 * time.Second,
	})
	defer func() { _ = client.Close() }()

	if err := client.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := <-renewedTokens; got != "tok-1" {
		t.Fatalf("initial token = %q, want tok-1", got)
	}

	start := time.Now()
	_, err = client.Subscribe(context.Background(),
		CryptoPriceSubscription("btcusd", ProviderPyth),
		CryptoPriceSubscription("ethusd", ProviderPyth),
	)
	var errAck *ErrorAck
	if !errors.As(err, &errAck) || errAck.Code != ErrorCodeRateLimited {
		t.Fatalf("expected rate_limited ErrorAck, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("frame-level batch error took %v; expected immediate completion", elapsed)
	}

	if err := client.RenewAccessToken(context.Background(), "tok-2"); err != nil {
		t.Fatal(err)
	}
	if got := <-renewedTokens; got != "tok-2" {
		t.Fatalf("renewed token = %q, want tok-2", got)
	}
}

func TestPolyBoltRetryAfterOn429AndAuthExpiredStopsReconnect(t *testing.T) {
	t.Run("429 Retry-After sets CloseError.RetryAfter", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
		}))
		defer srv.Close()

		client := New(Config{URL: "ws" + strings.TrimPrefix(srv.URL, "http")})
		defer func() { _ = client.Close() }()

		err := client.Connect(context.Background())
		var closeErr *CloseError
		if !errors.As(err, &closeErr) || closeErr.HTTPStatus != http.StatusTooManyRequests || closeErr.RetryAfter != 2*time.Second {
			t.Fatalf("expected 429 CloseError with RetryAfter=2s, got %+v", err)
		}
	})

	t.Run("auth_expired stops reconnect while auth_unavailable is retryable", func(t *testing.T) {
		if !isNonRetryableAuthError(&ErrorAck{Code: ErrorCodeAuthExpired}) {
			t.Fatal("auth_expired must stop reconnect")
		}
		if !isNonRetryableAuthError(&ErrorAck{Code: ErrorCodeAuthAttempts}) {
			t.Fatal("auth_attempts must stop reconnect")
		}
		if isNonRetryableAuthError(&ErrorAck{Code: ErrorCodeAuthUnavailable}) {
			t.Fatal("auth_unavailable should remain retryable")
		}
	})
}

func TestEsportsGameAndPlayFields(t *testing.T) {
	env := Envelope{Payload: json.RawMessage(`{"games":[{"number":1,"clock":{"seconds":30},"teams":[{"team_id":"A","players":[{"name":"P","kills":0,"buffs":[{"kind":"shield"}]}]}],"rounds":[{"number":2}]}],"recent_plays":[{"game":1,"occurred_at_ms":123,"player_name":"P"}]}`)}
	var doc EsportsSeriesDoc
	if err := env.DecodeEsportsSeries(&doc); err != nil {
		t.Fatal(err)
	}
	game := doc.Games[0]
	player := game.Teams[0].Players[0]
	if game.Clock.Seconds != 30 || game.Rounds[0].Number != 2 || player.Kills == nil || *player.Kills != 0 || player.Buffs[0].Kind != "shield" || *doc.RecentPlays[0].OccurredAtMs != 123 {
		t.Fatalf("%+v", doc)
	}
	for _, ack := range []Ack{{Code: "chainlink_not_entitled"}, {Status: 4012}, {Code: ErrorCodeBadFilter}} {
		if !isPermanentPerItemErrorAck(ack) {
			t.Fatal(ack)
		}
	}
}
