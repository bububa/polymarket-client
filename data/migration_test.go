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
		{Conditions: []string{condition}, Status: PositionStatusMergeable}, {User: "u", Title: strings.Repeat("界", 201)}, {User: "u", FilterAmount: new(math.NaN())}, {User: "u", Status: "unknown"}, {User: "u", SortDirection: "asc"},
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

func TestDistinctFiltersAndTradeWindow(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if q.Has("event_id") {
			if q.Get("event_id") != "2,1" || q.Get("start") != "1" || q.Get("end") != "10" || q.Get("user") != "u" {
				t.Errorf("wrong event filter %v", q)
			}
		} else if q.Get("condition") != testCondition {
			t.Errorf("wrong market filter %v", q)
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	ids := []string{" 0X" + strings.ToUpper(testCondition[2:]) + " "}
	distinct := make([]string, 21)
	for i := range distinct {
		ids = append(ids, testCondition)
		distinct[i] = fmt.Sprintf("0x%064x", i+1)
	}
	var trades Page[Trade]
	var positions Page[Position]
	if err := c.GetTrades(t.Context(), &TradeParams{Conditions: ids}, &trades); err != nil {
		t.Fatal(err)
	}
	if err := c.GetPositions(t.Context(), &PositionParams{Conditions: ids[:2]}, &positions); err != nil {
		t.Fatal(err)
	}
	events := []int{2, 2, 1}
	for range MaxConditionsPerQuery {
		events = append(events, 1)
	}
	if err := c.GetTrades(t.Context(), &TradeParams{User: " u ", EventIDs: events, Start: 1, End: 10}, &trades); err != nil {
		t.Fatal(err)
	}
	if ids[0][0] != ' ' || events[1] != 2 {
		t.Fatal("mutated selectors")
	}
	for _, p := range []TradeParams{{User: " "}, {Conditions: distinct}, {Conditions: []string{}}, {Conditions: []string{" "}}, {Conditions: []string{"invalid"}}, {EventIDs: []int{}}, {Conditions: ids, Start: 1}, {End: 10}} {
		if err := c.GetTrades(t.Context(), &p, &trades); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("unexpected requests %d", calls.Load())
	}
}
