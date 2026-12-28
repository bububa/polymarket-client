package clob

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsV2PositionIDOfficialVectors(t *testing.T) {
	// Matches ts-sdk/packages/client/src/protocol.test.ts:18-43,132-141
	// v2Position(1, 7, 1): bytes[0]=0x01, bytes[30]=0x07, bytes[31]=0x01
	v2Hex := "0100000000000000000000000000000000000000000000000000000000000701"
	v2Val, ok := new(big.Int).SetString(v2Hex, 16)
	if !ok {
		t.Fatal("parse v2 hex")
	}
	if !IsV2PositionID(v2Val.String()) {
		t.Fatalf("expected V2 position ID %s to return true", v2Val.String())
	}

	// Real Protocol V2 combo position ID from protocol.test.ts:19
	comboHex := "032def24bfb0c5c57fb236fac08b94236a000000000000000000000000000001"
	comboVal, ok := new(big.Int).SetString(comboHex, 16)
	if !ok || !IsV2PositionID(comboVal.String()) {
		t.Fatalf("expected combo V2 position ID to return true")
	}

	// Setting bit 40 exits the reserved V2 namespace.
	nonV2 := new(big.Int).Or(v2Val, new(big.Int).Lsh(big.NewInt(1), 40))
	if IsV2PositionID(nonV2.String()) {
		t.Fatalf("expected non-V2 token ID %s to return false", nonV2.String())
	}

	for _, bad := range []string{"", "  ", "-1", "invalid"} {
		if IsV2PositionID(bad) {
			t.Fatalf("expected invalid asset %q to return false", bad)
		}
	}
}

func TestOrderBuilderGetMarketOptionsAutoDetectsV2(t *testing.T) {
	v2ID, _ := new(big.Int).SetString("0100000000000000000000000000000000000000000000000000000000000701", 16)
	v1ID := new(big.Int).Or(v2ID, new(big.Int).Lsh(big.NewInt(1), 40))

	var negRiskCalled int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/tick-size/"):
			_, _ = w.Write([]byte(`{"minimum_tick_size":"0.005"}`))
		case r.URL.Path == "/neg-risk":
			negRiskCalled++
			_, _ = w.Write([]byte(`{"neg_risk":true}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	builder := NewOrderBuilder(NewClient(srv.URL))

	var v2Opts GetMarketOptionsResponse
	if err := builder.GetMarketOptions(context.Background(), v2ID.String(), &v2Opts); err != nil {
		t.Fatal(err)
	}
	if !v2Opts.ProtocolV2 || v2Opts.NegRisk || v2Opts.TickSize != "0.005" {
		t.Fatalf("v2Opts = %+v", v2Opts)
	}
	if negRiskCalled != 0 {
		t.Fatalf("expected /neg-risk to be skipped for V2 position ID, got %d calls", negRiskCalled)
	}

	var v1Opts GetMarketOptionsResponse
	if err := builder.GetMarketOptions(context.Background(), v1ID.String(), &v1Opts); err != nil {
		t.Fatal(err)
	}
	if v1Opts.ProtocolV2 || !v1Opts.NegRisk || negRiskCalled != 1 {
		t.Fatalf("v1Opts = %+v, negRiskCalled=%d", v1Opts, negRiskCalled)
	}
}

func TestCLOBOfficialSDKParityEndpoints(t *testing.T) {
	signer, err := ParsePrivateKey("4f3edf983ac636a65a842ce7c78d9aa706d3b113bce036f06f60d7fd4d0d0d01")
	if err != nil {
		t.Fatal(err)
	}

	var readonlyCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/orders-scoring":
			var ids []string
			if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
				t.Fatalf("expected bare JSON string array on POST /orders-scoring: %v", err)
			}
			if len(ids) != 2 || ids[0] != "o1" || ids[1] != "o2" {
				t.Fatalf("ids = %v", ids)
			}
			_, _ = w.Write([]byte(`{"o1":true,"o2":false}`))

		case r.Method == http.MethodGet && r.URL.Path == "/auth/api-keys":
			if r.Header.Get("POLY_API_KEY") == "" {
				t.Fatal("expected L2 auth headers on GET /auth/api-keys")
			}
			_, _ = w.Write([]byte(`{"apiKeys":["key-uuid-1","key-uuid-2"]}`))

		case r.Method == http.MethodPost && r.URL.Path == "/auth/builder-api-key":
			_, _ = w.Write([]byte(`{"key":"builder-uuid","secret":"bsec","passphrase":"bpass"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/auth/builder-api-key":
			_, _ = w.Write([]byte(`[{"key":"bk-1","createdAt":"2026-01-01T00:00:00Z"},"bk-bare"]`))

		case r.Method == http.MethodGet && r.URL.Path == "/auth/readonly-api-keys":
			readonlyCalls++
			if readonlyCalls == 1 {
				_, _ = w.Write([]byte(`{"readonlyApiKeys":["ro-1","ro-2"]}`))
			} else {
				_, _ = w.Write([]byte(`["ro-3"]`))
			}

		case r.Method == http.MethodGet && r.URL.Path == "/notifications":
			_, _ = w.Write([]byte(`[{"id":"42","type":1,"owner":"0xabc","payload":{"order_id":"o1"},"timestamp":1760000000}]`))

		case r.Method == http.MethodDelete && r.URL.Path == "/notifications":
			if got := r.URL.Query().Get("ids"); got != "1,2,3" {
				t.Fatalf("DropNotifications ids = %q, want 1,2,3", got)
			}
			if got := r.URL.Query().Get("signature_type"); got != "3" {
				t.Fatalf("DropNotifications signature_type = %q, want 3", got)
			}
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodGet && r.URL.Path == "/builder/trades":
			if r.Header.Get("POLY_API_KEY") != "" {
				t.Fatal("expected GET /builder/trades to work without L2 auth")
			}
			if r.URL.Query().Get("builder_code") != "0x0000000000000000000000000000000000000000000000000000000000000001" {
				t.Fatalf("builder_code = %q", r.URL.Query().Get("builder_code"))
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"bt-1","builderCode":"0x01","builderFee":"0.12","err_msg":"slippage"}],"next_cursor":"LTE=","limit":10,"count":1}`))

		case r.Method == http.MethodGet && r.URL.Path == "/fees/builder-fees/0x0000000000000000000000000000000000000000000000000000000000000001":
			_, _ = w.Write([]byte(`{"builder_maker_fee_rate_bps":0,"builder_taker_fee_rate_bps":25}`))

		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	l2Client := NewClient(srv.URL,
		WithSigner(signer),
		WithCredentials(Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}),
	)

	scoring, err := l2Client.AreOrdersScoring(context.Background(), []string{"o1", "o2"})
	if err != nil || !scoring["o1"] || scoring["o2"] {
		t.Fatalf("AreOrdersScoring = %+v, err=%v", scoring, err)
	}

	keys, err := l2Client.GetAPIKeys(context.Background())
	if err != nil || len(keys) != 2 || keys[0] != "key-uuid-1" {
		t.Fatalf("GetAPIKeys = %v, err=%v", keys, err)
	}

	var bCreds Credentials
	if err := l2Client.CreateBuilderAPIKey(context.Background(), &bCreds); err != nil {
		t.Fatal(err)
	}
	if bCreds.Key != "builder-uuid" || bCreds.Secret != "bsec" || bCreds.Passphrase != "bpass" {
		t.Fatalf("CreateBuilderAPIKey = %+v", bCreds)
	}

	bKeys, err := l2Client.GetBuilderAPIKeys(context.Background())
	if err != nil || len(bKeys) != 2 || bKeys[0].Key != "bk-1" || bKeys[1].Key != "bk-bare" {
		t.Fatalf("GetBuilderAPIKeys = %+v, err=%v", bKeys, err)
	}

	ro1, err := l2Client.GetReadonlyAPIKeys(context.Background())
	if err != nil || len(ro1) != 2 || ro1[0] != "ro-1" {
		t.Fatalf("GetReadonlyAPIKeys wrapped = %v, err=%v", ro1, err)
	}
	ro2, err := l2Client.GetReadonlyAPIKeys(context.Background())
	if err != nil || len(ro2) != 1 || ro2[0] != "ro-3" {
		t.Fatalf("GetReadonlyAPIKeys bare = %v, err=%v", ro2, err)
	}

	notifs, err := l2Client.GetNotifications(context.Background(), SignatureTypePoly1271)
	if err != nil || len(notifs) != 1 || notifs[0].ID != "42" || notifs[0].Timestamp.IsZero() {
		t.Fatalf("GetNotifications = %+v, err=%v", notifs, err)
	}

	sigType := SignatureTypePoly1271
	if err := l2Client.DropNotifications(context.Background(), &DropNotificationParams{
		IDs:           []string{"1", "2", "3"},
		SignatureType: &sigType,
	}); err != nil {
		t.Fatal(err)
	}

	// Public client (no L2 creds) for /builder/trades and /fees/builder-fees/{builderCode}
	pubClient := NewClient(srv.URL)
	var bTrades Page[BuilderTrade]
	if err := pubClient.GetBuilderTrades(context.Background(), &BuilderTradeParams{BuilderCode: ZeroBytes32}, &bTrades); err == nil {
		t.Fatal("expected error for zero builder_code")
	}
	code := "0x0000000000000000000000000000000000000000000000000000000000000001"
	if err := pubClient.GetBuilderTrades(context.Background(), &BuilderTradeParams{BuilderCode: code}, &bTrades); err != nil {
		t.Fatal(err)
	}
	if len(bTrades.Data) != 1 || bTrades.Data[0].ErrMsg != "slippage" || bTrades.Data[0].BuilderCode != "0x01" || bTrades.Data[0].BuilderFee != 0.12 {
		t.Fatalf("GetBuilderTrades = %+v", bTrades.Data)
	}

	var fees BuilderFeeRates
	if err := pubClient.GetBuilderFees(context.Background(), code, &fees); err != nil {
		t.Fatal(err)
	}
	if fees.MakerFeeRateBps != 0 || fees.TakerFeeRateBps != 25 {
		t.Fatalf("GetBuilderFees = %+v", fees)
	}

	if _, err := pubClient.GetPricesByQuery(context.Background(), []string{"t1", "t2"}, []Side{Buy}); err == nil {
		t.Fatal("expected error when sides length != tokenIDs length")
	}
}

func TestSignOrderDefaultsExpirationAndGuardsSessionSigner(t *testing.T) {
	signer, err := ParsePrivateKey("4f3edf983ac636a65a842ce7c78d9aa706d3b113bce036f06f60d7fd4d0d0d01")
	if err != nil {
		t.Fatal(err)
	}
	order := SignedOrder{
		TokenID:       "123456",
		MakerAmount:   "500000",
		TakerAmount:   "1000000",
		Side:          Buy,
		SignatureType: SignatureTypeEOA,
	}
	if err := SignOrder(signer, PolygonChainID, &order); err != nil {
		t.Fatal(err)
	}
	if order.Expiration != "0" {
		t.Fatalf("Expiration = %q, want \"0\"", order.Expiration)
	}
	raw, _ := json.Marshal(order)
	if !strings.Contains(string(raw), `"expiration":"0"`) {
		t.Fatalf("expected expiration:\"0\" in marshaled order: %s", raw)
	}

	if err := SignOrder(signer, PolygonChainID, &order, WithSignOrderSessionSigner(true)); err == nil {
		t.Fatal("expected error when WithSignOrderSessionSigner(true) is used on EOA order")
	}
}

func TestAdjustBuyAmountForFeesMatchesOfficialFormula(t *testing.T) {
	if err := ValidateFeeSlippage(0.5); err == nil {
		t.Fatal("expected error for feeSlippage=0.5")
	}
	if err := ValidateFeeSlippage(0); err != nil {
		t.Fatalf("unexpected error for feeSlippage=0: %v", err)
	}

	// amount=100, price=0.5, balance=100, feeRate=0.25, feeExponent=2, builderTakerFeeRate=0.0025, slippage=0
	// platformFeeRate = 0.25 * (0.25)^2 = 0.015625
	// platformFee = (100 / 0.5) * 0.015625 = 3.125
	// builderFee = 100 * 0.0025 = 0.25
	// adjusted = 100 - 3.125 - 0.25 = 96.625
	got, err := AdjustBuyAmountForFees(100, 0.5, 100, 0.25, 2, 0.0025, 0)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got-96.625) > 1e-9 {
		t.Fatalf("AdjustBuyAmountForFees = %v, want 96.625", got)
	}
}
