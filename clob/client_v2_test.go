package clob

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCLOBNewEndpointsAndValidations(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/geoblock":
			_, _ = w.Write([]byte(`{"blocked":false,"ip":"1.2.3.4","country":"IE","region":"L"}`))
		case "/v1/user/rate-limit-tier":
			_, _ = w.Write([]byte(`{"tier":"gold","usdc_volume":"612345.67","next_tier_threshold":2500000,"period":30,"tier_details":{"name":"gold","volume_threshold":500000,"cancel_rate_per_sec":800,"order_rate_per_sec":400,"order_burst":600,"cancel_burst":1200,"allow_negative":true}}`))
		case "/books":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || r.URL.RawQuery != "" || string(body) != `[{"token_id":"t1"},{"token_id":"t2"}]` {
				t.Errorf("unexpected books request %s %v %s: %v", r.Method, r.URL, body, err)
			}
			_, _ = w.Write([]byte(`[{"asset_id":"t1","bids":[{"price":"0.01","size":"10"},{"price":"0.49","size":"20"}],"asks":[{"price":"0.99","size":"10"},{"price":"0.51","size":"15"}]}]`))
		case "/midpoints":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || r.URL.RawQuery != "" || string(body) != `[{"token_id":"t1"},{"token_id":"t2"}]` {
				t.Errorf("unexpected midpoints request %s %v %s: %v", r.Method, r.URL, body, err)
			}
			_, _ = w.Write([]byte(`{"t1":"0.50","t2":"0.25"}`))
		case "/prices":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || r.URL.RawQuery != "" || string(body) != `[{"token_id":"t1","side":"BUY"}]` {
				t.Errorf("unexpected prices request %s %v %s: %v", r.Method, r.URL, body, err)
			}
			_, _ = w.Write([]byte(`{"t1":{"BUY":"0.49"}}`))
		case "/last-trades-prices":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || r.URL.RawQuery != "" || string(body) != `[{"token_id":"t1"}]` {
				t.Errorf("unexpected last-trades-prices request %s %v %s: %v", r.Method, r.URL, body, err)
			}
			_, _ = w.Write([]byte(`[{"token_id":"t1","price":"0.50","side":"BUY"}]`))
		case "/neg-risk/t1":
			_, _ = w.Write([]byte(`{"neg_risk":true}`))
		case "/orders-scoring":
			gotIDs := r.URL.Query()["order_ids"]
			if r.Method != http.MethodGet || len(gotIDs) != 2 || gotIDs[0] != "o1" || gotIDs[1] != "o2" {
				t.Fatalf("unexpected /orders-scoring: %s %s", r.Method, r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"o1":true,"o2":false}`))
		case "/notifications":
			if r.URL.Query().Get("signature_type") != "3" {
				t.Fatalf("notifications signature_type = %q, want 3", r.URL.Query().Get("signature_type"))
			}
			_, _ = w.Write([]byte(`[{"type":11,"owner":"0xowner","payload":{"tier":"gold"}}]`))
		case "/data/wallet-open-orders":
			if r.URL.Query().Get("session_keys") != "0x1111111111111111111111111111111111111111,0x2222222222222222222222222222222222222222" || r.URL.Query().Get("cursor") != "cur1" {
				t.Fatalf("wallet-open-orders query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"0xord","status":"LIVE","signer_address":"0x1111111111111111111111111111111111111111","maker_address":"0xdw","market":"0xm","asset_id":"123","side":"BUY","original_size":"10","size_matched":"0","price":"0.5","outcome":"Yes","order_type":"GTC","created_at":1780315200,"expiration":"0"}],"next_cursor":""}`))
		case "/cancel-wallet-orders":
			if r.Method != http.MethodDelete {
				t.Fatalf("cancel-wallet-orders method = %s", r.Method)
			}
			var body CancelWalletOrdersRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if !body.All {
				t.Fatalf("expected all=true, got %+v", body)
			}
			_, _ = w.Write([]byte(`{"canceled":["0xord"],"not_canceled":{}}`))
		case "/orders":
			if r.Method == http.MethodPost {
				if r.URL.RawQuery != "" {
					t.Fatalf("POST /orders must not send query params, got %q", r.URL.RawQuery)
				}
				var reqs []PostOrderRequest
				if err := json.NewDecoder(r.Body).Decode(&reqs); err != nil {
					t.Fatal(err)
				}
				if len(reqs) != 1 || reqs[0].PostOnly == nil || !*reqs[0].PostOnly {
					t.Fatalf("unexpected POST /orders body: %+v", reqs)
				}
				_, _ = w.Write([]byte(`[{"success":true,"orderID":"o1","status":"live","tradeIDs":["tr-9"]}]`))
			}
		case "/v1/heartbeats":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error_msg":"Invalid Heartbeat ID","heartbeat_id":"expected-uuid"}`))
		case "/rewards/user/total":
			_, _ = w.Write([]byte(`[{"date":"2026-12-01T00:00:00Z","asset_address":"0xpusd","maker_address":"0xmaker","earnings":15.5,"native_earnings":10.5,"sponsored_earnings":5.0,"asset_rate":1.0}]`))
		case "/midpoint":
			if r.URL.Query().Get("token_id") == "openapi" {
				_, _ = w.Write([]byte(`{"mid_price":"0.61"}`))
			} else {
				_, _ = w.Write([]byte(`{"mid":"0.42"}`))
			}
		case "/clob-markets/0xv2":
			_, _ = w.Write([]byte(`{"c":"0xv2","gst":"2026-12-10T18:00:00Z","r":{"min_size":10},"t":[{"t":"1","o":"Yes"}],"mos":5,"mts":0.01,"rfqe":false,"itode":true,"ibce":true,"fd":{"r":null,"e":2,"to":true},"oas":3,"v":"v2","ao":true,"aot":"2026-12-01T14:00:00Z"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithGeoblockHost(srv.URL),
		WithSigner(testKey()),
		WithCredentials(Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}),
	)
	ctx := context.Background()

	// Geoblock
	var geo GeoblockResponse
	if err := client.GetGeoblock(ctx, &geo); err != nil || geo.Blocked || geo.Country != "IE" {
		t.Fatalf("GetGeoblock = %+v, err=%v", geo, err)
	}

	// Rate limit tier
	var tier RateLimitTierResponse
	if err := client.GetRateLimitTier(ctx, &tier); err != nil || tier.Tier != "gold" || tier.TierDetails.OrderRatePerSec != 400 {
		t.Fatalf("GetRateLimitTier = %+v, err=%v", tier, err)
	}

	// GET batch market data + BestBid/BestAsk
	books, err := client.GetOrderBooksByQuery(ctx, []string{"t1", "t2"})
	if err != nil || len(books) != 1 {
		t.Fatalf("GetOrderBooksByQuery = %+v, err=%v", books, err)
	}
	bid, ok := books[0].BestBid()
	if !ok || bid.Price != 0.49 {
		t.Fatalf("BestBid = %+v, want 0.49", bid)
	}
	ask, ok := books[0].BestAsk()
	if !ok || ask.Price != 0.51 {
		t.Fatalf("BestAsk = %+v, want 0.51", ask)
	}

	mids, err := client.GetMidpointsByQuery(ctx, []string{"t1", "t2"})
	if err != nil || mids["t1"] != 0.50 {
		t.Fatalf("GetMidpointsByQuery = %+v, err=%v", mids, err)
	}
	prices, err := client.GetPricesByQuery(ctx, []string{"t1"}, []Side{Buy})
	if err != nil || prices["t1"][Buy] != 0.49 {
		t.Fatalf("GetPricesByQuery = %+v, err=%v", prices, err)
	}
	lasts, err := client.GetLastTradesPricesByQuery(ctx, []string{"t1"})
	if err != nil || len(lasts) != 1 || lasts[0].Price != 0.50 {
		t.Fatalf("GetLastTradesPricesByQuery = %+v, err=%v", lasts, err)
	}
	var nr NegRiskResponse
	if err := client.GetNegRiskByTokenID(ctx, "t1", &nr); err != nil || !nr.NegRisk {
		t.Fatalf("GetNegRiskByTokenID = %+v, err=%v", nr, err)
	}
	scoring, err := client.AreOrdersScoringByQuery(ctx, []string{"o1", "o2"})
	if err != nil || !scoring["o1"] || scoring["o2"] {
		t.Fatalf("AreOrdersScoringByQuery = %+v, err=%v", scoring, err)
	}

	// Notifications with signature_type
	notifs, err := client.GetNotifications(ctx, SignatureTypePoly1271)
	if err != nil || len(notifs) != 1 || notifs[0].Type != 11 {
		t.Fatalf("GetNotifications = %+v, err=%v", notifs, err)
	}

	// Dec 14 validation: asset_id without market rejected locally
	var openPage Page[OpenOrder]
	if err := client.GetOpenOrdersPage(ctx, &OpenOrderParams{AssetID: "123"}, &openPage); err == nil {
		t.Fatal("expected error when filtering /data/orders by asset_id without market")
	}

	// Wallet open orders & cancel wallet orders
	var walletOrders WalletOpenOrdersPage
	if err := client.GetWalletOpenOrders(ctx, &WalletOpenOrderParams{SessionKeys: []string{"0x1111111111111111111111111111111111111111", "0x2222222222222222222222222222222222222222"}, Cursor: "cur1"}, &walletOrders); err != nil || len(walletOrders.Data) != 1 {
		t.Fatalf("GetWalletOpenOrders = %+v, err=%v", walletOrders, err)
	}
	if err := client.CancelWalletOrders(ctx, &CancelWalletOrdersRequest{}, &CancelOrdersResponse{}); err == nil {
		t.Fatal("expected error when neither order_ids nor all=true is set")
	}
	var cancelResp CancelOrdersResponse
	if err := client.CancelWalletOrders(ctx, &CancelWalletOrdersRequest{All: true}, &cancelResp); err != nil || len(cancelResp.Canceled) != 1 {
		t.Fatalf("CancelWalletOrders = %+v, err=%v", cancelResp, err)
	}

	// PostOrders JSON postOnly + 15-order limit + tradeIDs
	yes := true
	order := SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}
	if err := client.SignOrder(&order); err != nil {
		t.Fatal(err)
	}
	postResp, err := client.PostOrders(ctx, []PostOrderRequest{{Order: order, Owner: "k", OrderType: GTC, PostOnly: &yes}})
	if err != nil || len(postResp) != 1 || len(postResp[0].TradeIDs) != 1 || postResp[0].TradeIDs[0] != "tr-9" {
		t.Fatalf("PostOrders = %+v, err=%v", postResp, err)
	}
	if _, err := client.PostOrders(ctx, make([]PostOrderRequest, 16)); err == nil {
		t.Fatal("expected error for >15 batch orders")
	}
	if err := client.CancelOrders(ctx, make([]string, 1001), &cancelResp); err == nil {
		t.Fatal("expected error for >1000 cancel order IDs")
	}
	if err := client.CancelWalletOrders(ctx, &CancelWalletOrdersRequest{OrderIDs: make([]string, 1001)}, &cancelResp); err == nil {
		t.Fatal("expected error for >1000 wallet cancel order IDs")
	}

	// Heartbeat 400 mismatch exposes ExpectedHeartbeatID
	var hb HeartbeatResponse
	err = client.SendHeartbeat(ctx, "wrong-id", &hb)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.ExpectedHeartbeatID != "expected-uuid" {
		t.Fatalf("expected APIError with ExpectedHeartbeatID=expected-uuid, got %v", err)
	}

	// TotalUserEarning native/sponsored breakdown
	var totals []TotalUserEarning
	if err := client.GetTotalEarningsForUserForDayWithParams(ctx, &UserRewardsParams{Date: "2026-12-01"}, &totals); err != nil {
		t.Fatal(err)
	}
	if len(totals) != 1 || totals[0].NativeEarnings == nil || *totals[0].NativeEarnings != 10.5 || totals[0].SponsoredEarnings == nil || *totals[0].SponsoredEarnings != 5.0 {
		t.Fatalf("unexpected totals: %+v", totals)
	}

	// Midpoint accepts both mid and mid_price
	var m1, m2 MidpointResponse
	if err := client.GetMidpoint(ctx, "live", &m1); err != nil || m1.Mid != 0.42 {
		t.Fatalf("GetMidpoint(live) = %+v, err=%v", m1, err)
	}
	if err := client.GetMidpoint(ctx, "openapi", &m2); err != nil || m2.Mid != 0.61 {
		t.Fatalf("GetMidpoint(openapi) = %+v, err=%v", m2, err)
	}

	// ClobMarketInfo full fields + nullable FeeInfo + nil NegRisk
	info := ClobMarketInfo{ConditionID: "0xv2"}
	if err := client.GetClobMarketInfo(ctx, &info); err != nil {
		t.Fatal(err)
	}
	if info.NegRisk != nil || info.Version != "v2" || !info.TakerOrderDelayEnabled || !info.BlockaidCheckEnabled || info.MinOrderAgeSeconds == nil || *info.MinOrderAgeSeconds != 3 || info.FeeDetails == nil || info.FeeDetails.Rate != nil || info.FeeDetails.Exponent == nil || *info.FeeDetails.Exponent != 2 || info.AcceptingOrders == nil || !*info.AcceptingOrders || info.AcceptingOrderTimestamp == nil || info.GameStartTime == nil {
		t.Fatalf("unexpected ClobMarketInfo: %+v", info)
	}
}

func TestPriceDirectionsAndBookIdentity(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prices":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || string(body) != `[{"token_id":"42","side":"BUY"},{"token_id":"42","side":"SELL"}]` {
				t.Errorf("unexpected prices %s %s %v", r.Method, body, err)
			}
			_, _ = w.Write([]byte(`{"42":{"BUY":"0.46","SELL":"0.47"}}`))
		case "/book":
			_, _ = w.Write([]byte(`{"asset_id":"99","market":"unexpected"}`))
		default:
			t.Error("unexpected request", r.URL)
		}
	})
	ctx := t.Context()
	prices, err := c.GetPricesByQuery(ctx, []string{"42", "42"}, []Side{Buy, Sell})
	if err != nil || prices["42"][Buy] != 0.46 || prices["42"][Sell] != 0.47 {
		t.Fatal(prices, err)
	}
	for _, p := range []BookParams{{TokenID: "42"}, {TokenID: "42", Side: "BID"}, {TokenID: " ", Side: Buy}} {
		if err := c.GetPrice(ctx, p.TokenID, p.Side, &PriceResponse{}); err == nil {
			t.Error("accepted price", p)
		}
		if _, err := c.GetPrices(ctx, []BookParams{p}); err == nil {
			t.Error("accepted prices", p)
		}
	}
	if _, err := c.GetPrices(ctx, nil); err == nil {
		t.Error("accepted empty price batch")
	}
	book := OrderBookSummary{AssetID: "42", Market: "old"}
	if err := c.GetOrderBook(ctx, &book); err == nil || book.AssetID != "42" || book.Market != "old" {
		t.Fatal(book, err)
	}
}
