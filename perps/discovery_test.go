package perps

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestGetMarketsRejectsEmptyRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{name: "null market", body: `{"markets":[null]}`},
		{name: "empty market", body: `{"markets":[{"instrument_id":0},{}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkStage4Request(t, r, http.MethodGet, "/v1/info/markets", false, "")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client := New(Config{Host: srv.URL})
			out := Markets{Markets: []MarketSnapshot{{InstrumentID: 42}}}
			if err := client.GetMarkets(t.Context(), nil, &out); err == nil ||
				len(out.Markets) != 1 || out.Markets[0].InstrumentID != 42 {
				t.Fatalf("invalid markets response changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestGetCuratedListsRejectsNullInstrumentIDs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"listed ID", `[{"name":"featured","instrument_ids":[null,6],"active_instrument_ids":[6]}]`},
		{"active ID", `[{"name":"featured","instrument_ids":[0,6],"active_instrument_ids":[null]}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/info/curated-lists", false, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}})
			if out, err := c.GetCuratedLists(t.Context()); err == nil || out != nil {
				t.Fatalf("invalid curated list = %+v, %v", out, err)
			}
		})
	}
}

func TestGatewayDiscoveryRoutes(t *testing.T) {
	testStage4Routes(t, []stage4Route{
		{
			name: "capabilities", method: "GET", path: "/v1/info/capabilities",
			response: `{"routes":["GET /v1/info/markets"],"ws_channels":["corporate-actions"],
				"body_fields":[{"route":"POST /v1/trade/orders","fields":["partial_position_tpsl"]}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Capabilities) error {
				return c.GetCapabilities(ctx, out)
			}, func(out Capabilities) bool {
				return len(out.Routes) == 1 && len(out.BodyFields) == 1 &&
					len(out.WSChannels) == 1 && out.WSChannels[0] == "corporate-actions"
			}),
		},
		{
			name: "markets", method: "GET", path: "/v1/info/markets", query: "include=sparkline%2Ctotals&instrument_ids=0%2C1",
			response: `{"markets":[{"instrument_id":0,"sparkline":["1"]}],"totals":{"market_count":89}}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Markets) error {
				return c.GetMarkets(ctx, &MarketsParams{InstrumentIDs: []InstrumentID{0, 1}, Sparkline: true, Totals: true}, out)
			}, func(out Markets) bool {
				return len(out.Markets) == 1 && out.Markets[0].OpenPrice == nil && out.Totals != nil && out.Totals.MarketCount == 89
			}),
		},
		{
			name: "curated lists", method: "GET", path: "/v1/info/curated-lists",
			response: `[{"name":"discover_featured","instrument_ids":[0,97],"active_instrument_ids":[0]}]`,
			call: func(t *testing.T, c *Client) {
				lists, err := c.GetCuratedLists(t.Context())
				if err != nil || len(lists) != 1 || lists[0].Name != "discover_featured" ||
					len(lists[0].InstrumentIDs) != 2 || len(lists[0].ActiveInstrumentIDs) != 1 || lists[0].ActiveInstrumentIDs[0] != 0 {
					t.Fatalf("curated lists = %+v, %v", lists, err)
				}
			},
		},
		{
			name: "largest positions", method: "GET", path: "/v1/info/largest-positions", query: "instrument_id=0&limit=1",
			response: `{"entries":[{"rank":1,"side":"short","size":"-2.5","leverage":4}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *LargestPositions) error {
				return c.GetLargestPositions(ctx, &LargestPositionsParams{Limit: 1}, out)
			}, func(out LargestPositions) bool {
				return len(out.Entries) == 1 && out.Entries[0].Size == "-2.5" && out.Entries[0].Leverage != nil
			}),
		},
		{
			name: "public portfolio metadata", method: "GET", path: "/v1/info/portfolio", query: "address=" + testProxy,
			response: `{"positions":[{"instrument_id":0,"leverage":5},{"instrument_id":1,"leverage":null}],
				"coverage":{"metadata_available":false,"missing_instrument_ids":[1],"collateral":"configured"}}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *PublicPortfolio) error {
				return c.GetPublicPortfolio(ctx, testProxy, out)
			}, func(out PublicPortfolio) bool {
				return len(out.Positions) == 2 && out.Positions[0].Leverage != nil && *out.Positions[0].Leverage == 5 &&
					out.Positions[1].Leverage == nil && out.Coverage != nil && out.Coverage.MetadataAvailable != nil &&
					!*out.Coverage.MetadataAvailable && out.Coverage.Collateral == "configured"
			}),
		},
		{
			name: "private portfolio metadata", method: "GET", path: "/v1/account/portfolio", private: true,
			response: `{"positions":[{"instrument_id":97,"size":"1","leverage":5,"share_unit_version":1},{"instrument_id":2,"size":"-1","leverage":null}],
				"margin":{"total_account_value":"10","available_order_margin":"0","total_initial_margin":"0",
				"total_maintenance_margin":"0","total_position_value":"1"},"withdrawable":"0","fee_tier":0,"in_liquidation":false,
				"timestamp":0,"trading_credit":{"balance":"50.5","locked_profit":"2.00"}}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Portfolio) error {
				return c.GetPortfolio(ctx, out)
			}, func(out Portfolio) bool {
				if len(out.Positions) != 2 || out.TradingCredit == nil {
					return false
				}
				p := out.Positions[0]
				return p.InstrumentID == 97 && p.Leverage == 5 && p.PublicPosition.Leverage != nil &&
					*p.PublicPosition.Leverage == 5 && p.ShareUnitVersion != nil && *p.ShareUnitVersion == 1 &&
					out.Positions[1].PublicPosition.Leverage == nil && out.Positions[1].Leverage == 0 &&
					out.TradingCredit.Balance == "50.5" && out.TradingCredit.LockedProfit == "2.00"
			}),
		},
		{
			name: "split instrument", method: "GET", path: "/v1/info/instruments", query: "instrument_id=97",
			response: `[{"instrument_id":97,"share_unit_version":1,"split_phase":"live","sequence":9007199254740993,"frozen":false,"price_observed_at":123}]`,
			call: func(t *testing.T, c *Client) {
				id := InstrumentID(97)
				rows, err := c.GetInstruments(t.Context(), &InstrumentParams{InstrumentID: &id})
				if err != nil || len(rows) != 1 {
					t.Fatalf("instruments = %+v, %v", rows, err)
				}
				instrument := rows[0]
				if instrument.ShareUnitVersion == nil || *instrument.ShareUnitVersion != 1 || instrument.SplitPhase != "live" ||
					instrument.Sequence == nil || *instrument.Sequence != 9007199254740993 ||
					instrument.Frozen == nil || *instrument.Frozen ||
					instrument.PriceObservedAt == nil || *instrument.PriceObservedAt != 123 {
					t.Fatalf("instrument split metadata = %+v", instrument)
				}
			},
		},
		{
			name: "symbol filter", method: "GET", path: "/v1/info/tickers", query: "instrument_id=0&symbol=SP500-USD",
			response: `[{"instrument_id":0,"symbol":"SP500-USD","share_unit_version":0,"split_phase":"live","sequence":0,"frozen":false,"price_observed_at":0}]`,
			call: func(t *testing.T, c *Client) {
				rows, err := c.GetFilteredTickers(t.Context(), &TickerParams{
					InstrumentID: new(InstrumentID), Symbol: "SP500-USD",
				})
				if err != nil || len(rows) != 1 {
					t.Fatalf("tickers = %+v, %v", rows, err)
				}
				ticker := rows[0]
				if ticker.Symbol != "SP500-USD" || ticker.SplitPhase != "live" ||
					ticker.ShareUnitVersion == nil || *ticker.ShareUnitVersion != 0 ||
					ticker.Sequence == nil || *ticker.Sequence != 0 || ticker.Frozen == nil || *ticker.Frozen ||
					ticker.PriceObservedAt == nil || *ticker.PriceObservedAt != 0 {
					t.Fatalf("ticker split metadata = %+v", ticker)
				}
			},
		},
		{
			name: "split index", method: "GET", path: "/v1/info/index", query: "asset=ANT",
			response: `{"asset":"ANT","index_price":"155.83","sequence":9007199254740993,"share_unit_version":1,"split_phase":"live","frozen":false,"price_observed_at":123}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *Index) error {
				return c.GetIndex(ctx, "ANT", out)
			}, func(out Index) bool {
				return out.IndexPrice == "155.83" && out.SplitPhase == "live" &&
					out.Sequence != nil && *out.Sequence == 9007199254740993 &&
					out.ShareUnitVersion != nil && *out.ShareUnitVersion == 1 &&
					out.Frozen != nil && !*out.Frozen && out.PriceObservedAt != nil && *out.PriceObservedAt == 123
			}),
		},
		{
			name: "stock splits", method: "GET", path: "/v1/info/stock-splits", query: "instrument_id=97",
			response: `{"sequence":9007199254740993,"events":[{"instrument_id":97,"kind":"split","old_shares":"1","new_shares":"8","share_unit_version":0}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *StockSplits) error {
				id := InstrumentID(97)
				return c.GetStockSplits(ctx, &InstrumentFilter{InstrumentID: &id}, out)
			}, func(out StockSplits) bool {
				return out.Sequence != nil && *out.Sequence == 9007199254740993 &&
					len(out.Events) == 1 && out.Events[0].ShareUnitVersion != nil && *out.Events[0].ShareUnitVersion == 0
			}),
		},
		{
			name: "private history", method: "GET", path: "/v1/account/trade-history",
			query: "cursor=opaque%2B&instrument_id=0&sort=asc", private: true,
			response: `{"data":[{"type":"stock_split","version":1}],"more":true,"cursor":"next"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *HistoryPage[json.RawMessage]) error {
				return c.GetTradeHistory(ctx, &FillsParams{InstrumentID: new(InstrumentID), Cursor: "opaque+", Sort: SortAscending}, out)
			}, func(out HistoryPage[json.RawMessage]) bool {
				return out.More && out.Cursor == "next" && len(out.Data) == 1 && string(out.Data[0]) == `{"type":"stock_split","version":1}`
			}),
		},
		{
			name: "public total PnL", method: "GET", path: "/v2/info/pnl",
			query:    "address=" + testProxy + "&interval=1h&start_timestamp=0",
			response: `{"data":[[1,null],[2,"0"]],"more":false}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *HistoryPage[TotalPnLPoint]) error {
				return c.GetPublicTotalPnL(ctx, &PublicAccountSeriesParams{
					Address: testProxy, AccountSeriesParams: AccountSeriesParams{Interval: Kline1h},
				}, out)
			}, func(out HistoryPage[TotalPnLPoint]) bool {
				return len(out.Data) == 2 && out.Data[0].Timestamp == 1 && out.Data[0].Value == nil &&
					out.Data[1].Value != nil && *out.Data[1].Value == "0"
			}),
		},
		{
			name: "public rewards", method: "GET", path: "/v1/info/rewards",
			response: `{"pools":[{"programs":[
				{"kind":"depth_bonus","terms":{"top_n":2}},
				{"kind":"liquidity","group":"compute_b300_b200"},
				{"kind":"taker_pool","min_volume":"1000","max_per_account":"150"}
			]}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *RewardPrograms) error {
				return c.GetRewardPrograms(ctx, out)
			}, func(out RewardPrograms) bool {
				if len(out.Pools) != 1 || len(out.Pools[0].Programs) != 3 {
					return false
				}
				programs := out.Pools[0].Programs
				return programs[0].Kind == "depth_bonus" && string(programs[0].Terms) == `{"top_n":2}` &&
					programs[1].Group == "compute_b300_b200" && programs[2].MinVolume == "1000" && programs[2].MaxPerAccount == "150"
			}),
		},
		{
			name: "account rewards", method: "GET", path: "/v1/info/rewards", private: true,
			response: `{"has_account":true}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *RewardPrograms) error {
				return c.GetAccountRewardPrograms(ctx, out)
			}, func(out RewardPrograms) bool {
				return out.HasAccount != nil && *out.HasAccount
			}),
		},
		{
			name: "public builder statistics", method: "GET", path: "/v1/info/builder-stats",
			query: "address=" + testProxy + "&period=1w", response: `{"data":[{"fee_asset":"pUSD","exchange_fee":"-1"}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *BuilderStats) error {
				return c.GetBuilderStats(ctx, testProxy, BuilderStatsWeek, out)
			}, func(out BuilderStats) bool { return len(out.Data) == 1 && out.Data[0].ExchangeFee == "-1" }),
		},
		{
			name: "credit vouchers", method: "GET", path: "/v1/credit/vouchers", private: true,
			response: `[{"state":"closed","unlock_volume":"0"}]`,
			call: stage4Read(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetTradingCreditVouchers(ctx, out)
			}, func(out json.RawMessage) bool {
				return string(out) == `[{"state":"closed","unlock_volume":"0"}]`
			}),
		},
		{
			name: "favorites", method: "GET", path: "/v1/account/favorites", query: "cursor=x%2B&limit=1", private: true,
			response: `{"data":[],"more":true,"cursor":"test"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetFavorites(ctx, &FavoritesParams{Cursor: "x+", Limit: 1}, out)
			}, func(out json.RawMessage) bool { return string(out) == `{"data":[],"more":true,"cursor":"test"}` }),
		},
		{
			name: "credit claim", method: "POST", path: "/v1/credit/claim", private: true,
			body: `{"campaign_id":"fixture"}`, response: `{"status":"ok"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.ClaimTradingCredit(ctx, json.RawMessage(`{"campaign_id":"fixture"}`), out)
			}, func(out json.RawMessage) bool { return string(out) == `{"status":"ok"}` }),
		},
	})
}

func TestLargestPositionsPageBounds(t *testing.T) {
	for _, tc := range []struct {
		name          string
		limit, offset int
		wantError     bool
	}{
		{name: "default at boundary", offset: 990},
		{name: "explicit at boundary", offset: 999, limit: 1},
		{name: "default over boundary", offset: 991, wantError: true},
		{name: "explicit over boundary", offset: 999, limit: 100, wantError: true},
		{name: "limit too large", limit: 101, wantError: true},
		{name: "negative offset", offset: -1, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.wantError {
					t.Error("invalid page reached the venue")
				}
				q := url.Values{"instrument_id": {"97"}, "offset": {strconv.Itoa(tc.offset)}}
				if tc.limit != 0 {
					q.Set("limit", strconv.Itoa(tc.limit))
				}
				checkStage4Request(t, r, http.MethodGet, "/v1/info/largest-positions", false, q.Encode())
				_, _ = w.Write([]byte(`{"instrument_id":97,"entries":[]}`))
			}))
			defer srv.Close()
			c := New(Config{Host: srv.URL})
			out := LargestPositions{InstrumentID: 1}
			err := c.GetLargestPositions(t.Context(), &LargestPositionsParams{
				InstrumentID: 97, Limit: tc.limit, Offset: tc.offset,
			}, &out)
			if tc.wantError {
				if err == nil || out.InstrumentID != 1 {
					t.Fatalf("invalid page = %+v, %v", out, err)
				}
			} else if err != nil || out.InstrumentID != 97 {
				t.Fatalf("valid page = %+v, %v", out, err)
			}
		})
	}
}

func TestAdditionalGatewayReads(t *testing.T) {
	const payload = `{"value":"0.000000000000000001"}`
	rawRead := func(call func(context.Context, *Client, *json.RawMessage) error) func(*testing.T, *Client) {
		return stage4Read(call, func(out json.RawMessage) bool { return string(out) == payload })
	}
	testStage4Routes(t, []stage4Route{
		{
			name: "localized copy", method: "GET", path: "/v1/info/copy", query: "locale=en&prefix=perps", response: `[]`,
			call: func(t *testing.T, c *Client) {
				rows, err := c.GetCopy(t.Context(), &CopyParams{Prefix: "perps", Locale: "en"})
				if err != nil || rows == nil || len(rows) != 0 {
					t.Fatalf("copy = %+v, %v", rows, err)
				}
			},
		},
		{
			name: "exact copy key", method: "GET", path: "/v1/info/copy", query: "key=perps.fixture&locale=en", response: `[]`,
			call: func(t *testing.T, c *Client) {
				rows, err := c.GetCopy(t.Context(), &CopyParams{Key: "perps.fixture", Locale: "en"})
				if err != nil || rows == nil || len(rows) != 0 {
					t.Fatalf("copy = %+v, %v", rows, err)
				}
			},
		},
		{
			name: "credit offers", method: "GET", path: "/v1/credit/offers", query: "address=" + testProxy,
			response: `[]`,
			call: stage4Read(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetTradingCreditOffers(ctx, testProxy, out)
			}, func(out json.RawMessage) bool { return string(out) == `[]` }),
		},
		{
			name: "referral children", method: "GET", path: "/v1/account/referral/children", query: "cursor=a%2B",
			private: true, response: `{"data":[{"account":"` + testProxy + `","registered_timestamp":123,"earnings":"0.50"}],"more":true,"cursor":"next"}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *HistoryPage[ReferralChild]) error {
				return c.GetReferralChildren(ctx, "a+", out)
			}, func(out HistoryPage[ReferralChild]) bool {
				return out.More && out.Cursor == "next" && len(out.Data) == 1 &&
					out.Data[0] == (ReferralChild{Account: testProxy, RegisteredTimestamp: 123, Earnings: "0.50"})
			}),
		},
		{
			name: "referral history", method: "GET", path: "/v1/account/referral/history",
			private: true, query: "end_date=2026-12-29&start_date=2026-12-01", response: payload,
			call: rawRead(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetReferralHistory(ctx, &ReferralHistoryParams{StartDate: "2026-12-01", EndDate: "2026-12-29"}, out)
			}),
		},
		{
			name: "referral progress", method: "GET", path: "/v1/perps/referrals/progress", private: true, response: payload,
			call: rawRead(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetReferralProgress(ctx, out)
			}),
		},
		{
			name: "taker rewards", method: "GET", path: "/v1/info/taker-rewards", query: "program=taker", response: payload,
			call: rawRead(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetTakerRewards(ctx, "taker", out)
			}),
		},
		{
			name: "taker rewards account", method: "GET", path: "/v1/info/taker-rewards/account",
			query: "address=" + testProxy + "&program=taker", response: payload,
			call: rawRead(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetTakerRewardsAccount(ctx, "taker", testProxy, out)
			}),
		},
		{
			name: "odds references", method: "GET", path: "/v1/info/odds-references", query: "instrument_id=0&is_buy=false",
			response: `{"references":[],"markets":[{"instrument_id":0,"full":false},{"instrument_id":1,"full":true}]}`,
			call: stage4Read(func(ctx context.Context, c *Client, out *OddsReferences) error {
				return c.GetOddsReferences(ctx, &OddsReferencesParams{}, out)
			}, func(out OddsReferences) bool {
				return len(out.Markets) == 2 && out.Markets[0] == (OddsMarket{}) && out.Markets[1].Full
			}),
		},
		{
			name: "odds orders", method: "GET", path: "/v1/account/odds-orders", private: true, response: payload,
			call: rawRead(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetOddsOrders(ctx, nil, out)
			}),
		},
		{
			name: "odds order history", method: "GET", path: "/v1/account/odds-orders/history",
			private: true, query: "cursor=abc", response: payload,
			call: rawRead(func(ctx context.Context, c *Client, out *json.RawMessage) error {
				return c.GetOddsOrderHistory(ctx, url.Values{"cursor": {"abc"}}, out)
			}),
		},
	})
}

func TestCopyFilterValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid filter reached the venue")
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	for _, params := range []CopyParams{{Prefix: "perps."}, {Key: "Perps"}, {Key: "perps.fixture", Prefix: "perps"}} {
		if _, err := c.GetCopy(t.Context(), &params); err == nil {
			t.Errorf("accepted invalid copy filter %+v", params)
		}
	}
}
