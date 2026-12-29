package gamma

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
			_, _ = fmt.Fprint(w, `{"notifications":[{"id":"123","publishedAt":"2026-12-02T01:02:03Z","message":"news","extra":42}],"next_cursor":"a+b/= ?"}`)
		case 2:
			if len(q) != 2 || q.Get("after_cursor") != "a+b/= ?" || q.Get("limit") != "100" {
				t.Error(q)
			}
			_, _ = fmt.Fprint(w, `{"notifications":null}`)
		case 3:
			_, _ = fmt.Fprint(w, `{"notifications":[]}`)
		case 4:
			_, _ = fmt.Fprint(w, `{"notifications":[{"publishedAt":"bad"}]}`)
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
		_, _ = fmt.Fprint(w, `{"markets":[{"manualActivation":false,"score":0,"categories":[{"id":"3"}],"unknown":true,"events":[{"subEvents":["a"],"automaticallyResolved":false,"series":[{"featured":true}]}]}]}`)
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

func TestEventKeysetHistoricalMarketAndRelations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"events":[{"id":"1","parentEvent":"parent","parentEventId":"7","negRiskAugmented":false,
            "eventMetadata":{"source":"schedule"},"bestLines":[{"id":"1","line":0}],
            "externalPartners":[{"id":1,"eventId":"1","partnerId":2,"externalId":"other","partner":{"id":2,"name":"partner"}}],
            "chats":[{"channelName":"channel"}],"templates":[{"displayName":"name"}],"collections":[{"title":"collection"}],
            "categories":[{"id":"5"}],"eventCreators":[{"creatorURL":"url"}],"tags":[{"templates":[{"eventSlug":"slug"}]}],
            "series":[{"categories":[{"id":"3"}],"chats":[{"live":false}],"collections":[{"id":"4"}]}],
            "markets":[{"id":"245948","umaEndDate":"November 1, 2022","umaEndDateIso":"2022-11-01",
            "approved":true,"tradingEligible":false,"submitted_by":"maker","resolutionMechanism":"oracle","fallbackResolutionType":"none",
            "secondsDelay":3,"takerDelayMs":250,"version":"v2","outcomes":"[\"Up\",\"Down\"]","positionIds":["10","11"],
            "clobTokenIds":["20","21"],"outcomePrices":["0","1"]}]},{"id":"2"}],"next_cursor":"next"}`)
	}))
	defer server.Close()
	var page EventKeysetPage
	if err := New(Config{Host: server.URL}).ListEventsKeyset(t.Context(), nil, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 2 || page.NextCursor != "next" {
		t.Fatal("incomplete page")
	}
	e := page.Events[0]
	if *e.ParentEvent != "parent" || *e.ParentEventID != 7 || *e.NegRiskAugmented || string(e.EventMetadata["source"]) != `"schedule"` || *e.BestLines[0].Line != 0 || e.ExternalPartners[0].Partner.Name != "partner" {
		t.Fatal("lost event fields")
	}
	if *e.Chats[0].ChannelName != "channel" || *e.Templates[0].DisplayName != "name" || *e.Collections[0].Title != "collection" || e.Categories[0].ID != "5" || *e.EventCreators[0].CreatorURL != "url" || *e.Tags[0].Templates[0].EventSlug != "slug" {
		t.Fatal("lost event relations")
	}
	series := e.Series[0]
	if *series.Chats[0].Live || series.Categories[0].ID != "3" || series.Collections[0].ID != "4" {
		t.Fatal("lost series relations")
	}
	m := e.Markets[0]
	if m.UMAEndDate.Time().Format("2006-01-02") != "2022-11-01" || !*m.Approved || *m.TradingEligible || *m.SubmittedBy != "maker" || *m.ResolutionMechanism != "oracle" || *m.FallbackResolutionType != "none" || *m.TakerDelayMs != 250 {
		t.Fatal("lost market fields")
	}
	assets, err := m.OutcomeAssets()
	if err != nil || len(assets) != 2 || assets[0].Label != "Up" || assets[0].AssetID != "10" || *assets[0].Price != 0 {
		t.Fatalf("%+v %v", assets, err)
	}
	m.Version = "v1"
	assets, err = m.OutcomeAssets()
	if err != nil || assets[1].AssetID != "21" {
		t.Fatalf("%+v %v", assets, err)
	}
	m.Outcomes = m.Outcomes[:1]
	if _, err := m.OutcomeAssets(); err == nil {
		t.Fatal("mismatched labels")
	}
	raw, err := json.Marshal(m)
	if err != nil || strings.Contains(string(raw), "secondsDelay") {
		t.Fatalf("retired field returned: %v", err)
	}
}

func TestGammaDateAndSportFields(t *testing.T) {
	var market Market
	for _, v := range []string{`"2022-11-01"`, `"2022-11-01T00:00:00Z"`, `"November 1, 2022"`, `null`} {
		if err := json.Unmarshal([]byte(`{"umaEndDate":`+v+`}`), &market); err != nil {
			t.Fatal(err)
		}
		if (market.UMAEndDate == nil) != (v == "null") {
			t.Fatal(v)
		}
	}
	if err := json.Unmarshal([]byte(`{"umaEndDate":"not a date"}`), &market); err == nil {
		t.Fatal("invalid date silently accepted")
	}
	var sport SportsMetadata
	if err := json.Unmarshal([]byte(`{"tagId":1,"primaryTagId":105925}`), &sport); err != nil || sport.TagID != 1 || sport.PrimaryTagID == nil || *sport.PrimaryTagID != 105925 {
		t.Fatalf("%+v %v", sport, err)
	}
}

func TestEventMarketTimeAndSportsMetadata(t *testing.T) {
	var page EventKeysetPage
	raw := `{"events":[{"id":"711714","usId":"game-1","maxMarketCount":3,
		"teams":[{"resolvedColor":{"light":"#abc","dark":"#123"}}],
		"markets":[{"id":"3399459","umaEndDate":"2026-11-01 14:01:20.431995+00:00:00",
		"marketMetadata":{"line_family":"full.total","line_kind":"alternate","line_anchor":0,
		"opticOddsFixtureId":"f","opticOddsMarketId":"m","opticOddsMarketName":"total",
		"opticOddsSelection":"home","opticOddsPoints":9.5,"opticOddsSelectionLine":"over","opticOddsTeamId":"t"}},
		{"id":"2","umaEndDate":"2026-11-01 15:01:50+01:00:30"}]}]}`
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		t.Fatal(err)
	}
	event := page.Events[0]
	if event.USID != "game-1" || event.MaxMarketCount == nil || *event.MaxMarketCount != 3 {
		t.Fatal("missing event metadata")
	}
	color := event.Teams[0].ResolvedColor
	if color == nil || color.Light != "#abc" || color.Dark != "#123" {
		t.Fatalf("team colors: %+v", color)
	}
	metadata := event.Markets[0].MarketMetadata
	if metadata == nil || metadata.LineFamily != "full.total" || metadata.LineKind != "alternate" || metadata.LineAnchor == nil || *metadata.LineAnchor != 0 {
		t.Fatalf("line: %+v", metadata)
	}
	if metadata.OpticOddsFixtureID != "f" || metadata.OpticOddsMarketID != "m" || metadata.OpticOddsMarketName != "total" ||
		metadata.OpticOddsSelection != "home" || metadata.OpticOddsPoints == nil || *metadata.OpticOddsPoints != 9.5 ||
		metadata.OpticOddsSelectionLine != "over" || metadata.OpticOddsTeamID != "t" {
		t.Fatalf("odds: %+v", metadata)
	}
	for i, nanos := range []int{431995000, 0} {
		got := event.Markets[i].UMAEndDate
		if got == nil || !got.Time().Equal(time.Date(2026, 11, 1, 14, 1, 20, nanos, time.UTC)) {
			t.Fatalf("market %d: %v", i, got)
		}
	}
	var invalid Market
	if err := json.Unmarshal([]byte(`{"umaEndDate":"bad"}`), &invalid); err == nil {
		t.Fatal("invalid date accepted")
	}
}

func TestOutcomeAssetsMissingPrice(t *testing.T) {
	for _, prices := range []string{`[null,0]`, `"[null,\"0\"]"`, `"null,0"`} {
		var market Market
		raw := fmt.Sprintf(`{"version":"v1","outcomes":["A","B"],"clobTokenIds":["1","2"],"outcomePrices":%s}`, prices)
		if err := json.Unmarshal([]byte(raw), &market); err != nil {
			t.Fatal(err)
		}
		assets, err := market.OutcomeAssets()
		if err != nil || len(assets) != 2 || assets[0].Price != nil || assets[1].Price == nil || *assets[1].Price != 0 {
			t.Fatalf("prices %s: %+v %v", prices, assets, err)
		}
		encoded, err := json.Marshal(market.OutcomePrices)
		if err != nil || string(encoded) != "[null,0]" {
			t.Fatalf("round trip: %s %v", encoded, err)
		}
	}
}

func TestCryptoConfigAndMissingPrices(t *testing.T) {
	var market Market
	err := json.Unmarshal([]byte(`{"cryptoMarketConfigId":"btc-5m-twap-60","cryptoMarketConfig":{"id":"btc-5m-twap-60","asset":"btc","duration":"5m","twapEnabled":true,"twapLookbackSeconds":60},"marketMetadata":{"opticOddsPlayerId":"player","gammaTeamId":42}}`), &market)
	if err != nil {
		t.Fatal(err)
	}
	cfg := market.CryptoMarketConfig
	if cfg == nil || market.CryptoMarketConfigID == nil || market.CryptoMarketConfigID.Value != "btc-5m-twap-60" || cfg.ID != market.CryptoMarketConfigID.Value || cfg.Asset != "btc" || cfg.Duration != "5m" || !cfg.TWAPEnabled || cfg.TWAPLookbackSeconds == nil || *cfg.TWAPLookbackSeconds != 60 {
		t.Fatalf("config %+v", cfg)
	}
	wire, err := json.Marshal(market.CryptoMarketConfigID)
	if err != nil || string(wire) != `"btc-5m-twap-60"` {
		t.Fatal(string(wire), err)
	}
	var ref Market
	if err := json.Unmarshal([]byte(`{"cryptoMarketConfigId":"btc-5m"}`), &ref); err != nil || ref.CryptoMarketConfigID == nil || ref.CryptoMarketConfigID.Value != "btc-5m" || ref.CryptoMarketConfig != nil {
		t.Fatal("invalid standalone ID", err)
	}
	md := market.MarketMetadata
	if md == nil || md.OpticOddsPlayerID == nil || *md.OpticOddsPlayerID != "player" || md.GammaTeamID == nil || *md.GammaTeamID != 42 {
		t.Fatalf("metadata %+v", md)
	}
	for _, raw := range []string{`[" ","0",null]`, `"[\"\",0,null]"`, `",0,null"`} {
		var m Market
		if err := json.Unmarshal([]byte(`{"outcomePrices":`+raw+`}`), &m); err != nil {
			t.Fatal(err)
		}
		p := m.OutcomePrices
		if len(p) != 3 || p[0] != nil || p[1] == nil || *p[1] != 0 || p[2] != nil {
			t.Fatalf("%s: %+v", raw, p)
		}
	}
}
