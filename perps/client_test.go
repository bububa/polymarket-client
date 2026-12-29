package perps_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/perps"
)

func TestClientPublicMarketAPI(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	id := perps.InstrumentID(0)
	end := int64(60_000)
	exchange := new(perps.Exchange)
	book := new(perps.Book)
	index := new(perps.Index)
	fees := new(perps.Fees)
	stats := new(perps.ExchangeStatistics)
	klines := new(perps.HistoryPage[perps.Kline])
	marks := new(perps.HistoryPage[perps.MarkPricePoint])
	books := new(perps.BookHistoryPage)
	depth := new(perps.HistoryPage[perps.BookDepth])
	trades := new(perps.HistoryPage[perps.Trade])
	funding := new(perps.HistoryPage[perps.FundingRate])

	tests := []struct {
		route string
		query string
		body  string
		check func(*perps.Client) error
	}{
		{route: "ping", body: `{"status":"ok"}`, check: func(c *perps.Client) error {
			return c.Ping(ctx)
		}},
		{route: "time", body: `{"time":1767225600000}`, check: func(c *perps.Client) error {
			got, err := c.GetServerTime(ctx)
			return checkValue(err, got, int64(1767225600000))
		}},
		{route: "exchange", body: `{"name":"Perps","engine_version":"v1"}`, check: func(c *perps.Client) error {
			err := c.GetExchange(ctx, exchange)
			return checkValue(err, exchange.EngineVersion, "v1")
		}},
		{route: "assets", body: `[{"asset":"pUSD","decimals":6}]`, check: func(c *perps.Client) error {
			got, err := c.GetAssets(ctx)
			return checkRow(err, got, func(a perps.Asset) string { return a.Symbol }, "pUSD")
		}},
		{
			route: "instruments", query: "category=index&instrument_id=0&instrument_type=perpetual",
			body: `[{"instrument_id":0,"category":"index","symbol":"INDEX-USD","close_only":true,"ui_live_time":null,
				"settlement":{"sequence":9007199254740993,"timestamp":2,"price":"1.005","insurance_debit":"0"}}]`,
			check: func(c *perps.Client) error {
				got, err := c.GetInstruments(ctx, &perps.InstrumentParams{
					InstrumentID: &id, InstrumentType: perps.InstrumentPerpetual, Category: perps.CategoryIndex,
				})
				return checkRow(err, got, func(i perps.Instrument) bool {
					return i.InstrumentID == 0 && i.CloseOnly && i.UILiveTime == nil &&
						i.Settlement != nil && i.Settlement.Sequence == 9_007_199_254_740_993
				}, true)
			},
		},
		{route: "tickers", body: `[{"instrument_id":0,"mark_price":"123.000000000000000001",
			"share_unit_version":0,"pricing_status":{"mode":"hold","anchor_price":"123.00","session_id":152013099874}}]`, check: func(c *perps.Client) error {
			got, err := c.GetTickers(ctx, nil)
			return checkRow(err, got, func(t perps.Ticker) bool {
				status := t.PricingStatus
				return t.MarkPrice == "123.000000000000000001" && t.ShareUnitVersion != nil && *t.ShareUnitVersion == 0 &&
					status != nil && status.Mode == "hold" && status.AnchorPrice == "123.00" &&
					status.SessionID != nil && *status.SessionID == 152013099874
			}, true)
		}},
		{
			route: "statistics", query: "instrument_id=0",
			body: `[{"instrument_id":9,"volume":"999"},{"instrument_id":0,"volume":"2",
				"share_unit_version":4,"klines":[[10,"1","2","1","2","0.001",5]]},{"instrument_id":8}]`,
			check: func(c *perps.Client) error {
				got, err := c.GetStatistics(ctx, &perps.InstrumentFilter{InstrumentID: &id})
				return checkValue(err, len(got) == 1 && got[0].InstrumentID == id &&
					got[0].ShareUnitVersion != nil && *got[0].ShareUnitVersion == 4 &&
					len(got[0].Klines) == 1 && got[0].Klines[0].Trades == 5 && got[0].Klines[0].Volume == "0.001", true)
			},
		},
		{
			route: "statistics", query: "instrument_id=0",
			body: `[{"instrument_id":9,"volume":"999"}]`,
			check: func(c *perps.Client) error {
				got, err := c.GetStatistics(ctx, &perps.InstrumentFilter{InstrumentID: &id})
				return checkValue(err, len(got) == 0, true)
			},
		},
		{
			route: "fees", query: "instrument_id=0",
			body: `{"fee_schedule":[{"instrument_id":0,"volume_window_hours":720,"maker_fee_rate":"0.0002",
				"tiers":[{"min_volume_30d":"0","volume_window_hours":720}],
				"fee_override":{"start_time":200,"end_time":null,"tiers":[{"maker_fee_rate":"0.0002"}]}}]}`,
			check: func(c *perps.Client) error {
				var effective perps.Fees
				err := c.GetInstrumentFees(ctx, id, &effective)
				return checkRow(err, effective.FeeSchedule, func(s perps.FeeScheduleEntry) bool {
					return s.InstrumentID != nil && *s.InstrumentID == 0 && s.VolumeWindowHours == 720 &&
						len(s.Tiers) == 1 && s.Tiers[0].VolumeWindowHours == 720 && s.FeeOverride != nil &&
						s.FeeOverride.StartTime == 200 && s.FeeOverride.EndTime == nil
				}, true)
			},
		},
		{
			route: "bbo", query: "instrument_id=0",
			body: `[{"instrument_id":0,"bid_price":"99","ask_price":"100"}]`,
			check: func(c *perps.Client) error {
				got, err := c.GetBBO(ctx, &perps.InstrumentFilter{InstrumentID: &id})
				return checkRow(err, got, func(q perps.BBO) string { return q.AskPrice }, "100")
			},
		},
		{
			route: "book", query: "depth=10&instrument_id=0",
			body: `{"instrument_id":0,"bids":[],"asks":[["100.00","0.010"]],"timestamp":1,"sequence":18446744073709551615}`,
			check: func(c *perps.Client) error {
				err := c.GetBook(ctx, &perps.BookParams{InstrumentID: id, Depth: 10}, book)
				snapshotOK := book.Bids != nil && len(book.Bids) == 0 && len(book.Asks) == 1 &&
					book.Asks[0].Quantity == "0.010" && book.Sequence == ^uint64(0)
				return checkValue(err, snapshotOK, true)
			},
		},
		{route: "index", query: "asset=TEST%2BUSD", body: `{"asset":"TEST+USD","index_price":"4","ts":1234,
			"pricing_status":{"mode":"bounded","no_increase":true}}`, check: func(c *perps.Client) error {
			err := c.GetIndex(ctx, "TEST+USD", index)
			return checkValue(err, index.Timestamp == 1234 && index.PricingStatus != nil &&
				index.PricingStatus.Mode == "bounded" && index.PricingStatus.NoIncrease, true)
		}},
		{route: "fees", body: `{"fee_schedule":[{"tiers":[{"min_volume_30d":"0","maker_fee_rate":"0.0002"}]}]}`, check: func(c *perps.Client) error {
			err := c.GetFees(ctx, fees)
			return checkRow(err, fees.FeeSchedule, func(s perps.FeeScheduleEntry) bool {
				return len(s.Tiers) == 1 && s.Tiers[0].MakerFeeRate == "0.0002"
			}, true)
		}},
		{route: "limit-tiers", body: `[{"min_volume_14d":"0","open_orders_limit":1000}]`, check: func(c *perps.Client) error {
			got, err := c.GetLimitTiers(ctx)
			return checkRow(err, got, func(l perps.LimitTier) uint64 { return l.OpenOrdersLimit }, 1000)
		}},
		{
			route: "exchange-stats", query: "end_timestamp=60000&start_timestamp=0",
			body: `{"start_timestamp":0,"end_timestamp":60000,"volume":"4","open_interest":null,"open_interest_timestamp":null,"fees":"1"}`,
			check: func(c *perps.Client) error {
				err := c.GetExchangeStatistics(ctx, &perps.ExchangeStatisticsParams{EndTimestamp: end}, stats)
				return checkValue(err, stats.OpenInterest == nil && stats.OpenInterestTimestamp == nil && stats.Fees == "1", true)
			},
		},
		{
			route: "klines", query: "end_timestamp=60000&instrument_id=0&interval=1s&start_timestamp=0",
			body: `{"data":[[0,"1","2","1","2","0.1",3]],"more":true}`,
			check: func(c *perps.Client) error {
				err := c.GetKlines(ctx, &perps.KlineParams{Interval: perps.Kline1s, EndTimestamp: &end}, klines)
				return checkRow(err, klines.Data, func(k perps.Kline) bool { return klines.More && k.Close == "2" }, true)
			},
		},
		{
			route: "mark-history", query: "instrument_id=0&interval=12h&start_timestamp=0",
			body: `{"data":[[0,"100.1000"]],"more":false}`,
			check: func(c *perps.Client) error {
				err := c.GetMarkPriceHistory(ctx, &perps.KlineParams{Interval: perps.Kline12h}, marks)
				return checkRow(err, marks.Data, func(p perps.MarkPricePoint) string { return p.Price }, "100.1000")
			},
		},
		{
			route: "book-history", query: "cursor=opaque%2B%2F%3D&depth=20&end_timestamp=60000&instrument_id=0&sort=desc&start_timestamp=0",
			body: `{"data":[{"timestamp":30000,"bids":[["100","1"]],"asks":[]}],"more":true,"cursor":"next+/="}`,
			check: func(c *perps.Client) error {
				err := c.GetBookHistory(ctx, &perps.BookHistoryParams{
					EndTimestamp: &end, Depth: 20, Sort: perps.SortDescending, Cursor: "opaque+/=",
				}, books)
				return checkRow(err, books.Data, func(s perps.BookSnapshot) bool {
					return s.Timestamp == 30000 && books.More && books.Cursor == "next+/="
				}, true)
			},
		},
		{
			route: "book-depth", query: "instrument_id=0&interval=30s&start_timestamp=0",
			body: `{"data":[{"timestamp":0,"samples":1,"mid":null,"spread_bps":null,
				"bid_depth":{"5":null,"10":"0"},"ask_depth":{"5":null}}],"more":false}`,
			check: func(c *perps.Client) error {
				err := c.GetBookDepthHistory(ctx, &perps.BookDepthParams{Interval: perps.BookDepth30s}, depth)
				return checkRow(err, depth.Data, func(d perps.BookDepth) bool {
					return d.Samples == 1 && d.Mid == nil && d.BidDepth.BPS5 == nil &&
						d.BidDepth.BPS10 != nil && *d.BidDepth.BPS10 == "0"
				}, true)
			},
		},
		{
			route: "trades", query: "instrument_id=0&start_timestamp=0",
			body: `{"data":[{"trade_id":9007199254740993,"instrument_id":0,"price":"2","quantity":"3","side":"short","timestamp":0,"settlement":true,"hash":"0x"}],
				"more":true,"cursor":"next+/="}`,
			check: func(c *perps.Client) error {
				var start int64
				err := c.GetRecentTrades(ctx, &perps.HistoryParams{StartTimestamp: &start}, trades)
				return checkRow(err, trades.Data, func(tr perps.Trade) bool {
					return tr.TradeID == 9_007_199_254_740_993 && tr.Settlement && tr.Side == perps.TradeSideShort &&
						trades.More && trades.Cursor == "next+/="
				}, true)
			},
		},
		{
			route: "funding", query: "instrument_id=0",
			body: `{"data":[{"funding_rate":"-0.000000000000000001","timestamp":0}],"more":false}`,
			check: func(c *perps.Client) error {
				err := c.GetFundingHistory(ctx, &perps.HistoryParams{}, funding)
				return checkRow(err, funding.Data, func(f perps.FundingRate) string { return f.FundingRate }, "-0.000000000000000001")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.route, func(t *testing.T) {
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				pod := "perps-test"
				w.Header().Set("x-pmp-pod", pod)
				w.Header().Set("Content-Type", "application/json")
				if r.Method != http.MethodGet || r.URL.RawQuery != tt.query {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if r.Header.Get("User-Agent") != "perps-test" || r.Header.Get("Polymarket-Proxy") != "" ||
					r.Header.Get("Polymarket-Secret") != "" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected request headers: %v", r.Header)
				}
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			c := perps.New(perps.Config{
				Host: srv.URL + "/", HTTPClient: srv.Client(), UserAgent: "perps-test",
				OnResponse: func(resp *http.Response) {
					paths = append(paths, resp.Request.URL.Path)
					if resp.Header.Get("x-pmp-pod") != "perps-test" {
						t.Error("missing pod header")
					}
				},
			})
			if err := tt.check(c); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(paths, []string{"/v1/info/" + tt.route}) {
				t.Fatalf("request paths = %v", paths)
			}
		})
	}
}

func checkValue[T comparable](err error, got, want T) error {
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("got %v, want %v", got, want)
	}
	return nil
}

func checkRow[T any, V comparable](err error, rows []T, field func(T) V, want V) error {
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return fmt.Errorf("got %d rows, want 1", len(rows))
	}
	return checkValue(nil, field(rows[0]), want)
}

func TestGetBookOutputOnFailure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "rate limited", status: 429, body: `{"status":"err","error":"ip_rate_limited"}`},
		{name: "invalid tuple", status: 200, body: `{"instrument_id":0,"timestamp":0,"sequence":6,"bids":[["90",null]],"asks":[]}`},
		{name: "wrong instrument", status: 200, body: `{"instrument_id":1,"timestamp":0,"sequence":6,"bids":[],"asks":[]}`},
		{name: "missing instrument", status: 200, body: `{"timestamp":0,"sequence":6,"bids":[],"asks":[]}`},
		{name: "null instrument", status: 200, body: `{"instrument_id":null,"timestamp":0,"sequence":6,"bids":[],"asks":[]}`},
		{name: "identity only", status: 200, body: `{"instrument_id":0}`},
		{name: "missing timestamp", status: 200, body: `{"instrument_id":0,"sequence":0,"bids":[],"asks":[]}`},
		{name: "null sequence", status: 200, body: `{"instrument_id":0,"timestamp":0,"sequence":null,"bids":[],"asks":[]}`},
		{name: "null side", status: 200, body: `{"instrument_id":0,"timestamp":0,"sequence":0,"bids":null,"asks":[]}`},
		{name: "missing body", status: 200, body: ``},
		{name: "null body", status: 200, body: `null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			out := perps.Book{Sequence: 5, Bids: []perps.BookLevel{{Price: "89", Quantity: "1"}}}
			err := perps.New(perps.Config{Host: srv.URL}).GetBook(t.Context(), &perps.BookParams{}, &out)
			if err == nil || out.Sequence != 5 || len(out.Bids) != 1 || out.Bids[0].Price != "89" {
				t.Fatalf("err = %v, out = %+v", err, out)
			}
			if tt.status == 429 {
				api, ok := errors.AsType[*perps.APIError](err)
				if !ok || api.StatusCode != 429 || api.Code != "ip_rate_limited" || api.RetryAfter != 2*time.Second {
					t.Fatalf("unexpected rate limit error: %v", err)
				}
			}
		})
	}
}

func TestGetBookAllowsEmptySidesAndZeroSequence(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"instrument_id":0,"timestamp":0,"sequence":0,"bids":[],"asks":[]}`)
	}))
	defer srv.Close()
	out := perps.Book{InstrumentID: 7, Timestamp: 7, Sequence: 7}
	err := perps.New(perps.Config{Host: srv.URL}).GetBook(t.Context(), &perps.BookParams{}, &out)
	if err != nil || out.InstrumentID != 0 || out.Timestamp != 0 || out.Sequence != 0 ||
		out.Bids == nil || out.Asks == nil || len(out.Bids) != 0 || len(out.Asks) != 0 {
		t.Fatalf("empty order book = %+v, %v", out, err)
	}
}

func TestMarketRequestsValidateBeforeIO(t *testing.T) {
	t.Parallel()
	c := perps.New(perps.Config{Host: "http://invalid.test", HTTPClient: &http.Client{Transport: noRoundTrip{t}}})
	ctx := t.Context()
	var book perps.Book
	if err := c.GetBook(ctx, nil, nil); !errors.Is(err, perps.ErrNilOutput) {
		t.Fatalf("nil output: %v", err)
	}
	if err := c.GetBook(ctx, &perps.BookParams{Depth: 50}, &book); err == nil {
		t.Fatal("accepted WS-only book depth over HTTP")
	}
	if err := c.GetMarkPriceHistory(ctx, &perps.KlineParams{Interval: "30s"}, new(perps.HistoryPage[perps.MarkPricePoint])); err == nil {
		t.Fatal("accepted book-depth-only interval for mark history")
	}
	if err := c.GetExchangeStatistics(ctx, &perps.ExchangeStatisticsParams{EndTimestamp: 32 * 86_400_000}, new(perps.ExchangeStatistics)); err == nil {
		t.Fatal("accepted exchange statistics window longer than 31 days")
	}
}

type noRoundTrip struct{ t *testing.T }

func (rt noRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.t.Errorf("unexpected network request: %s", r.URL)
	return nil, &url.Error{Op: "GET", URL: r.URL.String(), Err: errors.New("unexpected request")}
}
