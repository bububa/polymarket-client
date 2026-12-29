package clob

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func migrationClient(t *testing.T, handler http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	options := []Option{WithSigner(testKey()), WithCredentials(Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"})}
	return NewClient(server.URL, append(options, opts...)...)
}

func TestPostOrderReplacesResponseOnlyOnSuccess(t *testing.T) {
	var calls atomic.Int32
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		timestamp, _ := strconv.ParseInt(r.Header.Get("POLY_TIMESTAMP"), 10, 64)
		expected, err := BuildHMACSignature("c2VjcmV0", timestamp, r.Method, r.URL.Path, payload)
		if err != nil || r.Header.Get("POLY_SIGNATURE") != expected || r.Method != "POST" {
			t.Error("missing signed POST")
		}
		switch calls.Add(1) {
		case 1:
			_, _ = fmt.Fprint(w, `{"success":true,"orderID":"second","status":"live"}`)
		case 2:
			_, _ = fmt.Fprint(w, "null")
		case 3:
			w.WriteHeader(204)
		case 4:
			_, _ = fmt.Fprint(w, `{"orderID":"third","tradeIDs":42}`)
		case 5:
			http.Error(w, "denied", http.StatusForbidden)
		case 6:
			_, _ = fmt.Fprint(w, `[{"success":true,"orderID":"a","status":"live"},{"success":false,"errorMsg":"rejected","status":"","orderID":""}]`)
		}
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	out := PostOrderResponse{ErrorMsg: "old", TradeIDs: []string{"first"}}
	if err := c.PostOrder(t.Context(), &req, &out); err != nil || !out.IsAccepted() || out.ErrorMsg != "" || out.TradeIDs != nil || out.OrderID != "second" {
		t.Fatalf("order=%+v err=%v", out, err)
	}
	for range 4 {
		if err := c.PostOrder(t.Context(), &req, &out); err == nil || out.OrderID != "second" || !out.IsAccepted() {
			t.Fatalf("failed response mutated output: %+v %v", out, err)
		}
	}
	batch, err := c.PostOrders(t.Context(), []PostOrderRequest{req, req})
	if err != nil || len(batch) != 2 || !batch[0].IsAccepted() || batch[1].IsAccepted() {
		t.Fatalf("batch %v %v", batch, err)
	}
	req.OrderType = FAK
	req.PostOnly = new(true)
	if c.PostOrder(t.Context(), &req, &out) == nil || calls.Load() != 6 {
		t.Fatal("sent post-only FAK")
	}
}

func TestRejectUnsafeRequestsBeforeIO(t *testing.T) {
	var calls atomic.Int32
	handler := func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }
	c := migrationClient(t, handler)
	session := migrationClient(t, handler, WithSessionSigner(true))
	ctx := t.Context()
	var cancel CancelOrdersResponse
	for i, err := range []error{
		c.CancelMarketOrders(ctx, nil, &cancel),
		c.CancelMarketOrders(ctx, &OrderMarketCancelParams{AssetID: " "}, &cancel),
		c.CancelWalletOrders(ctx, &CancelWalletOrdersRequest{OrderIDs: []string{"bad"}}, &cancel),
		session.CancelWalletOrders(ctx, &CancelWalletOrdersRequest{All: true}, &cancel),
		c.GetWalletOpenOrders(ctx, &WalletOpenOrderParams{SessionKeys: []string{}}, &WalletOpenOrdersPage{}),
		c.GetWalletOpenOrders(ctx, &WalletOpenOrderParams{SessionKeys: []string{"0x1"}}, &WalletOpenOrdersPage{}),
		c.DropNotifications(ctx, nil), c.DropNotifications(ctx, &DropNotificationParams{IDs: []string{"x", " "}}),
		c.GetBalanceAllowance(ctx, &BalanceAllowanceParams{AssetType: AssetConditionalV2}, &BalanceAllowanceResponse{}),
		c.GetBuilderTrades(ctx, &BuilderTradeParams{BuilderCode: "0x1"}, &Page[BuilderTrade]{}),
		c.GetRewardsMarketsMulti(ctx, &RewardsMarketsMultiParams{MarketID: "0"}, &Page[MarketReward]{}),
		c.PostOrder(ctx, &PostOrderRequest{}, &PostOrderResponse{}),
		validateSessionDeadline(fmt.Sprint(time.Now().Unix() + 5)),
	} {
		if err == nil {
			t.Errorf("accepted invalid request %d", i)
		}
	}
	if _, err := c.GetCurrentRebates(ctx, &RebateParams{Date: "2026-02-30", MakerAddress: testKey().Address().Hex()}); err == nil {
		t.Error("accepted invalid date")
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected HTTP request")
	}
}

func TestReadOnlyOrderApproval(t *testing.T) {
	contracts, _ := Contracts(PolygonChainID)
	spender := strings.ToLower(contracts.ExchangeV3.Hex())
	for _, tc := range []struct {
		side       Side
		key, value string
		approved   bool
	}{
		{Buy, "wrong", "100", false}, {Buy, spender, "0", false}, {Buy, spender, "1000", false},
		{Buy, spender, MaxApprovalAmount().String(), true}, {Sell, spender, "0", false}, {Sell, spender, "1", true},
	} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.Method != "GET" || r.URL.Path != "/balance-allowance" || q.Get("signature_type") != "0" {
				t.Errorf("unexpected %v", r.URL)
			}
			if tc.side == Sell && (q.Get("asset_type") != string(AssetConditionalV2) || q.Get("token_id") != "42") {
				t.Errorf("SELL %v", r.URL)
			}
			if tc.side == Buy && q.Get("asset_type") != string(AssetCollateral) {
				t.Errorf("BUY %v", r.URL)
			}
			_, _ = fmt.Fprintf(w, `{"balance":"999999","allowances":{%q:%q}}`, tc.key, tc.value)
		})
		err := c.CheckOrderApproval(t.Context(), &SignedOrder{Side: tc.side, TokenID: "42"}, &CreateOrderOptions{ProtocolV2: true})
		var missing *OrderApprovalError
		if (err == nil) != tc.approved || err != nil && (!errors.As(err, &missing) || missing.Spender != contracts.ExchangeV3 || (missing.Amount == "") != (tc.key == "wrong")) {
			t.Fatalf("%+v %v", tc, err)
		}
	}
}

func TestBalanceRefreshAndEarningsReuse(t *testing.T) {
	var refresh atomic.Int32
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/balance-allowance":
			_, _ = fmt.Fprint(w, `{"allowances":{"new":"1"}}`)
		case "/balance-allowance/update":
			switch refresh.Add(1) {
			case 1:
				w.WriteHeader(404)
			case 2:
				w.WriteHeader(500)
			default:
				w.WriteHeader(204)
			}
		case "/rewards/user/total":
			if r.URL.Query().Has("next_cursor") {
				t.Error("total received cursor")
			}
			_, _ = fmt.Fprint(w, "[]")
		case "/rewards/user/percentages":
			q := r.URL.Query()
			if q.Has("next_cursor") || q.Has("sponsored") || q.Has("date") {
				t.Errorf("percentages %s", r.URL)
			}
			_, _ = fmt.Fprint(w, "{}")
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	})
	ctx := t.Context()
	p := BalanceAllowanceParams{AssetType: AssetCollateral}
	out := BalanceAllowanceResponse{Allowances: map[string]string{"old": "99"}}
	if err := c.GetBalanceAllowance(ctx, &p, &out); err != nil || len(out.Allowances) != 1 || out.Allowances["new"] != "1" {
		t.Fatalf("%+v %v", out, err)
	}
	for range 2 {
		if err := c.UpdateBalanceAllowance(ctx, &p, &out); err == nil || out.Allowances["new"] != "1" {
			t.Fatal("lost refresh error or previous result")
		}
	}
	if err := c.UpdateBalanceAllowance(ctx, &p, &out); err != nil || out.Allowances != nil {
		t.Fatal("stale allowances")
	}
	earn := UserEarning{Earnings: 99}
	if err := c.GetTotalEarningsForUserForDay(ctx, "2026-01-01", 0, &earn); err != nil || earn.Earnings != 0 {
		t.Fatal("stale earnings")
	}
	params := UserRewardsParams{NextCursor: "x", Sponsored: new(false), Date: "2026-01-01"}
	if _, err := c.GetRewardPercentagesWithParams(ctx, &params); err != nil {
		t.Fatal(err)
	}
	var totals []TotalUserEarning
	if err := c.GetTotalEarningsForUserForDayWithParams(ctx, &params, &totals); err != nil {
		t.Fatal(err)
	}
	q := (&RewardsMarketsMultiParams{MinPrice: new(Float64(0))}).toQuery()
	if q.Get("min_price") != "0" || params.toQuery().Get("sponsored") != "false" {
		t.Fatal(q)
	}
}

func TestBuilderTradeAssetPrecedence(t *testing.T) {
	for _, raw := range []string{`{"asset_id":"42"}`, `{"token_id":42}`, `{"assetId":"42","asset_id":"1","token_id":"2"}`} {
		var trade BuilderTrade
		if err := json.Unmarshal([]byte(raw), &trade); err != nil || trade.AssetID != "42" {
			t.Fatalf("%s: %+v %v", raw, trade, err)
		}
	}
}

func TestApprovalBuilderPreservesRevocationAndPartialAmount(t *testing.T) {
	client := NewClient("")
	for _, amount := range []*big.Int{big.NewInt(0), big.NewInt(17), MaxApprovalAmount()} {
		var tx CTFTransaction
		if err := client.BuildV2ApproveExchangeCollateralTx(amount, &tx); err != nil {
			t.Fatal(err)
		}
		if len(tx.Data) != 68 || new(big.Int).SetBytes(tx.Data[36:]).Cmp(amount) != 0 {
			t.Fatalf("unexpected approval amount for %s", amount)
		}
	}
}

func TestNotificationIdentityAndCancellationSelectors(t *testing.T) {
	var calls atomic.Int32
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1, 2:
			expected := "3"
			if calls.Load() == 2 {
				expected = "0"
			}
			if r.URL.Query().Get("ids") != "a,b" || r.URL.Query().Get("signature_type") != expected {
				t.Errorf("query %v", r.URL)
			}
		case 3, 4:
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["market"]+body["asset_id"] != "x" {
				t.Errorf("body %v %v", body, err)
			}
			_, _ = fmt.Fprint(w, "{}")
		}
	}, WithDefaultSignatureType(SignatureTypePoly1271))
	for _, id := range []*SignatureType{nil, new(SignatureTypeEOA)} {
		if err := c.DropNotifications(t.Context(), &DropNotificationParams{IDs: []string{"a", "b"}, SignatureType: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []OrderMarketCancelParams{{Market: "x"}, {AssetID: "x"}} {
		if err := c.CancelMarketOrders(t.Context(), &p, &CancelOrdersResponse{}); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}
