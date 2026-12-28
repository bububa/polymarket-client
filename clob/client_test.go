package clob

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetClobMarketInfoUsesV2EndpointAndFlexibleFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/clob-markets/0xabc" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		_, _ = w.Write([]byte(`{
			"c":"0xabc",
			"mts":"0.01",
			"mos":5,
			"nr":true,
			"fd":{"r":"0.02","e":"2","to":true},
			"t":[{"t":123,"o":"Yes"}],
			"rfqe":true
		}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	got := ClobMarketInfo{ConditionID: "0xabc"}
	if err := client.GetClobMarketInfo(context.Background(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ConditionID != "0xabc" || got.NegRisk == nil || !*got.NegRisk || !got.RFQEnabled {
		t.Fatalf("unexpected market info: %+v", got)
	}
	if got.Tokens[0].TokenID.String() != "123" || got.FeeDetails == nil || got.FeeDetails.Exponent == nil || float64(*got.FeeDetails.Exponent) != 2 {
		t.Fatalf("unexpected token/fee details: %+v", got)
	}
}

func TestCLOBAdditionalMarketDataEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rebates/current":
			if r.URL.Query().Get("date") != "2026-02-27" || r.URL.Query().Get("maker_address") != "0x1111111111111111111111111111111111111111" {
				t.Fatalf("rebate query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"date":"2026-02-27","condition_id":"0xcond","asset_address":"0xasset","maker_address":"0x1111111111111111111111111111111111111111","rebated_fees_usdc":"0.237519"}]`))
		case "/tick-size/token-1":
			_, _ = w.Write([]byte(`{"minimum_tick_size":0.01}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	rebates, err := client.GetCurrentRebates(context.Background(), &RebateParams{Date: "2026-02-27", MakerAddress: "0x1111111111111111111111111111111111111111"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rebates) != 1 || float64(rebates[0].RebatedFeesUSDC) != 0.237519 {
		t.Fatalf("unexpected rebates: %+v", rebates)
	}
	var tick TickSizeResponse
	if err := client.GetTickSizeByTokenID(context.Background(), "token-1", &tick); err != nil || tick.MinimumTickSize != TickSizeHundredth {
		t.Fatalf("tick=%+v err=%v", tick, err)
	}
}

const openOrderJSON = `{"id":"order-1","status":"LIVE","owner":"key","maker_address":"0xmaker","market":"0xabc","asset_id":"123","side":"BUY","price":"0.42","original_size":"10","size_matched":"0","outcome":"Yes","order_type":"GTC","expiration":"0","created_at":1780315200}`

func TestGetOpenOrdersAcceptsPagedAndArrayResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "data page",
			body: `{"count":1,"limit":10,"data":[` + openOrderJSON + `],"next_cursor":"LTE="}`,
		},
		{
			name: "orders page",
			body: `{"orders":[` + openOrderJSON + `],"next_cursor":"LTE="}`,
		},
		{
			name: "array",
			body: `[` + openOrderJSON + `]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
				}
				if r.URL.Query().Get("market") != "0xabc" {
					t.Fatalf("market query = %s", r.URL.RawQuery)
				}

				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			client := NewClient(
				srv.URL,
				WithSigner(testKey()),
				WithCredentials(Credentials{
					Key:        "test-key",
					Secret:     "c2VjcmV0",
					Passphrase: "test-passphrase",
				}),
			)

			got, err := client.GetOpenOrders(context.Background(), &OpenOrderParams{Market: "0xabc"})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("len(got) = %d, want 1", len(got))
			}
			if got[0].ID != "order-1" {
				t.Fatalf("ID = %q, want %q", got[0].ID, "order-1")
			}
			if got[0].AssetID.String() != "123" {
				t.Fatalf("AssetID = %q, want %q", got[0].AssetID.String(), "123")
			}
		})
	}
}

func TestGetOpenOrdersPageDecodesPaginationMetadata(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("market") != "0xabc" {
			t.Fatalf("market query = %s", r.URL.RawQuery)
		}

		_, _ = w.Write([]byte(`{
			"data": [
				` + openOrderJSON + `
			],
			"limit": 100,
			"count": 1,
			"next_cursor": "LTE="
		}`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var page Page[OpenOrder]
	if err := client.GetOpenOrdersPage(context.Background(), &OpenOrderParams{Market: "0xabc"}, &page); err != nil {
		t.Fatal(err)
	}

	if page.Limit != 100 {
		t.Fatalf("Limit = %d, want 100", page.Limit)
	}
	if page.Count != 1 {
		t.Fatalf("Count = %d, want 1", page.Count)
	}
	if page.NextCursor != "LTE=" {
		t.Fatalf("NextCursor = %q, want %q", page.NextCursor, "LTE=")
	}

	if len(page.Data) != 1 {
		t.Fatalf("len(page.Data) = %d, want 1", len(page.Data))
	}
	if page.Data[0].ID != "order-1" {
		t.Fatalf("ID = %q, want %q", page.Data[0].ID, "order-1")
	}
	if page.Data[0].Market != "0xabc" {
		t.Fatalf("Market = %q, want %q", page.Data[0].Market, "0xabc")
	}
	if page.Data[0].AssetID.String() != "123" {
		t.Fatalf("AssetID = %q, want %q", page.Data[0].AssetID.String(), "123")
	}
	if page.Data[0].Price.String() != "0.42" {
		t.Fatalf("Price = %v, want %q", page.Data[0].Price, "0.42")
	}
}

func TestGetOpenOrdersPageDecodesPaginationMetadataFromWrappedShapes(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "data wrapper",
			body: `{
				"data": [` + openOrderJSON + `],
				"limit": 100,
				"count": 1,
				"next_cursor": "data-cursor"
			}`,
		},
		{
			name: "orders wrapper",
			body: `{
				"orders": [` + openOrderJSON + `],
				"limit": 50,
				"count": 1,
				"next_cursor": "orders-cursor"
			}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
				}
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			client := NewClient(
				srv.URL,
				WithSigner(testKey()),
				WithCredentials(Credentials{
					Key:        "test-key",
					Secret:     "c2VjcmV0",
					Passphrase: "test-passphrase",
				}),
			)

			var page Page[OpenOrder]
			if err := client.GetOpenOrdersPage(context.Background(), nil, &page); err != nil {
				t.Fatal(err)
			}
			if len(page.Data) != 1 {
				t.Fatalf("len(page.Data) = %d, want 1", len(page.Data))
			}
			if page.Count != 1 {
				t.Fatalf("Count = %d, want 1", page.Count)
			}
			if page.NextCursor == "" {
				t.Fatal("NextCursor is empty")
			}

			switch tt.name {
			case "data wrapper":
				if page.Limit != 100 {
					t.Fatalf("Limit = %d, want 100", page.Limit)
				}
				if page.NextCursor != "data-cursor" {
					t.Fatalf("NextCursor = %q, want data-cursor", page.NextCursor)
				}
			case "orders wrapper":
				if page.Limit != 50 {
					t.Fatalf("Limit = %d, want 50", page.Limit)
				}
				if page.NextCursor != "orders-cursor" {
					t.Fatalf("NextCursor = %q, want orders-cursor", page.NextCursor)
				}
			}
		})
	}
}

func TestGetOpenOrdersPageSendsNextCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("market") != "0xabc" {
			t.Fatalf("market query = %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("next_cursor") != "LTE=" {
			t.Fatalf("next_cursor query = %q, want %q", r.URL.Query().Get("next_cursor"), "LTE=")
		}

		_, _ = w.Write([]byte(`{"data":[],"limit":10,"count":0,"next_cursor":"LTE="}`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var page Page[OpenOrder]
	if err := client.GetOpenOrdersPage(context.Background(), &OpenOrderParams{
		Market:     "0xabc",
		NextCursor: "LTE=",
	}, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 0 {
		t.Fatalf("len(page.Data) = %d, want 0", len(page.Data))
	}
}

func TestGetTradesPageUsesOfficialParamsAndEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/trades" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		q := r.URL.Query()
		if q.Get("maker_address") != "0x1234567890123456789012345678901234567890" || q.Get("market") != "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || q.Get("next_cursor") != "MA==" {
			t.Fatalf("trade query = %s", r.URL.RawQuery)
		}
		if q.Get("maker") != "" || q.Get("taker") != "" {
			t.Fatalf("unexpected legacy trade query = %s", r.URL.RawQuery)
		}

		_, _ = w.Write([]byte(`{
			"data": [
				{
					` + tradeIdentity + `,"id":"trade-1","market":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","asset_id":"123",
					"status":"CONFIRMED","maker_orders":[],"size":"10","price":"0.42",
					"err_msg":null
				}
			],
			"limit": 100,
			"count": 1,
			"next_cursor": "LTE="
		}`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var page Page[Trade]
	if err := client.GetTradesPage(context.Background(), &TradeParams{
		MakerAddress: "0x1234567890123456789012345678901234567890",
		Market:       "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		NextCursor:   "MA==",
	}, &page); err != nil {
		t.Fatal(err)
	}
	if page.NextCursor != "LTE=" || len(page.Data) != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	if page.Data[0].ID != "trade-1" || page.Data[0].AssetID.String() != "123" {
		t.Fatalf("unexpected trade: %+v", page.Data[0])
	}
}

func TestGetTradesAggregatesPages(t *testing.T) {
	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/trades" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		cursor := r.URL.Query().Get("next_cursor")
		cursors = append(cursors, cursor)
		switch cursor {
		case "MA==":
			_, _ = w.Write([]byte(`{"limit":10,"count":1,"data":[{` + tradeFields + `,"id":"trade-1","status":"CONFIRMED"}],"next_cursor":"cursor-2"}`))
		case "cursor-2":
			_, _ = w.Write([]byte(`{"limit":10,"count":1,"data":[{` + tradeFields + `,"id":"trade-2","status":"CONFIRMED"}],"next_cursor":"LTE="}`))
		default:
			t.Fatalf("unexpected cursor %q", cursor)
		}
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	trades, err := client.GetTrades(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(trades) != 2 {
		t.Fatalf("len(trades) = %d, want 2", len(trades))
	}
	if got := cursors; len(got) != 2 || got[0] != "MA==" || got[1] != "cursor-2" {
		t.Fatalf("cursors = %v", got)
	}
}

func TestGetMarketTradesEventsDecodesLiveActivityObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/markets/live-activity/0xabc" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		_, _ = w.Write([]byte(`{
			"condition_id":"0xabc",
			"id":253591,
			"question":"Will it happen?",
			"market_slug":"will-it-happen",
			"event_slug":"event",
			"series_slug":"",
			"icon":"https://example.com/icon.png",
			"image":"https://example.com/image.png",
			"tags":["All"]
		}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	var got MarketLiveActivity
	if err := client.GetMarketTradesEvents(context.Background(), "0xabc", &got); err != nil {
		t.Fatal(err)
	}
	if got.ConditionID != "0xabc" || got.Question != "Will it happen?" || len(got.Events) != 0 {
		t.Fatalf("unexpected live activity: %+v", got)
	}
	if len(got.Raw) == 0 {
		t.Fatal("Raw is empty")
	}
}

func TestGetMarketTradesEventsDecodesEventArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/markets/live-activity/0xabc" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		_, _ = w.Write([]byte(`[{
			"event_type":"trade",
			"market":{"condition_id":"0xabc","asset_id":"123","question":"Q","icon":"icon","slug":"slug"},
			"user":{"address":"0xuser","username":"alice","profile_picture":"p","optimized_profile_picture":"op","pseudonym":"a"},
			"side":"BUY",
			"size":"1",
			"price":"0.42",
			"outcome":"Yes",
			"outcome_index":0,
			"transaction_hash":"0xtx",
			"timestamp":"2024-05-01T12:00:00Z"
		}]`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	var got MarketLiveActivity
	if err := client.GetMarketTradesEvents(context.Background(), "0xabc", &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != 1 || got.Events[0].Market.AssetID.String() != "123" {
		t.Fatalf("unexpected events: %+v", got.Events)
	}
}

func TestSendHeartbeatUsesV1EndpointWithRotatingID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/heartbeats" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		var req HeartbeatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.HeartbeatID != "hb-prev" {
			t.Fatalf("heartbeat_id = %q, want hb-prev", req.HeartbeatID)
		}
		if r.Header.Get("POLY_API_KEY") != "test-key" {
			t.Fatalf("missing L2 auth headers: %#v", r.Header)
		}
		_, _ = w.Write([]byte(`{"heartbeat_id":"hb-next"}`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var out HeartbeatResponse
	if err := client.SendHeartbeat(context.Background(), "hb-prev", &out); err != nil {
		t.Fatal(err)
	}
	if out.HeartbeatID != "hb-next" {
		t.Fatalf("heartbeat_id = %q, want hb-next", out.HeartbeatID)
	}
}

func TestBuildOrder_UsesDefaultSignatureType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("market") != "0xabc" {
			t.Fatalf("market query = %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("next_cursor") != "LTE=" {
			t.Fatalf("next_cursor query = %q, want %q", r.URL.Query().Get("next_cursor"), "LTE=")
		}

		_, _ = w.Write([]byte(`{"data":[],"limit":10,"count":0,"next_cursor":"LTE="}`))
	}))
	defer srv.Close()
	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
		WithDefaultSignatureType(SignatureTypeProxy),
	)
	builder := NewOrderBuilder(client)

	var order SignedOrder
	if err := builder.BuildOrder(&OrderArgsV2{
		TokenID: "123",
		Price:   "0.50",
		Size:    "10",
		Side:    Buy,
		// SignatureType intentionally nil.
	}, &CreateOrderOptions{
		TickSize: "0.01",
	}, &order); err != nil {
		t.Fatal(err)
	}

	if order.SignatureType != SignatureTypeProxy {
		t.Fatalf("SignatureType = %d, want %d", order.SignatureType, SignatureTypeProxy)
	}
}

func TestBuildOrder_ExplicitSignatureTypeOverridesDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("market") != "0xabc" {
			t.Fatalf("market query = %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("next_cursor") != "LTE=" {
			t.Fatalf("next_cursor query = %q, want %q", r.URL.Query().Get("next_cursor"), "LTE=")
		}

		_, _ = w.Write([]byte(`{"data":[],"limit":10,"count":0,"next_cursor":"LTE="}`))
	}))
	defer srv.Close()
	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
		WithDefaultSignatureType(SignatureTypeProxy),
	)
	builder := NewOrderBuilder(client)
	SignatureType := SignatureTypeEOA
	var order SignedOrder
	if err := builder.BuildOrder(&OrderArgsV2{
		TokenID:       "123",
		Price:         "0.50",
		Size:          "10",
		Side:          Buy,
		SignatureType: &SignatureType,
	}, &CreateOrderOptions{
		TickSize: "0.01",
	}, &order); err != nil {
		t.Fatal(err)
	}

	if order.SignatureType != SignatureTypeEOA {
		t.Fatalf("SignatureType = %d, want %d", order.SignatureType, SignatureTypeEOA)
	}
}

func TestBuildMarketOrder_UsesDefaultSignatureType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("market") != "0xabc" {
			t.Fatalf("market query = %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("next_cursor") != "LTE=" {
			t.Fatalf("next_cursor query = %q, want %q", r.URL.Query().Get("next_cursor"), "LTE=")
		}

		_, _ = w.Write([]byte(`{"data":[],"limit":10,"count":0,"next_cursor":"LTE="}`))
	}))
	defer srv.Close()
	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
		WithDefaultSignatureType(SignatureTypeProxy),
	)
	builder := NewOrderBuilder(client)

	var order SignedOrder
	if err := builder.BuildMarketOrder(&MarketOrderArgsV2{
		TokenID: "123",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
		// SignatureType intentionally nil.
	}, &CreateOrderOptions{
		TickSize: "0.01",
	}, &order); err != nil {
		t.Fatal(err)
	}

	if order.SignatureType != SignatureTypeProxy {
		t.Fatalf("SignatureType = %d, want %d", order.SignatureType, SignatureTypeProxy)
	}
}

func TestBuildMarketOrder_ExplicitSignatureTypeOverridesDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/data/orders" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("market") != "0xabc" {
			t.Fatalf("market query = %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("next_cursor") != "LTE=" {
			t.Fatalf("next_cursor query = %q, want %q", r.URL.Query().Get("next_cursor"), "LTE=")
		}

		_, _ = w.Write([]byte(`{"data":[],"limit":10,"count":0,"next_cursor":"LTE="}`))
	}))
	defer srv.Close()
	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
		WithDefaultSignatureType(SignatureTypeProxy),
	)
	builder := NewOrderBuilder(client)
	SignatureType := SignatureTypeEOA
	var order SignedOrder
	if err := builder.BuildMarketOrder(&MarketOrderArgsV2{
		TokenID:       "123",
		Price:         "0.50",
		Amount:        "100",
		Side:          Buy,
		SignatureType: &SignatureType,
	}, &CreateOrderOptions{
		TickSize: "0.01",
	}, &order); err != nil {
		t.Fatal(err)
	}

	if order.SignatureType != SignatureTypeEOA {
		t.Fatalf("SignatureType = %d, want %d", order.SignatureType, SignatureTypeEOA)
	}
}

func TestUpdateBalanceAllowanceSendsGetQueryWithPoly1271AndConditionalV2(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/balance-allowance/update" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		q := r.URL.Query()
		if q.Get("asset_type") != string(AssetConditionalV2) {
			t.Fatalf("asset_type = %q, want %q", q.Get("asset_type"), AssetConditionalV2)
		}
		if q.Get("token_id") != "895257453734540292493143124621755605615887197499956109032745153687078305792" {
			t.Fatalf("token_id = %q", q.Get("token_id"))
		}
		if q.Get("signature_type") != "3" {
			t.Fatalf("signature_type = %q, want 3", q.Get("signature_type"))
		}
		_, _ = w.Write([]byte(`{"balance":"100","allowances":{"0xe3333700cA9d93003F00f0F71f8515005F6c00Aa":"100"}}`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var out BalanceAllowanceResponse
	if err := client.UpdateBalanceAllowance(context.Background(), &BalanceAllowanceParams{
		AssetType:     AssetConditionalV2,
		TokenID:       "895257453734540292493143124621755605615887197499956109032745153687078305792",
		SignatureType: SignatureTypePoly1271,
	}, &out); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateBalanceAllowancePreservesExplicitEOASignatureTypeZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/balance-allowance/update" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		q := r.URL.Query()
		if q.Get("asset_type") != string(AssetCollateral) {
			t.Fatalf("asset_type = %q, want %q", q.Get("asset_type"), AssetCollateral)
		}
		if !q.Has("signature_type") || q.Get("signature_type") != "0" {
			t.Fatalf("signature_type should be explicitly 0 for EOA, got query %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"balance":"100","allowance":"100"}`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var out BalanceAllowanceResponse
	if err := client.UpdateBalanceAllowance(context.Background(), &BalanceAllowanceParams{
		AssetType:     AssetCollateral,
		SignatureType: SignatureTypeEOA,
	}, &out); err != nil {
		t.Fatal(err)
	}
}

func TestRewardsUserEndpointsIncludeOfficialParams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s", r.Method)
		}
		if r.URL.Query().Get("signature_type") != "2" {
			t.Fatalf("signature_type query = %s", r.URL.RawQuery)
		}
		if r.URL.Query().Get("maker_address") != "0xmaker" {
			t.Fatalf("maker_address query = %s", r.URL.RawQuery)
		}

		switch r.URL.Path {
		case "/rewards/user":
			if r.URL.Query().Get("date") != "2026-05-13" ||
				r.URL.Query().Get("sponsored") != "true" ||
				r.URL.Query().Get("next_cursor") != "abc" {
				t.Fatalf("user rewards query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"date":"2026-05-13 00:00:00+00","condition_id":"0xcond","asset_address":"0xasset","maker_address":"0xmaker","earnings":"0.12","asset_rate":"1"}],"next_cursor":"LTE="}`))
		case "/rewards/user/total":
			if r.URL.Query().Get("date") != "2026-05-13" ||
				r.URL.Query().Get("sponsored") != "true" {
				t.Fatalf("total rewards query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"date":"2026-05-13 00:00:00+00","asset_address":"0xasset","maker_address":"0xmaker","earnings":"0.32","asset_rate":"1"}]`))
		case "/rewards/user/percentages":
			_, _ = w.Write([]byte(`{"0xcond":"0.38"}`))
		case "/rewards/user/markets":
			q := r.URL.Query()
			if q.Get("date") != "2026-05-13" ||
				q.Get("sponsored") != "true" ||
				q.Get("q") != "election" ||
				len(q["tag_slug"]) != 2 ||
				q["tag_slug"][0] != "sports" ||
				q["tag_slug"][1] != "politics" ||
				q.Get("favorite_markets") != "true" ||
				q.Get("no_competition") != "true" ||
				q.Get("only_mergeable") != "true" ||
				q.Get("only_open_orders") != "true" ||
				q.Get("only_open_positions") != "true" ||
				q.Get("order_by") != "earning_percentage" ||
				q.Get("position") != "DESC" ||
				q.Get("page_size") != "500" ||
				q.Get("next_cursor") != "def" {
				t.Fatalf("markets query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"total_count":42,"data":[{"condition_id":"0xcond","market_id":"248849","event_id":"12345","question":"Q","market_slug":"m","event_slug":"e","rewards_max_spread":"0.035","rewards_min_size":"100","market_competitiveness":"4.2","spread":"0.01","volume_24hr":"1234","tokens":[{"token_id":"1","outcome":"YES","price":"0.5"}],"rewards_config":[{"id":0,"asset_address":"0xasset","start_date":"2026-05-13","end_date":"2026-05-14","rate_per_day":"300","total_rewards":"300","total_days":"1"}],"maker_address":"0xmaker","earning_percentage":"0.38","earnings":[{"asset_address":"0xasset","earnings":"0.12","asset_rate":"1"}]}],"next_cursor":"LTE="}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var user Page[UserEarning]
	if err := client.GetEarningsForUserForDayWithParams(context.Background(), &UserRewardsParams{
		Date:          "2026-05-13",
		SignatureType: SignatureTypeGnosisSafe,
		MakerAddress:  "0xmaker",
		Sponsored:     new(true),
		NextCursor:    "abc",
	}, &user); err != nil {
		t.Fatal(err)
	}
	if len(user.Data) != 1 || user.Data[0].ConditionID != "0xcond" {
		t.Fatalf("unexpected user rewards: %+v", user)
	}

	var total []TotalUserEarning
	if err := client.GetTotalEarningsForUserForDayWithParams(context.Background(), &UserRewardsParams{
		Date:          "2026-05-13",
		SignatureType: SignatureTypeGnosisSafe,
		MakerAddress:  "0xmaker",
		Sponsored:     new(true),
	}, &total); err != nil {
		t.Fatal(err)
	}
	if len(total) != 1 || float64(total[0].Earnings) != 0.32 {
		t.Fatalf("unexpected total rewards: %+v", total)
	}

	pct, err := client.GetRewardPercentagesWithParams(context.Background(), &UserRewardsParams{
		SignatureType: SignatureTypeGnosisSafe,
		MakerAddress:  "0xmaker",
	})
	if err != nil {
		t.Fatal(err)
	}
	if float64(pct["0xcond"]) != 0.38 {
		t.Fatalf("unexpected percentages: %+v", pct)
	}

	var markets Page[UserRewardsEarning]
	if err := client.GetUserEarningsAndMarketsConfig(context.Background(), &EarningsParams{
		Date:              "2026-05-13",
		Sponsored:         new(true),
		Q:                 "election",
		TagSlugs:          []string{"sports", "politics"},
		FavoriteMarkets:   true,
		OrderBy:           "earning_percentage",
		Position:          "DESC",
		NoCompetition:     true,
		OnlyMergeable:     true,
		OnlyOpenOrders:    true,
		OnlyOpenPositions: true,
		PageSize:          500,
		MakerAddress:      "0xmaker",
		NextCursor:        "def",
	}, SignatureTypeGnosisSafe, &markets); err != nil {
		t.Fatal(err)
	}
	if len(markets.Data) != 1 ||
		int(markets.TotalCount) != 42 ||
		int(markets.Data[0].MarketID) != 248849 ||
		int(markets.Data[0].EventID) != 12345 ||
		float64(markets.Data[0].Spread) != 0.01 ||
		float64(markets.Data[0].Volume24h) != 1234 ||
		int(markets.Data[0].RewardsConfig[0].ID) != 0 {
		t.Fatalf("unexpected markets: %+v", markets)
	}
}

func TestRewardsMarketsMultiUsesOfficialParams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rewards/markets/multi" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		q := r.URL.Query()
		if q.Get("q") != "election" ||
			len(q["tag_slug"]) != 2 ||
			q["tag_slug"][0] != "sports" ||
			q["tag_slug"][1] != "politics" ||
			len(q["event_id"]) != 3 ||
			q["event_id"][0] != "100" ||
			q["event_id"][1] != "200" ||
			q["event_id"][2] != "300" ||
			q.Get("event_title") != "US election" ||
			q.Get("order_by") != "rate_per_day" ||
			q.Get("position") != "DESC" ||
			q.Get("page_size") != "50" ||
			q.Get("min_spread") != "0.01" ||
			q.Get("max_spread") != "0.1" ||
			q.Get("min_price") != "0.1" ||
			q.Get("max_price") != "0.9" ||
			q.Get("min_volume_24hr") != "1000" ||
			q.Get("max_volume_24hr") != "10000" ||
			q.Get("next_cursor") != "abc" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"data":[{"condition_id":"0xcond","event_id":"12345","created_at":"2024-05-01T12:00:00Z","group_item_title":"Group title","market_id":"248849","question":"Q","market_slug":"m","event_slug":"e","image":"https://example.com/image.png","one_day_price_change":"0.03","rewards_max_spread":"0.035","rewards_min_size":"100","market_competitiveness":"4.2","neg_risk":true,"spread":"0.01","volume_24hr":"1234","end_date":"2026-05-14 00:00:00+00","sponsored_daily_rate":"200","native_daily_rate":"100","total_daily_rate":"300","sponsors_count":2,"tokens":[{"token_id":"1","outcome":"YES","price":"0.5","winner":false}],"rewards_config":[{"id":7,"asset_address":"0xasset","start_date":"2026-05-13","end_date":"2026-05-14","rate_per_day":"300","total_rewards":"300","total_days":"1"}]}],"next_cursor":"LTE="}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	var out Page[MarketReward]
	if err := client.GetRewardsMarketsMulti(context.Background(), &RewardsMarketsMultiParams{
		Q:            "election",
		TagSlugs:     []string{"sports", "politics"},
		EventID:      []int{100, 200, 300},
		EventTitle:   "US election",
		OrderBy:      "rate_per_day",
		Position:     "DESC",
		PageSize:     50,
		MinSpread:    new(Float64(0.01)),
		MaxSpread:    new(Float64(0.1)),
		MinPrice:     new(Float64(0.1)),
		MaxPrice:     new(Float64(0.9)),
		MinVolume24h: new(Float64(1000)),
		MaxVolume24h: new(Float64(10000)),
		NextCursor:   "abc",
	}, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 1 ||
		out.Data[0].ConditionID != "0xcond" ||
		int(out.Data[0].EventID) != 12345 ||
		int(out.Data[0].MarketID) != 248849 ||
		out.Data[0].GroupItemTitle != "Group title" ||
		float64(out.Data[0].OneDayPriceChange) != 0.03 ||
		!out.Data[0].NegRisk ||
		float64(out.Data[0].TotalDailyRate) != 300 ||
		int(out.Data[0].SponsorsCount) != 2 ||
		int(out.Data[0].RewardsConfig[0].ID) != 7 ||
		float64(out.Data[0].RewardsConfig[0].TotalDays) != 1 {
		t.Fatalf("unexpected rewards markets: %+v", out)
	}
}

func TestCurrentRewardsUsesOfficialParamsAndFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rewards/markets/current" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		q := r.URL.Query()
		if q.Get("sponsored") != "true" || q.Get("next_cursor") != "abc" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"limit":500,"count":1,"next_cursor":"LTE=","data":[{"condition_id":"0xcond","rewards_max_spread":99,"rewards_min_size":10,"rewards_config":[{"id":0,"asset_address":"0xasset","start_date":"2024-03-01","end_date":"2500-12-31","rate_per_day":2,"total_rewards":92}],"sponsored_daily_rate":0.5,"sponsors_count":2,"native_daily_rate":2.5,"total_daily_rate":3}]}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	var out Page[CurrentReward]
	if err := client.GetCurrentRewardsWithParams(context.Background(), &CurrentRewardsParams{
		Sponsored:  new(true),
		NextCursor: "abc",
	}, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 1 ||
		out.Data[0].ConditionID != "0xcond" ||
		int(out.Data[0].RewardsConfig[0].ID) != 0 ||
		float64(out.Data[0].SponsoredDailyRate) != 0.5 ||
		int(out.Data[0].SponsorsCount) != 2 ||
		float64(out.Data[0].NativeDailyRate) != 2.5 ||
		float64(out.Data[0].TotalDailyRate) != 3 {
		t.Fatalf("unexpected current rewards: %+v", out)
	}
}

func TestRewardsForMarketUsesOfficialParamsAndFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rewards/markets/0xcond" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		q := r.URL.Query()
		if q.Get("sponsored") != "true" || q.Get("next_cursor") != "abc" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"limit":100,"count":1,"next_cursor":"LTE=","data":[{"condition_id":"0xcond","question":"Q","market_slug":"m","event_slug":"e","image":"https://example.com/image.png","rewards_max_spread":99,"rewards_min_size":10,"market_competitiveness":0.42,"tokens":[{"token_id":"1","outcome":"YES","price":0.8}],"rewards_config":[{"id":1,"asset_address":"0xasset","start_date":"2024-03-01","end_date":"2500-12-31","rate_per_day":0.25,"total_rewards":0,"total_days":174161}]}]}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	var out Page[MarketReward]
	if err := client.GetRewardsForMarketWithParams(context.Background(), "0xcond", &RewardsMarketParams{
		Sponsored:  new(true),
		NextCursor: "abc",
	}, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 1 ||
		out.Data[0].Question != "Q" ||
		float64(out.Data[0].MarketCompetitiveness) != 0.42 ||
		int(out.Data[0].RewardsConfig[0].ID) != 1 ||
		float64(out.Data[0].RewardsConfig[0].TotalDays) != 174161 {
		t.Fatalf("unexpected market rewards: %+v", out)
	}
}

func TestGetTotalEarningsForUserForDayAggregatesLegacyOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rewards/user/total" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("date") != "2026-05-13" || r.URL.Query().Get("signature_type") != "2" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[
			{"date":"2026-05-13 00:00:00+00","asset_address":"0xasset1","maker_address":"0xmaker","earnings":"0.30","asset_rate":"1"},
			{"date":"2026-05-13 00:00:00+00","asset_address":"0xasset2","maker_address":"0xmaker","earnings":"2","asset_rate":"0.50"}
		]`))
	}))
	defer srv.Close()

	client := NewClient(
		srv.URL,
		WithSigner(testKey()),
		WithCredentials(Credentials{
			Key:        "test-key",
			Secret:     "c2VjcmV0",
			Passphrase: "test-passphrase",
		}),
	)

	var out UserEarning
	if err := client.GetTotalEarningsForUserForDay(context.Background(), "2026-05-13", SignatureTypeGnosisSafe, &out); err != nil {
		t.Fatal(err)
	}
	if float64(out.Earnings) != 1.3 {
		t.Fatalf("earnings = %v, want 1.3", out.Earnings)
	}
	if out.AssetAddress != "" {
		t.Fatalf("asset_address = %q, want empty for multi-asset aggregate", out.AssetAddress)
	}
	if float64(out.AssetRate) != 1 {
		t.Fatalf("asset_rate = %v, want 1", out.AssetRate)
	}
}

func TestCLOBNilOutputGuardsFailBeforeHTTP(t *testing.T) {
	client := NewClient("http://127.0.0.1:1")
	ctx := context.Background()
	if err := client.GetGeoblock(ctx, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetGeoblock(nil) = %v, want ErrNilOutput", err)
	}
	if err := client.GetOpenOrdersPage(ctx, nil, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetOpenOrdersPage(nil out) = %v, want ErrNilOutput", err)
	}
	if err := client.PostOrder(ctx, &PostOrderRequest{}, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("PostOrder(nil out) = %v, want ErrNilOutput", err)
	}
	if err := NewOrderBuilder(client).BuildOrder(&OrderArgsV2{}, nil, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("BuildOrder(nil out) = %v, want ErrNilOutput", err)
	}
}
