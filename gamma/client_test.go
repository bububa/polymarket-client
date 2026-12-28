package gamma

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGammaIntegerIDEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/markets/123":
			_, _ = w.Write([]byte(`{"id":123,"conditionId":"0xcond","question":"Question?"}`))
		case "/events/234":
			_, _ = w.Write([]byte(`{"id":"234","ticker":"evt"}`))
		case "/series/345":
			_, _ = w.Write([]byte(`{"id":345,"ticker":"series"}`))
		case "/tags/456":
			_, _ = w.Write([]byte(`{"id":"456","label":"tag"}`))
		case "/tags/456/related-tags":
			if r.URL.Query().Get("status") != "active" {
				t.Fatalf("related-tag query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":1,"tagID":"456","relatedTagID":789,"rank":"2"}]`))
		case "/tags/456/related-tags/tags":
			_, _ = w.Write([]byte(`[{"id":789,"label":"related"}]`))
		case "/events/234/tags":
			_, _ = w.Write([]byte(`[{"id":"456","label":"event-tag","forceHide":true,"isCarousel":true}]`))
		case "/comments/567":
			_, _ = w.Write([]byte(`[{"id":"567","parentEntityType":"Event","parentEntityID":234,"body":"hello","userAddress":"0xabc","profile":{"name":"alice","profileImageOptimized":{"id":"img-1","imageUrlOptimized":"https://cdn/opt.png"},"positions":[{"tokenId":"101","positionSize":"500"}]},"reactions":[{"id":"r1","commentID":567,"reactionType":"HEART"}],"media":[{"id":"m1","commentID":567,"provider":"giphy","url":"https://img/1.gif"}]}]`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	market := Market{ID: 123}
	if err := client.GetMarket(context.Background(), &market); err != nil || int(market.ID) != 123 {
		t.Fatalf("market=%+v err=%v", market, err)
	}
	event := Event{ID: 234}
	if err := client.GetEvent(context.Background(), &event); err != nil || int(event.ID) != 234 {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	series := Series{ID: 345}
	if err := client.GetSeries(context.Background(), &series); err != nil || int(series.ID) != 345 {
		t.Fatalf("series=%+v err=%v", series, err)
	}
	tag := Tag{ID: 456}
	if err := client.GetTag(context.Background(), &tag); err != nil || int(tag.ID) != 456 {
		t.Fatalf("tag=%+v err=%v", tag, err)
	}
	relationships, err := client.GetRelatedTagRelationships(context.Background(), 456, &RelatedTagParams{Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if len(relationships) != 1 || int(relationships[0].TagID) != 456 || int(relationships[0].Rank) != 2 {
		t.Fatalf("relationships=%+v", relationships)
	}
	related, err := client.GetRelatedTags(context.Background(), 456, &RelatedTagParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(related) != 1 || int(related[0].ID) != 789 {
		t.Fatalf("related=%+v", related)
	}
	eventTags, err := client.GetEventTags(context.Background(), 234)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventTags) != 1 || int(eventTags[0].ID) != 456 || !eventTags[0].ForceHide || !eventTags[0].IsCarousel {
		t.Fatalf("eventTags=%+v", eventTags)
	}
	comments, err := client.GetComment(context.Background(), 567)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || string(comments[0].ID) != "567" || comments[0].ParentEntityID == nil || int(*comments[0].ParentEntityID) != 234 || comments[0].Profile == nil || comments[0].Profile.ProfileImageOptimized == nil || comments[0].Profile.ProfileImageOptimized.ImageURLOptimized != "https://cdn/opt.png" || len(comments[0].Profile.Positions) != 1 || len(comments[0].Reactions) != 1 || len(comments[0].Media) != 1 {
		t.Fatalf("comments=%+v", comments)
	}
}

func TestGammaIntegerIDFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/markets":
			if r.URL.Query().Get("tag_id") != "12" || r.URL.Query().Get("event_id") != "34" {
				t.Fatalf("market query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[]`))
		case "/series":
			if r.URL.Query().Get("tag_id") != "56" {
				t.Fatalf("series query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[]`))
		case "/comments":
			if r.URL.Query().Get("parent_entity_type") != "Event" || r.URL.Query().Get("parent_entity_id") != "78" {
				t.Fatalf("comments query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	if _, err := client.GetMarkets(context.Background(), &MarketFilterParams{TagID: 12, EventID: 34}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListSeries(context.Background(), &SeriesFilterParams{TagID: 56}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetComments(context.Background(), &CommentFilterParams{ParentEntityType: "Event", ParentEntityID: 78}); err != nil {
		t.Fatal(err)
	}
}

func TestGammaKeysetEndpoints(t *testing.T) {
	yes := true
	no := false
	volumeMin := 10.5
	liquidityMin := 0.25

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/events/keyset":
			q := r.URL.Query()
			if r.Method != http.MethodGet ||
				q.Get("limit") != "50" ||
				q.Get("after_cursor") != "evt-cursor" ||
				q.Get("ascending") != "false" ||
				q.Get("live") != "true" ||
				q.Get("title_search") != "election" ||
				q.Get("liquidity_min") != "0.25" ||
				q.Get("include_chat") != "true" ||
				q.Get("locale") != "en-US" {
				t.Fatalf("events query = %s", r.URL.RawQuery)
			}
			if got := q["id"]; len(got) != 2 || got[0] != "1" || got[1] != "2" {
				t.Fatalf("event ids = %v", got)
			}
			if got := q["tag_id"]; len(got) != 2 || got[0] != "7" || got[1] != "8" {
				t.Fatalf("event tag ids = %v", got)
			}
			if got := q["exclude_tag_id"]; len(got) != 1 || got[0] != "9" {
				t.Fatalf("event exclude tags = %v", got)
			}
			_, _ = w.Write([]byte(`{"events":[{"id":"1","title":"Election"}],"next_cursor":"evt-next"}`))
		case "/markets/keyset":
			q := r.URL.Query()
			if r.Method != http.MethodGet ||
				q.Get("limit") != "25" ||
				q.Get("after_cursor") != "mkt-cursor" ||
				q.Get("ascending") != "true" ||
				q.Get("closed") != "false" ||
				q.Get("volume_num_min") != "10.5" ||
				q.Get("include_tag") != "true" ||
				q.Get("uma_resolution_status") != "resolved" {
				t.Fatalf("markets query = %s", r.URL.RawQuery)
			}
			if got := q["condition_ids"]; len(got) != 2 || got[0] != "0x1" || got[1] != "0x2" {
				t.Fatalf("condition ids = %v", got)
			}
			if got := q["market_maker_address"]; len(got) != 0 {
				t.Fatalf("market maker addresses = %v", got)
			}
			_, _ = w.Write([]byte(`{"markets":[{"id":"10","question":"Question?"}],"next_cursor":"mkt-next"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	var events EventKeysetPage
	err := client.ListEventsKeyset(context.Background(), &EventKeysetParams{
		Limit:            50,
		AfterCursor:      "evt-cursor",
		Ascending:        &no,
		IDs:              []int{1, 2},
		Live:             &yes,
		TitleSearch:      "election",
		LiquidityMin:     &liquidityMin,
		TagIDs:           []int{7, 8},
		ExcludeTagIDs:    []int{9},
		IncludeChat:      &yes,
		IncludeBestLines: &yes,
		Locale:           "en-US",
	}, &events)
	if err != nil {
		t.Fatal(err)
	}
	if events.NextCursor != "evt-next" || len(events.Events) != 1 || events.Events[0].Title != "Election" {
		t.Fatalf("events=%+v", events)
	}

	var markets MarketKeysetPage
	err = client.ListMarketsKeyset(context.Background(), &MarketKeysetParams{
		Limit:               25,
		AfterCursor:         "mkt-cursor",
		Ascending:           &yes,
		Closed:              &no,
		ConditionIDs:        []string{"0x1", "0x2"},
		VolumeNumMin:        &volumeMin,
		IncludeTag:          &yes,
		UMAResolutionStatus: "resolved",
	}, &markets)
	if err != nil {
		t.Fatal(err)
	}
	if markets.NextCursor != "mkt-next" || len(markets.Markets) != 1 || markets.Markets[0].Question != "Question?" {
		t.Fatalf("markets=%+v", markets)
	}
}

func TestGammaFixedPathsNewEndpointsAndV2MarketVersion(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/public-profile":
			if r.URL.Query().Get("address") != "0xabc" {
				t.Fatalf("public-profile query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"proxyWallet":"0xabc","name":"alice","users":[{"id":"u1","creator":true,"mod":false}]}`))
		case "/comments/user_address/0xabc":
			if r.URL.Query().Get("limit") != "10" {
				t.Fatalf("user comments query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":1,"body":"hi"}]`))
		case "/markets/123/tags":
			_, _ = w.Write([]byte(`[{"id":5,"label":"Crypto","slug":"crypto"}]`))
		case "/market-clarifications":
			if r.URL.Query().Get("market_id") != "123" {
				t.Fatalf("clarifications query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":9,"marketId":123,"content":"Clarified","state":"success","clearBook":false}]`))
		case "/public-search":
			q := r.URL.Query()
			if q.Get("q") != "btc" || q.Get("search_profiles") != "true" || q.Get("limit_per_type") != "5" {
				t.Fatalf("public-search query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"events":[],"tags":[{"id":"1","label":"BTC","slug":"btc","event_count":3}],"profiles":[{"proxyWallet":"0xabc","name":"alice"}],"pagination":{"hasMore":false,"totalResults":2}}`))
		case "/sports":
			_, _ = w.Write([]byte(`[{"sport":"nba","image":"https://img","resolution":"https://nba.com","ordering":"away","tags":"1,2","series":"10"}]`))
		case "/tiers":
			if r.Method != http.MethodPost {
				t.Fatalf("tiers method = %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"tiers":[{"address":"0xabc","tier":6,"tier_name":"Obsidian","wv_30d":17189511.98}]}`))
		case "/v1/maker-tier/tiers":
			if r.Method != http.MethodPost {
				t.Fatalf("maker tiers method = %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"tiers":[{"address":"0xabc","snapshot_date":"2026-12-06","tier":2,"rebate_bps":700,"wv_30d":500000,"own_wv_30d":500000}]}`))
		case "/markets/999":
			_, _ = w.Write([]byte(`{"id":999,"version":"v2","resolutionStatus":"resolved","clobTokenIds":"[\"1\",\"2\"]","positionIds":["100","200"]}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	ctx := context.Background()

	profile := PublicProfile{Address: "0xabc"}
	if err := client.GetPublicProfile(ctx, &profile); err != nil || len(profile.Users) != 1 || !profile.Users[0].Creator {
		t.Fatalf("GetPublicProfile = %+v, err=%v", profile, err)
	}
	if profile.Address != "0xabc" {
		t.Fatalf("GetPublicProfile wiped out.Address: got %q, want %q", profile.Address, "0xabc")
	}

	userComments, err := client.GetCommentsByUserAddress(ctx, "0xabc", UserCommentsParams{Limit: 10})
	if err != nil || len(userComments) != 1 {
		t.Fatalf("GetCommentsByUserAddress = %+v, err=%v", userComments, err)
	}

	mtags, err := client.GetMarketTags(ctx, 123)
	if err != nil || len(mtags) != 1 || mtags[0].Slug != "crypto" {
		t.Fatalf("GetMarketTags = %+v, err=%v", mtags, err)
	}

	clarifs, err := client.ListMarketClarifications(ctx, &MarketClarificationParams{MarketIDs: []int{123}})
	if err != nil || len(clarifs) != 1 || clarifs[0].Content == nil || *clarifs[0].Content != "Clarified" {
		t.Fatalf("ListMarketClarifications = %+v, err=%v", clarifs, err)
	}

	yes := true
	var sr SearchResults
	if err := client.Search(ctx, &SearchParams{Q: "btc", SearchProfiles: &yes, LimitPerType: 5}, &sr); err != nil || len(sr.Profiles) != 1 || sr.Pagination == nil || sr.Pagination.TotalResults != 2 {
		t.Fatalf("Search = %+v, err=%v", sr, err)
	}

	sports, err := client.GetSports(ctx)
	if err != nil || len(sports) != 1 || sports[0].Sport != "nba" || sports[0].Resolution != "https://nba.com" || sports[0].Ordering != "away" || sports[0].Tags != "1,2" || sports[0].Series != "10" {
		t.Fatalf("GetSports = %+v, err=%v", sports, err)
	}

	var takerTiers TakerTiersResponse
	if err := client.GetTakerTiers(ctx, []string{"0xabc"}, &takerTiers); err != nil || len(takerTiers.Tiers) != 1 || takerTiers.Tiers[0].TierName != "Obsidian" {
		t.Fatalf("GetTakerTiers = %+v, err=%v", takerTiers, err)
	}

	var makerTiers MakerTiersResponse
	if err := client.GetMakerTiers(ctx, []string{"0xabc"}, &makerTiers); err != nil || len(makerTiers.Tiers) != 1 || makerTiers.Tiers[0].RebateBps != 700 {
		t.Fatalf("GetMakerTiers = %+v, err=%v", makerTiers, err)
	}

	// Protocol V2 market chooses positionIds even when clobTokenIds is also present.
	v2m := Market{ID: 999}
	if err := client.GetMarket(ctx, &v2m); err != nil {
		t.Fatal(err)
	}
	ids, err := v2m.OutcomeAssetIDs()
	if err != nil || len(ids) != 2 || ids[0] != "100" || ids[1] != "200" {
		t.Fatalf("v2 OutcomeAssetIDs = %v, err=%v", ids, err)
	}
	if v2m.ResolutionStatus != "resolved" {
		t.Fatalf("ResolutionStatus = %q, want resolved", v2m.ResolutionStatus)
	}
}

func TestGammaSDKParityRemediation(t *testing.T) {
	t.Parallel()
	yes := true

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/public-search":
			if got := q["presets"]; len(got) != 1 || got[0] != "sports" {
				t.Fatalf("presets = %v", got)
			}
			_, _ = w.Write([]byte(`{"events":[],"tags":[],"profiles":[{"id":"p1","proxyWallet":"0xabc","name":"alice","profileImageOptimized":{"id":"img-9","imageUrlOptimized":"https://cdn/alice.webp"}}],"pagination":{"hasMore":false,"totalResults":1}}`))
		case "/comments/keyset":
			if q.Get("parent_entity_type") != "Event" || q.Get("parent_entity_id") != "42" || q.Get("after_cursor") != "cur1" || q.Get("limit") != "5" {
				t.Fatalf("comments/keyset query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"comments":[{"id":"c1","body":"first","parentEntityType":"Event","parentEntityID":42,"tradeAsset":"100"}],"next_cursor":"cur2"}`))
		case "/market-clarifications":
			if q.Get("state") != "success" || q.Get("show_in_frontend") != "true" {
				t.Fatalf("clarifications query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":10,"marketId":123,"state":"success","showInFrontend":true,"txTimestamp":"2026-12-07T12:00:00Z"}]`))
		case "/markets/slug/foo-bar":
			if q.Get("include_tag") != "true" || q.Get("locale") != "en" {
				t.Fatalf("market by slug query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"id":7,"slug":"foo-bar","acceptingOrdersTimestamp":"2026-12-07T10:00:00Z","onchainEventId":"0xev","requestId":"0xreq","comboStatus":"enabled","takerDelayMs":500,"feesEnabled":true,"feeSchedule":{"rate":0.02,"exponent":2,"takerOnly":true,"rebateRate":0.2}}`))
		case "/events/88":
			if q.Get("include_chat") != "true" || q.Get("include_template") != "true" || q.Get("include_best_lines") != "true" || q.Get("locale") != "es" {
				t.Fatalf("event get query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"id":88,"createdBy":"user-uuid","updatedBy":"mod-uuid","version":"v2"}`))
		case "/markets":
			if q.Get("closed") != "any" || q.Get("resolution_status") != "active" {
				t.Fatalf("markets query = %s", r.URL.RawQuery)
			}
			if got := q["slug"]; len(got) != 2 || got[0] != "s1" || got[1] != "s2" {
				t.Fatalf("slug slice = %v", got)
			}
			if got := q["version"]; len(got) != 1 || got[0] != "v2" {
				t.Fatalf("version = %v", got)
			}
			if got := q["position_ids"]; len(got) != 1 || got[0] != "100" {
				t.Fatalf("position_ids = %v", got)
			}
			if got := q["request_ids"]; len(got) != 1 || got[0] != "0xreq" {
				t.Fatalf("request_ids = %v", got)
			}
			if got := q["onchain_event_ids"]; len(got) != 1 || got[0] != "0xev" {
				t.Fatalf("onchain_event_ids = %v", got)
			}
			_, _ = w.Write([]byte(`[]`))
		case "/events":
			if q.Get("closed") != "any" || q.Get("ended") != "true" {
				t.Fatalf("events query = %s", r.URL.RawQuery)
			}
			if got := q["slug"]; len(got) != 2 || got[0] != "e1" || got[1] != "e2" {
				t.Fatalf("event slugs = %v", got)
			}
			if got := q["version"]; len(got) != 1 || got[0] != "v2" {
				t.Fatalf("event version = %v", got)
			}
			_, _ = w.Write([]byte(`[]`))
		case "/tags/slug/crypto":
			if q.Get("include_template") != "true" || q.Get("locale") != "en" {
				t.Fatalf("tag query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"id":1,"slug":"crypto"}`))
		case "/series/5":
			if q.Get("include_chat") != "true" || q.Get("locale") != "en" {
				t.Fatalf("series query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"id":5}`))
		case "/public-profile":
			_, _ = w.Write([]byte(`{"proxyWallet":"0xabc","users":[{"id":"u1","communityMod":true,"creator":false,"mod":false}]}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	ctx := context.Background()

	var sr SearchResults
	if err := client.Search(ctx, &SearchParams{Q: "nba", Presets: []string{"sports"}}, &sr); err != nil {
		t.Fatal(err)
	}
	if len(sr.Profiles) != 1 || sr.Profiles[0].ProfileImageOptimized == nil || sr.Profiles[0].ProfileImageOptimized.ImageURLOptimized != "https://cdn/alice.webp" {
		t.Fatalf("Search profiles = %+v", sr.Profiles)
	}

	var cPage CommentKeysetPage
	if err := client.ListCommentsKeyset(ctx, &CommentKeysetParams{Limit: 5, AfterCursor: "cur1", ParentEntityType: "Event", ParentEntityID: 42}, &cPage); err != nil || cPage.NextCursor != "cur2" || len(cPage.Comments) != 1 || cPage.Comments[0].TradeAsset != "100" {
		t.Fatalf("ListCommentsKeyset = %+v, err=%v", cPage, err)
	}

	clars, err := client.ListMarketClarifications(ctx, &MarketClarificationParams{State: "success", ShowInFrontend: &yes})
	if err != nil || len(clars) != 1 || clars[0].TxTimestamp == nil || clars[0].TxTimestamp.Time().IsZero() {
		t.Fatalf("ListMarketClarifications = %+v, err=%v", clars, err)
	}

	m := Market{Slug: "foo-bar"}
	if err := client.GetMarket(ctx, &m, MarketGetOptions{IncludeTag: &yes, Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	if m.AcceptingOrdersTimestamp.Time().IsZero() || m.OnchainEventID != "0xev" || m.RequestID != "0xreq" || m.ComboStatus != "enabled" || m.TakerDelayMs == nil || int(*m.TakerDelayMs) != 500 || m.FeeSchedule == nil || m.FeeSchedule.RebateRate == nil || *m.FeeSchedule.RebateRate != 0.2 {
		t.Fatalf("GetMarket = %+v", m)
	}

	ev := Event{ID: 88}
	if err := client.GetEvent(ctx, &ev, EventGetOptions{IncludeChat: &yes, IncludeTemplate: &yes, IncludeBestLines: &yes, Locale: "es"}); err != nil {
		t.Fatal(err)
	}
	if string(ev.CreatedBy) != "user-uuid" || string(ev.UpdatedBy) != "mod-uuid" || ev.Version != "v2" {
		t.Fatalf("GetEvent = %+v", ev)
	}

	if _, err := client.GetMarkets(ctx, &MarketFilterParams{
		Slugs:            []string{"s1"},
		Slug:             "s2",
		ClosedAny:        true,
		Version:          []string{"v2"},
		PositionIDs:      []string{"100"},
		RequestIDs:       []string{"0xreq"},
		OnchainEventIDs:  []string{"0xev"},
		ResolutionStatus: "active",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.GetEvents(ctx, &EventFilterParams{
		Slugs:     []string{"e1"},
		Slug:      "e2",
		ClosedAny: true,
		Ended:     &yes,
		Version:   []string{"v2"},
	}); err != nil {
		t.Fatal(err)
	}

	tag := Tag{Slug: "crypto"}
	if err := client.GetTag(ctx, &tag, TagGetOptions{IncludeTemplate: &yes, Locale: "en"}); err != nil {
		t.Fatal(err)
	}

	series := Series{ID: 5}
	if err := client.GetSeries(ctx, &series, SeriesGetOptions{IncludeChat: &yes, Locale: "en"}); err != nil {
		t.Fatal(err)
	}

	pp := PublicProfile{Address: "0xabc"}
	if err := client.GetPublicProfile(ctx, &pp); err != nil || len(pp.Users) != 1 || !pp.Users[0].CommunityMod {
		t.Fatalf("GetPublicProfile = %+v, err=%v", pp, err)
	}

	// Wave 4 guards: empty slug, non-positive IDs, whitespace-only Search, Reward.Raw, object profileImageOptimized
	if err := client.Search(ctx, &SearchParams{Q: "   "}, &SearchResults{}); err == nil {
		t.Fatal("expected error for whitespace-only Search Q")
	}
	if _, err := client.GetRelatedTagRelationships(ctx, 0, &RelatedTagParams{}); err == nil {
		t.Fatal("expected error for id <= 0 on GetRelatedTagRelationships")
	}
	if _, err := client.GetRelatedTagRelationshipsBySlug(ctx, "  ", &RelatedTagParams{}); err == nil {
		t.Fatal("expected error for empty slug on GetRelatedTagRelationshipsBySlug")
	}
	if _, err := client.GetRelatedTags(ctx, -1, &RelatedTagParams{}); err == nil {
		t.Fatal("expected error for id <= 0 on GetRelatedTags")
	}
	if _, err := client.GetRelatedTagsBySlug(ctx, "", &RelatedTagParams{}); err == nil {
		t.Fatal("expected error for empty slug on GetRelatedTagsBySlug")
	}
	if _, err := client.GetComment(ctx, 0); err == nil {
		t.Fatal("expected error for id <= 0 on GetComment")
	}
	var rew Reward
	if err := json.Unmarshal([]byte(`{"id":7,"ratePerDay":12.5}`), &rew); err != nil || len(rew.Raw) == 0 || rew.ID != 7 {
		t.Fatalf("Reward.UnmarshalJSON failed: %+v, err=%v", rew, err)
	}
	objPP := PublicProfile{Address: "0xkeep"}
	if err := json.Unmarshal([]byte(`{"name":"bob","profileImageOptimized":{"id":"1","imageUrlOptimized":"https://cdn/opt.png"}}`), &objPP); err != nil {
		t.Fatalf("PublicProfile object image unmarshal failed: %v", err)
	}
	if objPP.Address != "0xkeep" || objPP.ProfileImageOptimized != "https://cdn/opt.png" || objPP.ProfileImageOptimizedObj == nil {
		t.Fatalf("unexpected PublicProfile object image: %+v", objPP)
	}

	// Event.Sport decodes both string and SportsMetadata object without failing
	var evStr, evObj Event
	if err := json.Unmarshal([]byte(`{"id":1,"sport":"nba"}`), &evStr); err != nil || evStr.Sport != "nba" || evStr.SportObj != nil {
		t.Fatalf("Event string sport = %+v, err=%v", evStr, err)
	}
	if err := json.Unmarshal([]byte(`{"id":2,"sport":{"id":10,"sport":"nba","ordering":"away"}}`), &evObj); err != nil || evObj.Sport != "nba" || evObj.SportObj == nil || evObj.SportObj.Ordering != "away" {
		t.Fatalf("Event object sport = %+v, err=%v", evObj, err)
	}

	// Wave 4.1 standardized Get* identifier guards (id <= 0 and whitespace slugs/addresses)
	if err := client.GetMarket(ctx, &Market{ID: -1}); err == nil {
		t.Fatal("expected error for negative ID on GetMarket")
	}
	if err := client.GetMarketBySlug(ctx, &Market{Slug: "   "}); err == nil {
		t.Fatal("expected error for whitespace slug on GetMarketBySlug")
	}
	if _, err := client.GetMarketTags(ctx, -5); err == nil {
		t.Fatal("expected error for negative ID on GetMarketTags")
	}
	if err := client.GetEvent(ctx, &Event{ID: -2}); err == nil {
		t.Fatal("expected error for negative ID on GetEvent")
	}
	if err := client.GetEventBySlug(ctx, &Event{Slug: "   "}); err == nil {
		t.Fatal("expected error for whitespace slug on GetEventBySlug")
	}
	if _, err := client.GetEventTags(ctx, -3); err == nil {
		t.Fatal("expected error for negative ID on GetEventTags")
	}
	if err := client.GetSeries(ctx, &Series{ID: -4}); err == nil {
		t.Fatal("expected error for negative ID on GetSeries")
	}
	if err := client.GetTag(ctx, &Tag{ID: -5}); err == nil {
		t.Fatal("expected error for negative ID on GetTag")
	}
	if err := client.GetTagBySlug(ctx, &Tag{Slug: "   "}); err == nil {
		t.Fatal("expected error for whitespace slug on GetTagBySlug")
	}
	if _, err := client.GetCommentsByUserAddress(ctx, "   "); err == nil {
		t.Fatal("expected error for whitespace address on GetCommentsByUserAddress")
	}
	if err := client.GetPublicProfile(ctx, &PublicProfile{Address: "   "}); err == nil {
		t.Fatal("expected error for whitespace address on GetPublicProfile")
	}
}

func TestWave6GammaDirectionalMetadata(t *testing.T) {
	var ev Event
	raw := `{"id":570555,"version":"v2","moduleType":"directional","markets":[{"id":1,"instrumentKind":"threshold","instrumentIndex":1},{"id":2,"instrumentKind":"bucket","instrumentIndex":0},{"id":3,"instrumentKind":"void"}]}`
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatalf("unmarshal directional Event: %v", err)
	}
	if ev.ModuleType != "directional" {
		t.Fatalf("Event.ModuleType = %q, want directional", ev.ModuleType)
	}
	if len(ev.Markets) != 3 {
		t.Fatalf("len(Markets) = %d, want 3", len(ev.Markets))
	}
	inst0 := ev.Markets[0].Instrument()
	if inst0 == nil || inst0.Kind != MarketInstrumentKindThreshold || inst0.Index != 1 {
		t.Fatalf("Markets[0].Instrument() = %+v, want threshold/1", inst0)
	}
	inst1 := ev.Markets[1].Instrument()
	if inst1 == nil || inst1.Kind != MarketInstrumentKindBucket || inst1.Index != 0 {
		t.Fatalf("Markets[1].Instrument() = %+v, want bucket/0", inst1)
	}
	if inst2 := ev.Markets[2].Instrument(); inst2 != nil {
		t.Fatalf("Markets[2].Instrument() = %+v, want nil when instrumentIndex is missing", inst2)
	}
}

func TestGammaUnmarshalReuseClearsStaleFieldsAndNilOutGuards(t *testing.T) {
	// Reusing Market / Event / PublicProfile across unmarshals clears stale fields.
	var m Market
	if err := json.Unmarshal([]byte(`{"id":1,"question":"old","version":"v2","resolutionStatus":"resolved"}`), &m); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"id":2,"question":"new"}`), &m); err != nil {
		t.Fatal(err)
	}
	if int(m.ID) != 2 || m.Question != "new" || m.Version != "" || m.ResolutionStatus != "" {
		t.Fatalf("stale Market fields retained on reuse: %+v", m)
	}

	var ev Event
	if err := json.Unmarshal([]byte(`{"id":1,"sport":{"id":10,"sport":"nba","ordering":"away"}}`), &ev); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"id":2,"sport":"nfl"}`), &ev); err != nil {
		t.Fatal(err)
	}
	if int(ev.ID) != 2 || ev.Sport != "nfl" || ev.SportObj != nil {
		t.Fatalf("stale Event.SportObj retained on reuse: %+v", ev)
	}

	var pp PublicProfile
	if err := json.Unmarshal([]byte(`{"name":"alice","bio":"old","profileImageOptimized":{"id":"1","imageUrlOptimized":"https://cdn/old.png"}}`), &pp); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"name":"bob","profileImageOptimized":"https://cdn/new.png"}`), &pp); err != nil {
		t.Fatal(err)
	}
	if pp.Name != "bob" || pp.Bio != "" || pp.ProfileImageOptimized != "https://cdn/new.png" || pp.ProfileImageOptimizedObj != nil {
		t.Fatalf("stale PublicProfile fields retained on reuse: %+v", pp)
	}

	client := New(Config{Host: "http://127.0.0.1:1"})
	ctx := context.Background()
	if err := client.GetMarket(ctx, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetMarket(nil) = %v, want ErrNilOutput", err)
	}
	if err := client.ListEventsKeyset(ctx, nil, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("ListEventsKeyset(nil out) = %v, want ErrNilOutput", err)
	}
	if err := client.Search(ctx, &SearchParams{Q: "btc"}, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("Search(nil out) = %v, want ErrNilOutput", err)
	}
}

func TestNullableMarketFeeType(t *testing.T) {
	for _, raw := range []string{`""`, `null`} {
		var m Market
		if err := json.Unmarshal([]byte(`{"feeType":`+raw+`}`), &m); err != nil || (m.FeeType == nil) != (raw == "null") {
			t.Fatal(raw, m.FeeType, err)
		}
	}
}
