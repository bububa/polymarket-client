package clob

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/internal/polyauth"
	"github.com/stretchr/testify/require"
)

func testKey() *polyauth.Signer {
	s, err := polyauth.ParsePrivateKey("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		panic(err)
	}
	return s
}

func TestBuildOrder_HappyPath(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	if err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.67",
		Size:    "10",
		Side:    Buy,
	}, nil, &order); err != nil {
		t.Fatal(err)
	}

	if order.MakerAmount.String() != "6700000" {
		t.Errorf("makerAmount = %s, want 6700000", order.MakerAmount)
	}
	if order.TakerAmount.String() != "10000000" {
		t.Errorf("takerAmount = %s, want 10000000", order.TakerAmount)
	}
	if order.Signature == "" {
		t.Fatal("signature is empty")
	}
	if order.Expiration.String() != "0" {
		t.Errorf("expiration = %s, want 0", order.Expiration)
	}
}

func TestBuildOrder_TickSizeRejectsMisaligned(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.673",
		Size:    "10",
		Side:    Buy,
	}, &CreateOrderOptions{TickSize: "0.01"}, &order)
	if err == nil {
		t.Fatal("expected error for price not aligned to tick size")
	}
}

func TestBuildOrder_TickSizeAcceptsAligned(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.67",
		Size:    "10",
		Side:    Buy,
	}, &CreateOrderOptions{TickSize: "0.01"}, &order)
	if err != nil {
		t.Fatal(err)
	}
}

func TestBuildOrder_Sell(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	if err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.25",
		Size:    "100",
		Side:    Sell,
	}, nil, &order); err != nil {
		t.Fatal(err)
	}

	if order.MakerAmount.String() != "100000000" {
		t.Errorf("makerAmount = %s, want 100000000", order.MakerAmount)
	}
	// SELL: takerAmount = ceil(price * size * 1e6) = ceil(25000000) = 25000000
	if order.TakerAmount.String() != "25000000" {
		t.Errorf("takerAmount = %s, want 25000000", order.TakerAmount)
	}
}

func TestBuildOrder_SellPriceInvariant(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	// SELL with non-integer takerAmount to verify ceil protection
	// price=0.3333333, size=1.0:
	// raw takerAmount = 333333.3 → ceil → 333334
	// implied price = 333334 / 1000000 = 0.333334 >= 0.3333333
	var order SignedOrder
	if err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.3333333",
		Size:    "1.0",
		Side:    Sell,
	}, nil, &order); err != nil {
		t.Fatal(err)
	}
	takerVal, err := strconv.ParseInt(order.TakerAmount.String(), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	makerVal, err := strconv.ParseInt(order.MakerAmount.String(), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if takerVal == 0 || makerVal == 0 {
		t.Fatal("zero amount")
	}
	impliedPrice := float64(takerVal) / float64(makerVal)
	if impliedPrice < 0.3333333 {
		t.Errorf("SELL implied price = %f, must be >= 0.3333333 (limit price)", impliedPrice)
	}
}

func TestBuildOrder_BuyPriceInvariant(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	// BUY with non-integer takerAmount
	// price=0.3333333, size=0.7:
	// makerAmount = floor(233333.31) = 233333
	// takerAmount = floor(700000) = 700000
	// implied price = 233333 / 700000 = 0.333332... <= 0.3333333
	var order SignedOrder
	if err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.3333333",
		Size:    "0.7",
		Side:    Buy,
	}, nil, &order); err != nil {
		t.Fatal(err)
	}
	makerVal, err := strconv.ParseInt(order.MakerAmount.String(), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	takerVal, err := strconv.ParseInt(order.TakerAmount.String(), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if makerVal == 0 || takerVal == 0 {
		t.Fatal("zero amount")
	}
	impliedPrice := float64(makerVal) / float64(takerVal)
	if impliedPrice > 0.3333333 {
		t.Errorf("BUY implied price = %f, must be <= 0.3333333 (limit price)", impliedPrice)
	}
}

func TestBuildOrder_WithCustomExpiration(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	if err := b.BuildOrder(&OrderArgsV2{
		TokenID:    "123456",
		Price:      "0.50",
		Size:       "10",
		Side:       Buy,
		Expiration: "9999999999",
	}, nil, &order); err != nil {
		t.Fatal(err)
	}
	if order.Expiration.String() != "9999999999" {
		t.Errorf("expiration = %s, want 9999999999", order.Expiration)
	}
}

func TestBuildOrder_NegRiskSignatureDiverges(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	args := &OrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Size:    "10",
		Side:    Buy,
	}

	var orderNormal SignedOrder
	if err := b.BuildOrder(args, &CreateOrderOptions{NegRisk: false}, &orderNormal); err != nil {
		t.Fatal(err)
	}

	var orderNegRisk SignedOrder
	if err := b.BuildOrder(args, &CreateOrderOptions{NegRisk: true}, &orderNegRisk); err != nil {
		t.Fatal(err)
	}

	if orderNormal.Signature == orderNegRisk.Signature {
		t.Fatal("signatures with NegRisk=false and NegRisk=true must differ")
	}
}

func TestBuildOrder_InvalidBytes32(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	err := b.BuildOrder(&OrderArgsV2{
		TokenID:     "123456",
		Price:       "0.50",
		Size:        "10",
		Side:        Buy,
		BuilderCode: "not-valid-hex",
	}, nil, &order)
	if err == nil {
		t.Fatal("expected error for invalid builder code")
	}

	err = b.BuildOrder(&OrderArgsV2{
		TokenID:  "123456",
		Price:    "0.50",
		Size:     "10",
		Side:     Buy,
		Metadata: "0xabc",
	}, nil, &order)
	if err == nil {
		t.Fatal("expected error for invalid metadata")
	}
}

func TestBuildMarketOrder_HappyPath_BUY(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	if err := b.BuildMarketOrder(&MarketOrderArgsV2{
		TokenID: "789",
		Price:   "0.5",
		Amount:  "100",
		Side:    Buy,
	}, nil, &order); err != nil {
		t.Fatal(err)
	}
	// BUY: makerAmount = 100 USDC, takerAmount = 100/0.5 = 200 shares
	if order.MakerAmount.String() != "100000000" {
		t.Errorf("makerAmount = %s, want 100000000", order.MakerAmount)
	}
	if order.TakerAmount.String() != "200000000" {
		t.Errorf("takerAmount = %s, want 200000000", order.TakerAmount)
	}
	if order.Builder != ZeroBytes32 {
		t.Errorf("market order builder = %q, want %q", order.Builder, ZeroBytes32)
	}
}

func TestBuildMarketOrder_HappyPath_SELL(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var order SignedOrder
	if err := b.BuildMarketOrder(&MarketOrderArgsV2{
		TokenID: "789",
		Price:   "0.45",
		Amount:  "200",
		Side:    Sell,
	}, nil, &order); err != nil {
		t.Fatal(err)
	}
	// SELL: makerAmount = 200 shares, takerAmount = 200*0.45 = 90 USDC
	if order.MakerAmount.String() != "200000000" {
		t.Errorf("makerAmount = %s, want 200000000", order.MakerAmount)
	}
	if order.TakerAmount.String() != "90000000" {
		t.Errorf("takerAmount = %s, want 90000000", order.TakerAmount)
	}
}

func TestCreateAndPostOrder_WithServer(t *testing.T) {
	signer := testKey()

	var gotReq PostOrderRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/order" {
			http.Error(w, "not found", 404)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(PostOrderResponse{Success: true, Status: OrderPostStatusLive, OrderID: "order-123"}) //nolint:errcheck
	}))
	defer srv.Close()

	client := NewClient(srv.URL, WithSigner(signer), WithChainID(PolygonChainID), WithCredentials(Credentials{Key: "test-key"}))
	b := NewOrderBuilder(client)

	var resp PostOrderResponse
	if err := b.CreateAndPostOrder(context.Background(), &OrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Size:    "20",
		Side:    Buy,
	}, nil, GTC, nil, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Success {
		t.Fatal("expected success")
	}
	if gotReq.OrderType != GTC {
		t.Errorf("posted orderType = %s, want GTC", gotReq.OrderType)
	}
	if gotReq.DeferExec != nil {
		t.Errorf("deferExec should be nil when not set, got %v", *gotReq.DeferExec)
	}
}

func TestCreateAndPostMarketOrder_FOK(t *testing.T) {
	signer := testKey()

	var gotReq PostOrderRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(PostOrderResponse{Success: true, Status: OrderPostStatusLive, OrderID: "mkt-456"}) //nolint:errcheck
	}))
	defer srv.Close()

	client := NewClient(srv.URL, WithSigner(signer), WithChainID(PolygonChainID), WithCredentials(Credentials{Key: "test-key"}))
	b := NewOrderBuilder(client)

	var resp PostOrderResponse
	if err := b.CreateAndPostMarketOrder(context.Background(), &MarketOrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
	}, nil, FOK, nil, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Success {
		t.Fatal("expected success")
	}
	if gotReq.OrderType != FOK {
		t.Errorf("market post orderType = %s, want FOK", gotReq.OrderType)
	}
}

func TestCreateAndPostMarketOrder_RejectGTC(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var resp PostOrderResponse
	err := b.CreateAndPostMarketOrder(context.Background(), &MarketOrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
	}, nil, GTC, nil, &resp)
	if err == nil {
		t.Fatal("expected error for GTC market order")
	}
}

func TestCreateAndPostMarketOrder_RejectGTD(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	var resp PostOrderResponse
	err := b.CreateAndPostMarketOrder(context.Background(), &MarketOrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
	}, nil, GTD, nil, &resp)
	if err == nil {
		t.Fatal("expected error for GTD market order")
	}
}

func TestCreateAndPostMarketOrder_RejectPostOnlyAllowDeferExec(t *testing.T) {
	signer := testKey()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req PostOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if req.DeferExec == nil || !*req.DeferExec {
			http.Error(w, "missing deferExec", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"orderID":"mkt-789","status":"matched","tradeIDs":["tr-1","tr-2"]}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, WithSigner(signer), WithChainID(PolygonChainID), WithCredentials(Credentials{Key: "test-key", Secret: "c2VjcmV0", Passphrase: "pass"}))
	b := NewOrderBuilder(client)

	yes := true
	var resp PostOrderResponse
	err := b.CreateAndPostMarketOrder(context.Background(), &MarketOrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
	}, nil, FOK, &PostOrderOptions{PostOnly: &yes}, &resp)
	if err == nil {
		t.Fatal("expected error for postOnly=true + FOK")
	}

	err = b.CreateAndPostMarketOrder(context.Background(), &MarketOrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
	}, nil, FAK, &PostOrderOptions{PostOnly: &yes}, &resp)
	if err == nil {
		t.Fatal("expected error for postOnly=true + FAK")
	}

	// deferExec=true must be allowed on FAK/FOK (it is separate from postOnly).
	err = b.CreateAndPostMarketOrder(context.Background(), &MarketOrderArgsV2{
		TokenID: "123456",
		Price:   "0.50",
		Amount:  "100",
		Side:    Buy,
	}, nil, FAK, &PostOrderOptions{DeferExec: &yes}, &resp)
	if err != nil {
		t.Fatalf("deferExec=true on FAK should succeed, got: %v", err)
	}
	if len(resp.TradeIDs) != 2 || resp.TradeIDs[0] != "tr-1" {
		t.Fatalf("TradeIDs = %v, want [tr-1 tr-2]", resp.TradeIDs)
	}
}

func TestValidatePriceRange(t *testing.T) {
	for _, tt := range []struct {
		price    string
		allowOne bool
		wantErr  bool
	}{
		{"0.50", false, false},
		{"0.99", false, false},
		{"0.0001", false, false},
		{"0", false, true},
		{"-0.1", false, true},
		{"1.0", false, true},
		{"1.2", false, true},
		{"1.0", true, false},
		{"1.1", true, true},
		{"not-a-number", false, true},
		{"", false, true},
	} {
		t.Run("limit_"+tt.price, func(t *testing.T) {
			err := validatePriceRange(tt.price, tt.allowOne)
			if (err != nil) != tt.wantErr {
				t.Errorf("validatePriceRange(%q, %v) err = %v, wantErr = %v", tt.price, tt.allowOne, err, tt.wantErr)
			}
		})
	}
}

func TestComputeMarketOrderAmounts_CeilProtectsWorstPrice_BUY(t *testing.T) {
	maker, taker, err := computeMarketOrderAmounts("0.333333", "100", Buy)
	if err != nil {
		t.Fatal(err)
	}
	// implied price = makerAmount / takerAmount should be <= worstPrice
	// floor takerAmount would give implied price > worstPrice
	takerVal, _ := strconv.ParseInt(taker, 10, 64)
	makerVal, _ := strconv.ParseInt(maker, 10, 64)
	if takerVal == 0 {
		t.Fatal("taker is zero")
	}
	impliedPrice := float64(makerVal) / float64(takerVal)
	if impliedPrice > 0.333334 {
		t.Errorf("implied price %f exceeds worst price 0.333333", impliedPrice)
	}
}

func TestComputeMarketOrderAmounts_CeilProtectsWorstPrice_SELL(t *testing.T) {
	maker, taker, err := computeMarketOrderAmounts("0.333333", "100", Sell)
	if err != nil {
		t.Fatal(err)
	}
	makerVal, _ := strconv.ParseInt(maker, 10, 64)
	takerVal, _ := strconv.ParseInt(taker, 10, 64)
	if takerVal == 0 {
		t.Fatal("taker is zero")
	}
	impliedPrice := float64(takerVal) / float64(makerVal)
	if impliedPrice < 0.333332 {
		t.Errorf("implied price %f below worst price 0.333333", impliedPrice)
	}
}

func TestBuildOrder_EmptyTickSizeSkipsTickValidation(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	b := NewOrderBuilder(client)

	// "0.673" is NOT aligned to 0.01 tick, but empty TickSize should skip validation
	var order SignedOrder
	err := b.BuildOrder(&OrderArgsV2{
		TokenID: "123456",
		Price:   "0.673",
		Size:    "10",
		Side:    Buy,
	}, &CreateOrderOptions{TickSize: ""}, &order)
	if err != nil {
		t.Fatalf("expected no error with empty TickSize, got %v", err)
	}
}

func TestBuildOrder_WithMakerUsesFunderAsMaker(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	builder := NewOrderBuilder(client)

	funder := "0x1111111111111111111111111111111111111111"
	SignatureType := SignatureTypeProxy
	var order SignedOrder
	err := builder.BuildOrder(&OrderArgsV2{
		TokenID:       "123",
		Price:         "0.50",
		Size:          "10",
		Side:          Buy,
		SignatureType: &SignatureType,
		Maker:         funder,
	}, &CreateOrderOptions{TickSize: "0.01"}, &order)

	require.NoError(t, err)
	require.Equal(t, strings.ToLower(funder), strings.ToLower(order.Maker))
	require.NotEmpty(t, order.Signature)
}

func TestBuildOrder_EmptyMakerDefaultsToSigner(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	builder := NewOrderBuilder(client)
	SignatureType := SignatureTypeEOA
	var order SignedOrder
	err := builder.BuildOrder(&OrderArgsV2{
		TokenID:       "123",
		Price:         "0.50",
		Size:          "10",
		Side:          Buy,
		SignatureType: &SignatureType,
	}, &CreateOrderOptions{TickSize: "0.01"}, &order)

	require.NoError(t, err)
	require.Equal(t, strings.ToLower(client.Signer().Address().Hex()), strings.ToLower(order.Maker))
}

func TestBuildMarketOrder_WithMakerUsesFunderAsMaker(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer))
	builder := NewOrderBuilder(client)

	funder := "0x1111111111111111111111111111111111111111"
	SignatureTypeProxy := SignatureTypeProxy
	var order SignedOrder
	err := builder.BuildMarketOrder(&MarketOrderArgsV2{
		TokenID:       "123",
		Price:         "0.50",
		Amount:        "100",
		Side:          Buy,
		SignatureType: &SignatureTypeProxy,
		Maker:         funder,
	}, &CreateOrderOptions{TickSize: "0.01"}, &order)

	require.NoError(t, err)
	require.Equal(t, strings.ToLower(funder), strings.ToLower(order.Maker))
}
