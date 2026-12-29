package ws_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/perps"
	"github.com/bububa/polymarket-client/perps/ws"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var accountCredentials = perps.Credentials{
	Proxy: "0x9965507D1a55bcC2695C58ba16FB37d819B0A4dc", Secret: "mock-perps-secret",
}

func portfolioSnapshot(accountValue string) string {
	return `{"positions":[],"margin":{"total_account_value":"` + accountValue + `","available_order_margin":"0",
		"total_initial_margin":"0","total_maintenance_margin":"0","total_position_value":"0"},
		"withdrawable":"0","in_liquidation":false,"fee_tier":0,"timestamp":0}`
}

func expectAuth(s socketPeer, reply string) bool {
	s.t.Helper()
	var req struct {
		ID      uint64 `json:"id,omitempty"`
		Request string `json:"req,omitempty"`
		Op      struct {
			Type string `json:"type,omitempty"`
			Args struct {
				Proxy  string `json:"proxy,omitempty"`
				Secret string `json:"secret,omitempty"`
			} `json:"args,omitzero"`
		} `json:"op,omitzero"`
	}
	if err := wsjson.Read(s.ctx, s.conn, &req); err != nil {
		s.t.Errorf("read authentication: %v", err)
		return false
	}
	if req.ID == 0 || req.Request != "post" || req.Op.Type != "auth" ||
		req.Op.Args.Proxy != accountCredentials.Proxy || req.Op.Args.Secret != accountCredentials.Secret {
		s.t.Error("expected credential auth frame")
		return false
	}
	if reply != "" {
		s.ack(request{ID: req.ID + 50}, `{"status":"err","error":"unrelated"}`)
		s.ack(request{ID: req.ID}, reply)
	}
	return true
}

func TestCorporateActionsAndPrivateTradeHistory(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			if !expectAuth(s, `{"status":"ok"}`) {
				return
			}
			req, ok := s.expect("sub", "corporate-actions::97", "trade-history", "portfolio")
			if !ok {
				return
			}
			s.ack(req, `[{"status":"ok"},{"status":"ok"},{"status":"ok"}]`)
			s.send(`{"ch":"corporate-actions::97","ets":100,"ts":101,"sq":30,"data":{
				"instrument_id":97,"kind":"split","old_shares":"1","new_shares":"8","share_unit_version":1}}`)
			s.send(`{"ch":"trade-history","ets":100,"ts":101,"sq":31,"data":[{"type":"stock_split","position_delta":"7"}]}`)
			s.send(`{"ch":"portfolio","ets":100,"ts":102,"sq":32,"data":{
				"sequence":32,"positions":[{"instrument_id":97,"size":"1","sequence":31,"share_unit_version":1}],
				"margin":{"total_account_value":"0","available_order_margin":"0","total_initial_margin":"0",
				"total_maintenance_margin":"0","total_position_value":"1"},
				"withdrawable":"0","in_liquidation":false,"fee_tier":0,"timestamp":102}}`)
			s.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	iid := perps.InstrumentID(97)
	_, err := client.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicCorporateActions, InstrumentID: &iid},
		ws.Subscription{Topic: ws.TopicTradeHistory}, ws.Subscription{Topic: ws.TopicPortfolio})
	noError(t, err)
	action, ok := nextEvent(t, client).(ws.CorporateActionEvent)
	if !ok || action.Action.ShareUnitVersion == nil || *action.Action.ShareUnitVersion != 1 || action.Action.NewShares != "8" {
		t.Fatalf("corporate action = %+v", action)
	}
	history, ok := nextEvent(t, client).(ws.TradeHistoryEvent)
	if !ok || string(history.Data) != `[{"type":"stock_split","position_delta":"7"}]` {
		t.Fatalf("trade history = %+v", history)
	}
	portfolio, ok := nextEvent(t, client).(ws.PortfolioEvent)
	if !ok || portfolio.Portfolio.Sequence == nil || *portfolio.Portfolio.Sequence != 32 ||
		len(portfolio.Portfolio.Positions) != 1 || portfolio.Portfolio.Positions[0].ShareUnitVersion == nil ||
		*portfolio.Portfolio.Positions[0].ShareUnitVersion != *action.Action.ShareUnitVersion {
		t.Fatalf("portfolio after share-unit change = %+v", portfolio)
	}
}

func TestFundsUpdatesAcceptObjectsAndBatches(t *testing.T) {
	t.Parallel()
	const deposit = `{"hash":"0x","asset":"pUSD","amount":"10","status":"confirmed"}`
	const withdrawal = `{"withdraw_id":17,"asset":"pUSD","amount":"2","fee":"0","hash":"0x","status":"confirmed"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			if !expectAuth(s, `{"status":"ok"}`) {
				return
			}
			req, ok := s.expect("sub", "deposits", "withdrawals")
			if !ok {
				return
			}
			s.ack(req, `[{"status":"ok"},{"status":"ok"}]`)
			s.send(`{"ch":"deposits","ts":101,"sq":1,"data":` + deposit + `}`)
			s.send(`{"ch":"withdrawals","ts":102,"sq":1,"data":` + withdrawal + `}`)
			s.send(`{"ch":"deposits","ts":103,"sq":2,"data":[` + deposit + `,` + deposit + `]}`)
			s.send(`{"ch":"withdrawals","ts":104,"sq":2,"data":[` + withdrawal + `,` + withdrawal + `]}`)
			s.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL), ws.WithCredentials(accountCredentials), ws.WithAutoReconnect(false))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	_, err := client.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicDeposits}, ws.Subscription{Topic: ws.TopicWithdrawals})
	noError(t, err)
	for _, count := range []int{1, 2} {
		in, ok := nextEvent(t, client).(ws.DepositsEvent)
		if !ok || in.Sequence != uint64(count) || len(in.Deposits) != count || in.Deposits[0].Amount != "10" {
			t.Fatalf("deposit update = %+v", in)
		}
		out, ok := nextEvent(t, client).(ws.WithdrawalsEvent)
		if !ok || out.Sequence != uint64(count) || len(out.Withdrawals) != count || out.Withdrawals[0].WithdrawalID != 17 {
			t.Fatalf("withdrawal update = %+v", out)
		}
	}
}

func TestAuthenticatedReplayAndRecovery(t *testing.T) {
	t.Parallel()
	var connections atomic.Int32
	drop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := connections.Add(1)
		accept(t, w, r, func(s socketPeer) {
			if attempt == 2 {
				if expectAuth(s, `{"status":"err","error":"ip_rate_limited"}`) {
					s.waitForClose()
				}
				return
			}
			if !expectAuth(s, `{"status":"ok","pod":"auth-pod"}`) {
				return
			}
			if attempt == 1 {
				req, ok := s.expect("sub", "portfolio", "notifications", "builderFills")
				if !ok {
					return
				}
				s.ack(req, `[{"status":"ok"},{"status":"ok"},{"status":"ok"}]`)
				select {
				case <-drop:
				case <-s.ctx.Done():
					t.Error(s.ctx.Err())
				}
				return
			}
			if attempt != 3 {
				t.Errorf("unexpected connection %d", attempt)
				return
			}
			req, ok := s.expect("sub", "builderFills", "notifications", "portfolio")
			if !ok {
				return
			}
			s.send(`{"ch":"portfolio","ts":10,"sq":4,"data":` + portfolioSnapshot("56.78") + `}`)
			s.send(`{"ch":"notifications","ts":11,"sq":9,"data":{"id":"one","type":"position_opened"}}`)
			s.ack(req, `[{"status":"err","error":"builder_disabled"},{"status":"ok"},{"status":"ok"}]`)
			s.send(`{"ch":"notifications","ts":12,"sq":9,"data":{"id":"two","type":"position_closed"}}`)
			s.send(`{"ch":"notifications","ts":13,"sq":30,"type":"resync"}`)
			s.send(`{"ch":"portfolio","ts":14,"sq":6,"data":` + portfolioSnapshot("60.00") + `}`)
			s.waitForClose()
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	if c.Pod() != "auth-pod" {
		t.Fatalf("pod = %q", c.Pod())
	}
	_, err := c.Subscribe(t.Context(),
		ws.Subscription{Topic: ws.TopicPortfolio},
		ws.Subscription{Topic: ws.TopicNotifications},
		ws.Subscription{Topic: ws.TopicBuilderFills},
	)
	noError(t, err)
	close(drop)
	_ = nextError(t, c) // transport interruption
	err = nextError(t, c)
	if reject, ok := errors.AsType[*ws.AuthError](err); !ok || reject.Code != "ip_rate_limited" {
		t.Fatalf("expected temporary authentication rate limit, got %v", err)
	}
	err = nextError(t, c)
	if reject, ok := errors.AsType[*ws.SubscriptionError](err); !ok || reject.Ack.Channel != "builderFills" {
		t.Fatalf("private partial replay result = %v", err)
	}
	if event, ok := nextEvent(t, c).(ws.ResyncEvent); !ok || event.Channel != "" ||
		!slices.Equal(event.RejectedSubscriptions, []ws.ReplayRejection{{Channel: "builderFills", Error: "builder_disabled"}}) {
		t.Fatalf("expected global resync, got %+v", event)
	}
	if event, ok := nextEvent(t, c).(ws.PortfolioEvent); !ok || event.Portfolio.Margin.TotalAccountValue != "56.78" {
		t.Fatalf("pre-ACK portfolio event = %+v", event)
	}
	for _, id := range []string{"one", "two"} {
		if event, ok := nextEvent(t, c).(ws.NotificationEvent); !ok || event.Notification.ID != id {
			t.Fatalf("notification event = %+v, want %s", event, id)
		}
	}
	if event, ok := nextEvent(t, c).(ws.ResyncEvent); !ok || event.Reason != ws.ResyncServer ||
		event.Channel != "notifications" || event.Sequence != 30 {
		t.Fatalf("server resync = %+v", event)
	}
	if event, ok := nextEvent(t, c).(ws.ResyncEvent); !ok || event.Reason != ws.ResyncSequenceGap ||
		event.Channel != "portfolio" || event.PreviousSequence != 4 || event.Sequence != 6 {
		t.Fatalf("sequence gap = %+v", event)
	}
	if event, ok := nextEvent(t, c).(ws.PortfolioEvent); !ok || event.Portfolio.Margin.TotalAccountValue != "60.00" {
		t.Fatalf("portfolio event after gap = %+v", event)
	}
}

func TestReplayRejectionWhenErrorsFull(t *testing.T) {
	t.Parallel()
	dropFirst := make(chan struct{})
	var connections atomic.Int32
	// These channels sort ahead of notifications and saturate Errors during replay.
	const publicChannels = 20
	var channels []string
	var subscriptions []ws.Subscription
	for i := range publicChannels {
		channels = append(channels, fmt.Sprintf("bbo::%d", i))
		id := perps.InstrumentID(i)
		subscriptions = append(subscriptions, ws.Subscription{Topic: ws.TopicBBO, InstrumentID: &id})
	}
	channels = append(channels, "notifications", "portfolio")
	subscriptions = append(subscriptions, ws.Subscription{Topic: ws.TopicNotifications}, ws.Subscription{Topic: ws.TopicPortfolio})
	replayChannels := slices.Clone(channels)
	slices.Sort(replayChannels)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := connections.Add(1)
		accept(t, w, r, func(s socketPeer) {
			if !expectAuth(s, `{"status":"ok"}`) {
				return
			}
			switch attempt {
			case 1:
				req, ok := s.expect("sub", channels...)
				if !ok {
					return
				}
				s.ack(req, `[`+strings.Repeat(`{"status":"ok"},`, len(channels)-1)+`{"status":"ok"}]`)
				select {
				case <-dropFirst:
				case <-s.ctx.Done():
					t.Error(s.ctx.Err())
				}
			case 2:
				req, ok := s.expect("sub", replayChannels...)
				if !ok {
					return
				}
				s.send(`{"ch":"portfolio","ts":2,"sq":4,"data":` + portfolioSnapshot("7.25") + `}`)
				s.ack(req, `[`+strings.Repeat(`{"status":"err","error":"unavailable"},`, publicChannels)+
					`{"status":"err","error":"notifications_disabled","ref":"retry-2"},{"status":"ok"}]`)
				s.waitForClose()
			default:
				t.Errorf("unexpected connection %d", attempt)
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	_, err := c.Subscribe(t.Context(), subscriptions...)
	noError(t, err)
	close(dropFirst)

	marker, ok := nextEvent(t, c).(ws.ResyncEvent)
	if len(c.Errors()) != cap(c.Errors()) {
		t.Fatal("expected a full error channel")
	}
	want := ws.ReplayRejection{Channel: "notifications", Error: "notifications_disabled", Ref: "retry-2"}
	if !ok || len(marker.RejectedSubscriptions) != publicChannels+1 || !slices.Contains(marker.RejectedSubscriptions, want) {
		t.Fatalf("resync did not carry the private rejection: %+v", marker)
	}
	if event, ok := nextEvent(t, c).(ws.PortfolioEvent); !ok || event.Portfolio.Margin.TotalAccountValue != "7.25" {
		t.Fatalf("accepted subscription's buffered update = %+v", event)
	}
}

func TestAuthenticationStopsOnRevokedCredentials(t *testing.T) {
	t.Parallel()
	var connections atomic.Int32
	drop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := connections.Add(1)
		accept(t, w, r, func(s socketPeer) {
			if attempt == 1 {
				if expectAuth(s, `{"status":"ok"}`) {
					select {
					case <-drop:
					case <-s.ctx.Done():
						t.Error(s.ctx.Err())
					}
				}
				return
			}
			if expectAuth(s, fmt.Sprintf(`{"status":"err","error":"revoked %s"}`, accountCredentials.Secret)) {
				s.waitForClose()
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	close(drop)
	_ = nextError(t, c)
	err := nextError(t, c)
	if _, ok := errors.AsType[*ws.AuthError](err); !ok || strings.Contains(err.Error(), accountCredentials.Secret) {
		t.Fatalf("expected redacted authentication rejection")
	}
	select {
	case err := <-c.Errors():
		t.Fatalf("unexpected retry: %v", err)
	case <-time.After(450 * time.Millisecond):
		if connections.Load() != 2 || c.IsConnected() {
			t.Fatal("expected reconnect to stop after the credentials were rejected")
		}
	}
}

func TestAuthenticationRejectsContradictoryAck(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			if expectAuth(s, `{"status":"ok","error":"unauthorized"}`) {
				s.waitForClose()
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = c.Close() }()
	if err := c.Connect(t.Context()); err == nil || c.IsConnected() {
		t.Fatalf("contradictory auth acknowledgement: connected = %t, err = %v", c.IsConnected(), err)
	}
}

func TestCloseWhileAuthenticating(t *testing.T) {
	t.Parallel()
	pending := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			if expectAuth(s, "") {
				close(pending)
				s.waitForClose()
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.Connect(ctx) }()
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal("authentication did not start")
	}
	noError(t, c.Close())
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("connect returned %v", err)
	}
	if _, ok := <-c.Events(); ok {
		t.Fatal("expected closed events channel")
	}
}

func ExampleWithCredentials() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/account/portfolio" {
			if r.Header.Get("Polymarket-Secret") != accountCredentials.Secret {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = fmt.Fprint(w, portfolioSnapshot("100.00"))
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		var auth request
		if wsjson.Read(ctx, conn, &auth) != nil || auth.Request != "post" {
			return
		}
		if wsjson.Write(ctx, conn, map[string]any{"id": auth.ID, "data": map[string]string{"status": "ok"}}) != nil {
			return
		}
		var subscription request
		if wsjson.Read(ctx, conn, &subscription) != nil || subscription.Request != "sub" {
			return
		}
		if wsjson.Write(ctx, conn, map[string]any{"id": subscription.ID, "data": []map[string]string{{"status": "ok"}}}) != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"ch":"portfolio","ts":10,"sq":1,"data":`+portfolioSnapshot("105.00")+`}`))
		_, _, _ = conn.Read(ctx)
	}))
	defer srv.Close()

	rest := perps.New(perps.Config{Host: srv.URL, Credentials: &accountCredentials})
	var snapshot perps.Portfolio
	if err := rest.GetPortfolio(ctx, &snapshot); err != nil {
		panic(err)
	}
	fmt.Println("snapshot:", snapshot.Margin.TotalAccountValue)
	stream := ws.New(ws.WithHost(srv.URL), ws.WithCredentials(accountCredentials))
	defer func() { _ = stream.Close() }()
	if err := stream.Connect(ctx); err != nil {
		panic(err)
	}
	if _, err := stream.Subscribe(ctx, ws.Subscription{Topic: ws.TopicPortfolio}); err != nil {
		panic(err)
	}
	select {
	case event := <-stream.Events():
		if update, ok := event.(ws.PortfolioEvent); ok {
			fmt.Println("update:", update.Portfolio.Margin.TotalAccountValue)
		}
	case <-ctx.Done():
		panic(ctx.Err())
	}
	// Output:
	// snapshot: 100.00
	// update: 105.00
}
