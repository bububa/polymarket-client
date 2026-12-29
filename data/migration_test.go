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
		_, _ = fmt.Fprint(w, `{"data":[]}`)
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
		{Conditions: []string{condition}, Status: PositionStatusMergeable}, {User: testUser, Title: strings.Repeat("界", 201)}, {User: testUser, FilterAmount: new(math.NaN())}, {User: testUser, Status: "unknown"}, {User: testUser, SortDirection: "asc"},
	} {
		if c.GetPositions(ctx, &p, &Page[Position]{}) == nil {
			t.Fatal(p)
		}
	}
	for _, date := range []string{"2025-12-30", "2026-02-30", time.Now().UTC().Format(time.DateOnly)} {
		if c.GetPositionsSnapshot(ctx, &PositionsSnapshotParams{User: testUser, Date: date}, &PositionsSnapshotPage{}) == nil {
			t.Fatal(date)
		}
	}
	for _, p := range []ComboPositionParams{{User: testUser, Statuses: []ComboPositionStatus{}}, {User: testUser, UpdatedAfter: new(int64(253402300800))}} {
		if c.GetComboPositions(ctx, &p, &Page[ComboPosition]{}) == nil {
			t.Fatal(p)
		}
	}
	if c.GetActivity(ctx, &ActivityParams{User: testUser, SortBy: "CASH"}, &Page[Activity]{}) == nil || c.GetTrades(ctx, &TradeParams{Side: "bad"}, &Page[Trade]{}) == nil {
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
			if q.Get("event_id") != "2,1" || q.Get("start") != "1" || q.Get("end") != "10" || q.Get("user") != testUser {
				t.Errorf("wrong event filter %v", q)
			}
		} else if q.Get("condition") != testCondition {
			t.Errorf("wrong market filter %v", q)
		}
		_, _ = fmt.Fprint(w, `{"data":[]}`)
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
	if err := c.GetTrades(t.Context(), &TradeParams{User: " " + testUser + " ", EventIDs: events, Start: 1, End: 10}, &trades); err != nil {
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

func TestMarketConditionFamilies(t *testing.T) {
	binary := "0x01" + strings.Repeat("ab", 30)
	neg := "0x02" + strings.Repeat("cd", 30)
	directional := "0x044f3ac2e5a585735d4292855e9eb6b2380005000000000000000000008002"
	for _, id := range []string{binary, neg, directional} {
		ids := []string{id, id + "00"}
		for range MaxConditionsPerQuery {
			ids = append(ids, id)
		}
		got, err := normalizeConditions(ids, marketCondition)
		if err != nil || len(got) != 1 || got[0] != id+"00" || ids[0] != id {
			t.Fatal(id, got, err)
		}
	}
	for _, id := range []string{comboCondition, "0x04" + strings.Repeat("00", 30), "0xff" + strings.Repeat("00", 30), binary + "," + neg} {
		if _, err := normalizeConditions([]string{id}, marketCondition); err == nil {
			t.Fatal("accepted", id)
		}
	}
	got, err := normalizeConditions([]string{comboCondition, comboCondition + "00", comboCondition + "01"}, comboConditionID)
	if err != nil || len(got) != 1 || got[0] != comboCondition {
		t.Fatal(got, err)
	}
	for _, id := range []string{binary, comboCondition + "02"} {
		if _, err := normalizeConditions([]string{id}, comboConditionID); err == nil {
			t.Fatal("accepted Combo", id)
		}
	}
}

func TestConditionWireEncodingByRoute(t *testing.T) {
	short := "0x01" + strings.Repeat("ab", 30)
	ids := []string{short}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := short + "00"
		switch r.URL.Path {
		case "/v2/trades", "/v2/tokens", "/v2/activity":
			want = short
		case "/v2/positions", "/v2/holders", "/v2/oi", "/v2/value", "/v2/resolutions":
		default:
			t.Error(r.URL)
		}
		if r.URL.Query().Get("condition") != want {
			t.Error(r.URL)
		}
		if r.URL.Path == "/v2/value" {
			_, _ = fmt.Fprint(w, `{"data":{"value":1}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL})
	ctx := t.Context()
	_, oiErr := c.GetOpenInterest(ctx, ids)
	_, tokensErr := c.GetTokens(ctx, &TokensParams{Conditions: ids})
	_, resErr := c.GetResolutions(ctx, &ResolutionsParams{Conditions: ids})
	for _, err := range []error{oiErr, tokensErr, resErr,
		c.GetPositions(ctx, &PositionParams{Conditions: ids}, &Page[Position]{}),
		c.GetHolders(ctx, &HoldersParams{Conditions: ids}, &Page[MetaHolder]{}),
		c.GetTrades(ctx, &TradeParams{Conditions: ids}, &Page[Trade]{}),
		c.GetActivity(ctx, &ActivityParams{User: testUser, Conditions: ids}, &Page[Activity]{}),
		c.GetValue(ctx, testUser, ids, &PortfolioValue{}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []string{" ", "0xabc", strings.Repeat("1", 40), "0x" + strings.Repeat("g", 40)} {
		if c.GetTrades(ctx, &TradeParams{User: user, Conditions: ids}, &Page[Trade]{}) == nil ||
			c.GetPositions(ctx, &PositionParams{User: user, Conditions: ids}, &Page[Position]{}) == nil ||
			c.GetActivity(ctx, &ActivityParams{User: user, Conditions: ids}, &Page[Activity]{}) == nil ||
			c.GetValue(ctx, user, ids, &PortfolioValue{}) == nil {
			t.Fatal("accepted malformed user", user)
		}
	}
}
