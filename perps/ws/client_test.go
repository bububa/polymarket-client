package ws_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/perps"
	"github.com/bububa/polymarket-client/perps/ws"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type request struct {
	ID       uint64   `json:"id,omitempty"`
	Request  string   `json:"req,omitempty"`
	Channels []string `json:"chs,omitempty"`
	Op       struct {
		Type string `json:"type,omitempty"`
	} `json:"op,omitzero"`
}

type socketPeer struct {
	t    *testing.T
	ctx  context.Context
	conn *websocket.Conn
}

func accept(t *testing.T, w http.ResponseWriter, r *http.Request, script func(socketPeer)) {
	t.Helper()
	if r.Header.Get("Polymarket-Proxy") != "" || r.Header.Get("Polymarket-Secret") != "" ||
		r.Header.Get("Authorization") != "" {
		t.Error("public connection sent credentials")
	}
	w.Header().Set("x-pmp-pod", "local-perps")
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		t.Errorf("accept: %v", err)
		return
	}
	defer func() { _ = conn.CloseNow() }()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	script(socketPeer{t: t, ctx: ctx, conn: conn})
}

func (s socketPeer) expect(op string, channels ...string) (request, bool) {
	s.t.Helper()
	var req request
	if err := wsjson.Read(s.ctx, s.conn, &req); err != nil {
		s.t.Errorf("read request: %v", err)
		return req, false
	}
	if req.Request != op || !slices.Equal(req.Channels, channels) {
		s.t.Errorf("request = %+v; want %s %v", req, op, channels)
		return req, false
	}
	return req, true
}

func (s socketPeer) send(data string) {
	s.t.Helper()
	if err := s.conn.Write(s.ctx, websocket.MessageText, []byte(data)); err != nil {
		s.t.Errorf("write: %v", err)
	}
}

func (s socketPeer) ack(req request, data string) {
	s.t.Helper()
	s.send(fmt.Sprintf(`{"id":%d,"data":%s}`, req.ID, data))
}

func (s socketPeer) waitForClose() {
	s.t.Helper()
	if _, _, err := s.conn.Read(s.ctx); err == nil || errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
		s.t.Errorf("expected peer to close, got %v", err)
	}
}

func nextEvent(t *testing.T, c *ws.Client) ws.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	select {
	case event := <-c.Events():
		return event
	case <-ctx.Done():
		t.Fatal("timed out waiting for Perps event")
		return nil
	}
}

func nextError(t *testing.T, c *ws.Client) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	select {
	case err := <-c.Errors():
		return err
	case <-ctx.Done():
		t.Fatal("timed out waiting for Perps error")
		return nil
	}
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const bookFrame = `{"ch":"book::0","ts":100,"ets":0,"sq":9007199254740993,"data":{"b":[["100.00","0.000000000000000001"]],"a":[]}}`

func TestPublicSubscriptions(t *testing.T) {
	t.Parallel()
	channels := []string{"book::0", "book::0::50", "bbo::0", "trades::0", "klines::0::1s",
		"tickers::all", "tickers::0", "statistics::all", "statistics::0"}
	const accepted = `[{"status":"ok"},{"status":"ok"},{"status":"ok"},{"status":"ok"},{"status":"ok"},
		{"status":"ok"},{"status":"ok"},{"status":"ok"},{"status":"ok"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			req, ok := s.expect("sub", channels...)
			if !ok {
				return
			}
			s.ack(request{ID: req.ID + 50}, `[]`)
			s.send(bookFrame) // Updates can precede the ACK.
			s.ack(req, accepted)
			for _, event := range []string{
				`{"ch":"book::0::50","ts":101,"ets":99,"sq":3,"data":{"b":[],"a":[["101","1"]]}}`,
				`{"ch":"bbo::0","ts":101,"sq":3,"data":{"iid":0,"bp":"100","bq":"2","ap":"101","aq":"4"}}`,
				`{"ch":"trades::0","ts":102,"sq":88,"data":[{"tid":18446744073709551615,"iid":0,"side":"short","p":"100","qty":"2","ts":101,"settlement":true},{"tid":2,"iid":0,"side":"long","p":"100","qty":"2","ts":101}]}`,
				`{"ch":"klines::0::1s","ts":201,"sq":90,"data":[[200,"1","2","1","2","3",4]]}`,
				`{"ch":"tickers::all","ts":202,"sq":91,"data":[{"iid":0,"mark":"4"},{"iid":1,"mark":"5"}]}`,
				`{"ch":"tickers::all","ts":202,"sq":92,"data":{"iid":0,"mark":"6"}}`,
				`{"ch":"tickers::0","ts":202,"sq":91,"data":{"iid":0,"mark":"4","fr":"-0.001",
					"sequence":9007199254740993,"share_unit_version":0,"split_phase":"live","frozen":false,"price_observed_at":199,
					"pricing_status":{"mode":"bounded","no_increase":true}}}`,
				`{"ch":"statistics::all","ts":203,"sq":91,"data":[{"iid":0,"vol":"7","klines":[]}]}`,
				`{"ch":"statistics::all","ts":203,"sq":92,"data":{"iid":1,"vol":"9","klines":[]}}`,
				`{"ch":"statistics::0","ts":203,"sq":94,"data":{"iid":0,"vol":"8","open":"2","share_unit_version":2,
					"klines":[[200,"1","2","1","2","3",4]]}}`,
			} {
				s.send(event)
			}
			if req, ok = s.expect("unsub", channels...); ok {
				s.ack(req, accepted)
				s.waitForClose()
			}
		})
	}))
	defer srv.Close()

	c := ws.New(ws.WithHost(srv.URL), ws.WithAutoReconnect(false))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	if !c.IsConnected() || c.Pod() != "local-perps" {
		t.Fatal("not connected to the expected gateway pod")
	}
	id := perps.InstrumentID(0)
	subs := []ws.Subscription{
		{Topic: ws.TopicBook, InstrumentID: &id},
		{Topic: ws.TopicBook, InstrumentID: &id, Depth: 20}, // Alias, sent once.
		{Topic: ws.TopicBook, InstrumentID: &id, Depth: 50},
		{Topic: ws.TopicBBO, InstrumentID: &id},
		{Topic: ws.TopicTrades, InstrumentID: &id},
		{Topic: ws.TopicKlines, InstrumentID: &id, Interval: perps.Kline1s},
		{Topic: ws.TopicTickers},
		{Topic: ws.TopicTickers, InstrumentID: &id},
		{Topic: ws.TopicStatistics},
		{Topic: ws.TopicStatistics, InstrumentID: &id},
	}
	acks, err := c.Subscribe(t.Context(), subs...)
	noError(t, err)
	if len(acks) != len(channels) || acks[0].Channel != "book::0" {
		t.Fatalf("acks = %+v", acks)
	}
	if acks, err := c.Subscribe(t.Context(), subs...); err != nil || len(acks) != 0 {
		t.Fatalf("redundant subscribe: acks = %v, err = %v", acks, err)
	}
	book, ok := nextEvent(t, c).(ws.BookEvent)
	if !ok || book.EventTimestamp != nil || book.Sequence != 9_007_199_254_740_993 ||
		book.Depth != 20 || len(book.Bids) != 1 || book.Bids[0].Quantity != "0.000000000000000001" {
		t.Fatalf("book = %+v", book)
	}
	deep, ok := nextEvent(t, c).(ws.BookEvent)
	if !ok || deep.Depth != 50 || deep.EventTimestamp == nil || *deep.EventTimestamp != 99 {
		t.Fatalf("deep book = %+v", deep)
	}
	bbo, ok := nextEvent(t, c).(ws.BBOEvent)
	if !ok || bbo.Quote.AskPrice != "101" {
		t.Fatalf("bbo = %+v", bbo)
	}
	trades, ok := nextEvent(t, c).(ws.TradesEvent)
	if !ok || len(trades.Trades) != 2 || trades.Trades[0].TradeID != ^uint64(0) ||
		!trades.Trades[0].Settlement || trades.Trades[1].Settlement {
		t.Fatalf("trades = %+v", trades)
	}
	klines, ok := nextEvent(t, c).(ws.KlinesEvent)
	if !ok || klines.Interval != perps.Kline1s || len(klines.Klines) != 1 || klines.Klines[0].Trades != 4 {
		t.Fatalf("klines = %+v", klines)
	}
	allTickers, ok := nextEvent(t, c).(ws.TickersEvent)
	if !ok || len(allTickers.Tickers) != 2 || allTickers.Tickers[1].InstrumentID != 1 {
		t.Fatalf("all tickers = %+v", allTickers)
	}
	allTickers, ok = nextEvent(t, c).(ws.TickersEvent)
	if !ok || allTickers.Channel != "tickers::all" || len(allTickers.Tickers) != 1 ||
		allTickers.Tickers[0].InstrumentID != 0 || allTickers.Tickers[0].MarkPrice != "6" {
		t.Fatalf("all tickers single-object update = %+v", allTickers)
	}
	singleTicker, ok := nextEvent(t, c).(ws.TickersEvent)
	if !ok || len(singleTicker.Tickers) != 1 || singleTicker.Tickers[0].FundingRate != "-0.001" {
		t.Fatalf("single ticker = %+v", singleTicker)
	}
	ticker := singleTicker.Tickers[0]
	if singleTicker.Sequence != 91 || ticker.Sequence == nil || *ticker.Sequence != 9007199254740993 ||
		ticker.Frozen == nil || *ticker.Frozen || ticker.PriceObservedAt == nil || *ticker.PriceObservedAt != 199 ||
		ticker.ShareUnitVersion == nil || *ticker.ShareUnitVersion != 0 || ticker.SplitPhase != "live" || ticker.PricingStatus == nil ||
		ticker.PricingStatus.Mode != "bounded" || !ticker.PricingStatus.NoIncrease {
		t.Fatalf("single ticker metadata = %+v", ticker)
	}
	allStats, ok := nextEvent(t, c).(ws.StatisticsEvent)
	if !ok || len(allStats.Statistics) != 1 || allStats.Statistics[0].Volume != "7" {
		t.Fatalf("all statistics = %+v", allStats)
	}
	allStats, ok = nextEvent(t, c).(ws.StatisticsEvent)
	if !ok || allStats.Channel != "statistics::all" || len(allStats.Statistics) != 1 ||
		allStats.Statistics[0].InstrumentID != 1 || allStats.Statistics[0].Volume != "9" {
		t.Fatalf("all statistics single-object update = %+v", allStats)
	}
	singleStats, ok := nextEvent(t, c).(ws.StatisticsEvent)
	if !ok || len(singleStats.Statistics) != 1 || len(singleStats.Statistics[0].Klines) != 1 ||
		singleStats.Statistics[0].ShareUnitVersion == nil || *singleStats.Statistics[0].ShareUnitVersion != 2 {
		t.Fatalf("single statistic = %+v", singleStats)
	}
	acks, err = c.Unsubscribe(t.Context(), subs...)
	noError(t, err)
	if len(acks) != len(channels) || acks[len(acks)-1].Channel != "statistics::0" {
		t.Fatalf("unsubscribe acks = %+v", acks)
	}
	noError(t, c.Close())
	if _, ok := <-c.Events(); ok {
		t.Fatal("event stream did not close")
	}
}

func TestCommandWideSubscriptionAcknowledgements(t *testing.T) {
	t.Parallel()
	channels := []string{"tickers::all", "statistics::all"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			for _, step := range []struct{ method, ack string }{
				{"sub", `{"status":"ok"}`},
				{"unsub", `{"status":"err","error":"message_rate_limited"}`},
				{"unsub", `{"status":"ok"}`},
			} {
				req, ok := s.expect(step.method, channels...)
				if !ok {
					return
				}
				s.ack(req, step.ack)
			}
			s.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL), ws.WithAutoReconnect(false))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	subs := []ws.Subscription{{Topic: ws.TopicTickers}, {Topic: ws.TopicStatistics}}

	acks, err := client.Subscribe(t.Context(), subs...)
	noError(t, err)
	if len(acks) != 2 || acks[0].Channel != channels[0] || acks[1].Channel != channels[1] || acks[1].Status != "ok" {
		t.Fatalf("aggregate subscribe acknowledgement = %+v", acks)
	}
	acks, err = client.Unsubscribe(t.Context(), subs...)
	var rejected *ws.SubscriptionError
	if !errors.As(err, &rejected) || len(acks) != 2 || acks[1].Error != "message_rate_limited" || !client.IsConnected() {
		t.Fatalf("aggregate rejection = %+v, %v", acks, err)
	}
	acks, err = client.Unsubscribe(t.Context(), subs...)
	noError(t, err)
	if len(acks) != 2 || acks[1].Channel != channels[1] || acks[1].Status != "ok" {
		t.Fatalf("aggregate unsubscribe acknowledgement = %+v", acks)
	}
}

func TestReconnectRetriesCommandWideSubscriptionRejection(t *testing.T) {
	t.Parallel()
	channels := []string{"statistics::all", "tickers::all"}
	var connections atomic.Int32
	disconnect := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connections.Add(1)
		accept(t, w, r, func(s socketPeer) {
			req, ok := s.expect("sub", channels...)
			if !ok {
				return
			}
			switch n {
			case 1:
				s.ack(req, `{"status":"ok"}`)
				select {
				case <-disconnect:
				case <-s.ctx.Done():
				}
			case 2:
				s.ack(req, `{"status":"err","error":"message_rate_limited"}`)
				s.waitForClose()
			default:
				s.ack(req, `{"status":"ok"}`)
				s.waitForClose()
			}
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	_, err := client.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicStatistics}, ws.Subscription{Topic: ws.TopicTickers})
	close(disconnect)
	noError(t, err)
	event, ok := nextEvent(t, client).(ws.ResyncEvent)
	if !ok || len(event.RejectedSubscriptions) != 0 || connections.Load() != 3 {
		t.Fatalf("expected both subscriptions restored on third connection: event = %+v, connections = %d",
			event, connections.Load())
	}
}

func TestReconnectIsolatesPermanentCommandWideSubscriptionRejection(t *testing.T) {
	t.Parallel()
	var connections atomic.Int32
	drop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connections.Add(1)
		accept(t, w, r, func(s socketPeer) {
			req, ok := s.expect("sub", "book::0", "trades::0")
			if !ok {
				return
			}
			if n == 1 {
				s.ack(req, `{"status":"ok"}`)
				select {
				case <-drop:
				case <-s.ctx.Done():
				}
				return
			}
			s.ack(req, `{"status":"err","error":"invalid channel"}`)
			if book, ok := s.expect("sub", "book::0"); ok {
				s.ack(book, `{"status":"ok"}`)
			}
			if trades, ok := s.expect("sub", "trades::0"); ok {
				s.ack(trades, `{"status":"err","error":"invalid channel","ref":"gone"}`)
			}
			s.send(bookFrame)
			s.waitForClose()
		})
	}))
	defer server.Close()
	client := ws.New(ws.WithHost(server.URL))
	defer func() { _ = client.Close() }()
	noError(t, client.Connect(t.Context()))
	id := new(perps.InstrumentID)
	_, err := client.Subscribe(t.Context(),
		ws.Subscription{Topic: ws.TopicBook, InstrumentID: id},
		ws.Subscription{Topic: ws.TopicTrades, InstrumentID: id},
	)
	close(drop)
	noError(t, err)
	event, ok := nextEvent(t, client).(ws.ResyncEvent)
	if !ok || len(event.RejectedSubscriptions) != 1 || event.RejectedSubscriptions[0].Channel != "trades::0" ||
		event.RejectedSubscriptions[0].Ref != "gone" || connections.Load() != 2 {
		t.Fatalf("reconnect event = %+v, connections = %d", event, connections.Load())
	}
	if _, ok := nextEvent(t, client).(ws.BookEvent); !ok {
		t.Fatal("book updates did not resume")
	}
}

func TestReconnectReplaysOnlyConfirmedSubscriptions(t *testing.T) {
	t.Parallel()
	var connection atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connection.Add(1)
		accept(t, w, r, func(s socketPeer) {
			switch n {
			case 1:
				req, ok := s.expect("sub", "book::0", "bbo::0", "trades::0")
				if !ok {
					return
				}
				s.ack(req, `[{"status":"ok"},{"status":"err","error":"invalid channel","ref":"ref-1"},{"status":"ok"}]`)
				if req, ok = s.expect("unsub", "trades::0"); ok {
					s.ack(req, `[{"status":"ok"}]`)
				}
			case 2:
				if req, ok := s.expect("sub", "book::0"); ok {
					s.send(bookFrame)
					s.ack(req, `[{"status":"ok"}]`)
					s.waitForClose()
				}
			default:
				t.Errorf("unexpected connection %d", n)
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	id := perps.InstrumentID(0)
	book := ws.Subscription{Topic: ws.TopicBook, InstrumentID: &id}
	bbo := ws.Subscription{Topic: ws.TopicBBO, InstrumentID: &id}
	trades := ws.Subscription{Topic: ws.TopicTrades, InstrumentID: &id}
	acks, err := c.Subscribe(t.Context(), book, bbo, trades)
	rejected, ok := errors.AsType[*ws.SubscriptionError](err)
	if !ok || rejected.Ack.Ref != "ref-1" || len(acks) != 3 || acks[2].Status != "ok" {
		t.Fatalf("partial result = %+v, %v", acks, err)
	}
	_, err = c.Unsubscribe(t.Context(), trades)
	noError(t, err)
	if _, ok := nextEvent(t, c).(ws.ResyncEvent); !ok {
		t.Fatal("expected resync before replay snapshot")
	}
	if _, ok := nextEvent(t, c).(ws.BookEvent); !ok {
		t.Fatal("expected book snapshot after reconnect")
	}
}

func TestReconnectRetainsAcceptedChannelsAfterReplayRejection(t *testing.T) {
	t.Parallel()
	var connection atomic.Int32
	dropFirst := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connection.Add(1)
		accept(t, w, r, func(s socketPeer) {
			if n > 2 {
				t.Errorf("unexpected connection %d", n)
				return
			}
			req, ok := s.expect("sub", "book::0", "trades::0")
			if !ok {
				return
			}
			if n == 1 {
				s.ack(req, `[{"status":"ok"},{"status":"ok"}]`)
				select {
				case <-dropFirst:
				case <-s.ctx.Done():
					t.Error(s.ctx.Err())
				}
				return
			}
			s.ack(req, `[{"status":"ok"},{"status":"err","error":"invalid channel","ref":"replay-1"}]`)
			s.send(bookFrame)
			if retry, ok := s.expect("sub", "trades::0"); ok {
				s.ack(retry, `[{"status":"ok"}]`)
				s.waitForClose()
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	id := perps.InstrumentID(0)
	book := ws.Subscription{Topic: ws.TopicBook, InstrumentID: &id}
	trades := ws.Subscription{Topic: ws.TopicTrades, InstrumentID: &id}
	_, err := c.Subscribe(t.Context(), book, trades)
	noError(t, err)
	close(dropFirst)

	_ = nextError(t, c) // The original socket closed.
	rejected, ok := errors.AsType[*ws.SubscriptionError](nextError(t, c))
	if !ok || rejected.Ack.Channel != "trades::0" || rejected.Ack.Ref != "replay-1" {
		t.Fatalf("expected a replay rejection for trades, got %v", rejected)
	}
	event := nextEvent(t, c)
	if _, ok := event.(ws.ResyncEvent); !ok {
		t.Fatalf("expected resync after partial replay, got %T", event)
	}
	if _, ok := nextEvent(t, c).(ws.BookEvent); !ok {
		t.Fatal("successful book subscription was lost")
	}
	acks, err := c.Subscribe(t.Context(), book, trades)
	noError(t, err)
	if len(acks) != 1 || acks[0].Channel != "trades::0" || !c.IsConnected() {
		t.Fatalf("expected to retry only trades on the same connection, got %+v", acks)
	}
}

func TestReconnectBuffersUpdatesBeforeReplayAck(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		burst int
		lost  bool
	}{
		{name: "burst exceeds live event buffer", burst: 8},
		{name: "overflow resyncs instead of reconnecting", burst: 1024, lost: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var connections atomic.Int32
			dropFirst := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := connections.Add(1)
				accept(t, w, r, func(s socketPeer) {
					if n > 2 {
						t.Errorf("unexpected connection %d", n)
						return
					}
					req, ok := s.expect("sub", "book::0")
					if !ok {
						return
					}
					if n == 1 {
						s.ack(req, `[{"status":"ok"}]`)
						select {
						case <-dropFirst:
						case <-s.ctx.Done():
							t.Error(s.ctx.Err())
						}
						return
					}
					for i := range tt.burst {
						s.send(fmt.Sprintf(`{"ch":"book::0","ts":100,"sq":%d,"data":{"b":[],"a":[]}}`, i+1))
					}
					s.ack(req, `[{"status":"ok"}]`)
					if tt.lost {
						// Wait for the client to finish draining replay, then
						// verify ordinary updates still arrive on this socket.
						if extra, ok := s.expect("sub", "bbo::0"); ok {
							s.ack(extra, `[{"status":"ok"}]`)
							s.send(bookFrame)
						}
					}
					s.waitForClose()
				})
			}))
			defer srv.Close()
			c := ws.New(ws.WithHost(srv.URL), ws.WithEventBuffer(1))
			defer func() { _ = c.Close() }()
			noError(t, c.Connect(t.Context()))
			id := perps.InstrumentID(0)
			_, err := c.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicBook, InstrumentID: &id})
			noError(t, err)
			close(dropFirst)

			_ = nextError(t, c) // The original socket closed.
			event := nextEvent(t, c)
			marker, ok := event.(ws.ResyncEvent)
			if !ok {
				t.Fatalf("expected resync before replay updates, got %T", event)
			}
			if tt.lost {
				if marker.Reason != ws.ResyncBufferOverflow {
					t.Fatalf("expected replay overflow marker, got %+v", marker)
				}
				if err := nextError(t, c); !errors.Is(err, ws.ErrEventBufferFull) {
					t.Fatalf("expected reported replay overflow, got %v", err)
				}
				_, err := c.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicBBO, InstrumentID: &id})
				noError(t, err)
				event, ok := nextEvent(t, c).(ws.BookEvent)
				if !ok || event.Sequence != 9_007_199_254_740_993 {
					t.Fatalf("expected fresh snapshot after the overflow, got %+v", event)
				}
			} else {
				for i := range tt.burst {
					event, ok := nextEvent(t, c).(ws.BookEvent)
					if !ok || event.Sequence != uint64(i+1) {
						t.Fatalf("replay event %d = %+v", i+1, event)
					}
				}
			}
			if !c.IsConnected() || connections.Load() != 2 {
				t.Fatal("replay did not finish on the second connection")
			}
		})
	}
}

func TestUncertainAcknowledgements(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		ack  string
	}{
		{name: "timeout"},
		{name: "empty ack", ack: `[]`},
		{name: "contradictory channel ack", ack: `[{"status":"ok","error":"unauthorized"}]`},
		{name: "contradictory command ack", ack: `{"status":"ok","error":"unauthorized"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var connections atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := connections.Add(1)
				accept(t, w, r, func(s socketPeer) {
					req, ok := s.expect("sub", "book::0")
					if !ok {
						return
					}
					s.ack(req, `[{"status":"ok"}]`)
					if n == 1 {
						req, ok = s.expect("unsub", "book::0")
						if ok && tt.ack != "" {
							s.ack(req, tt.ack)
						}
					}
					s.waitForClose()
				})
			}))
			defer srv.Close()
			c := ws.New(ws.WithHost(srv.URL), ws.WithAckTimeout(120*time.Millisecond))
			defer func() { _ = c.Close() }()
			noError(t, c.Connect(t.Context()))
			id := perps.InstrumentID(0)
			book := ws.Subscription{Topic: ws.TopicBook, InstrumentID: &id}
			_, err := c.Subscribe(t.Context(), book)
			noError(t, err)
			acks, err := c.Unsubscribe(t.Context(), book)
			if err == nil || acks != nil {
				t.Fatalf("uncertain unsubscribe: acks = %v, err = %v", acks, err)
			}
			if tt.ack == "" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected deadline error, got %v", err)
			}
			if _, ok := nextEvent(t, c).(ws.ResyncEvent); !ok || connections.Load() != 2 {
				t.Fatal("connection did not recover its last confirmed state")
			}
		})
	}
}

func TestHeartbeatAndStaleSession(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			if ping, ok := s.expect("post"); !ok || ping.ID != 0 || ping.Op.Type != "ping" {
				t.Errorf("unexpected heartbeat: %+v", ping)
				return
			}
			// Keep reading pings but send no traffic back to the client.
			for {
				if _, _, err := s.conn.Read(s.ctx); err != nil {
					return
				}
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL), ws.WithHeartbeatInterval(15*time.Millisecond),
		ws.WithStaleTimeout(250*time.Millisecond), ws.WithAutoReconnect(false))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	if err := nextError(t, c); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected stale connection timeout, got %v", err)
	}
	if c.IsConnected() {
		t.Fatal("connection stayed ready after stale timeout")
	}
}

func TestCloseReleasesPendingSubscription(t *testing.T) {
	t.Parallel()
	pending := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept(t, w, r, func(s socketPeer) {
			if _, ok := s.expect("sub", "book::0"); ok {
				close(pending)
				s.waitForClose()
			}
		})
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL))
	defer func() { _ = c.Close() }()
	noError(t, c.Connect(t.Context()))
	result := make(chan error, 1)
	id := perps.InstrumentID(0)
	go func() {
		_, err := c.Subscribe(t.Context(), ws.Subscription{Topic: ws.TopicBook, InstrumentID: &id})
		result <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	noError(t, c.Close())
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pending operation error = %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := c.Connect(t.Context()); !errors.Is(err, ws.ErrClosed) {
		t.Fatalf("connect after Close: %v", err)
	}
}

func TestDialErrorIncludesPod(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-pmp-pod", "perps-overloaded")
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := ws.New(ws.WithHost(srv.URL))
	defer func() { _ = c.Close() }()
	err := c.Connect(t.Context())
	dial, ok := errors.AsType[*ws.DialError](err)
	if !ok || dial.HTTPStatus != 503 || dial.Pod != "perps-overloaded" || dial.RetryAfter != 2*time.Second {
		t.Fatalf("bad dial error: %v", err)
	}
}

func ExampleClient_Subscribe() {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/info/instruments", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"instrument_id":1,"symbol":"BTC-PERP"}]`)
	})
	mux.HandleFunc("/v1/info/book", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"instrument_id":1,"bids":[["65000","2"]],"asks":[],"timestamp":1,"sequence":1}`)
	})
	mux.HandleFunc("/v1/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		var req request
		if wsjson.Read(r.Context(), conn, &req) == nil {
			_ = wsjson.Write(r.Context(), conn, map[string]any{"id": req.ID, "data": []ws.Ack{{Status: "ok"}}})
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(
				`{"ch":"book::1","ts":2,"sq":3,"data":{"b":[["65001","1"]],"a":[]}}`,
			))
		}
		if wsjson.Read(r.Context(), conn, &req) == nil {
			_ = wsjson.Write(r.Context(), conn, map[string]any{"id": req.ID, "data": []ws.Ack{{Status: "ok"}}})
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpClient := perps.New(perps.Config{Host: server.URL})
	instruments, err := httpClient.GetInstruments(ctx, nil)
	if err != nil || len(instruments) == 0 {
		return
	}
	instrument := instruments[0]
	var snapshot perps.Book
	if err := httpClient.GetBook(ctx, &perps.BookParams{InstrumentID: instrument.InstrumentID}, &snapshot); err != nil {
		return
	}
	fmt.Println(instrument.Symbol, snapshot.Bids[0].Price)

	stream := ws.New(ws.WithHost(server.URL + "/v1/ws"))
	defer func() { _ = stream.Close() }()
	if err := stream.Connect(ctx); err != nil {
		return
	}
	sub := ws.Subscription{Topic: ws.TopicBook, InstrumentID: &instrument.InstrumentID}
	if _, err := stream.Subscribe(ctx, sub); err != nil {
		return
	}
	select {
	case event := <-stream.Events():
		if book, ok := event.(ws.BookEvent); ok {
			fmt.Println(book.Bids[0].Price)
		}
	case <-ctx.Done():
		return
	}
	if _, err := stream.Unsubscribe(ctx, sub); err == nil {
		fmt.Println("unsubscribed")
	}
	// Output:
	// BTC-PERP 65000
	// 65001
	// unsubscribed
}
