package data

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	testUser        = "0x1111111111111111111111111111111111111111"
	missingUser     = "0x2222222222222222222222222222222222222222"
	testCondition   = "0xc1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1"
	secondCondition = "0xc2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2"
	comboCondition  = "0x03abababababababababababababababababababababababababababababab"
)

func TestDataV2AllCoreEndpoints(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("offset") || r.URL.Query().Has("market") || r.URL.Query().Has("market_id") {
			t.Fatalf("obsolete v1 query param sent on %s: %s", r.URL.Path, r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/v2/status":
			_, _ = w.Write([]byte(`{"data":{"age_seconds":2,"computed_at":"2026-12-07T00:00:00Z","ingestion":{"chain_id":137,"cursors":4,"lagging":[]},"serving":{"mechanisms":[]}}}`))
		case "/v2/positions":
			if r.URL.Query().Get("condition") != testCondition || r.URL.Query().Get("sort_by") != "AVG_PRICE" {
				t.Fatalf("unexpected /v2/positions query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"proxy_wallet":"0xu","condition_id":"0xc1","token_id":"111","status":"OPEN","current_size":10,"avg_price":0.45,"event_title":"Next CEO?","group_item_title":"Alice","first_entry_at":1760000000,"last_event_at":1760001000,"redeemable":false,"mergeable":true}],"pagination":{"limit":50,"has_more":true,"next_cursor":"cur-2"}}`))
		case "/v2/positions/snapshot":
			if r.URL.Query().Get("user") != testUser || (r.URL.Query().Get("date") != "2026-12-03" && r.URL.Query().Get("cursor") != "snap-cur-2") {
				t.Fatalf("unexpected /v2/positions/snapshot query: %s", r.URL.RawQuery)
			}
			if r.URL.Query().Get("cursor") == "snap-cur-2" {
				_, _ = w.Write([]byte(`{"data":[],"pagination":{"has_more":false}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"asset":"111","avg_price":0.4,"condition_id":"0xc1","cost_basis":4.0,"module":1,"outcome":"Yes","price":0.6,"price_source":"mark","size":10,"value":6.0}],"pagination":{"limit":100,"has_more":false,"next_cursor":null},"summary":{"closed_block":80000000,"cost_basis":4.0,"cut":"2026-12-04T00:00:00Z","date":"2026-12-03","positions":1,"value":6.0,"value_by_source":{"basis":0,"mark":6.0,"settlement":0}}}`))
		case "/v2/value":
			_, _ = w.Write([]byte(`{"data":{"proxy_wallet":"0xu","value":123.45}}`))
		case "/v2/trades":
			_, _ = w.Write([]byte(`{"data":[{"proxy_wallet":"0xu","condition_id":"0xc1","token_id":"111","side":"BUY","size":5,"price":0.5,"timestamp":1760000000,"transaction_hash":"0xtx"}],"pagination":{"limit":20,"has_more":false,"next_cursor":null}}`))
		case "/v2/activity":
			_, _ = w.Write([]byte(`{"data":[{"proxy_wallet":"0xu","condition_id":"0xc1","token_id":"111","type":"REDEEM","size":10,"usdc_size":10,"timestamp":1760000000,"transaction_hash":"0xtx","is_combo":false}],"pagination":{"limit":20,"has_more":false,"next_cursor":null}}`))
		case "/v2/holders":
			if r.URL.Query().Get("include_pnl") != "true" {
				t.Fatalf("expected include_pnl=true, got %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"token_id":"111","holders":[{"proxy_wallet":"0xh","token_id":"111","amount":500,"outcome_index":0,"avg_price":0.4,"realized_pnl":12.5}]}],"pagination":{"limit":20,"has_more":false,"next_cursor":null}}`))
		case "/v2/oi":
			_, _ = w.Write([]byte(`{"data":[{"condition_id":"0xc1","value":9999.5}]}`))
		case "/v2/live-volume":
			if got := r.URL.Query().Get("event_id"); got != "99" && got != "99,100" {
				t.Fatalf("unexpected /v2/live-volume query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":{"taker_volume_total":5000,"conditions":[{"condition_id":"0xc1","taker_volume":5000}]}}`))
		case "/v2/approvals":
			_, _ = w.Write([]byte(`{"data":{"address":"0xu","chain_id":137,"checked_at":"2026-12-07T00:00:00Z","contracts":[{"id":"pusd-ex3","feature":"v2_trading","standard":"ERC20","token":"0xpusd","spender":"0xex3","approved":true}]}}`))
		case "/v2/resolutions":
			_, _ = w.Write([]byte(`{"data":[{"condition_id":"0xc1","question_id":"0xq1","status":"active","new_version_q":true,"payouts":[1,0],"extended_review":false,"was_disputed":true,"last_update_timestamp":"2026-12-07T00:00:00Z","transaction_hash":"0xtx","log_index":"4","expected_settlement_time":"2026-12-08T00:00:00Z","settlement_time_basis":"proposal_expiration","uma":{"cycle":1,"state":"proposed","requested_at":"2026-12-06T00:00:00Z","proposal_count":1,"dispute_count":0}}]}`))
		case "/v2/tokens":
			_, _ = w.Write([]byte(`{"data":[{"token_id":"111","condition_id":"0xc1","module":"binary","outcome":"Yes","outcome_index":0,"resolved":false}]}`))
		case "/v2/prices-history":
			if r.URL.Query().Get("bucket_seconds") != "60" && r.URL.Query().Get("as_of") != "1760000000" {
				t.Fatalf("unexpected /v2/prices-history query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"price":0.52,"resolution_seconds":60,"timestamp":1760000000}],"pagination":{"limit":100,"has_more":false,"next_cursor":null}}`))
		case "/v2/user-pnl":
			_, _ = w.Write([]byte(`{"data":{"proxy_wallet":"0xu","interval":"1m","fidelity":"1d","source_fidelity":"1d","points":[{"timestamp":1760000000,"source_block":80000000,"trade_count":5,"volume":100,"volume_usdc":50,"realized_pnl":10,"realized_market_pnl":10,"realized_combo_pnl":0,"realized_lp_pnl":0}]}}`))
		case "/v2/user-stats":
			if r.URL.Query().Get("user") == missingUser {
				_, _ = w.Write([]byte(`{"data":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"proxy_wallet":"0xu","trades":42,"views":10,"biggest_win":250.5,"all_time_pnl":{"timestamp":1760000000,"source_block":80000000,"trade_count":42,"volume":1000,"volume_usdc":500,"realized_pnl":100,"realized_market_pnl":100,"realized_combo_pnl":0,"realized_lp_pnl":0}}}`))
		case "/v2/user-volume":
			_, _ = w.Write([]byte(`{"data":{"trade_count":12,"volume":200,"volume_usdc":100}}`))
		case "/v2/leaderboard":
			if r.URL.Query().Get("user") == missingUser {
				_, _ = w.Write([]byte(`{"data":null}`))
				return
			}
			if r.URL.Query().Get("user") != "" {
				_, _ = w.Write([]byte(`{"data":{"user_id":"0xu","user_name":"alice","pnl":100,"volume":500,"rank_pnl":7,"rank_volume":12}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"rank":1,"user_id":"0xu","user_name":"alice","pnl":100,"volume":500}],"pagination":{"limit":10,"has_more":false,"next_cursor":null}}`))
		case "/v2/biggest-winners":
			_, _ = w.Write([]byte(`{"data":[{"win_rank":1,"user_id":"0xu","condition_id":"0xc1","position_id":"111","event_id":99,"pnl":5000,"resolved_at":1760000000}],"pagination":{"limit":10,"has_more":false,"next_cursor":null}}`))
		case "/v2/builders/leaderboard":
			_, _ = w.Write([]byte(`{"data":[{"rank":1,"builder_name":"acme","builder_code":"0x01","volume":9000,"active_users":120}],"pagination":{"limit":10,"has_more":false,"next_cursor":null}}`))
		case "/v2/builders/volume":
			_, _ = w.Write([]byte(`{"data":[{"date":"2026-12-01","rank":1,"builder_name":"acme","builder_code":"0x01","volume":1000,"active_users":50}]}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	ctx := context.Background()

	var status ServiceStatus
	if err := client.GetStatus(ctx, &status); err != nil || status.Ingestion.ChainID != 137 {
		t.Fatalf("GetStatus = %+v, err=%v", status, err)
	}

	// Local validation: sort_by=AVG_PRICE rejected for user-scoped CLOSED and any REDEEMABLE_LOST,
	// but allowed for market-anchored CLOSED (user=="").
	var posPage Page[Position]
	if err := client.GetPositions(ctx, &PositionParams{User: testUser, Status: PositionStatusClosed, SortBy: "AVG_PRICE"}, &posPage); err == nil {
		t.Fatal("expected error for sort_by=AVG_PRICE with user-scoped status=CLOSED")
	}
	if err := client.GetPositions(ctx, &PositionParams{Status: PositionStatusRedeemableLost, SortBy: "AVG_PRICE"}, &posPage); err == nil {
		t.Fatal("expected error for sort_by=AVG_PRICE with status=REDEEMABLE_LOST")
	}
	if err := client.GetPositions(ctx, &PositionParams{Conditions: []string{testCondition}, Status: PositionStatusClosed, SortBy: "AVG_PRICE"}, &posPage); err != nil {
		t.Fatalf("expected market-anchored CLOSED + AVG_PRICE to succeed, got %v", err)
	}

	posPage = Page[Position]{}
	if err := client.GetPositions(ctx, &PositionParams{User: testUser, Status: PositionStatusOpen, Conditions: []string{testCondition}, SortBy: "AVG_PRICE"}, &posPage); err != nil || len(posPage.Data) != 1 || posPage.Data[0].EventTitle != "Next CEO?" || posPage.Data[0].GroupItemTitle != "Alice" || posPage.Pagination.NextCursor == nil || *posPage.Pagination.NextCursor != "cur-2" {
		t.Fatalf("GetPositions = %+v, err=%v", posPage, err)
	}

	var snapPage PositionsSnapshotPage
	if err := client.GetPositionsSnapshot(ctx, &PositionsSnapshotParams{User: testUser}, &snapPage); err == nil {
		t.Fatal("expected error when both date and cursor are empty")
	}
	if err := client.GetPositionsSnapshot(ctx, &PositionsSnapshotParams{User: testUser, Date: "2026-12-03"}, &snapPage); err != nil || len(snapPage.Data) != 1 || snapPage.Summary == nil || snapPage.Summary.Value != 6.0 {
		t.Fatalf("GetPositionsSnapshot = %+v, err=%v", snapPage, err)
	}
	if err := client.GetPositionsSnapshot(ctx, &PositionsSnapshotParams{User: testUser, Cursor: "snap-cur-2"}, &snapPage); err != nil || snapPage.Summary != nil || len(snapPage.Data) != 0 {
		t.Fatalf("GetPositionsSnapshot(cursor-only) err = %v", err)
	}

	var val PortfolioValue
	if err := client.GetValue(ctx, testUser, []string{testCondition}, &val); err != nil || val.Value != 123.45 {
		t.Fatalf("GetValue = %+v, err=%v", val, err)
	}

	var trades Page[Trade]
	if err := client.GetTrades(ctx, &TradeParams{User: testUser}, &trades); err != nil || len(trades.Data) != 1 {
		t.Fatalf("GetTrades = %+v, err=%v", trades, err)
	}

	var activity Page[Activity]
	if err := client.GetActivity(ctx, &ActivityParams{User: testUser}, &activity); err != nil || len(activity.Data) != 1 || activity.Data[0].Type != "REDEEM" {
		t.Fatalf("GetActivity = %+v, err=%v", activity, err)
	}

	yes := true
	var holders Page[MetaHolder]
	if err := client.GetHolders(ctx, &HoldersParams{Conditions: []string{testCondition}, IncludePnL: &yes}, &holders); err != nil || len(holders.Data) != 1 || holders.Data[0].Holders[0].RealizedPnL == nil || *holders.Data[0].Holders[0].RealizedPnL != 12.5 {
		t.Fatalf("GetHolders = %+v, err=%v", holders, err)
	}

	ois, err := client.GetOpenInterest(ctx, []string{testCondition})
	if err != nil || len(ois) != 1 || ois[0].Value != 9999.5 {
		t.Fatalf("GetOpenInterest = %+v, err=%v", ois, err)
	}

	var lv LiveVolume
	if err := client.GetLiveVolume(ctx, 99, &lv); err != nil || lv.TakerVolumeTotal != 5000 {
		t.Fatalf("GetLiveVolume = %+v, err=%v", lv, err)
	}
	if err := client.GetLiveVolumes(ctx, []int{99, 100}, &lv); err != nil || lv.TakerVolumeTotal != 5000 {
		t.Fatalf("GetLiveVolumes = %+v, err=%v", lv, err)
	}
	if err := client.GetLiveVolumes(ctx, make([]int, MaxConditionsPerQuery+1), &lv); err == nil {
		t.Fatal("expected error when GetLiveVolumes exceeds 20 event_ids")
	}

	var appr Approvals
	if err := client.GetApprovals(ctx, testUser, &appr); err != nil || len(appr.Contracts) != 1 || !appr.Contracts[0].Approved {
		t.Fatalf("GetApprovals = %+v, err=%v", appr, err)
	}

	if _, err := client.GetResolutions(ctx, &ResolutionsParams{EventIDs: make([]int, MaxConditionsPerQuery+1)}); err == nil {
		t.Fatal("expected error when GetResolutions exceeds 20 event_ids")
	}
	if _, err := client.GetResolutions(ctx, &ResolutionsParams{EventIDs: []int{0}}); err == nil {
		t.Fatal("expected error for non-positive event_id")
	}
	if _, err := client.GetResolutions(ctx, &ResolutionsParams{QuestionIDs: []string{"0xq1", "0xq2"}}); err == nil {
		t.Fatal("expected error for multiple question_ids")
	}
	resolutions, err := client.GetResolutions(ctx, &ResolutionsParams{Conditions: []string{testCondition}})
	if err != nil || len(resolutions) != 1 || resolutions[0].UMA == nil || resolutions[0].UMA.State != "proposed" || resolutions[0].ExpectedSettlementTime == nil || len(resolutions[0].Payouts) != 2 || resolutions[0].Payouts[0] != 1 {
		t.Fatalf("GetResolutions = %+v, err=%v", resolutions, err)
	}

	// Local validation: /v2/tokens single selector
	if _, err := client.GetTokens(ctx, &TokensParams{TokenIDs: []string{"111"}, Conditions: []string{testCondition}}); err == nil {
		t.Fatal("expected error when both token_id and condition are set on /v2/tokens")
	}
	tokens, err := client.GetTokens(ctx, &TokensParams{TokenIDs: []string{"111"}})
	if err != nil || len(tokens) != 1 || tokens[0].Module != TokenModuleBinary {
		t.Fatalf("GetTokens = %+v, err=%v", tokens, err)
	}

	var hist Page[PricePoint]
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111", BucketSeconds: 60, AsOf: 1760000000}, &hist); err == nil {
		t.Fatal("expected error when combining as_of with bucket_seconds")
	}
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111", Interval: "1d", BucketSeconds: 60}, &hist); err != nil || len(hist.Data) != 1 || hist.Data[0].Price != 0.52 {
		t.Fatalf("GetPricesHistory = %+v, err=%v", hist, err)
	}
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111", AsOf: 1760000000}, &hist); err != nil {
		t.Fatalf("GetPricesHistory(as_of) = %v", err)
	}

	var pnl UserPnlSeries
	if err := client.GetUserPnL(ctx, &UserPnlParams{User: testUser, Interval: "1m"}, &pnl); err != nil || len(pnl.Points) != 1 {
		t.Fatalf("GetUserPnL = %+v, err=%v", pnl, err)
	}

	var stats UserStats
	if err := client.GetUserStats(ctx, testUser, &stats); err != nil || stats.Trades != 42 || stats.AllTimePnL == nil {
		t.Fatalf("GetUserStats = %+v, err=%v", stats, err)
	}
	var missingStats UserStats
	if err := client.GetUserStats(ctx, missingUser, &missingStats); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserStats(missing) = %+v, err=%v, want ErrNotFound", missingStats, err)
	}

	var uvol UserVolume
	if err := client.GetUserVolume(ctx, &UserVolumeParams{User: testUser}, &uvol); err != nil || uvol.VolumeUSDC != 100 {
		t.Fatalf("GetUserVolume = %+v, err=%v", uvol, err)
	}

	var lb Page[LeaderboardEntry]
	if err := client.GetLeaderboard(ctx, &LeaderboardParams{TimePeriod: TimePeriodAll}, &lb); err != nil || len(lb.Data) != 1 || lb.Data[0].Rank != 1 {
		t.Fatalf("GetLeaderboard = %+v, err=%v", lb, err)
	}
	var ulb LeaderboardUserEntry
	if err := client.GetUserLeaderboardRank(ctx, &UserLeaderboardParams{User: testUser}, &ulb); err != nil || ulb.RankPnL == nil || *ulb.RankPnL != 7 {
		t.Fatalf("GetUserLeaderboardRank = %+v, err=%v", ulb, err)
	}
	var missingUlb LeaderboardUserEntry
	if err := client.GetUserLeaderboardRank(ctx, &UserLeaderboardParams{User: missingUser}, &missingUlb); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserLeaderboardRank(missing) = %+v, err=%v, want ErrNotFound", missingUlb, err)
	}

	var winners Page[BiggestWinner]
	if err := client.GetBiggestWinners(ctx, &BiggestWinnersParams{TimePeriod: TimePeriodAll}, &winners); err != nil || len(winners.Data) != 1 || winners.Data[0].WinRank != 1 {
		t.Fatalf("GetBiggestWinners = %+v, err=%v", winners, err)
	}

	var blb Page[BuilderStanding]
	if err := client.GetBuilderLeaderboard(ctx, &BuilderLeaderboardParams{TimePeriod: TimePeriodAll}, &blb); err != nil || len(blb.Data) != 1 || blb.Data[0].BuilderCode != "0x01" {
		t.Fatalf("GetBuilderLeaderboard = %+v, err=%v", blb, err)
	}

	if _, err := client.GetBuilderVolume(ctx, &BuilderVolumeParams{Interval: "1d"}); err == nil {
		t.Fatal("expected error for invalid builders volume interval \"1d\"")
	}
	bvol, err := client.GetBuilderVolume(ctx, &BuilderVolumeParams{Interval: TimePeriodDay})
	if err != nil || len(bvol) != 1 || bvol[0].Volume != 1000 {
		t.Fatalf("GetBuilderVolume = %+v, err=%v", bvol, err)
	}

	// Wave 4 Data API v2 parameter invariant checks
	if err := client.GetPositions(ctx, &PositionParams{}, &posPage); err == nil {
		t.Fatal("expected error when both user and conditions are empty on GetPositions")
	}
	if err := client.GetPositions(ctx, &PositionParams{Conditions: []string{testCondition, secondCondition}}, &posPage); err == nil {
		t.Fatal("expected error for market-anchored GetPositions with >1 condition")
	}
	if err := client.GetPositions(ctx, &PositionParams{User: testUser, Conditions: []string{testCondition}, EventIDs: []int{1}}, &posPage); err == nil {
		t.Fatal("expected error combining condition and event_id on GetPositions")
	}
	if err := client.GetPositions(ctx, &PositionParams{User: testUser, EventIDs: []int{-1}}, &posPage); err == nil {
		t.Fatal("expected error for negative event_id on GetPositions")
	}
	if err := client.GetHolders(ctx, &HoldersParams{Conditions: []string{testCondition, secondCondition}, IncludePnL: &yes}, &holders); err == nil {
		t.Fatal("expected error for include_pnl=true with >1 condition on GetHolders")
	}
	if err := client.GetHolders(ctx, &HoldersParams{Conditions: []string{testCondition}, IncludePnL: &yes, Limit: 101}, &holders); err == nil {
		t.Fatal("expected error for include_pnl=true with limit > 100 on GetHolders")
	}
	if err := client.GetTrades(ctx, &TradeParams{Conditions: []string{testCondition}, EventIDs: []int{1}}, &trades); err == nil {
		t.Fatal("expected error combining condition and event_id on GetTrades")
	}
	if err := client.GetActivity(ctx, &ActivityParams{User: testUser, EventIDs: []int{0}}, &activity); err == nil {
		t.Fatal("expected error for non-positive event_id on GetActivity")
	}

	// Wave 4.1 Data API v2 polish: whitespace-only selector rejection, prices-history bounds, page limits, combo window
	if err := client.GetPositions(ctx, &PositionParams{Conditions: []string{"   "}}, &posPage); err == nil {
		t.Fatal("expected error for whitespace-only Conditions on GetPositions")
	}
	if err := client.GetHolders(ctx, &HoldersParams{Conditions: []string{"  "}}, &holders); err == nil {
		t.Fatal("expected error for whitespace-only Conditions on GetHolders")
	}
	if _, err := client.GetTokens(ctx, &TokensParams{TokenIDs: []string{"  "}}); err == nil {
		t.Fatal("expected error for whitespace-only TokenIDs on GetTokens")
	}
	if _, err := client.GetResolutions(ctx, &ResolutionsParams{Conditions: []string{"  "}}); err == nil {
		t.Fatal("expected error for whitespace-only Conditions on GetResolutions")
	}
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111"}, &hist); err == nil {
		t.Fatal("expected error for GetPricesHistory with no window/interval/as_of/cursor")
	}
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111", Start: -1}, &hist); err == nil {
		t.Fatal("expected error for negative Start on GetPricesHistory")
	}
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111", End: 100}, &hist); err == nil {
		t.Fatal("expected error for End without Start on GetPricesHistory")
	}
	if err := client.GetPricesHistory(ctx, &PriceHistoryParams{TokenID: "111", Start: 200, End: 100}, &hist); err == nil {
		t.Fatal("expected error for End <= Start on GetPricesHistory")
	}
	if err := client.GetTrades(ctx, &TradeParams{Limit: 1001}, &trades); err == nil {
		t.Fatal("expected error for limit > 1000 on GetTrades")
	}
	if err := client.GetLeaderboard(ctx, &LeaderboardParams{Limit: -1}, &lb); err == nil {
		t.Fatal("expected error for negative limit on GetLeaderboard")
	}
	var comboPage Page[ComboPosition]
	after, before := int64(200), int64(100)
	if err := client.GetComboPositions(ctx, &ComboPositionParams{User: testUser, UpdatedAfter: &after, UpdatedBefore: &before}, &comboPage); err == nil {
		t.Fatal("expected error for inverted UpdatedAfter/UpdatedBefore on GetComboPositions")
	}
	neg := int64(-5)
	if err := client.GetComboPositions(ctx, &ComboPositionParams{User: testUser, UpdatedAfter: &neg}, &comboPage); err == nil {
		t.Fatal("expected error for negative UpdatedAfter on GetComboPositions")
	}

	// Nil output guards fail before HTTP I/O
	if err := client.GetStatus(ctx, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetStatus(nil) = %v, want ErrNilOutput", err)
	}
	if err := client.GetPositions(ctx, &PositionParams{User: testUser}, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetPositions(nil out) = %v, want ErrNilOutput", err)
	}
	if err := client.GetUserStats(ctx, testUser, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetUserStats(nil out) = %v, want ErrNilOutput", err)
	}
}

func TestWave6PositionMetadataAndDirectionalActivity(t *testing.T) {
	// 1. Directional position with full MarketMetadata & Instrument
	var dirPos Position
	rawDir := `{"proxy_wallet":"0xu","condition_id":"0x044f3ac2e5a585735d4292855e9eb6b238000500000000000000000000800200","token_id":"999","metadata":{"module":"directional","module_id":4,"instrument":{"kind":"threshold","index":2,"bucket_count":5}}}`
	if err := json.Unmarshal([]byte(rawDir), &dirPos); err != nil {
		t.Fatalf("unmarshal directional Position: %v", err)
	}
	if dirPos.Metadata == nil || dirPos.Metadata.Module != TokenModuleDirectional || dirPos.Metadata.ModuleID != 4 {
		t.Fatalf("unexpected directional Metadata: %+v", dirPos.Metadata)
	}
	if dirPos.Metadata.Instrument == nil || dirPos.Metadata.Instrument.Kind != InstrumentKindThreshold || dirPos.Metadata.Instrument.Index != 2 || dirPos.Metadata.Instrument.BucketCount != 5 {
		t.Fatalf("unexpected directional Instrument: %+v", dirPos.Metadata.Instrument)
	}

	// 2. Non-directional v1_ctf position without instrument
	var ctfPos Position
	if err := json.Unmarshal([]byte(`{"proxy_wallet":"0xu","metadata":{"module":"v1_ctf","module_id":0}}`), &ctfPos); err != nil {
		t.Fatalf("unmarshal v1_ctf Position: %v", err)
	}
	if ctfPos.Metadata == nil || ctfPos.Metadata.Module != TokenModuleV1CTF || ctfPos.Metadata.ModuleID != 0 || ctfPos.Metadata.Instrument != nil {
		t.Fatalf("unexpected v1_ctf Metadata: %+v", ctfPos.Metadata)
	}

	// 3. Directional activity row with event_id and ActivityType constants
	var act Activity
	if err := json.Unmarshal([]byte(`{"type":"DIRECTIONAL_SPLIT","event_id":"0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000","usdc_size":"25"}`), &act); err != nil {
		t.Fatalf("unmarshal directional Activity: %v", err)
	}
	if act.Type != ActivityTypeDirectionalSplit || act.EventID != "0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000" {
		t.Fatalf("unexpected directional Activity: %+v", act)
	}
}

func TestUserVolumeBoundsAndPnLFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("user") != testUser {
			t.Error(r.URL)
		}
		switch r.URL.Path {
		case "/v2/user-volume":
			if query.Has("start") || query.Get("end") != "12" {
				t.Error(r.URL)
			}
			_, _ = w.Write([]byte(`{"data":{"volume":0,"volume_usdc":0,"trade_count":0}}`))
		case "/v2/user-pnl":
			_, _ = w.Write([]byte(`{"data":{"proxy_wallet":"` + testUser + `","interval":"all","fidelity":"18h","source_fidelity":"1d","points":[]}}`))
			if query.Get("interval") != "all" || query.Get("fidelity") != "18h" {
				t.Error(r.URL)
			}
		default:
			t.Error(r.URL)
		}

	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	var vol UserVolume
	for _, p := range []UserVolumeParams{
		{User: testUser, End: -1}, {User: testUser, Start: -1}, {User: testUser, Start: 9, End: 8},
		{User: "0X" + testUser[2:]},
	} {
		if err := c.GetUserVolume(t.Context(), &p, &vol); err == nil {
			t.Error("accepted", p)
		}
	}
	if err := c.GetUserVolume(t.Context(), &UserVolumeParams{User: testUser, End: 12}, &vol); err != nil {
		t.Fatal(err)
	}
	var pnl UserPnlSeries
	for _, p := range []UserPnlParams{{User: testUser, Interval: "bad"}, {User: testUser, Fidelity: "2h"}} {
		if err := c.GetUserPnL(t.Context(), &p, &pnl); err == nil {
			t.Error("accepted", p)
		}
	}
	p := UserPnlParams{User: testUser, Interval: "AlL", Fidelity: "18H"}
	if err := c.GetUserPnL(t.Context(), &p, &pnl); err != nil || p.Interval != "AlL" || p.Fidelity != "18H" || pnl.Points == nil {
		t.Fatal(err, p, pnl)
	}
}

func TestInvalidUserResponsesPreserveOutput(t *testing.T) {
	for _, body := range []string{`{}`, `{"data":null}`, `{"data":{}}`, `{"data":{"volume":null,"volume_usdc":0,"trade_count":0}}`,
		`{"data":{"volume":"","volume_usdc":0,"trade_count":0}}`,
		`{"data":{"volume":" ","volume_usdc":0,"trade_count":0}}`,
		`{"data":{"volume":-1,"volume_usdc":0,"trade_count":0}}`,
		`{"data":{"volume":0,"volume_usdc":-1,"trade_count":0}}`,
		`{"data":{"volume":0,"volume_usdc":0,"trade_count":-1}}`,
		`{"data":{"volume":0,"volume_usdc":0,"trade_count":""}}`,
		`{"data":{"proxy_wallet":"wallet","interval":"1d","fidelity":"18h","source_fidelity":"1d","points":[]}}`,
		`{"data":{"proxy_wallet":"wallet","interval":"all","fidelity":"1h","source_fidelity":"1d","points":null}}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		client := New(Config{Host: srv.URL})
		vol := UserVolume{Volume: 77}
		if err := client.GetUserVolume(t.Context(), &UserVolumeParams{User: testUser}, &vol); err == nil || vol.Volume != 77 {
			t.Error(body, vol, err)
		}
		pnl := UserPnlSeries{Interval: "old"}
		if err := client.GetUserPnL(t.Context(), &UserPnlParams{User: testUser, Interval: "all", Fidelity: "1h"}, &pnl); err == nil || pnl.Interval != "old" {
			t.Error(body, pnl, err)
		}
		srv.Close()
	}
}

func TestUserPnlRequiredObservations(t *testing.T) {
	const valid = `{"timestamp":123,"source_block":"1","trade_count":0,"volume":".42","volume_usdc":0,"realized_pnl":"-1.5","realized_market_pnl":-2,"realized_combo_pnl":0.5,"realized_lp_pnl":0,"economic_pnl":null,"fees":0}`
	cases := []string{valid, strings.Replace(valid, `"fees":0`, `"fees":""`, 1), "null", "{}", `{"timestamp":123,"realized_pnl":null}`}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(valid), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"timestamp", "source_block", "trade_count", "volume", "volume_usdc", "realized_pnl", "realized_market_pnl", "realized_combo_pnl", "realized_lp_pnl"} {
		for _, bad := range []string{"null", `""`, `" "`} {
			cases = append(cases, strings.Replace(valid, `"`+key+`":`+string(fields[key]), `"`+key+`":`+bad, 1))
		}
	}
	for _, point := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":{"proxy_wallet":"wallet","interval":"all","fidelity":"1h","source_fidelity":"1d","points":[` + point + `]}}`))
		}))
		out := UserPnlSeries{Interval: "old"}
		err := New(Config{Host: srv.URL}).GetUserPnL(t.Context(), &UserPnlParams{User: testUser}, &out)
		srv.Close()
		if point != valid {
			if err == nil || out.Interval != "old" {
				t.Error(point, out, err)
			}
		} else if err != nil || len(out.Points) != 1 || out.Points[0].Volume != 0.42 || out.Points[0].RealizedPnL != -1.5 || out.Points[0].EconomicPnL != nil || out.Points[0].Fees == nil || *out.Points[0].Fees != 0 {
			t.Fatal(out, err)
		}
	}
}

func TestEmbeddedPnlPointAndStatsValidation(t *testing.T) {
	var row struct {
		UserPnlPoint
		Label string `json:"label"`
	}
	if err := json.Unmarshal([]byte(`{"label":"outer","realized_pnl":-1,"volume":".42"}`), &row); err != nil || row.Label != "outer" || row.RealizedPnL != -1 || row.Volume != 0.42 {
		t.Fatal(row, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"proxy_wallet":"new","all_time_pnl":{"realized_pnl":-1}}}`))
	}))
	defer server.Close()
	stats := UserStats{ProxyWallet: "old"}
	if err := New(Config{Host: server.URL}).GetUserStats(t.Context(), testUser, &stats); err == nil || stats.ProxyWallet != "old" {
		t.Fatal(stats, err)
	}
}
