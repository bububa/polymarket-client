package perps

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const fillFields = `"order_id":0,"instrument_id":0,"side":"long","price":"1","quantity":"1","timestamp":100`
const backstopFields = `"cross":true,"asset":"pUSD","transferred":"0","cash_before":"0","cash_after":"0","sequence":0`

func TestAccountConfigRequiresCompleteMatchingRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
		count      int
	}{
		{name: "missing instrument", body: `[{"leverage":3,"cross":false}]`},
		{name: "missing leverage", body: `[{"instrument_id":0,"cross":false}]`},
		{name: "null margin mode", body: `[{"instrument_id":0,"leverage":3,"cross":null}]`},
		{name: "other instrument after valid row", body: `[{"instrument_id":0,"leverage":3,"cross":false},{"instrument_id":1,"leverage":3,"cross":false}]`},
		{name: "empty", body: `[]`, valid: true},
		{name: "explicit zero ID and false mode", body: `[{"instrument_id":0,"leverage":3,"cross":false}]`, valid: true, count: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/config", true, "instrument_id=0")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			rows, err := c.GetAccountConfig(t.Context(), &InstrumentFilter{InstrumentID: new(InstrumentID)})
			if !tc.valid {
				if err == nil || rows != nil {
					t.Fatalf("invalid config = %+v, %v", rows, err)
				}
				return
			}
			if err != nil || rows == nil || len(rows) != tc.count {
				t.Fatalf("valid config = %+v, %v", rows, err)
			}
			if tc.count == 1 && rows[0] != (AccountConfig{InstrumentID: 0, Leverage: 3, Cross: false}) {
				t.Fatalf("decoded config = %+v", rows[0])
			}
		})
	}
}

func TestAccountLimitsRequiresCompleteResponse(t *testing.T) {
	t.Parallel()
	const complete = `{"actions_per_minute":0,"actions_per_minute_limit":0,"actions_burst":0,"actions_burst_limit":0,
		"open_orders":0,"open_orders_limit":0,"reset":0,"messages_per_minute":0}`
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{name: "empty object", body: `{}`},
		{name: "null reset", body: strings.Replace(complete, `"reset":0`, `"reset":null`, 1)},
		{name: "invalid type", body: strings.Replace(complete, `"reset":0`, `"reset":false`, 1)},
		{name: "explicit zeros", body: complete, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/limits", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := AccountLimits{OpenOrders: 5}
			out := prior
			err := c.GetAccountLimits(t.Context(), &out)
			if tc.valid {
				if err != nil || out != (AccountLimits{}) {
					t.Fatalf("valid account limits = %+v, %v", out, err)
				}
			} else if err == nil || out != prior {
				t.Fatalf("invalid account limits changed output: %+v, %v", out, err)
			}
		})
	}
}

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
				_, _ = fmt.Fprintf(w, `{"data":[{"trade_id":9007199254740993,`+fillFields+`}],"more":true,"cursor":%q}`, cursor)
			case cursor:
				_, _ = fmt.Fprint(w, `{"data":[{"trade_id":9007199254740994,`+fillFields+`}],"more":false}`)
			default:
				t.Errorf("unexpected cursor = %q", q.Get("cursor"))
			}
		})
	}
	mux.HandleFunc("GET /v1/account/backstops", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "":
			_, _ = fmt.Fprint(w, `{"data":[{"id":89,"instrument_id":null,"timestamp":0,`+backstopFields+`}],"more":true}`)
		case "89":
			_, _ = fmt.Fprint(w, `{"data":[],"more":false,"coverage":{"notes":["pending history schema"]}}`)
		case "missing":
			_, _ = fmt.Fprint(w, `{"data":[],"more":true}`)
		case "90":
			_, _ = fmt.Fprint(w, `{"data":[{"id":90,"instrument_id":null,"timestamp":0,`+backstopFields+`}],"more":true}`)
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
	for _, cursor := range []string{"missing", "90"} {
		page := BackstopsPage{HistoryPage: HistoryPage[AccountBackstop]{Cursor: "prior"}}
		if err := c.GetBackstops(ctx, &BackstopsParams{Cursor: cursor}, &page); err == nil || page.Cursor != "prior" {
			t.Errorf("invalid backstops page for cursor %q: %+v, %v", cursor, page, err)
		}
	}
}

func TestLegacyHistoryCursorRequiresLastID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		row  string
		want string
	}{
		{name: "absent ID", row: `{}`},
		{name: "null ID", row: `{"id":null,"trade_id":null}`},
		{name: "explicit zero ID", row: `{"id":0,"trade_id":0,` + fillFields + `,` + backstopFields + `}`, want: "0"},
		{name: "large ID", row: `{"id":9007199254740993,"trade_id":9007199254740993,` + fillFields + `,` + backstopFields + `}`, want: "9007199254740993"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"data":[%s],"more":true}`, tc.row)
			}))
			defer srv.Close()
			client := New(Config{Host: srv.URL, Credentials: stage4Credentials()})
			ctx := t.Context()
			backstops := BackstopsPage{HistoryPage: HistoryPage[AccountBackstop]{Cursor: "prior"}}
			err := client.GetBackstops(ctx, nil, &backstops)
			if tc.want == "" {
				if err == nil || backstops.Cursor != "prior" {
					t.Errorf("invalid backstops response changed output: %+v, %v", backstops, err)
				}
			} else if err != nil || backstops.Cursor != tc.want || !backstops.More || len(backstops.Data) != 1 {
				t.Errorf("backstops = %+v, %v; want cursor %q", backstops, err, tc.want)
			}
			for _, read := range []func(*FillsPage) error{
				func(out *FillsPage) error { return client.GetFills(ctx, nil, out) },
				func(out *FillsPage) error { return client.GetPublicFills(ctx, testOwner, nil, out) },
			} {
				fills := FillsPage{Cursor: "prior"}
				err := read(&fills)
				if tc.want == "" {
					if !errors.Is(err, ErrMissingFillsCursor) || fills.Cursor != "prior" {
						t.Errorf("invalid fills response changed output: %+v, %v", fills, err)
					}
				} else if err != nil || fills.Cursor != tc.want || !fills.More || len(fills.Data) != 1 {
					t.Errorf("fills = %+v, %v; want cursor %q", fills, err, tc.want)
				}
			}
		})
	}
}

func TestBackstopsRejectIncompleteRecordsBeforeAdvancing(t *testing.T) {
	t.Parallel()
	const validRow = `{"id":89,"instrument_id":null,"timestamp":0,` + backstopFields + `}`
	for _, tc := range []struct{ name, row string }{
		{name: "null before valid cursor row", row: `null`},
		{name: "empty object before valid cursor row", row: `{ }`},
		{name: "missing instrument key", row: `{"id":1,"timestamp":0,` + backstopFields + `}`},
		{name: "missing transfer data", row: `{"id":1,"instrument_id":0,"timestamp":0}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/backstops", true, "cursor=prior")
				return jsonTestResponse(http.StatusOK, `{"data":[`+tc.row+`,`+validRow+`],"more":true}`), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := BackstopsPage{HistoryPage: HistoryPage[AccountBackstop]{
				Data: []AccountBackstop{{ID: 42}}, Cursor: "prior", More: true,
			}}
			out := prior
			if err := c.GetBackstops(t.Context(), &BackstopsParams{Cursor: "prior"}, &out); err == nil ||
				!reflect.DeepEqual(out, prior) {
				t.Fatalf("incomplete backstops page changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestFillsMissingCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "":
			_, _ = fmt.Fprint(w, `{"data":[{"trade_id":9007199254740993,`+fillFields+`}],"more":true}`)
		case "9007199254740993":
			if r.URL.Path != "/v1/account/fills" && (r.URL.Path != "/v1/info/fills" || r.URL.Query().Has("instrument_id")) {
				t.Errorf("legacy cursor sent to %s", r.URL)
			}
			_, _ = fmt.Fprint(w, `{"data":[],"more":false}`)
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

func TestFillsRejectRepeatedCursor(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/info/position-fills", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") != "opaque+" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprint(w, `{"data":[{"trade_id":42,`+fillFields+`}],"more":true,"cursor":"opaque+"}`)
	})
	mux.HandleFunc("/v1/account/fills", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") != "42" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprint(w, `{"data":[{"trade_id":42,`+fillFields+`}],"more":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(Config{Host: srv.URL, Credentials: stage4Credentials()})
	for _, tc := range []struct {
		name string
		read func(*FillsPage) error
	}{
		{name: "opaque position fills", read: func(out *FillsPage) error {
			return c.GetPositionFills(t.Context(), &PositionFillsParams{Address: testOwner, Cursor: "opaque+"}, out)
		}},
		{name: "legacy trade ID fallback", read: func(out *FillsPage) error {
			return c.GetFills(t.Context(), &FillsParams{Cursor: "42"}, out)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := FillsPage{Cursor: "prior", Data: []AccountFill{{TradeID: 1}}}
			if err := tc.read(&out); !errors.Is(err, ErrMissingFillsCursor) ||
				out.Cursor != "prior" || out.More || len(out.Data) != 1 || out.Data[0].TradeID != 1 {
				t.Fatalf("repeated cursor changed output or did not fail: %+v, %v", out, err)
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
			_, _ = fmt.Fprint(w, `[{"order_id":9007199254740993,"instrument_id":0,"status":"open"}]`)
		case cursor:
			_, _ = fmt.Fprint(w, `[{"order_id":9007199254740994,"instrument_id":0,"status":"filled"}]`)
		case "rejected cursor":
			w.Header().Set("X-Next-Cursor", "discarded")
			http.Error(w, "bad cursor", http.StatusBadRequest)
		case "repeated cursor":
			w.Header().Set("X-Next-Cursor", "repeated cursor")
			_, _ = fmt.Fprint(w, `[{"order_id":9007199254740995,"instrument_id":0,"status":"open"}]`)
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
	for _, cursor := range []string{"rejected cursor", "repeated cursor"} {
		filter.Cursor = cursor
		if err := client.GetOrdersPage(t.Context(), filter, &page); err == nil || page.NextCursor != "" ||
			len(page.Data) != 1 || page.Data[0].OrderID != 9007199254740994 {
			t.Errorf("failed page for cursor %q: %+v, %v", cursor, page, err)
		}
	}
	if len(responseHeaders) != 4 || responseHeaders[0] != cursor || responseHeaders[1] != "" ||
		responseHeaders[2] != "discarded" || responseHeaders[3] != "repeated cursor" {
		t.Fatalf("configured response hook saw %v", responseHeaders)
	}
}

func TestOrderAndFillReadsRejectIncompleteRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, orders, fills string
		valid               bool
	}{
		{name: "null records", orders: `[null]`, fills: `[null]`},
		{name: "empty records", orders: `[{}]`, fills: `[{}]`},
		{name: "missing identities", orders: `[{"instrument_id":0,"status":"open"}]`,
			fills: `[{` + fillFields + `}]`},
		{name: "explicit zero IDs", orders: `[{"order_id":0,"instrument_id":0,"status":"open"}]`,
			fills: `[{"trade_id":0,` + fillFields + `}]`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/v1/account/open-orders":
					return jsonTestResponse(http.StatusOK, tc.orders), nil
				case "/v1/account/orders":
					resp := jsonTestResponse(http.StatusOK, tc.orders)
					resp.Header = http.Header{"X-Next-Cursor": {"next"}}
					return resp, nil
				case "/v1/account/fills":
					return jsonTestResponse(http.StatusOK, `{"data":`+tc.fills+`,"more":true,"cursor":"next"}`), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL)
					return nil, nil
				}
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			ctx := t.Context()
			open, openErr := client.GetOpenOrders(ctx, nil)
			orders := OrdersPage{Data: []Order{{OrderID: 7}}, NextCursor: "prior"}
			orderErr := client.GetOrdersPage(ctx, nil, &orders)
			fills := FillsPage{Data: []AccountFill{{TradeID: 7}}, Cursor: "prior"}
			fillErr := client.GetFills(ctx, nil, &fills)
			if !tc.valid {
				if openErr == nil || open != nil || orderErr == nil || orders.NextCursor != "prior" ||
					len(orders.Data) != 1 || orders.Data[0].OrderID != 7 ||
					fillErr == nil || fills.Cursor != "prior" || len(fills.Data) != 1 || fills.Data[0].TradeID != 7 {
					t.Fatalf("incomplete records: open = %+v (%v), orders = %+v (%v), fills = %+v (%v)",
						open, openErr, orders, orderErr, fills, fillErr)
				}
				return
			}
			if openErr != nil || len(open) != 1 || open[0].OrderID != 0 ||
				orderErr != nil || orders.NextCursor != "next" || len(orders.Data) != 1 || orders.Data[0].OrderID != 0 ||
				fillErr != nil || fills.Cursor != "next" || len(fills.Data) != 1 || fills.Data[0].TradeID != 0 {
				t.Fatalf("valid records: open = %+v (%v), orders = %+v (%v), fills = %+v (%v)",
					open, openErr, orders, orderErr, fills, fillErr)
			}
		})
	}
}

func TestOrdersRejectRowsOutsideRequestedFilters(t *testing.T) {
	t.Parallel()
	const largeOrderID = uint64(9007199254740993)
	id, instrument := largeOrderID, InstrumentID(0)
	for _, tc := range []struct {
		name, orderID, instrumentID, clientOrderID string
		valid                                      bool
	}{
		{name: "wrong order", orderID: "9007199254740992", instrumentID: "0", clientOrderID: testClientOrderID},
		{name: "wrong instrument", orderID: "9007199254740993", instrumentID: "1", clientOrderID: testClientOrderID},
		{name: "wrong client order", orderID: "9007199254740993", instrumentID: "0", clientOrderID: "00000000000000000000000000000000"},
		{name: "matching", orderID: "9007199254740993", instrumentID: "0", clientOrderID: testClientOrderID, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/v1/account/orders" {
					checkStage4Request(t, r, http.MethodGet, r.URL.Path, true, "client_order_id="+testClientOrderID+
						"&cursor=prior&instrument_id=0&order_id=9007199254740993")
				}
				body := fmt.Sprintf(`[{"order_id":%s,"instrument_id":%s,"status":"open","client_order_id":%q}]`,
					tc.orderID, tc.instrumentID, tc.clientOrderID)
				resp := jsonTestResponse(http.StatusOK, body)
				resp.Header = http.Header{"X-Next-Cursor": {"next"}}
				return resp, nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			params := &OrdersParams{OrderID: &id, ClientOrderID: testClientOrderID, InstrumentID: &instrument, Cursor: "prior"}
			prior := OrdersPage{Data: []Order{{OrderID: 42}}, NextCursor: "prior"}
			out := prior
			err := client.GetOrdersPage(t.Context(), params, &out)
			if tc.valid {
				if err != nil || out.NextCursor != "next" || len(out.Data) != 1 || out.Data[0].OrderID != largeOrderID {
					t.Fatalf("matching orders page = %+v, %v", out, err)
				}
			} else if err == nil || !reflect.DeepEqual(prior, out) {
				t.Fatalf("mismatched orders page changed output: %+v, %v", out, err)
			}
			if tc.instrumentID != "0" {
				orders, err := client.GetOpenOrders(t.Context(), &InstrumentFilter{InstrumentID: &instrument})
				if err == nil || orders != nil {
					t.Fatalf("mismatched open orders = %+v, %v", orders, err)
				}
			}
		})
	}
}

func TestFillReadsRejectRowsForAnotherInstrument(t *testing.T) {
	t.Parallel()
	const fillForOtherInstrument = `{"trade_id":1,"order_id":0,"instrument_id":1,"side":"long","price":"1","quantity":"1","timestamp":100}`
	tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("instrument_id") != "0" {
			t.Errorf("missing explicit zero instrument filter: %s", r.URL)
		}
		body := `{"data":[{"trade_id":0,` + fillFields + `},` + fillForOtherInstrument + `],"more":true,"cursor":"next"}`
		return jsonTestResponse(http.StatusOK, body), nil
	})
	client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
	instrument := InstrumentID(0)
	params := &FillsParams{InstrumentID: &instrument, Cursor: "prior"}
	for _, tc := range []struct {
		name string
		read func(*FillsPage) error
	}{
		{"private", func(out *FillsPage) error { return client.GetFills(t.Context(), params, out) }},
		{"public", func(out *FillsPage) error { return client.GetPublicFills(t.Context(), testOwner, params, out) }},
		{"public position", func(out *FillsPage) error {
			return client.GetPositionFills(t.Context(), &PositionFillsParams{
				Address: testOwner, InstrumentID: instrument, Cursor: "prior",
			}, out)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAccountHistoryPage(t, tc.name, false, AccountFill{TradeID: 42}, tc.read)
		})
	}
}

func TestGetBalancesRequiresCompleteRecords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
		count      int
	}{
		{name: "null row", body: `[null]`},
		{name: "incomplete row", body: `[{"asset":"pUSD","balance":"0"}]`},
		{name: "zero balance", body: `[{"asset":"pUSD","balance":"0","value":"0"}]`, valid: true, count: 1},
		{name: "empty balances", body: `[]`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/balances", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			balances, err := client.GetBalances(t.Context())
			if tc.valid {
				if err != nil || balances == nil || len(balances) != tc.count ||
					(tc.count == 1 && balances[0] != (Balance{Asset: "pUSD", Balance: "0", Value: "0"})) {
					t.Fatalf("valid balances = %+v, %v", balances, err)
				}
			} else if err == nil || balances != nil {
				t.Fatalf("invalid balances = %+v, %v", balances, err)
			}
		})
	}
}

func TestAutoCancelReadDistinguishesMissingAndDisarmed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{name: "empty", body: `{}`},
		{name: "null deadline", body: `{"deadline":null,"triggered":0,"daily_limit":10,"next_reset":0}`},
		{name: "missing limit", body: `{"deadline":0,"triggered":0,"next_reset":0}`},
		{name: "disarmed", body: `{"deadline":0,"triggered":0,"daily_limit":10,"next_reset":0}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/auto-cancel", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := AutoCancelStatus{Deadline: 1000, Triggered: 4, DailyLimit: 11, NextReset: 2000}
			out := prior
			err := client.GetAutoCancelStatus(t.Context(), &out)
			if tc.valid {
				if err != nil || out != (AutoCancelStatus{DailyLimit: 10}) {
					t.Fatalf("disarmed status = %+v, %v", out, err)
				}
			} else if err == nil || out != prior {
				t.Fatalf("invalid status changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestGetOrdersPreservesTrailingStop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/account/orders" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `[
			{"order_id":1,"instrument_id":0,"status":"armed","tpsl":{"kind":"sl","scope":"position","trp":"0","trail_bps":200,"act":"105.0000000000000000000000001","trail_anchor":"0","trail_active":false}},
			{"order_id":2,"instrument_id":0,"status":"armed","tpsl":{"kind":"sl","scope":"position","trp":"99"}}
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

func TestAccountPagesRequireAdvancingCursor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		cursor      string
		tradeHeader string
		want        string
	}{
		{name: "missing cursor"},
		{name: "null cursor", cursor: `null`},
		{name: "empty cursor", cursor: `""`},
		{name: "repeated body cursor", cursor: `"prior+"`},
		{name: "repeated header cursor", cursor: `"prior+"`, tradeHeader: "prior+"},
		{name: "advancing body cursor", cursor: `"next+"`, want: "next+"},
		{name: "advancing header cursor", cursor: `"next+"`, tradeHeader: "next+", want: "next+"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body string
				switch r.URL.Path {
				case "/v1/account/notifications":
					body = `{"items":[],"unread":0,"has_more":true,"durable_source_seq":123`
					if tc.cursor != "" {
						body += `,"next_cursor":` + tc.cursor
					}
				case "/v1/account/builder-earnings":
					body = `{"data":[],"more":true,"start_timestamp":1,"end_timestamp":500,"as_of_sequence":123`
					if tc.cursor != "" {
						body += `,"cursor":` + tc.cursor
					}
				case "/v1/account/referral/children", "/v1/account/trade-history":
					body = `{"data":[],"more":true`
					if r.URL.Path == "/v1/account/trade-history" && tc.tradeHeader != "" {
						w.Header().Set("X-Next-Cursor", tc.tradeHeader)
					} else if tc.cursor != "" {
						body += `,"cursor":` + tc.cursor
					}
				default:
					t.Errorf("unexpected request: %s", r.URL)
					return
				}
				checkStage4Request(t, r, http.MethodGet, r.URL.Path, true, "cursor=prior%2B")
				_, _ = fmt.Fprint(w, body+"}")
			}))
			defer srv.Close()
			c := New(Config{Host: srv.URL, Credentials: stage4Credentials()})
			notifications := NotificationsPage{DurableSourceSequence: 99}
			err := c.GetNotifications(t.Context(), &NotificationsParams{Cursor: "prior+"}, &notifications)
			if tc.want == "" {
				if err == nil || notifications.DurableSourceSequence != 99 {
					t.Errorf("invalid notifications page changed output: %+v, %v", notifications, err)
				}
			} else if err != nil || notifications.NextCursor == nil || *notifications.NextCursor != tc.want {
				t.Errorf("valid notifications page = %+v, %v", notifications, err)
			}
			earnings := BuilderEarningsPage{AsOfSequence: 99}
			err = c.GetBuilderEarnings(t.Context(), &BuilderEarningsParams{Cursor: "prior+"}, &earnings)
			if tc.want == "" {
				if err == nil || earnings.AsOfSequence != 99 {
					t.Errorf("invalid builder earnings page changed output: %+v, %v", earnings, err)
				}
			} else if err != nil || earnings.Cursor != tc.want {
				t.Errorf("valid builder earnings page = %+v, %v", earnings, err)
			}
			children := HistoryPage[ReferralChild]{Cursor: "prior"}
			err = c.GetReferralChildren(t.Context(), "prior+", &children)
			if tc.want == "" {
				if err == nil || children.Cursor != "prior" {
					t.Errorf("invalid referral children page: %+v, %v", children, err)
				}
			} else if err != nil || children.Cursor != tc.want {
				t.Errorf("valid referral children page = %+v, %v", children, err)
			}
			trades := HistoryPage[json.RawMessage]{Cursor: "prior"}
			err = c.GetTradeHistory(t.Context(), &FillsParams{Cursor: "prior+"}, &trades)
			if tc.want == "" {
				if err == nil || trades.Cursor != "prior" {
					t.Errorf("invalid trade history page: %+v, %v", trades, err)
				}
			} else if err != nil || trades.Cursor != tc.want {
				t.Errorf("valid trade history page = %+v, %v", trades, err)
			}
		})
	}
}

func TestTradeHistoryRejectsMalformedRowsBeforeAdvancing(t *testing.T) {
	t.Parallel()
	const adjustment = `{"type":"stock_split","position_delta":"7","future_field":null}`
	for _, tc := range []struct {
		name, rows string
		valid      bool
	}{
		{name: "null after a valid adjustment", rows: `[` + adjustment + `,null]`},
		{name: "scalar row", rows: `[42]`},
		{name: "empty object", rows: `[{}]`},
		{name: "valid adjustment", rows: `[` + adjustment + `]`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/trade-history", true, "cursor=prior")
				resp := jsonTestResponse(http.StatusOK, `{"data":`+tc.rows+`,"more":true}`)
				resp.Header = http.Header{"X-Next-Cursor": {"next"}}
				return resp, nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := HistoryPage[json.RawMessage]{Data: []json.RawMessage{json.RawMessage(`{"type":"prior"}`)}, Cursor: "prior", More: true}
			out := prior
			err := client.GetTradeHistory(t.Context(), &FillsParams{Cursor: "prior"}, &out)
			if tc.valid {
				if err != nil || out.Cursor != "next" || !out.More || len(out.Data) != 1 || string(out.Data[0]) != adjustment {
					t.Fatalf("valid trade history = %+v, %v", out, err)
				}
			} else if err == nil || !reflect.DeepEqual(out, prior) {
				t.Fatalf("invalid trade history changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestAccountRecoveryPagesRequireWatermarks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		notifications string
		earnings      string
		valid         bool
	}{
		{
			name:          "missing page flags",
			notifications: `{"items":[],"unread":0,"durable_source_seq":0,"next_cursor":null}`,
			earnings:      `{"data":[],"start_timestamp":0,"end_timestamp":0,"as_of_sequence":0}`,
		},
		{
			name:          "missing watermarks",
			notifications: `{"items":[],"unread":0,"has_more":false,"next_cursor":null}`,
			earnings:      `{"data":[],"more":false,"start_timestamp":0,"end_timestamp":0}`,
		},
		{
			name:          "null watermarks",
			notifications: `{"items":[],"unread":0,"has_more":false,"durable_source_seq":null,"next_cursor":null}`,
			earnings:      `{"data":[],"more":false,"start_timestamp":0,"end_timestamp":0,"as_of_sequence":null}`,
		},
		{
			name:          "explicit zero and false",
			notifications: `{"items":[],"unread":0,"has_more":false,"durable_source_seq":0,"next_cursor":null}`,
			earnings:      `{"data":[],"more":false,"start_timestamp":0,"end_timestamp":0,"as_of_sequence":0}`,
			valid:         true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /v1/account/notifications", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, tc.notifications)
			})
			mux.HandleFunc("GET /v1/account/builder-earnings", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, tc.earnings)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			c := New(Config{Host: srv.URL, Credentials: stage4Credentials()})

			notifications := NotificationsPage{DurableSourceSequence: 99, HasMore: true}
			notificationErr := c.GetNotifications(t.Context(), nil, &notifications)
			earnings := BuilderEarningsPage{AsOfSequence: 99, More: true, Cursor: "prior"}
			earningsErr := c.GetBuilderEarnings(t.Context(), nil, &earnings)
			if tc.valid {
				if notificationErr != nil || notifications.DurableSourceSequence != 0 || notifications.HasMore ||
					notifications.Items == nil || notifications.NextCursor != nil {
					t.Errorf("valid notifications page = %+v, %v", notifications, notificationErr)
				}
				if earningsErr != nil || earnings.AsOfSequence != 0 || earnings.More || earnings.Data == nil || earnings.Cursor != "" {
					t.Errorf("valid builder earnings page = %+v, %v", earnings, earningsErr)
				}
			} else {
				if notificationErr == nil || notifications.DurableSourceSequence != 99 || !notifications.HasMore || notifications.Items != nil {
					t.Errorf("invalid notifications page changed output: %+v, %v", notifications, notificationErr)
				}
				if earningsErr == nil || earnings.AsOfSequence != 99 || !earnings.More || earnings.Data != nil || earnings.Cursor != "prior" {
					t.Errorf("invalid builder earnings page changed output: %+v, %v", earnings, earningsErr)
				}
			}
		})
	}
}

func TestNotificationPageRequiresUnreadAndCursor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{name: "missing unread", fields: `,"next_cursor":null`},
		{name: "null unread", fields: `,"unread":null,"next_cursor":null`},
		{name: "missing cursor on final page", fields: `,"unread":0`},
		{name: "invalid cursor type", fields: `,"unread":0,"next_cursor":false`},
		{name: "zero unread and explicit null cursor", fields: `,"unread":0,"next_cursor":null`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/notifications", true, "")
				return jsonTestResponse(http.StatusOK, `{"items":[],"has_more":false,"durable_source_seq":8`+tc.fields+`}`), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
			previousCursor := "prior"
			out := NotificationsPage{Unread: 42, NextCursor: &previousCursor}
			err := c.GetNotifications(t.Context(), nil, &out)
			if tc.valid {
				if err != nil || out.Unread != 0 || out.NextCursor != nil || out.DurableSourceSequence != 8 {
					t.Fatalf("valid notifications page = %+v, %v", out, err)
				}
			} else if err == nil || out.Unread != 42 || out.NextCursor != &previousCursor {
				t.Fatalf("invalid notifications page changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestAccountHistoryRequiresPaginationFields(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{name: "missing more", body: `{"data":[]}`},
		{name: "null more", body: `{"data":[],"more":null}`},
		{name: "null data", body: `{"data":null,"more":false}`},
		{name: "explicit final page", body: `{"data":[],"more":false}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := tradeTestTransport(func(_ *http.Request) (*http.Response, error) {
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
			series := &AccountSeriesParams{Interval: Kline1h, StartTimestamp: 1}
			checkAccountHistoryPage(t, "equity", tc.valid, AccountSeriesPoint{Timestamp: 42}, func(out *HistoryPage[AccountSeriesPoint]) error {
				return c.GetAccountEquity(t.Context(), series, out)
			})
			checkAccountHistoryPage(t, "PnL", tc.valid, AccountSeriesPoint{Timestamp: 42}, func(out *HistoryPage[AccountSeriesPoint]) error {
				return c.GetAccountPnL(t.Context(), series, out)
			})
			checkAccountHistoryPage(t, "funding", tc.valid, FundingPayment{ID: 42}, func(out *HistoryPage[FundingPayment]) error {
				return c.GetAccountFunding(t.Context(), nil, out)
			})
			checkAccountHistoryPage(t, "rewards", tc.valid, AccountReward{Date: "prior"}, func(out *HistoryPage[AccountReward]) error {
				return c.GetAccountRewards(t.Context(), nil, out)
			})
			checkAccountHistoryPage(t, "deposits", tc.valid, Deposit{Hash: "prior"}, func(out *HistoryPage[Deposit]) error {
				return c.GetDeposits(t.Context(), nil, out)
			})
			checkAccountHistoryPage(t, "withdrawals", tc.valid, Withdrawal{Hash: "prior"}, func(out *HistoryPage[Withdrawal]) error {
				return c.GetWithdrawals(t.Context(), &TransferHistoryParams{Status: "confirmed"}, out)
			})
		})
	}
}

func checkAccountHistoryPage[T any](t *testing.T, route string, valid bool, prior T, read func(*HistoryPage[T]) error) {
	t.Helper()
	out := HistoryPage[T]{Data: []T{prior}, More: true, Cursor: "prior"}
	err := read(&out)
	if valid {
		if err != nil || out.More || out.Data == nil || len(out.Data) != 0 || out.Cursor != "" {
			t.Errorf("%s valid page = %+v, %v", route, out, err)
		}
	} else if err == nil || !out.More || out.Cursor != "prior" || len(out.Data) != 1 || !reflect.DeepEqual(out.Data[0], prior) {
		t.Errorf("%s invalid page changed output: %+v, %v", route, out, err)
	}
}

func TestFundsHistoryRejectsIncompleteRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, row string }{
		{name: "null", row: `null`},
		{name: "empty object", row: `{}`},
		{name: "no record identity", row: `{"asset":"pUSD","amount":"0","status":"pending"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(_ *http.Request) (*http.Response, error) {
				return jsonTestResponse(http.StatusOK, `{"data":[`+tc.row+`],"more":true,"cursor":"next"}`), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			ctx := t.Context()
			checkAccountHistoryPage(t, "deposits", false, Deposit{Hash: "prior"}, func(out *HistoryPage[Deposit]) error {
				return c.GetDeposits(ctx, nil, out)
			})
			checkAccountHistoryPage(t, "withdrawals", false, Withdrawal{WithdrawalID: 42}, func(out *HistoryPage[Withdrawal]) error {
				return c.GetWithdrawals(ctx, nil, out)
			})
			checkAccountHistoryPage(t, "funding", false, FundingPayment{ID: 42}, func(out *HistoryPage[FundingPayment]) error {
				return c.GetAccountFunding(ctx, nil, out)
			})
		})
	}
}

func TestFundsHistoryPreservesZeroAndPendingWithdrawal(t *testing.T) {
	t.Parallel()
	tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"data":[{"withdraw_id":0,"asset":"pUSD","amount":"0","status":"pending","hash":null}],"more":false}`
		if r.URL.Path == "/v1/account/funding" {
			body = `{"data":[{"id":0,"instrument_id":0,"size":"1","funding_rate":"0","funding_asset":"pUSD","funding":"0","timestamp":0}],"more":false}`
		}
		return jsonTestResponse(http.StatusOK, body), nil
	})
	c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
	var withdrawals HistoryPage[Withdrawal]
	if err := c.GetWithdrawals(t.Context(), nil, &withdrawals); err != nil || len(withdrawals.Data) != 1 ||
		withdrawals.Data[0].WithdrawalID != 0 || withdrawals.Data[0].Status != "pending" {
		t.Fatalf("pending withdrawal = %+v, %v", withdrawals, err)
	}
	var funding HistoryPage[FundingPayment]
	if err := c.GetAccountFunding(t.Context(), nil, &funding); err != nil || len(funding.Data) != 1 || funding.Data[0].ID != 0 {
		t.Fatalf("funding = %+v, %v", funding, err)
	}
}

func TestGetPortfolioRejectsIncompleteSnapshot(t *testing.T) {
	t.Parallel()
	const snapshot = `{"positions":[],"margin":{"total_account_value":"0","available_order_margin":"0",
		"total_initial_margin":"0","total_maintenance_margin":"0","total_position_value":"0"},
		"withdrawable":"0","in_liquidation":false,"fee_tier":0,"timestamp":0}`
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{name: "empty object", body: `{}`},
		{name: "null positions", body: strings.Replace(snapshot, `"positions":[]`, `"positions":null`, 1)},
		{name: "null position row", body: strings.Replace(snapshot, `"positions":[]`, `"positions":[null]`, 1)},
		{name: "missing margin field", body: strings.Replace(snapshot, `"total_account_value":"0",`, "", 1)},
		{name: "missing liquidation flag", body: strings.Replace(snapshot, `"in_liquidation":false,`, "", 1)},
		{name: "empty position list with zero values", body: snapshot, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				checkStage4Request(t, r, http.MethodGet, "/v1/account/portfolio", true, "")
				return jsonTestResponse(http.StatusOK, tc.body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
			out := Portfolio{Positions: []Position{{PublicPosition: PublicPosition{Size: "1"}}},
				Withdrawable: "10", Timestamp: 99, InLiquidation: true, FeeTier: 7}
			err := client.GetPortfolio(t.Context(), &out)
			if !tc.valid {
				if err == nil || len(out.Positions) != 1 || out.Positions[0].Size != "1" ||
					out.Withdrawable != "10" || out.Timestamp != 99 || !out.InLiquidation || out.FeeTier != 7 {
					t.Fatalf("invalid snapshot changed output: %+v, %v", out, err)
				}
				return
			}
			if err != nil || out.Positions == nil || len(out.Positions) != 0 ||
				out.Withdrawable != "0" || out.Timestamp != 0 || out.InLiquidation || out.FeeTier != 0 {
				t.Fatalf("valid flat snapshot = %+v, %v", out, err)
			}
		})
	}
}

const builderEarningFixture = `{"earning_id":"1:1:0","trade_id":1,"order_id":2,"instrument_id":0,"trader":"` + testOwner +
	`","buy":false,"price":"1.25","quantity":"1","side":"maker","timestamp":0,"sequence":90,"notional":"1.25",` +
	`"fee_asset":"pUSD","fee":"0","builder_fee":"0","total_fee":"0","fee_rate":"0"}`

func TestRecoveryPagesRejectIncompleteRows(t *testing.T) {
	t.Parallel()
	const notification = `{"notification":{"id":"notice","type":"future_notification"},"read_at":null,"ts":0}`
	for _, tc := range []struct {
		name, notification, earning string
		valid                       bool
	}{
		{name: "empty records", notification: `{}`, earning: `{}`},
		{name: "null records", notification: `null`, earning: `null`},
		{
			name:         "missing notification timestamp and earning ID",
			notification: strings.Replace(notification, `,"ts":0`, "", 1),
			earning:      strings.Replace(builderEarningFixture, `"earning_id":"1:1:0",`, "", 1),
		},
		{
			name:         "missing read status and earning direction",
			notification: strings.Replace(notification, `,"read_at":null`, "", 1),
			earning:      strings.Replace(builderEarningFixture, `"buy":false,`, "", 1),
		},
		{name: "explicit zeroes and null read time", notification: notification, earning: builderEarningFixture, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/v1/account/notifications" {
					body := `{"items":[` + tc.notification + `],"unread":1,"durable_source_seq":90,"has_more":false,"next_cursor":null}`
					return jsonTestResponse(http.StatusOK, body), nil
				}
				checkStage4Request(t, r, http.MethodGet, "/v1/account/builder-earnings", true, "")
				body := `{"data":[` + tc.earning + `],"start_timestamp":0,"end_timestamp":500,"as_of_sequence":90,"more":false}`
				return jsonTestResponse(http.StatusOK, body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: transport}, Credentials: stage4Credentials()})
			notices := NotificationsPage{DurableSourceSequence: 10, Items: []NotificationItem{{Notification: Notification{ID: "prior"}}}}
			earnings := BuilderEarningsPage{AsOfSequence: 10, Data: []BuilderEarning{{EarningID: "prior"}}}
			noticeErr := client.GetNotifications(t.Context(), nil, &notices)
			earningErr := client.GetBuilderEarnings(t.Context(), nil, &earnings)
			if !tc.valid {
				if noticeErr == nil || notices.DurableSourceSequence != 10 || len(notices.Items) != 1 ||
					notices.Items[0].Notification.ID != "prior" {
					t.Errorf("incomplete notification changed the output: %+v, %v", notices, noticeErr)
				}
				if earningErr == nil || earnings.AsOfSequence != 10 || len(earnings.Data) != 1 || earnings.Data[0].EarningID != "prior" {
					t.Errorf("incomplete earning changed the output: %+v, %v", earnings, earningErr)
				}
				return
			}
			if noticeErr != nil || notices.DurableSourceSequence != 90 || len(notices.Items) != 1 ||
				notices.Items[0].Notification.ID != "notice" || notices.Items[0].ReadAt != nil || notices.Items[0].Timestamp != 0 {
				t.Errorf("valid notification = %+v, %v", notices, noticeErr)
			}
			if earningErr != nil || earnings.AsOfSequence != 90 || len(earnings.Data) != 1 ||
				earnings.Data[0].EarningID != "1:1:0" || earnings.Data[0].InstrumentID != 0 ||
				earnings.Data[0].Buy || earnings.Data[0].TradeID != 1 || earnings.Data[0].OrderID != 2 || earnings.Data[0].Sequence != 90 {
				t.Errorf("valid earning = %+v, %v", earnings, earningErr)
			}
		})
	}
}

func TestBuilderEarningsRowsMustFitReportedSnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, row, start, end, cutoff string
		valid                         bool
	}{
		{name: "before window", row: builderEarningFixture, start: "1", end: "500", cutoff: "90"},
		{name: "after window", row: strings.Replace(builderEarningFixture, `"timestamp":0`, `"timestamp":501`, 1),
			start: "0", end: "500", cutoff: "90"},
		{name: "after cutoff", row: builderEarningFixture, start: "0", end: "500", cutoff: "89"},
		{name: "reversed window", row: builderEarningFixture, start: "2", end: "1", cutoff: "90"},
		{name: "inclusive boundaries", row: builderEarningFixture, start: "0", end: "0", cutoff: "90", valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				body := `{"data":[` + tc.row + `],"more":true,"cursor":"next",` +
					`"start_timestamp":` + tc.start + `,"end_timestamp":` + tc.end + `,"as_of_sequence":` + tc.cutoff + `}`
				return jsonTestResponse(http.StatusOK, body), nil
			})
			client := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			out := BuilderEarningsPage{Cursor: "prior", AsOfSequence: 7, Data: []BuilderEarning{{EarningID: "prior"}}}
			err := client.GetBuilderEarnings(t.Context(), nil, &out)
			if tc.valid {
				if err != nil || out.AsOfSequence != 90 || out.Cursor != "next" || len(out.Data) != 1 {
					t.Fatalf("valid snapshot = %+v, %v", out, err)
				}
			} else if err == nil || out.AsOfSequence != 7 || out.Cursor != "prior" ||
				len(out.Data) != 1 || out.Data[0].EarningID != "prior" {
				t.Fatalf("invalid snapshot changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestBuilderEarningsContinuationPreservesSnapshot(t *testing.T) {
	t.Parallel()
	start, end, cutoff := int64(0), int64(500), uint64(44)
	window := AccountHistoryParams{StartTimestamp: &start, EndTimestamp: &end}
	pinned := BuilderEarningsParams{AccountHistoryParams: window, AsOfSequence: &cutoff, Cursor: "prior"}
	for _, tc := range []struct {
		name, snapshot string
		params         BuilderEarningsParams
		valid          bool
	}{
		{name: "changed start", params: pinned, snapshot: `"start_timestamp":1,"end_timestamp":500,"as_of_sequence":44`},
		{name: "changed end", params: pinned, snapshot: `"start_timestamp":0,"end_timestamp":501,"as_of_sequence":44`},
		{name: "increased cutoff", params: pinned, snapshot: `"start_timestamp":0,"end_timestamp":500,"as_of_sequence":45`},
		{name: "decreased cutoff", params: pinned, snapshot: `"start_timestamp":0,"end_timestamp":500,"as_of_sequence":43`},
		{name: "same snapshot", params: pinned, snapshot: `"start_timestamp":0,"end_timestamp":500,"as_of_sequence":44`, valid: true},
		{name: "cursor only", params: BuilderEarningsParams{Cursor: "prior"},
			snapshot: `"start_timestamp":0,"end_timestamp":500,"as_of_sequence":44`, valid: true},
		{name: "initial page can lag", params: BuilderEarningsParams{AsOfSequence: &cutoff},
			snapshot: `"start_timestamp":0,"end_timestamp":500,"as_of_sequence":43`, valid: true},
		{name: "initial page cannot exceed cutoff", params: BuilderEarningsParams{AsOfSequence: &cutoff},
			snapshot: `"start_timestamp":0,"end_timestamp":500,"as_of_sequence":45`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
				if tc.params == pinned {
					checkStage4Request(t, r, http.MethodGet, "/v1/account/builder-earnings", true,
						"as_of_sequence=44&cursor=prior&end_timestamp=500&start_timestamp=0")
				}
				return jsonTestResponse(http.StatusOK, `{"data":[],"more":true,"cursor":"next",`+tc.snapshot+`}`), nil
			})
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, Credentials: stage4Credentials()})
			prior := BuilderEarningsPage{StartTimestamp: start, EndTimestamp: end, AsOfSequence: cutoff,
				Cursor: "prior", Data: []BuilderEarning{{EarningID: "prior"}}}
			out := prior
			err := c.GetBuilderEarnings(t.Context(), &tc.params, &out)
			if tc.valid {
				if err != nil || out.Cursor != "next" || out.Data == nil || len(out.Data) != 0 {
					t.Fatalf("valid continuation = %+v, %v", out, err)
				}
			} else if err == nil || !reflect.DeepEqual(out, prior) {
				t.Fatalf("invalid continuation changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestAccountRecoveryAndSnapshots(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/account/notifications", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("since_seq") != "90" || q.Get("cursor") != "previous+page" || q.Get("limit") != "20" {
			t.Errorf("notification query = %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprint(w, `{"items":[{"notification":{"id":"stable-id","type":"future_notification","extra":"preserved"},"ts":100,"read_at":null}],"unread":1,"durable_source_seq":95,"has_more":false,"next_cursor":null}`)
	})
	mux.HandleFunc("GET /v1/account/builder-earnings", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("as_of_sequence") != "90" || q.Get("cursor") != "receipt+page" {
			t.Errorf("builder query = %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprint(w, `{"data":[`+strings.Replace(builderEarningFixture, `"timestamp":0`, `"timestamp":1`, 1)+`],"start_timestamp":1,"end_timestamp":500,"as_of_sequence":90,"more":false}`)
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
		cardFields := `,"leverage":null,"pnl_percent":null`
		if r.Header.Get(secretHeader) == "fixture" {
			cardFields = `,"leverage":7,"pnl_percent":"1.23"`
		}
		_, _ = fmt.Fprint(w, `{"active":[{"instrument_id":0,"status":"ok","snapshot":{`+positionCardValues+cardFields+
			`}}],"history":[{"instrument_id":0,"trade_id":"1","status":"history_pending"}],"history_as_of_at":99}`)
	})
	mux.HandleFunc("GET /v1/account/pnl", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("start_timestamp") == "0" {
			_, _ = fmt.Fprint(w, `{"data":[[100,"-0.000000001"]],"more":true}`)
		} else {
			_, _ = fmt.Fprint(w, `{"data":[[100,null]],"more":false}`)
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
		HistoryFills: []PositionSnapshotFill{{TradeID: "0001"}}, Authenticated: true,
	}
	if err := c.GetPositionSnapshots(ctx, &params, &snapshots); err != nil ||
		len(snapshots.Active) != 1 || snapshots.Active[0].Snapshot == nil || snapshots.Active[0].Snapshot.Leverage == nil ||
		*snapshots.Active[0].Snapshot.Leverage != 7 || snapshots.Active[0].Snapshot.PnLPercent == nil ||
		*snapshots.Active[0].Snapshot.PnLPercent != "1.23" ||
		len(snapshots.History) != 1 || snapshots.History[0].TradeID != "1" || snapshots.History[0].Status != "history_pending" {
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
