package perps

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccountHistoryPaging(t *testing.T) {
	const cursor = "opaque+/same=millisecond"
	mux := http.NewServeMux()
	for _, route := range []string{"/v1/account/fills", "/v1/info/fills", "/v1/info/position-fills"} {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("sort") != "asc" || q.Get("instrument_id") != "0" {
				t.Errorf("filters = %s", r.URL.RawQuery)
			}
			if route == "/v1/account/fills" {
				if q.Has("address") || r.Header.Get(secretHeader) != "fixture" {
					t.Error("private fill request is missing authentication or has an address filter")
				}
			} else if q.Get("address") != testOwner || r.Header.Get(secretHeader) != "" {
				t.Error("public fill request must use an address without authentication")
			}
			switch q.Get("cursor") {
			case "":
				fmt.Fprintf(w, `{"data":[{"trade_id":9007199254740993,"timestamp":100}],"more":true,"cursor":%q}`, cursor)
			case cursor:
				fmt.Fprint(w, `{"data":[{"trade_id":9007199254740994,"timestamp":100}],"more":false}`)
			default:
				t.Errorf("unexpected cursor = %q", q.Get("cursor"))
			}
		})
	}
	mux.HandleFunc("GET /v1/account/backstops", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "":
			fmt.Fprint(w, `{"data":[{"id":89,"instrument_id":null}],"more":true}`)
		case "89":
			fmt.Fprint(w, `{"data":[],"more":false,"coverage":{"notes":["pending history schema"]}}`)
		default:
			t.Errorf("backstop query = %s", r.URL.RawQuery)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{Host: srv.URL, Credentials: &Credentials{Proxy: testProxy, Secret: "fixture"}})
	ctx := t.Context()
	var instrument InstrumentID
	for _, list := range []func(string, *FillsPage) error{
		func(cursor string, out *FillsPage) error {
			return c.GetFills(ctx, &FillsParams{InstrumentID: &instrument, Sort: SortAscending, Cursor: cursor}, out)
		},
		func(cursor string, out *FillsPage) error {
			return c.GetPublicFills(ctx, testOwner, &FillsParams{InstrumentID: &instrument, Sort: SortAscending, Cursor: cursor}, out)
		},
		func(cursor string, out *FillsPage) error {
			return c.GetPositionFills(ctx, &PositionFillsParams{Address: testOwner, Sort: SortAscending, Cursor: cursor}, out)
		},
	} {
		var page FillsPage
		if err := list("", &page); err != nil || !page.More || page.Cursor != cursor ||
			len(page.Data) != 1 || page.Data[0].TradeID != 9007199254740993 {
			t.Fatalf("first page = %+v, %v", page, err)
		}
		if err := list(page.Cursor, &page); err != nil || page.More || page.Cursor != "" ||
			len(page.Data) != 1 || page.Data[0].TradeID != 9007199254740994 {
			t.Fatalf("second page = %+v, %v", page, err)
		}
	}
	var backstops BackstopsPage
	if err := c.GetBackstops(ctx, nil, &backstops); err != nil || backstops.Cursor != "89" ||
		len(backstops.Data) != 1 || backstops.Data[0].InstrumentID != nil {
		t.Fatalf("first backstops page = %+v, %v", backstops, err)
	}
	if err := c.GetBackstops(ctx, &BackstopsParams{Cursor: backstops.Cursor}, &backstops); err != nil ||
		backstops.Coverage == nil || len(backstops.Coverage.Notes) != 1 || backstops.Cursor != "" {
		t.Fatalf("covered page = %+v, %v", backstops, err)
	}
}

func TestFillsMissingCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "":
			fmt.Fprint(w, `{"data":[{"trade_id":9007199254740993}],"more":true}`)
		case "9007199254740993":
			if r.URL.Path != "/v1/account/fills" && (r.URL.Path != "/v1/info/fills" || r.URL.Query().Has("instrument_id")) {
				t.Errorf("legacy cursor sent to %s", r.URL)
			}
			fmt.Fprint(w, `{"data":[],"more":false}`)
		default:
			t.Errorf("unexpected cursor in %s", r.URL)
		}
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL, Credentials: &Credentials{Proxy: testProxy, Secret: "fixture"}})
	ctx := t.Context()
	instrument := InstrumentID(0)
	for _, tc := range []struct {
		name        string
		list        func(string, *FillsPage) error
		allowLegacy bool
	}{
		{"private filtered", func(cursor string, page *FillsPage) error {
			return c.GetFills(ctx, &FillsParams{InstrumentID: &instrument, Cursor: cursor}, page)
		}, true},
		{"public unfiltered", func(cursor string, page *FillsPage) error {
			return c.GetPublicFills(ctx, testOwner, &FillsParams{Cursor: cursor}, page)
		}, true},
		{"public filtered", func(cursor string, page *FillsPage) error {
			return c.GetPublicFills(ctx, testOwner, &FillsParams{InstrumentID: &instrument, Cursor: cursor}, page)
		}, false},
		{"public position cycle", func(cursor string, page *FillsPage) error {
			return c.GetPositionFills(ctx, &PositionFillsParams{Address: testOwner, Cursor: cursor}, page)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := FillsPage{Cursor: "prior"}
			err := tc.list("", &page)
			if !tc.allowLegacy {
				if !errors.Is(err, ErrMissingFillsCursor) || page.Cursor != "prior" || page.Data != nil || page.More {
					t.Fatalf("expected missing cursor error and original page, got %+v, %v", page, err)
				}
				return
			}
			if err != nil || !page.More || page.Cursor != "9007199254740993" {
				t.Fatalf("expected legacy cursor, got %+v, %v", page, err)
			}
			if err := tc.list(page.Cursor, &page); err != nil || page.More || page.Cursor != "" {
				t.Fatalf("expected final page, got %+v, %v", page, err)
			}
		})
	}
}

func TestGetOrdersPage(t *testing.T) {
	const cursor = "opaque+/same=millisecond"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/v1/account/orders" ||
			q.Get("instrument_id") != "0" || q.Get("start_timestamp") != "100" {
			t.Errorf("unexpected orders request %s %s", r.Method, r.URL)
		}
		if r.Header.Get(proxyHeader) != testProxy || r.Header.Get(secretHeader) != stage4Secret {
			t.Error("order history request is missing credentials")
		}
		switch q.Get("cursor") {
		case "":
			w.Header().Set("X-Next-Cursor", cursor)
			fmt.Fprint(w, `[{"order_id":9007199254740993}]`)
		case cursor:
			fmt.Fprint(w, `[{"order_id":9007199254740994}]`)
		case "rejected cursor":
			w.Header().Set("X-Next-Cursor", "discarded")
			http.Error(w, "bad cursor", http.StatusBadRequest)
		default:
			t.Errorf("unexpected order cursor %q", q.Get("cursor"))
			http.Error(w, "bad cursor", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	var responseHeaders []string
	client := New(Config{
		Host: server.URL, Credentials: stage4Credentials(),
		OnResponse: func(resp *http.Response) {
			responseHeaders = append(responseHeaders, resp.Header.Get("X-Next-Cursor"))
		},
	})
	start := int64(100)
	filter := &OrdersParams{InstrumentID: new(InstrumentID), StartTimestamp: &start}
	var page OrdersPage
	if err := client.GetOrdersPage(t.Context(), filter, &page); err != nil || page.NextCursor != cursor ||
		len(page.Data) != 1 || page.Data[0].OrderID != 9007199254740993 {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	filter.Cursor = page.NextCursor
	if err := client.GetOrdersPage(t.Context(), filter, &page); err != nil || page.NextCursor != "" ||
		len(page.Data) != 1 || page.Data[0].OrderID != 9007199254740994 {
		t.Fatalf("last page = %+v, %v", page, err)
	}
	filter.Cursor = "rejected cursor"
	if err := client.GetOrdersPage(t.Context(), filter, &page); err == nil || page.NextCursor != "" ||
		len(page.Data) != 1 || page.Data[0].OrderID != 9007199254740994 {
		t.Fatalf("failed page changed output: %+v, %v", page, err)
	}
	if len(responseHeaders) != 3 || responseHeaders[0] != cursor || responseHeaders[1] != "" || responseHeaders[2] != "discarded" {
		t.Fatalf("configured response hook saw %v", responseHeaders)
	}
}

func TestGetOrdersPreservesTrailingStop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/account/orders" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		fmt.Fprint(w, `[
			{"order_id":1,"tpsl":{"kind":"sl","scope":"position","trp":"0","trail_bps":200,"act":"105.0000000000000000000000001","trail_anchor":"0","trail_active":false}},
			{"order_id":2,"tpsl":{"kind":"sl","scope":"position","trp":"99"}}
		]`)
	}))
	defer srv.Close()
	c := New(Config{Host: srv.URL, Credentials: &Credentials{Proxy: testProxy, Secret: "fixture"}})
	orders, err := c.GetOrders(t.Context(), nil)
	if err != nil || len(orders) != 2 {
		t.Fatalf("orders = %+v, %v", orders, err)
	}
	trailing := orders[0].TPSL
	if trailing == nil || trailing.TrailingBPS == nil || *trailing.TrailingBPS != 200 ||
		trailing.ActivationPrice != "105.0000000000000000000000001" || trailing.TrailingAnchor != "0" ||
		trailing.TrailingActive == nil || *trailing.TrailingActive {
		t.Fatalf("trailing order fields = %+v", trailing)
	}
	if fixed := orders[1].TPSL; fixed == nil || fixed.TrailingBPS != nil || fixed.TrailingActive != nil {
		t.Fatalf("fixed stop fields = %+v", fixed)
	}
}

func TestAccountRecoveryAndSnapshots(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/account/notifications", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("since_seq") != "90" || q.Get("cursor") != "previous+page" || q.Get("limit") != "20" {
			t.Errorf("notification query = %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"items":[{"notification":{"id":"stable-id","type":"future_notification","extra":"preserved"},"ts":100,"read_at":null}],"unread":1,"durable_source_seq":95,"has_more":false,"next_cursor":null}`)
	})
	mux.HandleFunc("GET /v1/account/builder-earnings", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("as_of_sequence") != "90" || q.Get("cursor") != "receipt+page" {
			t.Errorf("builder query = %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"data":[{"earning_id":"1:1:0","sequence":90}],"start_timestamp":1,"end_timestamp":500,"as_of_sequence":90,"more":false}`)
	})
	mux.HandleFunc("POST /v1/info/position-snapshots", func(w http.ResponseWriter, r *http.Request) {
		var body positionSnapshotsRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode position snapshot request: %v", err)
			return
		}
		if len(body.HistoryFills) != 1 || body.HistoryFills[0].InstrumentID == nil ||
			*body.HistoryFills[0].InstrumentID != 0 || body.HistoryFills[0].Timestamp == nil ||
			*body.HistoryFills[0].Timestamp != 0 {
			t.Errorf("missing explicit zero fields in request: %+v", body.HistoryFills)
		}
		if r.Header.Get(secretHeader) == "fixture" {
			fmt.Fprint(w, `{"active":[{"instrument_id":0,"status":"ok","snapshot":{"leverage":7,"pnl_percent":"1.23"}}],"history":[],"history_as_of_at":99}`)
		} else {
			fmt.Fprint(w, `{"active":[{"instrument_id":0,"status":"ok","snapshot":{"leverage":null,"pnl_percent":null}}],"history":[],"history_as_of_at":99}`)
		}
	})
	mux.HandleFunc("GET /v1/account/pnl", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("start_timestamp") == "0" {
			fmt.Fprint(w, `{"data":[[100,"-0.000000001"]],"more":true}`)
		} else {
			fmt.Fprint(w, `{"data":[[100,null]],"more":false}`)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{Host: srv.URL, Credentials: &Credentials{Proxy: testProxy, Secret: "fixture"}})
	ctx := t.Context()
	seq := uint64(90)
	var notifications NotificationsPage
	if err := c.GetNotifications(ctx, &NotificationsParams{SinceSequence: &seq, Cursor: "previous+page", Limit: 20}, &notifications); err != nil ||
		notifications.DurableSourceSequence != 95 || len(notifications.Items) != 1 ||
		notifications.Items[0].Notification.ID != "stable-id" || notifications.Items[0].ReadAt != nil {
		t.Fatalf("notifications = %+v, %v", notifications, err)
	}
	var earnings BuilderEarningsPage
	if err := c.GetBuilderEarnings(ctx, &BuilderEarningsParams{AsOfSequence: &seq, Cursor: "receipt+page"}, &earnings); err != nil ||
		earnings.AsOfSequence != 90 || len(earnings.Data) != 1 || earnings.Data[0].EarningID != "1:1:0" {
		t.Fatalf("builder earnings = %+v, %v", earnings, err)
	}
	var snapshots PositionSnapshots
	params := PositionSnapshotsParams{
		Address: testOwner, ActiveInstrumentIDs: []InstrumentID{0},
		HistoryFills: []PositionSnapshotFill{{TradeID: "1"}}, Authenticated: true,
	}
	if err := c.GetPositionSnapshots(ctx, &params, &snapshots); err != nil ||
		len(snapshots.Active) != 1 || snapshots.Active[0].Snapshot == nil || snapshots.Active[0].Snapshot.Leverage == nil {
		t.Fatalf("owner snapshots = %+v, %v", snapshots, err)
	}
	params.Authenticated = false
	if err := c.GetPositionSnapshots(ctx, &params, &snapshots); err != nil ||
		len(snapshots.Active) != 1 || snapshots.Active[0].Snapshot == nil ||
		snapshots.Active[0].Snapshot.Leverage != nil || snapshots.Active[0].Snapshot.PnLPercent != nil {
		t.Fatalf("public snapshots = %+v, %v", snapshots, err)
	}
	var pnl HistoryPage[AccountSeriesPoint]
	if err := c.GetAccountPnL(ctx, &AccountSeriesParams{Interval: Kline1h}, &pnl); err != nil ||
		len(pnl.Data) != 1 || pnl.Data[0].Value != "-0.000000001" || !pnl.More {
		t.Fatalf("PnL = %+v, %v", pnl, err)
	}
	if err := c.GetAccountPnL(ctx, &AccountSeriesParams{Interval: Kline1h, StartTimestamp: 100}, &pnl); err == nil ||
		len(pnl.Data) != 1 || pnl.Data[0].Value != "-0.000000001" || !pnl.More {
		t.Fatalf("failed decode changed PnL: %+v, %v", pnl, err)
	}
}
