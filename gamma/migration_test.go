package gamma

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPublicMarketNotificationPages(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/market-notifications" || r.Header.Get("POLY_API_KEY") != "" {
			t.Errorf("unexpected request %s", r.URL)
		}
		q := r.URL.Query()
		switch calls.Add(1) {
		case 1:
			if len(q) != 0 {
				t.Error(q)
			}
			fmt.Fprint(w, `{"notifications":[{"id":"123","publishedAt":"2026-12-02T01:02:03Z","message":"news","extra":42}],"next_cursor":"a+b/= ?"}`)
		case 2:
			if len(q) != 2 || q.Get("after_cursor") != "a+b/= ?" || q.Get("limit") != "100" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"notifications":null}`)
		case 3:
			fmt.Fprint(w, `{"notifications":[]}`)
		case 4:
			fmt.Fprint(w, `{"notifications":[{"publishedAt":"bad"}]}`)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	c := New(Config{Host: server.URL})
	ctx := t.Context()
	var page MarketNotificationsPage
	if c.ListMarketNotifications(ctx, nil, nil) != ErrNilOutput {
		t.Fatal("nil out")
	}
	for _, limit := range []int{-1, 101} {
		if c.ListMarketNotifications(ctx, &MarketNotificationParams{Limit: limit}, &page) == nil {
			t.Fatal(limit)
		}
	}
	if err := c.ListMarketNotifications(ctx, nil, &page); err != nil || len(page.Notifications) != 1 || page.Notifications[0].ID != 123 || page.Notifications[0].Message != "news" {
		t.Fatalf("%+v %v", page, err)
	}
	if err := c.ListMarketNotifications(ctx, &MarketNotificationParams{AfterCursor: page.NextCursor, Limit: 100}, &page); err != nil || page.NextCursor != "" || page.Notifications != nil {
		t.Fatalf("%+v %v", page, err)
	}
	if err := c.ListMarketNotifications(ctx, &MarketNotificationParams{Limit: 1}, &page); err != nil || page.Notifications == nil {
		t.Fatalf("%+v %v", page, err)
	}
	page.NextCursor = "keep"
	for range 2 {
		if err := c.ListMarketNotifications(ctx, nil, &page); err == nil || page.NextCursor != "keep" {
			t.Fatalf("page=%+v err=%v", page, err)
		}
	}
}

func TestMarketSelectorsAndTypedMetadata(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"markets":[{"manualActivation":false,"score":0,"categories":[{"id":"3"}],"unknown":true,"events":[{"subEvents":["a"],"automaticallyResolved":false,"series":[{"featured":true}]}]}]}`)
	}))
	defer server.Close()
	c := New(Config{Host: server.URL})
	ctx := t.Context()
	var page MarketKeysetPage
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = fmt.Sprint(i + 1)
	}
	for _, p := range []MarketKeysetParams{
		{ClosedAny: true}, {ClosedAny: true, Slugs: []string{" "}}, {PositionIDs: ids}, {Version: []string{}}, {Version: []string{"V1"}}, {Version: []string{"v1", "v2", "v1"}}, {ResolutionStatus: "unknown"},
	} {
		if c.ListMarketsKeyset(ctx, &p, &page) == nil {
			t.Fatal(p)
		}
	}
	if _, err := c.GetMarkets(ctx, &MarketFilterParams{ClosedAny: true}); err == nil {
		t.Fatal("empty offset filter")
	}
	if err := c.ListEventsKeyset(ctx, &EventKeysetParams{Version: []string{"v3"}}, &EventKeysetPage{}); err == nil {
		t.Fatal("bad version")
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected I/O")
	}
	for _, p := range []MarketKeysetParams{{ClosedAny: true, RequestIDs: ids[:1]}, {ClosedAny: true, OnchainEventIDs: ids[:100], Version: []string{"v1", "v2"}}} {
		if err := c.ListMarketsKeyset(ctx, &p, &page); err != nil || len(page.Markets) != 1 {
			t.Fatalf("%+v %v", page, err)
		}
	}
	m := page.Markets[0]
	if m.ManualActivation == nil || *m.ManualActivation || m.Score == nil || *m.Score != 0 || m.ClearBookOnStart != nil || m.Categories[0].ID != "3" || !strings.Contains(string(m.Raw), "unknown") {
		t.Fatal("lost market fields")
	}
	e := m.Events[0]
	if e.SubEvents[0] != "a" || e.AutomaticallyResolved == nil || !*e.Series[0].Featured {
		t.Fatal("lost nested fields")
	}
	var sport SportsMetadata
	if err := json.Unmarshal([]byte(`{"updatedAt":"2026-12-12T00:00:00Z"}`), &sport); err != nil || sport.UpdatedAt == nil {
		t.Fatal(err)
	}
}

func TestOutcomeIDsDoNotCrossProtocolVersions(t *testing.T) {
	var market Market
	if err := json.Unmarshal([]byte(`{"clobTokenIds":["1","2"],"positionIds":["3","4"]}`), &market); err != nil {
		t.Fatal(err)
	}
	for version, want := range map[string]string{"v1": "1", "v2": "3"} {
		market.Version = version
		ids, err := market.OutcomeAssetIDs()
		if err != nil || len(ids) != 2 || ids[0] != want {
			t.Fatalf("%s: %v %v", version, ids, err)
		}
	}
	market.Version = "v3"
	if _, err := market.OutcomeAssetIDs(); err == nil {
		t.Fatal("guessed IDs for an unknown version")
	}
}
