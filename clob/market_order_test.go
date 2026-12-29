package clob

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestMarketBuyBudget(t *testing.T) {
	b := NewOrderBuilder(NewClient("", WithSigner(testKey())))
	args := MarketOrderArgsV2{TokenID: "42", Price: "0.5", Amount: "100", MaxSpend: "100", Side: Buy}
	opts := CreateOrderOptions{TickSize: "0.01"}
	var out SignedOrder
	if err := b.BuildMarketOrder(&args, &opts, &out); err == nil {
		t.Fatal("missing fee schedule")
	}
	opts.BuyFees = &MarketBuyFees{Rate: decimal.RequireFromString("0.25"), Exponent: decimal.NewFromInt(2), BuilderTakerRate: decimal.RequireFromString("0.0025")}
	// Python SDK 0.24.0 adjusts to 96.73518742442563482466747279 before truncation.
	for _, tc := range []struct{ budget, want string }{{"100", "96730000"}, {"200", "100000000"}, {"0.001", ""}, {"-1", ""}, {"invalid", ""}} {
		args.MaxSpend = tc.budget
		err := b.BuildMarketOrder(&args, &opts, &out)
		if tc.want == "" {
			if err == nil {
				t.Errorf("accepted %s", tc.budget)
			}
		} else if err != nil || string(out.MakerAmount) != tc.want {
			t.Errorf("%s: %v %v", tc.budget, out.MakerAmount, err)
		}
	}
	args.MaxSpend = "100"
	args.Side = Sell
	if err := b.BuildMarketOrder(&args, &opts, &out); err == nil {
		t.Fatal("accepted SELL budget")
	}
}

func TestMarketOrderDepthAndFees(t *testing.T) {
	code := "0x" + strings.Repeat("1", 64)
	client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tick-size/42":
			_, _ = fmt.Fprint(w, `{"minimum_tick_size":"0.01"}`)
		case "/neg-risk":
			_, _ = fmt.Fprint(w, `{"neg_risk":false}`)
		case "/markets-by-token/42":
			_, _ = fmt.Fprint(w, `{"condition_id":"market"}`)
		case "/clob-markets/market":
			_, _ = fmt.Fprint(w, `{"c":"market","t":[{"t":"42"}],"fd":{"r":"0.25","e":2}}`)
		case "/fees/builder-fees/" + code:
			_, _ = fmt.Fprint(w, `{"builder_taker_fee_rate_bps":"25"}`)
		case "/book":
			_, _ = fmt.Fprint(w, `{"asset_id":"42","market":"market","tick_size":"0.01","neg_risk":false,"min_order_size":"0.01",
            "asks":[{"price":"0.50","size":"300"},{"price":"0.40","size":"1"}],
            "bids":[{"price":"0.30","size":"2"},{"price":"0.35","size":"1"}]}`)
		case "/order":
			_, _ = fmt.Fprint(w, `{"success":true,"orderID":"id","status":"matched"}`)
		default:
			t.Errorf("unexpected request %v", r.URL)
		}
	})
	b := NewOrderBuilder(client)
	args := MarketOrderArgsV2{TokenID: "42", Amount: "100", Side: Buy, AutoPrice: true, BuilderCode: code, MaxSpend: "100"}
	var order SignedOrder
	for _, price := range []string{"", "0.50"} {
		args.Price = price
		if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err != nil || order.MakerAmount != "96730000" || order.TakerAmount != "193460000" || args.Amount != "100" || args.Price != price {
			t.Fatalf("price %q: %v %+v", price, err, order)
		}
	}
	args = MarketOrderArgsV2{TokenID: "42", Amount: "1", Side: Sell, AutoPrice: true}
	if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err != nil || order.TakerAmount != "350000" {
		t.Fatal(err, order)
	}
	args.Amount = "4"
	if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err == nil {
		t.Fatal("FOK accepted insufficient bids")
	}
	resolved, _, err := b.resolveMarketOrder(t.Context(), args, FAK)
	if err != nil || resolved.Price != "0.3" {
		t.Fatal(err, resolved)
	}
	var receipt PostOrderResponse
	if err := b.CreateAndPostMarketOrderForToken(t.Context(), &args, FAK, nil, &receipt); err != nil || receipt.OrderID != "id" {
		t.Fatal(err, receipt)
	}
	args.TokenID = "43"
	if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err == nil {
		t.Fatal("accepted mismatched book")
	}
}

func TestBuilderOrderCredentialsAreScoped(t *testing.T) {
	creds := Credentials{Key: "bk", Secret: "c2VjcmV0", Passphrase: "bp"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			if r.Header.Get("POLY_BUILDER_API_KEY") != "" {
				t.Error("leaked builder credentials")
			}
			_, _ = fmt.Fprint(w, `"ok"`)
			return
		}
		ts, err := strconv.ParseInt(r.Header.Get("POLY_BUILDER_TIMESTAMP"), 10, 64)
		if err != nil {
			t.Error(err)
		}
		expected, err := BuildHMACSignature(creds.Secret, ts, "GET", r.URL.Path, nil)
		if err != nil || r.Header.Get("POLY_BUILDER_SIGNATURE") != expected || r.Header.Get("POLY_BUILDER_API_KEY") != "bk" || r.Header.Get("POLY_BUILDER_PASSPHRASE") != "bp" || r.Header.Get("POLY_API_KEY") != "" {
			t.Error("invalid builder headers")
		}
		if r.URL.Path == "/data/order/a" {
			_, _ = fmt.Fprint(w, strings.Replace(openOrderJSON, "order-1", "a", 1))
			return
		}
		if r.URL.Path != "/data/orders" || r.URL.Query().Get("market") != "market" {
			t.Error(r.URL)
		}
		_, _ = fmt.Fprint(w, `{"data":[],"limit":10,"count":0,"next_cursor":"LTE="}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, WithBuilderOrderCredentials(creds))
	if err := c.GetOrder(t.Context(), &OpenOrder{ID: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetOpenOrders(t.Context(), &OpenOrderParams{Market: "market"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetOk(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(srv.URL, WithBuilderOrderCredentials(Credentials{})).GetOpenOrders(t.Context(), nil); err == nil {
		t.Fatal("accepted empty credentials")
	}
}

func TestMarketOrderPriceOptIn(t *testing.T) {
	b := NewOrderBuilder(migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/book":
			_, _ = fmt.Fprint(w, `{"asset_id":"42","tick_size":"0.1","neg_risk":false,"min_order_size":"0.01","asks":[{"price":"0.7","size":"100"}],"bids":[{"price":"0.1","size":"1"}]}`)
		case "/tick-size/42":
			_, _ = fmt.Fprint(w, `{"minimum_tick_size":0.1}`)
		case "/neg-risk":
			_, _ = fmt.Fprint(w, `{"neg_risk":false}`)
		default:
			t.Errorf("unexpected submission %s", r.URL)
		}
	}))
	var order SignedOrder
	for _, side := range []Side{Buy, Sell} {
		args := MarketOrderArgsV2{TokenID: "42", Side: side, Amount: "1"}
		for _, kind := range []OrderType{FAK, FOK} {
			if err := b.CreateAndPostMarketOrderForToken(t.Context(), &args, kind, nil, &PostOrderResponse{}); err == nil || !strings.Contains(err.Error(), "AutoPrice") {
				t.Fatal(side, kind, err)
			}
		}
		args.AutoPrice = true
		if err := b.BuildMarketOrder(&args, nil, &order); err == nil {
			t.Fatal("offline price required")
		}
		if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err != nil {
			t.Fatal(err)
		}
		if side == Buy && order.TakerAmount != "1428000" {
			t.Fatal(order)
		}
		var preview MarketOrderPreview
		if err := b.client.PreviewMarketOrder(t.Context(), &args, FOK, &preview); err != nil {
			t.Fatal(err)
		}
		err := b.BuildMarketOrderForToken(t.Context(), &preview.Order, &order)
		if preview.CanBuildExplicit != (err == nil) {
			t.Fatalf("preview disagrees with explicit build: %+v %v", preview, err)
		}
		if side == Buy && err == nil {
			t.Fatal("preview bypassed explicit BUY protection")
		}
		if side == Sell && (err != nil || order.TakerAmount != "100000") {
			t.Fatal("preview lost explicit SELL floor", order, err)
		}
		args.Price = "0.7"
		err = b.BuildMarketOrderForToken(t.Context(), &args, &order)
		if side == Buy && err == nil {
			t.Fatal("bypassed explicit BUY cap")
		}
		if side == Sell && (err != nil || order.TakerAmount != "700000") {
			t.Fatal("lost SELL floor", order, err)
		}
	}
	args := MarketOrderArgsV2{TokenID: "42", Side: Sell, Amount: "2", AutoPrice: true}
	if err := b.BuildMarketOrderForTokenWithType(t.Context(), &args, FAK, &order); err != nil || order.TakerAmount != "200000" {
		t.Fatal(order, err)
	}
}

func TestBookProtocolAndMissingPrice(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/book" || r.URL.Query().Get("token_id") != "42" {
			t.Error(r.URL)
		}
		_, _ = fmt.Fprint(w, `{"asset_id":"42","version":"v1","tick_size":"0.1","neg_risk":false,"min_order_size":"0.01","asks":[{"price":"0.5","size":"10"}]}`)
	})
	book := OrderBookSummary{AssetID: "42"}
	if err := c.GetOrderBook(t.Context(), &book); err != nil || book.Version != "v1" {
		t.Fatal(book, err)
	}
	// The reserved bits of 42 identify a V2 token. Do not sign on a V1 book.
	args := MarketOrderArgsV2{AutoPrice: true, TokenID: "42", Side: Buy, Amount: "1"}
	var out SignedOrder
	if err := NewOrderBuilder(c).BuildMarketOrderForToken(t.Context(), &args, &out); err == nil || out.Signature != "" {
		t.Fatal(out, err)
	}
	offline := NewOrderBuilder(migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("missing price caused I/O", r.URL)
	}))
	args.AutoPrice = false
	if err := offline.BuildMarketOrderForToken(t.Context(), &args, &out); err == nil {
		t.Fatal("accepted missing price")
	}
}

func TestAutoPriceUsesExecutableAmount(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		side                            Side
		amount, budget, fee, asks, bids string
		maker, taker                    String
	}{
		{"sell skips worse bid", Sell, "10.009", "", "", "[]",
			`[{"price":"0.10","size":"25"},{"price":"0.60","size":"10"}]`, "10000000", "6000000"},
		{"sell fits single bid", Sell, "10.009", "", "", "[]",
			`[{"price":"0.60","size":"10"}]`, "10000000", "6000000"},
		{"buy capped by budget", Buy, "100", "10", "0",
			`[{"price":"0.90","size":"200"},{"price":"0.50","size":"20"}]`, "[]", "10000000", "20000000"},
		{"buy fits after fees", Buy, "100", "10", "0.10",
			`[{"price":"0.50","size":"19.04"}]`, "[]", "9520000", "19040000"},
		{"buy recalculates at second ask", Buy, "100", "10", "0.10",
			`[{"price":"0.50","size":"18"},{"price":"0.80","size":"1"}]`, "[]", "9530000", "11912500"},
		{"buy includes first level fees", Buy, "100", "10", "0.05",
			`[{"price":"0.10","size":"10"},{"price":"0.90","size":"200"}]`, "[]", "9910000", "11011100"},
		{"buy truncates to cents", Buy, "10.009", "", "",
			`[{"price":"0.50","size":"20"}]`, "[]", "10000000", "20000000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/book":
					_, _ = fmt.Fprintf(w, `{"asset_id":"42","market":"m","tick_size":"0.01","neg_risk":false,"min_order_size":"0.01","asks":%s,"bids":%s}`, tc.asks, tc.bids)
				case "/clob-markets/m":
					_, _ = fmt.Fprintf(w, `{"c":"m","t":[{"t":"42"}],"fd":{"r":%s,"e":1}}`, tc.fee)
				default:
					t.Error("unexpected request", r.URL)
				}
			})
			args := MarketOrderArgsV2{TokenID: "42", Side: tc.side, Amount: tc.amount, MaxSpend: tc.budget, AutoPrice: true}
			for _, kind := range []OrderType{FOK, FAK} {
				var order SignedOrder
				err := NewOrderBuilder(client).BuildMarketOrderForTokenWithType(t.Context(), &args, kind, &order)
				if err != nil || order.MakerAmount != tc.maker || order.TakerAmount != tc.taker || args.Price != "" || args.Amount != tc.amount {
					t.Fatalf("%s maker=%s taker=%s args=%+v err=%v", kind, order.MakerAmount, order.TakerAmount, args, err)
				}
			}
		})
	}
}

func TestUnsignedMarketEstimateAndAtomicBuild(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/book" || r.Header.Get("POLY_SIGNATURE") != "" {
			t.Error(r.URL, r.Header)
		}
		_, _ = fmt.Fprint(w, `{"asset_id":"42","market":"m","tick_size":"0.01","neg_risk":false,"min_order_size":"0.01","asks":[{"price":"0.50","size":"10"}],"bids":[{"price":"0.40","size":"2"}]}`)
	}))
	defer srv.Close()
	client := NewClient(srv.URL)
	args := MarketOrderArgsV2{TokenID: "42", Amount: "5", Side: Buy}
	if price, err := client.EstimateMarketPrice(t.Context(), &args, ""); err != nil || price != "0.5" || args.AutoPrice || args.Price != "" {
		t.Fatal(price, args, err)
	}
	args.Side = Sell
	if _, err := client.EstimateMarketPrice(t.Context(), &args, FOK); err == nil {
		t.Fatal("insufficient depth")
	}
	if price, err := client.EstimateMarketPrice(t.Context(), &args, FAK); err != nil || price != "0.4" {
		t.Fatal(price, err)
	}
	args.Price = "0.7"
	if _, err := client.EstimateMarketPrice(t.Context(), &args, FAK); err == nil {
		t.Fatal("ignored explicit limit")
	}
	args.Price = ""
	args.Amount = "1"
	args.AutoPrice = true
	b := NewOrderBuilder(client)
	old := SignedOrder{TokenID: "old", Signature: "old"}
	order := old
	if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err == nil || order != old {
		t.Fatal(order, err)
	}
	if err := b.BuildOrder(&OrderArgsV2{TokenID: "42", Price: "0.5", Size: "1", Side: Buy}, &CreateOrderOptions{TickSize: "0.01"}, &order); err == nil || order != old {
		t.Fatal(order, err)
	}
}

func TestPreviewRetainsDepthBudgetAndLimits(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/book":
			_, _ = fmt.Fprint(w, `{"asset_id":"42","market":"m","tick_size":"0.01","min_order_size":"5","neg_risk":false,"asks":[{"price":"0.9","size":"200"},{"price":"0.1","size":"10"}]}`)
		case "/clob-markets/m":
			_, _ = fmt.Fprint(w, `{"c":"m","t":[{"t":"42"}],"fd":{"r":"0.05","e":1}}`)
		case "/tick-size/42":
			_, _ = fmt.Fprint(w, `{"minimum_tick_size":"0.01"}`)
		case "/neg-risk":
			_, _ = fmt.Fprint(w, `{"neg_risk":false}`)
		default:
			t.Error(r.URL)
		}
	})
	args := MarketOrderArgsV2{TokenID: "42", Side: Buy, Amount: "100", MaxSpend: "10"}
	var p MarketOrderPreview
	if err := c.PreviewMarketOrder(t.Context(), &args, FOK, &p); err != nil {
		t.Fatal(err)
	}
	if p.Order.Price != "0.9" || p.Order.Amount != "9.91" || p.Order.MaxSpend != "" || p.Order.AutoPrice || p.Order.depth != nil ||
		p.EstimatedFees == nil || p.EstimatedFees.String() != "0.08955" || p.EstimatedTotal.String() != "9.99955" ||
		p.MinOrderSize.String() != "5" || p.Partial || args.Amount != "100" || args.AutoPrice || args.Price != "" || args.MaxSpend != "10" {
		t.Fatalf("%+v %+v", p, args)
	}
	b := NewOrderBuilder(c)
	args.AutoPrice = true
	for _, input := range []*MarketOrderArgsV2{&args, &p.Order} {
		var signed SignedOrder
		if err := b.BuildMarketOrderForToken(t.Context(), input, &signed); err != nil || signed.MakerAmount != "9910000" || signed.TakerAmount != "11011100" ||
			signed.MakerAmount != p.MakerAmount || signed.TakerAmount != p.TakerAmount {
			t.Fatal(signed, err)
		}
	}
	args.Amount, args.MaxSpend = "300", "300"
	if err := c.PreviewMarketOrder(t.Context(), &args, FAK, &p); err != nil || !p.Partial || p.EstimatedTotal.String() != "181.945" || p.EstimatedFees.String() != "0.945" {
		t.Fatal(p, err)
	}
}

func TestPreviewRequestedDepthAndMinimumShares(t *testing.T) {
	for _, second := range []string{"", `,{"price":"0.6","size":"30"}`} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, `{"asset_id":"42","tick_size":"0.1","neg_risk":false,"min_order_size":5,
			"asks":[{"price":"0.5","size":"10"}%s],"bids":[{"price":"0.4","size":"20"}]}`, second)
		})
		args := MarketOrderArgsV2{TokenID: "42", Side: Buy, Amount: "5.009"}
		if err := c.PreviewMarketOrder(t.Context(), &args, "", nil); !errors.Is(err, ErrNilOutput) {
			t.Fatal(err)
		}
		var p MarketOrderPreview
		want := ""
		if second != "" {
			want = "0.6"
		}
		if err := c.PreviewMarketOrder(t.Context(), &args, "", &p); err != nil || p.RequestedPrice != want || p.Order.Price != "0.5" || p.Order.Amount != "5" || p.EstimatedFees != nil {
			t.Fatal(p, err)
		}
		for _, side := range []Side{Buy, Sell} {
			args.Side = side
			args.AutoPrice = true
			args.Amount = "2.50"
			if side == Sell {
				args.Amount = "5.00"
			}
			if err := c.PreviewMarketOrder(t.Context(), &args, FOK, &p); err != nil {
				t.Fatal(err)
			}
			args.Amount = "0.01"
			for _, kind := range []OrderType{FAK, FOK} {
				var order SignedOrder
				if _, err := c.EstimateMarketPrice(t.Context(), &args, kind); err == nil || !strings.Contains(err.Error(), "min_order_size") {
					t.Fatal(err)
				}
				if err := NewOrderBuilder(c).BuildMarketOrderForTokenWithType(t.Context(), &args, kind, &order); err == nil || order.Signature != "" {
					t.Fatal(order, err)
				}
			}
		}
	}
}

func TestMarketDepthMinimumAndPreviewLimits(t *testing.T) {
	for _, min := range []string{"", `,"min_order_size":null`, `,"min_order_size":"0"`, `,"min_order_size":-1`, `,"min_order_size":""`} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, `{"asset_id":"42","neg_risk":false,"tick_size":"0.1","asks":[{"price":"0.9","size":"50"}]%s}`, min)
		})
		args := MarketOrderArgsV2{TokenID: "42", Side: Buy, Amount: "0.01", AutoPrice: true}
		p := MarketOrderPreview{MakerAmount: "old"}
		if err := c.PreviewMarketOrder(t.Context(), &args, FOK, &p); err == nil || p.MakerAmount != "old" {
			t.Fatal(min, p, err)
		}
		var order SignedOrder
		if err := NewOrderBuilder(c).BuildMarketOrderForToken(t.Context(), &args, &order); err == nil || order.Signature != "" {
			t.Fatal(min, order, err)
		}
	}
	for _, tc := range []struct {
		amount, asks, price, requested string
		canBuild                       bool
	}{
		{"4.58", `[{"price":"0.9","size":"50"}]`, "0.9", "0.9", false},
		{"5.009", `[{"price":"0.5","size":"10"},{"price":"0.99","size":"1"}]`, "0.5", "", true},
		{"5.009", `[{"price":"0.5","size":"10"},{"price":"0.6","size":"0"}]`, "0.5", "", true},
	} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, `{"asset_id":"42","neg_risk":false,"min_order_size":"5","tick_size":"0.1","asks":%s}`, tc.asks)
		})
		args := MarketOrderArgsV2{TokenID: "42", Side: Buy, Amount: tc.amount}
		var p MarketOrderPreview
		if err := c.PreviewMarketOrder(t.Context(), &args, FOK, &p); err != nil || p.Order.Price != tc.price || p.RequestedPrice != tc.requested || p.CanBuildExplicit != tc.canBuild {
			t.Fatal(tc, p, err)
		}
		err := NewOrderBuilder(c).BuildMarketOrder(&p.Order, &CreateOrderOptions{TickSize: "0.1"}, &SignedOrder{})
		if (err == nil) != tc.canBuild {
			t.Fatal("explicit price protection disagrees with preview", tc, err)
		}
	}
}

func TestMarketFeeRoundingAndConservativeBudget(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/book":
			_, _ = fmt.Fprint(w, `{"asset_id":"42","market":"m","tick_size":"0.001","min_order_size":"5","neg_risk":false,"asks":[{"price":"0.333","size":"50"}]}`)
		case "/clob-markets/m":
			_, _ = fmt.Fprint(w, `{"c":"m","t":[{"t":"42"}],"fd":{"r":0.05,"e":1}}`)
		default:
			t.Error("unexpected request", r.URL)
		}
	})
	b := NewOrderBuilder(c)
	fees := &MarketBuyFees{Rate: decimal.RequireFromString("0.05"), Exponent: decimal.NewFromInt(1)}
	opts := CreateOrderOptions{TickSize: "0.001", BuyFees: fees}
	for _, tc := range []struct {
		budget, amount, fee, total string
		conservative               bool
	}{
		{"5.18742", "5.02", "0.16742", "5.18742", false},
		{"5.187417", "5.01", "0.16708", "5.17708", false},
		{"5.187417", "4.94", "0.16475", "5.10475", true},
	} {
		args := MarketOrderArgsV2{TokenID: "42", Side: Buy, AutoPrice: true, Amount: "5.02", MaxSpend: tc.budget, ConservativeBudget: tc.conservative}
		var p MarketOrderPreview
		if err := c.PreviewMarketOrder(t.Context(), &args, FOK, &p); err != nil || p.Order.Amount != tc.amount || p.EstimatedFees.String() != tc.fee || p.EstimatedTotal.String() != tc.total || p.Order.ConservativeBudget {
			t.Fatalf("%+v preview %+v err %v", tc, p, err)
		}
		var order SignedOrder
		if err := b.BuildMarketOrderForToken(t.Context(), &args, &order); err != nil || order.MakerAmount != p.MakerAmount {
			t.Fatal(tc, order, err)
		}
		args.Price = "0.333"
		if err := b.BuildMarketOrder(&args, &opts, &order); err != nil || order.MakerAmount != p.MakerAmount {
			t.Fatal(tc, order, err)
		}
	}
	args := MarketOrderArgsV2{TokenID: "42", Side: Buy, Price: "0.9", Amount: "100", MaxSpend: "10", ConservativeBudget: true}
	opts.TickSize = "0.01"
	var order SignedOrder
	if err := b.BuildMarketOrder(&args, &opts, &order); err != nil || order.MakerAmount != "9520000" {
		t.Fatal(order, err)
	}
	args.MaxSpend = ""
	if err := b.BuildMarketOrder(&args, &opts, &order); err == nil {
		t.Fatal("ignored conservative budget")
	}
	fees.BuilderTakerRate = decimal.RequireFromString("0.000001")
	if got := fees.estimatedFees(decimal.NewFromInt(1), decimal.RequireFromString("1.000009")); got.String() != "0.000001" {
		t.Fatalf("subminimum platform fee or rounded builder fee: %s", got)
	}
}
