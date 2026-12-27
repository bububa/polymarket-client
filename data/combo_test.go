package data

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDataV2ComboPositionsAndActivity(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/positions/combos":
			if r.URL.Query().Get("user") != testUser || r.URL.Query().Get("condition") != comboCondition ||
				r.URL.Query().Get("sort_by") != "CURRENT_VALUE" ||
				r.URL.Query().Get("status") != "OPEN,RESOLVED_PARTIAL" ||
				r.URL.Query().Get("updated_after") != "0" {
				t.Fatalf("unexpected /v2/positions/combos query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"combo_condition_id":"0x03abc","combo_position_id":"12345","proxy_wallet":"0xu","outcome_index":0,"outcome_label":"Yes","current_size":10,"entry_avg_price_usdc":0.4,"entry_cost_usdc":4.0,"entry_fees_usdc":0.05,"gross_entry_cost_usdc":4.05,"realized_payout_usdc":0,"status":"OPEN","redeemable":false,"first_entry_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T01:00:00Z","updated_at_micros":1764550800000000,"legs_total":2,"legs_resolved":0,"legs_pending":2,"legs":[]}],"pagination":{"limit":50,"has_more":false,"next_cursor":null}}`))
		case "/v2/activity/combos":
			if r.URL.Query().Get("user") != testUser || r.URL.Query().Get("condition") != comboCondition {
				t.Fatalf("unexpected /v2/activity/combos query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"act-1","type":"FUTURE_TYPE","proxy_wallet":"0xu","combo_condition_id":"0x03abc","combo_position_id":"12345","amount_usdc":4.0,"timestamp":1764550800,"transaction_hash":"0xtx","block_number":80000000,"legs":[]}],"pagination":{"limit":50,"has_more":false,"next_cursor":null}}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	ctx := context.Background()

	zero := int64(0)
	var posPage Page[ComboPosition]
	if err := client.GetComboPositions(ctx, &ComboPositionParams{
		User:     testUser,
		Statuses: []ComboPositionStatus{ComboPositionRedeemable, ComboPositionOpen},
	}, &posPage); err == nil {
		t.Fatal("expected error combining REDEEMABLE with other statuses")
	}

	if err := client.GetComboPositions(ctx, &ComboPositionParams{
		User:         testUser,
		Conditions:   []string{comboCondition},
		Statuses:     []ComboPositionStatus{ComboPositionOpen, ComboPositionResolvedPartial},
		SortBy:       ComboPositionSortCurrentValue,
		UpdatedAfter: &zero,
	}, &posPage); err != nil || len(posPage.Data) != 1 || posPage.Data[0].OutcomeLabel != "Yes" || posPage.Data[0].GrossEntryCost != 4.05 {
		t.Fatalf("GetComboPositions = %+v, err=%v", posPage, err)
	}

	var actPage Page[ComboActivity]
	if err := client.GetComboActivity(ctx, &ComboActivityParams{
		User:       testUser,
		Conditions: []string{comboCondition},
	}, &actPage); err != nil || len(actPage.Data) != 1 || actPage.Data[0].IsKnown() || actPage.Data[0].Unknown() == nil {
		t.Fatalf("GetComboActivity = %+v, err=%v", actPage, err)
	}
}
