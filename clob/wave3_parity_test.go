package clob

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

func TestWave3OrderValidationAndRounding(t *testing.T) {
	signer := testKey()
	client := NewClient("", WithSigner(signer), WithChainID(PolygonChainID))

	// 1. Salt > MaxSafeOrderSalt rejected on both EOA and POLY_1271 paths
	tooBigSalt := Int64(MaxSafeOrderSalt + 1)
	eoaOrder := &SignedOrder{
		TokenID:       "123",
		MakerAmount:   "500000",
		TakerAmount:   "1000000",
		Side:          Buy,
		SignatureType: SignatureTypeEOA,
		Salt:          tooBigSalt,
	}
	if err := client.SignOrder(eoaOrder); err == nil || !strings.Contains(err.Error(), "max safe integer") {
		t.Fatalf("expected max safe salt error on EOA, got %v", err)
	}

	dwOrder := &SignedOrder{
		TokenID:       "123",
		MakerAmount:   "500000",
		TakerAmount:   "1000000",
		Side:          Buy,
		SignatureType: SignatureTypePoly1271,
		Maker:         "0x0000000000000000000000000000000000000002",
		Signer:        "0x0000000000000000000000000000000000000002",
		Salt:          tooBigSalt,
	}
	if err := client.SignOrder(dwOrder); err == nil || !strings.Contains(err.Error(), "max safe integer") {
		t.Fatalf("expected max safe salt error on POLY_1271, got %v", err)
	}

	// 2. Deposit wallet invalid non-empty expiration rejected
	badExpOrder := &SignedOrder{
		TokenID:       "123",
		MakerAmount:   "500000",
		TakerAmount:   "1000000",
		Side:          Buy,
		SignatureType: SignatureTypePoly1271,
		Maker:         "0x0000000000000000000000000000000000000002",
		Signer:        "0x0000000000000000000000000000000000000002",
		Expiration:    "not-a-uint",
	}
	if err := client.SignOrder(badExpOrder); err == nil || !strings.Contains(err.Error(), "expiration") {
		t.Fatalf("expected expiration validation error on POLY_1271, got %v", err)
	}

	// 3. GTD minimum expiration is 180 seconds
	now := time.Unix(1760000000, 0)
	nowFn := func() time.Time { return now }
	if err := validateExpiration(GTD, &SignedOrder{Expiration: String(strconv.FormatInt(now.Unix()+179, 10))}, nowFn); err == nil {
		t.Fatal("expected error for GTD expiration < 180s")
	}
	if err := validateExpiration(GTD, &SignedOrder{Expiration: String(strconv.FormatInt(now.Unix()+180, 10))}, nowFn); err != nil {
		t.Fatalf("unexpected error for GTD expiration == 180s: %v", err)
	}
	if err := validateExpiration(GTC, &SignedOrder{Expiration: String(strconv.FormatInt(now.Unix()+300, 10))}, nowFn); err == nil {
		t.Fatal("expected error for non-zero expiration on GTC order")
	}
	if err := validateExpiration(GTC, &SignedOrder{Expiration: String("0")}, nowFn); err != nil {
		t.Fatalf("unexpected error for GTC expiration == 0: %v", err)
	}

	// 4. Market order price = 1.0 rejected when TickSize = "0.01" (must be in [0.01, 0.99])
	b := NewOrderBuilder(client)
	var mktOrd SignedOrder
	if err := b.BuildMarketOrder(&MarketOrderArgsV2{
		TokenID: "123",
		Price:   "1.00",
		Amount:  "10",
		Side:    Buy,
	}, &CreateOrderOptions{TickSize: "0.01"}, &mktOrd); err == nil {
		t.Fatal("expected error for price 1.00 with tickSize 0.01")
	}

	// 5. Limit order RoundingConfig quantization (matching ts-sdk)
	// tickSize 0.01: size -> 2dp (floor), amount -> 4dp (floor)
	// price 0.55, size 10.129 -> size 10.12 (10120000), amount 10.12 * 0.55 = 5.566 -> 5566000
	makerAmt, takerAmt, err := computeLimitOrderAmounts("0.55", "10.129", Sell, "0.01")
	if err != nil {
		t.Fatalf("computeLimitOrderAmounts: %v", err)
	}
	if makerAmt != "10120000" || takerAmt != "5566000" {
		t.Fatalf("got (%s, %s), want (10120000, 5566000)", makerAmt, takerAmt)
	}
	// tickSize 0.1: amount -> 3dp (floor); size 10.15 * 0.3 = 3.045 -> 3045000; size 10.11 * 0.3 = 3.033 -> 3033000;
	// size 10.11 * 0.005 (tickSize 0.005 -> 5dp) = 0.05055 -> 50550
	m2, t2, err := computeLimitOrderAmounts("0.005", "10.11", Buy, "0.005")
	if err != nil {
		t.Fatalf("computeLimitOrderAmounts(0.005): %v", err)
	}
	if m2 != "50550" || t2 != "10110000" {
		t.Fatalf("0.005 tick got (%s, %s), want (50550, 10110000)", m2, t2)
	}
}

func TestOrderBuilderForTokenPropagatesSessionSigner(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/tick-size"):
			_, _ = w.Write([]byte(`{"minimum_tick_size":"0.01"}`))
		case strings.HasPrefix(r.URL.Path, "/neg-risk"):
			_, _ = w.Write([]byte(`{"neg_risk":false}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	signer := testKey()
	sigType := SignatureTypePoly1271
	client := NewClient(srv.URL, WithSigner(signer), WithChainID(PolygonChainID))
	b := NewOrderBuilder(client, WithOrderBuilderSessionSigner(true))

	var order SignedOrder
	err := b.BuildOrderForToken(context.Background(), &OrderArgsV2{
		TokenID:       "123456",
		Price:         "0.45",
		Size:          "10",
		Side:          Buy,
		SignatureType: &sigType,
		Maker:         "0x0000000000000000000000000000000000000002",
	}, &order)
	if err != nil {
		t.Fatalf("BuildOrderForToken: %v", err)
	}
	const erc6492Magic = "6492649264926492649264926492649264926492649264926492649264926492"
	if !strings.HasSuffix(strings.ToLower(order.Signature), erc6492Magic) {
		t.Fatalf("expected ERC-6492 session signer signature, got %s", order.Signature)
	}
}

func TestGetMarketsLiveActivityAndTypedNotifications(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/markets/live-activity" {
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
		var ids []string
		if err := json.NewDecoder(r.Body).Decode(&ids); err != nil {
			t.Fatalf("decode ids: %v", err)
		}
		if len(ids) != 2 {
			t.Fatalf("ids len = %d, want 2", len(ids))
		}
		_, _ = w.Write([]byte(`[{"condition_id":"0xaaa","id":1,"question":"Q1"},{"condition_id":"0xbbb","id":2,"question":"Q2"}]`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	got, err := client.GetMarketsLiveActivity(context.Background(), []string{"0xaaa", "0xbbb"})
	if err != nil {
		t.Fatalf("GetMarketsLiveActivity: %v", err)
	}
	if len(got) != 2 || got[0].ConditionID != "0xaaa" || got[1].Question != "Q2" {
		t.Fatalf("unexpected live activity batch: %+v", got)
	}
	if _, err := client.GetMarketsLiveActivity(context.Background(), nil); err == nil {
		t.Fatal("expected error for empty conditionIDs")
	}

	// Typed notification decoding
	rawNotif := `{"id":"n-1","type":2,"owner":"0xabc","payload":{"asset_id":"100","market":"0xcond","order_id":"0xord","side":"BUY","price":"0.50","original_size":"10","matched_size":"10","remaining_size":"0","outcome":"Yes","outcome_index":0,"trade_id":"t-1","transaction_hash":"0xtx"}}`
	var n Notification
	if err := json.Unmarshal([]byte(rawNotif), &n); err != nil {
		t.Fatalf("unmarshal Notification: %v", err)
	}
	if NotificationType(n.Type) != NotificationTypeOrderFill {
		t.Fatalf("notification type = %d, want %d", n.Type, NotificationTypeOrderFill)
	}
	var payload OrderNotificationPayload
	if err := n.DecodePayload(&payload); err != nil {
		t.Fatalf("DecodePayload: %v", err)
	}
	if payload.OrderID != "0xord" || payload.TradeID != "t-1" || payload.MatchedSize != "10" {
		t.Fatalf("unexpected order payload: %+v", payload)
	}

	// Type 3/4 MarketNotificationPayload snake_case condition_id & neg_risk
	rawMarketNotif := `{"id":"n-3","type":4,"owner":"0xabc","payload":{"condition_id":"0xcond4","question":"Q?","neg_risk":true,"active":true,"closed":true,"minimum_tick_size":"0.01"}}`
	var nMarket Notification
	if err := json.Unmarshal([]byte(rawMarketNotif), &nMarket); err != nil {
		t.Fatalf("unmarshal market Notification: %v", err)
	}
	var mp MarketNotificationPayload
	if err := nMarket.DecodePayload(&mp); err != nil {
		t.Fatalf("DecodePayload(market): %v", err)
	}
	if mp.ConditionID != "0xcond4" || mp.NegRisk == nil || !*mp.NegRisk || mp.Closed == nil || !*mp.Closed {
		t.Fatalf("unexpected market payload: %+v", mp)
	}

	// Type 10 AutoRedeemedNotificationPayload integer & string legs via shared.Int
	for _, rawAuto := range []string{
		`{"id":"n-10a","type":10,"owner":"0xabc","payload":{"conditionId":"0xcombo","positionId":"123","amount":"5.0","txnHash":"0xtx","legs":3,"outcomeIndex":1,"proxyWallet":"0xproxy"}}`,
		`{"id":"n-10b","type":10,"owner":"0xabc","payload":{"conditionId":"0xcombo","positionId":"123","amount":"5.0","txnHash":"0xtx","legs":"3","outcomeIndex":"1"}}`,
	} {
		var nAuto Notification
		if err := json.Unmarshal([]byte(rawAuto), &nAuto); err != nil {
			t.Fatalf("unmarshal auto-redeem Notification: %v", err)
		}
		var ap AutoRedeemedNotificationPayload
		if err := nAuto.DecodePayload(&ap); err != nil {
			t.Fatalf("DecodePayload(auto-redeem): %v", err)
		}
		if ap.Legs != 3 || ap.OutcomeIndex != 1 {
			t.Fatalf("unexpected auto-redeem payload: %+v", ap)
		}
	}

	// Type 11 TakerTierUpgradedNotificationPayload integer & string tiers via shared.Int
	for _, rawTier := range []string{
		`{"id":"n-11a","type":11,"owner":"0xabc","payload":{"previous_tier":1,"tier":2,"rebate_bps":15,"snapshot_date":"2026-12-10"}}`,
		`{"id":"n-11b","type":11,"owner":"0xabc","payload":{"previous_tier":"1","tier":"2","rebate_bps":"15","snapshot_date":"2026-12-10"}}`,
	} {
		var nTier Notification
		if err := json.Unmarshal([]byte(rawTier), &nTier); err != nil {
			t.Fatalf("unmarshal tier Notification: %v", err)
		}
		var tp TakerTierUpgradedNotificationPayload
		if err := nTier.DecodePayload(&tp); err != nil {
			t.Fatalf("DecodePayload(tier): %v", err)
		}
		if tp.PreviousTier != 1 || tp.Tier != 2 || tp.RebateBps != 15 {
			t.Fatalf("unexpected tier payload: %+v", tp)
		}
	}

	// Type 6 ChildCommentNotificationPayload & numeric date fields on MarketNotificationPayload
	rawChild := `{"id":"n-6","type":6,"owner":"0xabc","payload":{"id":"c-42","body":"hi","parentCommentID":"c-1","parentEntityID":100,"parentEntityType":"Event","eventSlug":"ev-1"}}`
	var nChild Notification
	if err := json.Unmarshal([]byte(rawChild), &nChild); err != nil {
		t.Fatalf("unmarshal child comment Notification: %v", err)
	}
	var cp ChildCommentNotificationPayload
	if err := nChild.DecodePayload(&cp); err != nil {
		t.Fatalf("DecodePayload(child comment): %v", err)
	}
	if cp.ID != "c-42" || cp.ParentEntityID == nil || *cp.ParentEntityID != 100 {
		t.Fatalf("unexpected child comment payload: %+v", cp)
	}
	var mpNum MarketNotificationPayload
	if err := json.Unmarshal([]byte(`{"condition_id":"0xc","end_date_iso":1765324800000,"game_start_time":1765324800000}`), &mpNum); err != nil || mpNum.EndDateISO != "1765324800000" {
		t.Fatalf("numeric market notification dates failed: %+v, err=%v", mpNum, err)
	}
}

func TestCollectionIDAndPositionIDMainnetVectorAndSafety(t *testing.T) {
	// Real Polygon mainnet CTF market ("Xi Jinping out before 2027?"):
	// conditionId = 0xa467b14d51f01b957109d9cbb1d6c124fab2a089d52ed8f471d23c2812e743b7
	// collateral  = USDC.e 0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174
	condID := common.HexToHash("0xa467b14d51f01b957109d9cbb1d6c124fab2a089d52ed8f471d23c2812e743b7")
	usdce := common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174")

	cYes := CollectionID(common.Hash{}, condID, big.NewInt(1))
	cNo := CollectionID(common.Hash{}, condID, big.NewInt(2))
	posYes := PositionID(usdce, cYes).String()
	posNo := PositionID(usdce, cNo).String()

	const wantYes = "32338220190071351435772801779725302244575775216413325951443816017994629993401"
	const wantNo = "25659310674993675562345759665114759892400026242514633218387667107987341231962"
	if posYes != wantYes {
		t.Fatalf("Yes PositionID = %s, want %s", posYes, wantYes)
	}
	if posNo != wantNo {
		t.Fatalf("No PositionID = %s, want %s", posNo, wantNo)
	}

	// Non-zero parentCollectionID composes via alt_bn128 addition without panicking
	nested := CollectionID(cYes, condID, big.NewInt(2))
	if nested == (common.Hash{}) || nested == cYes || nested == cNo {
		t.Fatalf("unexpected nested CollectionID = %s", nested.Hex())
	}

	// Invalid indexSet values must not panic
	if got := CollectionID(common.Hash{}, condID, nil); got != (common.Hash{}) {
		t.Fatalf("nil indexSet = %s, want zero", got.Hex())
	}
	if got := CollectionID(common.Hash{}, condID, big.NewInt(-1)); got != (common.Hash{}) {
		t.Fatalf("negative indexSet = %s, want zero", got.Hex())
	}
	overflow := new(big.Int).Lsh(big.NewInt(1), 256)
	if got := CollectionID(common.Hash{}, condID, overflow); got != (common.Hash{}) {
		t.Fatalf("overflow indexSet = %s, want zero", got.Hex())
	}

	// NegRisk CTF split/merge routing + uint256 overflow rejection + sendCTFTxAndWait nil output guard
	client := NewClient("", WithChainID(PolygonChainID))
	cc, _ := Contracts(PolygonChainID)
	var splitTx, mergeTx CTFTransaction
	splitReq := SplitBinary(cc.Collateral, condID, big.NewInt(1_000_000))
	splitReq.NegRisk = true
	if err := client.BuildSplitPositionTx(splitReq, &splitTx); err != nil {
		t.Fatalf("BuildSplitPositionTx(NegRisk): %v", err)
	}
	if splitTx.To != cc.NegRiskCTFCollateralAdapter {
		t.Fatalf("splitTx.To = %s, want NegRiskCTFCollateralAdapter %s", splitTx.To, cc.NegRiskCTFCollateralAdapter)
	}
	mergeReq := MergeBinary(cc.Collateral, condID, big.NewInt(1_000_000))
	mergeReq.NegRisk = true
	if err := client.BuildMergePositionsTx(mergeReq, &mergeTx); err != nil {
		t.Fatalf("BuildMergePositionsTx(NegRisk): %v", err)
	}
	if mergeTx.To != cc.NegRiskCTFCollateralAdapter {
		t.Fatalf("mergeTx.To = %s, want NegRiskCTFCollateralAdapter %s", mergeTx.To, cc.NegRiskCTFCollateralAdapter)
	}
	splitReq.Amount = overflow
	if err := client.BuildSplitPositionTx(splitReq, &splitTx); err == nil {
		t.Fatal("expected uint256 overflow error on split amount")
	}
	if err := client.sendCTFTxAndWait(context.Background(), &splitTx, nil); err == nil {
		t.Fatal("expected error for nil receipt output before dialing RPC")
	}
}

func TestWithSignOrderSaltValidationAndGetOrderNullAndTradesReadonly(t *testing.T) {
	signer, err := ParsePrivateKey("0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	baseOrder := func() SignedOrder {
		return SignedOrder{
			Maker:         signer.Address().Hex(),
			Signer:        signer.Address().Hex(),
			TokenID:       "12345",
			MakerAmount:   "1000000",
			TakerAmount:   "2000000",
			Side:          Buy,
			SignatureType: SignatureTypeEOA,
		}
	}
	o1 := baseOrder()
	if err := SignOrder(signer, PolygonChainID, &o1, WithSignOrderSalt(big.NewInt(-5))); err == nil {
		t.Fatal("expected error for negative WithSignOrderSalt")
	}
	o2 := baseOrder()
	if err := SignOrder(signer, PolygonChainID, &o2, WithSignOrderSalt(big.NewInt(MaxSafeOrderSalt+1))); err == nil {
		t.Fatal("expected error for >MaxSafeOrderSalt WithSignOrderSalt")
	}

	// GetOrder HTTP 200 null -> ErrOrderNotFound; GetTrades readonly fallback + cycle guard
	var tradeCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/data/order/missing":
			_, _ = w.Write([]byte("null"))
		case r.URL.Path == "/data/trades":
			tradeCalls++
			if r.Header.Get("POLY_READONLY_API_KEY") != "ro-key" {
				t.Errorf("expected readonly api key header, got %q", r.Header.Get("POLY_READONLY_API_KEY"))
			}
			// Repeat same next_cursor to exercise cycle guard
			_, _ = w.Write([]byte(`{"limit":10,"count":1,"data":[{` + tradeFields + `,"id":"t1","status":"CONFIRMED"}],"next_cursor":"CUR1"}`))
		case r.URL.Path == "/ok":
			w.Header().Set("Poly-RateLimit-Remaining", "199")
			w.Header().Set("Poly-RateLimit-Reset", "1760000060")
			w.Header().Set("Poly-RateLimit-Tier", "standard")
			_, _ = w.Write([]byte("\"OK\"\n"))
		}
	}))
	defer srv.Close()

	var gotRL RateLimitInfo
	l2Client := NewClient(srv.URL, WithSigner(signer), WithCredentials(Credentials{Key: "k", Secret: "c2VjcmV0", Passphrase: "p"}), WithRateLimitHandler(func(info *RateLimitInfo) {
		gotRL = *info
	}))
	ord := OpenOrder{ID: "missing"}
	if err := l2Client.GetOrder(context.Background(), &ord); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("GetOrder(null) err = %v, want ErrOrderNotFound", err)
	}
	okStr, err := l2Client.GetOk(context.Background())
	if err != nil || okStr != "OK" {
		t.Fatalf("GetOk = %q, err = %v", okStr, err)
	}
	if gotRL.Remaining == nil || *gotRL.Remaining != 199 || gotRL.Reset == nil || *gotRL.Reset != 1760000060 || gotRL.Tier != "standard" {
		t.Fatalf("unexpected RateLimitInfo: %+v", gotRL)
	}

	roClient := NewClient(srv.URL, WithReadonlyAPIKey("ro-key", signer.Address().Hex()))
	trades, err := roClient.GetTrades(context.Background(), nil)
	if !errors.Is(err, ErrTradeCursorRepeated) {
		t.Fatalf("GetTrades(readonly): %v", err)
	}
	if trades != nil || tradeCalls != 2 {
		t.Fatalf("expected cycle guard to stop after 2 calls, got %d calls / %d trades", tradeCalls, len(trades))
	}

	// parseRateLimitHeaders rejects negative Reset and does not fire solely on Warning: false.
	hNeg := http.Header{}
	hNeg.Set("Poly-RateLimit-Reset", "-10")
	hNeg.Set("Poly-RateLimit-Warning", "false")
	if info, ok := parseRateLimitHeaders(hNeg); ok || info.Reset != nil {
		t.Fatalf("expected negative reset + warning=false to be ignored, got info=%+v ok=%v", info, ok)
	}
	hWarn := http.Header{}
	hWarn.Set("Poly-RateLimit-Warning", "TRUE")
	if info, ok := parseRateLimitHeaders(hWarn); !ok || info.Warning != "TRUE" {
		t.Fatalf("expected warning=TRUE to fire, got info=%+v ok=%v", info, ok)
	}
}

func TestWave6Dec2026CLOBContracts(t *testing.T) {
	// 1. RateLimitTierResponse with rate_limit_multiplier and effective_limits
	var tier RateLimitTierResponse
	rawTier := `{"tier":"gold","usdc_volume":750000,"next_tier_threshold":2500000,"period":30,"tier_details":{"name":"gold","volume_threshold":500000,"cancel_rate_per_sec":800,"order_rate_per_sec":400,"order_burst":600,"cancel_burst":1200,"allow_negative":true},"rate_limit_multiplier":0.5,"effective_limits":{"order_rate_per_sec":200,"order_burst":300,"cancel_rate_per_sec":400,"cancel_burst":600}}`
	if err := json.Unmarshal([]byte(rawTier), &tier); err != nil {
		t.Fatalf("unmarshal RateLimitTierResponse: %v", err)
	}
	if tier.RateLimitMultiplier == nil || float64(*tier.RateLimitMultiplier) != 0.5 {
		t.Fatalf("RateLimitMultiplier = %v, want 0.5", tier.RateLimitMultiplier)
	}
	if tier.EffectiveLimits == nil || tier.EffectiveLimits.OrderRatePerSec != 200 || tier.EffectiveLimits.CancelBurst != 600 {
		t.Fatalf("EffectiveLimits = %+v, want 200/600", tier.EffectiveLimits)
	}

	// 2. Trade.MatchTimeMicro and MatchedAt()
	var tr Trade
	if err := json.Unmarshal([]byte(`{"id":"t1","match_time":"1777996829","match_time_micro":"1777996829000042"}`), &tr); err != nil {
		t.Fatalf("unmarshal Trade: %v", err)
	}
	if tr.MatchTimeMicro != "1777996829000042" {
		t.Fatalf("MatchTimeMicro = %q", tr.MatchTimeMicro)
	}
	wantMicro := time.UnixMicro(1777996829000042).UTC()
	if !tr.MatchedAt().Equal(wantMicro) {
		t.Fatalf("MatchedAt() = %v, want %v", tr.MatchedAt(), wantMicro)
	}
	var trFallback Trade
	if err := json.Unmarshal([]byte(`{"id":"t2","match_time":"1777996829"}`), &trFallback); err != nil {
		t.Fatalf("unmarshal fallback Trade: %v", err)
	}
	if trFallback.MatchedAt().Unix() != 1777996829 {
		t.Fatalf("fallback MatchedAt() = %v", trFallback.MatchedAt())
	}

	// 3. PostOrderResponse.IsAccepted rejects placement-time canceled status
	accepted := PostOrderResponse{Success: true, OrderID: "ord-1", Status: OrderPostStatusLive}
	if !accepted.IsAccepted() {
		t.Fatal("expected live order response to be accepted")
	}
	canceledAtPlacement := PostOrderResponse{Success: true, OrderID: "ord-2", Status: OrderPostStatusCanceled}
	if canceledAtPlacement.IsAccepted() {
		t.Fatal("expected status=canceled at placement to be rejected by IsAccepted()")
	}
	unmatched := PostOrderResponse{Success: true, OrderID: "ord-3", Status: OrderPostStatusUnmatched}
	if unmatched.IsAccepted() {
		t.Fatal("expected status=unmatched to be rejected by IsAccepted()")
	}

	// 4. MaxApprovalAmount returns a fresh copy of MAX_UINT256
	max1 := MaxApprovalAmount()
	if max1.Cmp(uint256Max) != 0 {
		t.Fatalf("MaxApprovalAmount() = %s, want MAX_UINT256", max1.String())
	}
	max1.SetInt64(0)
	if MaxApprovalAmount().Cmp(uint256Max) != 0 {
		t.Fatal("MaxApprovalAmount() must return an independent copy")
	}
}
