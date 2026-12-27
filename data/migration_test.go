package data

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDataFilterBoundaries(t *testing.T) {
	var calls atomic.Int32
	condition := "0x" + strings.Repeat("ab", 31)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.URL.Path == "/v2/tokens" && q.Get("token_id") != "1,0,2" && q.Get("condition") != condition {
			t.Error(q)
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	ctx := t.Context()
	var history Page[PricePoint]
	for _, p := range []PriceHistoryParams{
		{Interval: "1w", BucketSeconds: 60}, {Interval: "1m", BucketSeconds: 599}, {Interval: "1D"}, {Interval: "all", BucketSeconds: 86401}, {Start: 1, End: 2 + 15*86400}, {Start: 1}, {Start: 2, End: 2}, {AsOf: 2, Limit: 1}, {AsOf: 2, Cursor: "c"}, {AsOf: 2, BucketSeconds: 60},
	} {
		p.TokenID = "42"
		if c.GetPricesHistory(ctx, &p, &history) == nil {
			t.Fatal(p)
		}
	}
	for _, p := range []PositionParams{
		{Conditions: []string{"c"}, Status: PositionStatusMergeable}, {User: "u", Title: strings.Repeat("界", 201)}, {User: "u", FilterAmount: new(math.NaN())}, {User: "u", Status: "unknown"}, {User: "u", SortDirection: "asc"},
	} {
		if c.GetPositions(ctx, &p, &Page[Position]{}) == nil {
			t.Fatal(p)
		}
	}
	for _, date := range []string{"2025-12-30", "2026-02-30", time.Now().UTC().Format(time.DateOnly)} {
		if c.GetPositionsSnapshot(ctx, &PositionsSnapshotParams{User: "u", Date: date}, &PositionsSnapshotPage{}) == nil {
			t.Fatal(date)
		}
	}
	for _, p := range []ComboPositionParams{{User: "u", Statuses: []ComboPositionStatus{}}, {User: "u", UpdatedAfter: new(int64(253402300800))}} {
		if c.GetComboPositions(ctx, &p, &Page[ComboPosition]{}) == nil {
			t.Fatal(p)
		}
	}
	if c.GetActivity(ctx, &ActivityParams{User: "u", SortBy: "CASH"}, &Page[Activity]{}) == nil || c.GetTrades(ctx, &TradeParams{Side: "bad"}, &Page[Trade]{}) == nil {
		t.Fatal("invalid filter")
	}
	if _, err := c.GetResolutions(ctx, &ResolutionsParams{QuestionID: condition}); err == nil {
		t.Fatal("short question_id")
	}
	for _, p := range []TokensParams{{TokenIDs: []string{"-1"}}, {TokenIDs: []string{strings.Repeat("1", 79)}}, {Conditions: []string{"0xFF"}}} {
		if _, err := c.GetTokens(ctx, &p); err == nil {
			t.Fatal(p)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid query reached transport")
	}
	ids := []string{"001", "000", "2"}
	for range 51 {
		ids = append(ids, "1")
	}
	for _, p := range []TokensParams{{TokenIDs: ids}, {Conditions: []string{condition, "0x" + strings.ToUpper(condition[2:])}}} {
		if _, err := c.GetTokens(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	if ids[0] != "001" {
		t.Fatal("mutated input")
	}
	for _, p := range []PriceHistoryParams{{Start: 1, End: 1 + 15*86400}, {Interval: "1w", BucketSeconds: 300}, {Interval: "max", BucketSeconds: 600}, {Cursor: "c"}} {
		p.TokenID = "42"
		if err := c.GetPricesHistory(ctx, &p, &history); err != nil {
			t.Fatal(err)
		}
	}
}
