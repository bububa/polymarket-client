package clob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/shared"
	"github.com/shopspring/decimal"
)

func TestOrderDecimalPrecision(t *testing.T) {
	var r PostOrderResponse
	for _, tc := range []struct{ raw, want string }{
		{`"9007199254740993"`, "9007199254740993"},
		{`9007199254740993.012345`, "9007199254740993.012345"},
		{`"1.2300"`, "1.23"},
		{`""`, "0"},
	} {
		payload := fmt.Sprintf(`{"makingAmount":%s,"takingAmount":%s}`, tc.raw, tc.raw)
		if err := json.Unmarshal([]byte(payload), &r); err != nil {
			t.Fatal(err)
		}
		expected := decimal.RequireFromString(tc.want)
		var making *shared.Decimal
		var taking *Decimal
		making, taking = r.MakingAmount, r.TakingAmount
		if making == nil || taking == nil || !making.Equal(expected) || !taking.Equal(expected) {
			t.Fatalf("%s: %+v", payload, r)
		}
		encoded, err := json.Marshal(r)
		if err != nil || !strings.Contains(string(encoded), `"makingAmount":"`+tc.want+`"`) {
			t.Fatalf("%s %v", encoded, err)
		}
	}
}

func TestPlacementReceiptValidation(t *testing.T) {
	for _, raw := range []string{`{}`, `{"error":"unknown"}`, `{"success":true,"orderID":null,"status":"live"}`,
		`{"orderID":"a","status":"matched"}`, `{"success":true,"orderID":"a"}`, `{"success":true,"status":"live","orderID":""}`,
		`{"success":true,"orderID":"a","status":"matched","takingAmount":null}`,
		`{"success":true,"orderID":"a","status":"matched","makingAmount":" "}`,
		`{"success":true,"orderID":"a","status":"matched","takingAmount":"\u0020\t"}`,
		`{"success":true,"orderID":"a","status":"LIVE"}`,
		`{"success":true,"orderID":"a","status":"matched","makingAmount":"bad"}`} {
		if _, err := decodeOrderReceipt([]byte(raw)); !errors.Is(err, ErrOrderResultUnknown) {
			t.Fatalf("accepted %s: %v", raw, err)
		}
	}
	rejected, err := decodeOrderReceipt([]byte(`{"success":true,"orderID":"","status":"","errorMsg":"post-only mode","makingAmount":"","takingAmount":""}`))
	if err != nil || rejected.IsAccepted() || rejected.ErrorMsg != "post-only mode" {
		t.Fatalf("rejection %+v %v", rejected, err)
	}
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/order" {
			_, _ = fmt.Fprint(w, `{}`)
			return
		}
		_, _ = fmt.Fprint(w, `[{"orderID":"a","success":true,"status":"live","makingAmount":"9007199254740993"},{"success":true,"orderID":"b","status":"matched","makingAmount":" "},null,{"orderID":"c","success":true,"status":"matched","takingAmount":"0.000001"}]`)
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	old := PostOrderResponse{OrderID: "old"}
	if err := c.PostOrder(t.Context(), &req, &old); !errors.Is(err, ErrOrderResultUnknown) || old.OrderID != "old" {
		t.Fatalf("%+v %v", old, err)
	}
	rows, err := c.PostOrders(t.Context(), []PostOrderRequest{req, req, req, req})
	if !errors.Is(err, ErrOrderResultUnknown) || !strings.Contains(err.Error(), "order 1") || !strings.Contains(err.Error(), "order 2") || len(rows) != 4 || !rows[0].IsAccepted() || !rows[3].IsAccepted() || rows[0].MakingAmount.String() != "9007199254740993" || rows[3].TakingAmount.String() != "0.000001" {
		t.Fatalf("%v %v", rows, err)
	}
}

func TestHeartbeatRequiresNewID(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", `{"heartbeat_id":" "}`, `{"status":"ok"}`} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			if raw == "" {
				w.WriteHeader(204)
				return
			}
			_, _ = fmt.Fprint(w, raw)
		})
		ack := HeartbeatResponse{HeartbeatID: "previous"}
		if err := c.SendHeartbeat(t.Context(), "previous", &ack); err == nil || ack.HeartbeatID != "previous" {
			t.Fatalf("%q: %+v %v", raw, ack, err)
		}
	}
}

const tradeIdentity = `"taker_order_id":"order","owner":"owner","maker_address":"0x1234567890123456789012345678901234567890",
	"trader_side":"TAKER","side":"BUY","outcome":"YES","bucket_index":0,"last_update":"1700000001","match_time":"1700000000"`

const tradeFields = tradeIdentity + `,"market":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","asset_id":"42","size":"10","price":"0.5","maker_orders":[]`

func TestPlacementSettlement(t *testing.T) {
	first := "0x" + strings.Repeat("a", 64)
	second := "0x" + strings.Repeat("b", 64)
	var calls atomic.Int32
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/data/trades" {
			t.Errorf("unexpected %s %v", r.Method, r.URL)
		}
		switch r.URL.Query().Get("id") {
		case "a":
			if calls.Add(1) == 1 {
				_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"a","status":"TRADE_STATUS_MINED","transaction_hash":"replaced"}]}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"a","status":"TRADE_STATUS_CONFIRMED","transaction_hash":"`+first+`"}]}`)
		case "b":
			_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"b","status":"TRADE_STATUS_FAILED","transaction_hash":"failed"}]}`)
		case "c":
			_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"c","status":"CONFIRMED","transaction_hash":"`+second+`"}]}`)
		case "d":
			_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"d","status":"CONFIRMED","transaction_hash":"`+first+`"}]}`)
		case "malformed":
			_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"malformed","status":"CONFIRMED","transaction_hash":"bad"}]}`)
		case "missing":
			_, _ = fmt.Fprint(w, `{"limit":100,"count":1,"next_cursor":"LTE=","data":[{`+tradeFields+`,"id":"missing","status":"CONFIRMED"}]}`)
		case "pending":
			_, _ = fmt.Fprint(w, `{"data":[],"limit":100,"count":0,"next_cursor":"LTE="}`)
		case "RETRYING", "MATCHED_NOT_BROADCASTED", "UNKNOWN":
			id := r.URL.Query().Get("id")
			_, _ = fmt.Fprintf(w, `{"data":[{`+tradeFields+`,"id":%q,"status":"TRADE_STATUS_%s","transaction_hash":%q}],"limit":10,"count":1,"next_cursor":"LTE="}`, id, id, first)
		default:
			t.Errorf("unexpected lookup %v", r.URL)
		}
	})
	r := PostOrderResponse{Success: true, OrderID: "order", Status: "matched", TradeIDs: []string{"a", "a", "b", "c", "d"}, TransactionHashes: []string{"early"}}
	hashes, err := c.WaitForOrderFillSettlement(t.Context(), &r)
	if err != nil || !slices.Equal(hashes, []string{first, second}) || calls.Load() != 2 {
		t.Fatalf("%v %v", hashes, err)
	}
	r.TradeIDs = []string{"b"}
	if _, err = c.WaitForOrderFillSettlement(t.Context(), &r); !errors.Is(err, ErrOrderFillsFailed) {
		t.Fatal(err)
	}
	r.TradeIDs = []string{"missing"}
	if _, err = c.WaitForOrderFillSettlement(t.Context(), &r); err == nil {
		t.Fatal("accepted missing hash")
	}
	r.TradeIDs = []string{"malformed"}
	if _, err := c.WaitForOrderFillSettlement(t.Context(), &r); err == nil {
		t.Fatal("accepted invalid confirmed hash")
	}
	r.TradeIDs = nil
	for _, invalid := range []string{"", "early", "0x" + strings.Repeat("g", 64)} {
		r.TransactionHashes = []string{first, invalid}
		if _, err := c.WaitForOrderFillSettlement(t.Context(), &r); err == nil {
			t.Fatal("accepted invalid receipt hash", invalid)
		}
	}
	r.TransactionHashes = []string{first, second, first}
	if hashes, err = c.WaitForOrderFillSettlement(t.Context(), &r); err != nil || !slices.Equal(hashes, []string{first, second}) {
		t.Fatalf("%v %v", hashes, err)
	}
	for _, id := range []string{"RETRYING", "MATCHED_NOT_BROADCASTED", "UNKNOWN", "pending"} {
		r.TradeIDs = []string{id}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		_, err = c.WaitForOrderFillSettlement(ctx, &r)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(id, err)
		}
	}
	if _, err = c.WaitForOrderFillSettlement(t.Context(), nil); err == nil {
		t.Fatal("accepted nil order")
	}
}

func TestOrderErrorMessage(t *testing.T) {
	for _, tc := range []struct{ field, text string }{
		{"", ""},
		{`,"errorMsg":null`, ""},
		{`,"errorMsg":""`, ""},
		{`,"errorMsg":"rejected"`, "rejected"},
	} {
		raw := `{"success":true,"orderID":"X","status":"live"` + tc.field + `}`
		receipt, err := decodeOrderReceipt([]byte(raw))
		if err != nil || receipt.ErrorMsg != tc.text || receipt.ErrorMessage() != tc.text || receipt.IsAccepted() != (tc.text == "") {
			t.Fatalf("%s: %+v %v", raw, receipt, err)
		}
		encoded, err := json.Marshal(receipt)
		if err != nil || !strings.Contains(string(encoded), `"errorMsg":`) {
			t.Fatal(string(encoded), err)
		}
		var restored PostOrderResponse
		if err := json.Unmarshal(encoded, &restored); err != nil || restored.ErrorMsg != receipt.ErrorMsg {
			t.Fatal(restored, err)
		}
	}
}

func TestOrderDecimalPresence(t *testing.T) {
	for _, tc := range []struct {
		raw            string
		making, taking bool
	}{
		{`{"errorMsg":"","makingAmount":0,"takingAmount":"0"}`, true, true},
		{`{"takingAmount":""}`, false, true},
		{`{"makingAmount":"0"}`, true, false},
		{`{"success":true,"orderID":"ok","status":"matched"}`, false, false},
	} {
		var r PostOrderResponse
		if err := json.Unmarshal([]byte(tc.raw), &r); err != nil {
			t.Fatal(err)
		}
		if (r.MakingAmount != nil) != tc.making || (r.TakingAmount != nil) != tc.taking {
			t.Fatalf("presence %s: %+v", tc.raw, r)
		}
		encoded, err := json.Marshal(r)
		if err != nil || !strings.Contains(string(encoded), `"errorMsg":""`) ||
			strings.Contains(string(encoded), `"makingAmount"`) != tc.making || strings.Contains(string(encoded), `"takingAmount"`) != tc.taking {
			t.Fatalf("round trip: %s %v", encoded, err)
		}
	}
}

func TestBatchCountMismatchPreservesServerOrder(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"success":true,"orderID":"returned","status":"live"}]`)
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	rows, err := c.PostOrders(t.Context(), []PostOrderRequest{req, req})
	if !errors.Is(err, ErrOrderResultUnknown) || len(rows) != 1 || rows[0].OrderID != "returned" {
		t.Fatalf("short response: %+v %v", rows, err)
	}
}

func TestEmbeddedOrderReceiptKeepsSiblingFields(t *testing.T) {
	type log struct {
		PostOrderResponse
		OrderKey string `json:"orderKey"`
	}
	entry := log{PostOrderResponse: PostOrderResponse{OrderID: "123"}, OrderKey: "abc"}
	for _, item := range []any{entry, &entry} {
		b, err := json.Marshal(item)
		if err != nil || !strings.Contains(string(b), `"orderKey":"abc"`) || !strings.Contains(string(b), `"orderID":"123"`) {
			t.Fatalf("%s %v", b, err)
		}
		var decoded log
		if err := json.Unmarshal(b, &decoded); err != nil || decoded.OrderKey != "abc" || decoded.OrderID != "123" || decoded.ErrorMsg != "" || decoded.MakingAmount != nil || decoded.TakingAmount != nil {
			t.Fatal(decoded, err)
		}
	}
}

func TestBatchReceiptOptionalFields(t *testing.T) {
	var rows []PostOrderResponse
	if err := json.Unmarshal([]byte(`[{"success":true,"orderID":"a","status":"live"},{"errorMsg":"","makingAmount":"","takingAmount":0}]`), &rows); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []PostOrderResponse
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 2 || decoded[0].MakingAmount != nil || decoded[0].TakingAmount != nil || decoded[0].ErrorMsg != "" ||
		decoded[1].MakingAmount == nil || !decoded[1].MakingAmount.IsZero() || decoded[1].TakingAmount == nil || !decoded[1].TakingAmount.IsZero() || decoded[1].ErrorMsg != "" {
		t.Fatalf("receipt presence lost: %s", data)
	}
	if _, err := decodeOrderReceipt([]byte(`{"success":true,"orderID":"a","status":"live","makingAmount":null}`)); !errors.Is(err, ErrOrderResultUnknown) {
		t.Fatal(err)
	}
}

func TestOrderQueriesRejectIncompleteResponses(t *testing.T) {
	for _, body := range []string{`{"id":"other","status":"LIVE"}`, `{"id":"a"}`, `{"id":"a","status":"LIVE"}`, `{"data":[{"id":"a"}]}`, `{}`, `null`, `{"data":null}`, `{"orders":[{}]}`, ""} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
		order := OpenOrder{ID: "a", Status: "old"}
		if err := c.GetOrder(t.Context(), &order); err == nil || order.ID != "a" || order.Status != "old" {
			t.Fatal(body, order, err)
		}
		page := Page[OpenOrder]{NextCursor: "old"}
		if err := c.GetOpenOrdersPage(t.Context(), nil, &page); err == nil || page.NextCursor != "old" {
			t.Fatal(body, page, err)
		}
	}
}

func TestOrderSubmissionTruncatedSuccess(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = fmt.Fprint(w, `{"success":true`)
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	out := PostOrderResponse{OrderID: "old"}
	single := c.PostOrder(t.Context(), &req, &out)
	_, batch := c.PostOrders(t.Context(), []PostOrderRequest{req})
	for _, err := range []error{single, batch} {
		if !errors.Is(err, ErrOrderResultUnknown) || !errors.Is(err, io.ErrUnexpectedEOF) || out.OrderID != "old" {
			t.Fatal(err, out)
		}
	}
}

func TestPlacementResponseLostBeforeHeaders(t *testing.T) {
	var received atomic.Int32
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		if err != nil || !json.Valid(payload) {
			t.Errorf("incomplete request: %v", err)
			return
		}
		received.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	out := PostOrderResponse{OrderID: "old"}
	single := c.PostOrder(t.Context(), &req, &out)
	_, batch := c.PostOrders(t.Context(), []PostOrderRequest{req})
	for _, err := range []error{single, batch} {
		if !errors.Is(err, ErrOrderResultUnknown) || !errors.Is(err, io.EOF) || out.OrderID != "old" || received.Load() != 2 {
			t.Fatal(err, out, received.Load())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.PostOrder(ctx, &req, &out); !errors.Is(err, context.Canceled) || errors.Is(err, ErrOrderResultUnknown) {
		t.Fatal("misclassified pre-write cancellation", err)
	}
}

func TestReceiptExportAndWhitespace(t *testing.T) {
	for _, arrays := range []string{"", `,"transactionsHashes":[],"tradeIDs":[]`} {
		raw := `{"success":true,"orderID":"X","status":"matched","errorMsg":"","makingAmount":"1","takingAmount":"2"` + arrays + "}"
		receipt, err := decodeOrderReceipt([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		b, err := receipt.MarshalReceiptJSON()
		if err != nil || !strings.Contains(string(b), `"errorMsg":""`) || strings.Contains(string(b), "null") ||
			strings.Contains(string(b), `"tradeIDs":[]`) != (arrays != "") || strings.Contains(string(b), `"transactionsHashes":[]`) != (arrays != "") {
			t.Fatalf("export %s %v", b, err)
		}
	}
	receipt, err := decodeOrderReceipt([]byte(`{"success":true,"orderID":"X","status":"live","errorMsg":" "}`))
	if err != nil || receipt.IsAccepted() || receipt.ErrorCode() != OrderErrorUnknown || receipt.ErrorMsg != " " {
		t.Fatal(receipt, err)
	}
}

func TestRequiredOrderFields(t *testing.T) {
	for _, key := range []string{"price", "size_matched", "original_size", "owner", "status", "id", "market", "maker_address", "asset_id", "outcome", "side", "order_type", "created_at", "signer_address", "expiration"} {
		t.Run(key, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(openOrderJSON), &fields); err != nil {
				t.Fatal(err)
			}
			fields["signer_address"] = json.RawMessage(`"0xsigner"`)
			fields[key] = json.RawMessage("null")
			body, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/data/order/order-1" {
					_, _ = w.Write(body)
					return
				}
				_, _ = fmt.Fprintf(w, `{"data":[%s],"limit":10,"count":1,"next_cursor":""}`, body)
			})
			old := OpenOrder{ID: "order-1", Status: "old"}
			if err := c.GetOrder(t.Context(), &old); (err == nil) != (key == "signer_address" || key == "expiration") || err != nil && old.Status != "old" {
				t.Fatal(old, err)
			}
			if _, err := c.GetOpenOrders(t.Context(), nil); (err == nil) != (key == "signer_address" || key == "expiration") {
				t.Fatal(err)
			}
			page := WalletOpenOrdersPage{NextCursor: "old"}
			err = c.GetWalletOpenOrders(t.Context(), nil, &page)
			if (err == nil) != (key == "owner" || key == "expiration") || err != nil && page.NextCursor != "old" {
				t.Fatal(page, err)
			}
		})
	}
}

func TestOrderReadExactDecimalsAndFilters(t *testing.T) {
	const signer = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, tc := range []struct{ price, want string }{
		{".42", "0.42"}, {"00.42", "0.42"}, {"0.42 ", "0.42"}, {"0.420000000000000001", "0.420000000000000001"},
	} {
		row := strings.Replace(openOrderJSON, "0.42", tc.price, 1)
		row = strings.Replace(row, `"original_size":"10"`, `"original_size":"10.000000000000000001","signer_address":"`+signer+`"`, 1)
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/data/order/order-1" {
				_, _ = fmt.Fprint(w, row)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[%s],"limit":10,"count":1,"next_cursor":"LTE="}`, row)
		})
		order := OpenOrder{ID: "order-1"}
		if err := c.GetOrder(t.Context(), &order); err != nil || order.Price.String() != tc.want || order.OriginalSize.String() != "10.000000000000000001" || !order.SizeMatched.IsZero() {
			t.Fatal(order, err)
		}
		var page Page[OpenOrder]
		if err := c.GetOpenOrdersPage(t.Context(), &OpenOrderParams{ID: "order-1", AssetID: "123", Market: "0xABC"}, &page); err != nil || page.Data[0].Price.String() != tc.want {
			t.Fatal(page, err)
		}
		var wallet WalletOpenOrdersPage
		if err := c.GetWalletOpenOrders(t.Context(), &WalletOpenOrderParams{SessionKeys: []string{"0x" + strings.Repeat("A", 40)}}, &wallet); err != nil || wallet.Data[0].Price.String() != tc.want {
			t.Fatal(wallet, err)
		}
		for _, p := range []OpenOrderParams{{ID: "other"}, {Market: "0xabc", AssetID: "456"}, {Market: "other"}} {
			page.NextCursor = "old"
			if err := c.GetOpenOrdersPage(t.Context(), &p, &page); err == nil || page.NextCursor != "old" {
				t.Fatal(p, err)
			}
		}
		for _, p := range []WalletOpenOrderParams{{SessionKeys: []string{"0x" + strings.Repeat("b", 40)}}, {AssetID: "456"}, {Market: "other"}} {
			wallet.NextCursor = "old"
			if err := c.GetWalletOpenOrders(t.Context(), &p, &wallet); err == nil || wallet.NextCursor != "old" {
				t.Fatal(p, err)
			}
		}
	}
}

func TestInvalidOrderRows(t *testing.T) {
	for _, pair := range [][2]string{
		{"BUY", "bogus"}, {"0.42", "-1"}, {"0.42", "1.01"}, {"0.42", "NaN"}, {"0.42", " "},
		{`"original_size":"10"`, `"original_size":0`},
		{`"size_matched":"0"`, `"size_matched":""`},
		{`"size_matched":"0"`, `"size_matched":"10.000000000000000001"`},
		{`"size_matched":"0"`, `"size_matched":"-1"`},
		{`"count":1`, `"count":2`}, {`"count":1`, `"count":0`},
	} {
		body := strings.Replace(`{"data":[`+openOrderJSON+`],"count":1,"limit":10,"next_cursor":"LTE="}`, pair[0], pair[1], 1)
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
		if _, err := c.GetOpenOrders(t.Context(), nil); err == nil {
			t.Fatal(body)
		}
	}
}

func TestPlacementDetailErrorsPreserveAcceptance(t *testing.T) {
	for _, detail := range []string{`"takingAmount":"-1"`, `"makingAmount":-1`, `"tradeIDs":[" "]`} {
		body := `{"success":true,"orderID":"accepted","status":"matched","errorMsg":"",` + detail + `}`
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/orders" {
				_, _ = fmt.Fprintf(w, `[%s,{"success":true,"orderID":"ok","status":"live"}]`, body)
				return
			}
			_, _ = fmt.Fprint(w, body)
		})
		req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
		if err := c.SignOrder(&req.Order); err != nil {
			t.Fatal(err)
		}
		var out PostOrderResponse
		err := c.PostOrder(t.Context(), &req, &out)
		if !errors.Is(err, ErrInvalidOrderDetails) || errors.Is(err, ErrOrderResultUnknown) || !out.IsAccepted() || out.OrderID != "accepted" || out.ErrorCode() != OrderErrorNone {
			t.Fatal(out, err)
		}
		rows, err := c.PostOrders(t.Context(), []PostOrderRequest{req, req})
		if !errors.Is(err, ErrInvalidOrderDetails) || len(rows) != 2 || rows[0].OrderID != "accepted" || rows[1].OrderID != "ok" {
			t.Fatal(rows, err)
		}
	}
}

func TestTruncatedOrderErrorRetainsStatus(t *testing.T) {
	for _, code := range []int{400, 502} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "250")
			w.Header().Set("X-Request-ID", "trace")
			w.WriteHeader(code)
			_, _ = fmt.Fprint(w, "partial")
		})
		req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
		if err := c.SignOrder(&req.Order); err != nil {
			t.Fatal(err)
		}
		out := PostOrderResponse{OrderID: "old"}
		err := c.PostOrder(t.Context(), &req, &out)
		var api *APIError
		if !errors.As(err, &api) || api.StatusCode != code || api.TraceID != "trace" || string(api.Body) != "partial" || !errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ErrOrderResultUnknown) != (code == 502) || out.OrderID != "old" {
			t.Fatal(err, api, out)
		}
	}
}

func TestNullableMarketTimes(t *testing.T) {
	var m Market
	for _, value := range []string{`"1780315200"`, `null`} {
		raw := fmt.Sprintf(`{"accepting_order_timestamp":%[1]s,"game_start_time":%[1]s,"end_date_iso":%[1]s}`, value)
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		for _, field := range []*Time{m.AcceptingOrderTimestamp, m.GameStartTime, m.EndDateISO} {
			if (field == nil) != (value == "null") {
				t.Fatal(raw, m)
			}
		}
	}
}

func TestTradePageContract(t *testing.T) {
	const trade = `{` + tradeIdentity + `,"id":"t","market":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","asset_id":"42","status":"TRADE_STATUS_CONFIRMED",
	"price":"0.500000000000000001","size":10.000000000000000001,
	"maker_orders":[{"order_id":"o","asset_id":"42","owner":"maker","maker_address":"wallet","side":"SELL","outcome":"YES","price":0.500000000000000001,"matched_amount":"10.000000000000000001"}]}`
	const page = `{"limit":100,"count":2,"next_cursor":"LTE=","data":[` + trade + `]}`
	for _, body := range []string{page, `{"trades":[` + trade + `]}`, `[` + trade + `]`} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
		var got Page[Trade]
		if err := c.GetTradesPage(t.Context(), &TradeParams{ID: "t", Market: "0xAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", AssetID: "42"}, &got); err != nil || len(got.Data) != 1 {
			t.Fatal(body, got, err)
		}
		row := got.Data[0]
		if row.Status != "TRADE_STATUS_CONFIRMED" || row.Price.String() != "0.500000000000000001" ||
			row.Size.String() != "10.000000000000000001" || len(row.MakerOrders) != 1 ||
			!row.Price.Equal(row.MakerOrders[0].Price.Decimal) || !row.Size.Equal(row.MakerOrders[0].MatchedAmount.Decimal) {
			t.Fatal(row)
		}
		for _, p := range []TradeParams{{ID: "other"}, {Market: "other"}, {AssetID: "other"}} {
			got.NextCursor = "old"
			if err := c.GetTradesPage(t.Context(), &p, &got); err == nil || got.NextCursor != "old" {
				t.Fatal(p, got, err)
			}
		}
	}
	for _, body := range []string{"", "null", "{}", `{"data":null}`, `{"trades":null}`, `[null]`, `[{}]`,
		`{"data":[],"limit":10,"count":0}`, `{"data":[],"count":0,"next_cursor":""}`,
		`{"data":[],"limit":10,"next_cursor":""}`, `{"data":[],"limit":10,"count":-1,"next_cursor":""}`,
		`{"data":[],"limit":10,"count":0,"next_cursor":null}`} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
		if _, err := c.GetTrades(t.Context(), nil); err == nil {
			t.Error("invalid trades", body)
		}
		if _, err := c.GetOpenOrders(t.Context(), nil); err == nil {
			t.Error("invalid orders", body)
		}
	}
}

func TestOrderExpirySentinels(t *testing.T) {
	for _, expiry := range []string{"", "null", `""`, `"0"`, "0", `"1893456000"`} {
		for _, kind := range []OrderType{GTC, GTD} {
			body := strings.Replace(openOrderJSON, `"expiration":"0",`, "", 1)
			if expiry != "" {
				body = strings.Replace(body, "{", `{"expiration":`+expiry+",", 1)
			}
			body = strings.Replace(body, "GTC", string(kind), 1)
			body = strings.Replace(body, "{", `{"signer_address":"signer",`, 1)
			var row orderRow
			if err := json.Unmarshal([]byte(body), &row); err != nil {
				t.Fatal(err)
			}
			for _, wallet := range []bool{true, false} {
				order, err := row.order(wallet)
				hasExpiry := expiry == `"1893456000"`
				if (err != nil) != (kind == GTD && !hasExpiry) || order.Expiration.IsZero() == hasExpiry {
					t.Fatal(kind, wallet, expiry, order, err)
				}
			}
		}
	}
}

func TestTradeRequiredFields(t *testing.T) {
	const valid = `{` + tradeFields + `,"id":"t","status":"CONFIRMED"}`
	const maker = `{"order_id":"o","asset_id":"42","owner":"maker","maker_address":"wallet","side":"SELL","outcome":"YES","price":"0.5","matched_amount":"10"}`
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(valid), &fields); err != nil {
		t.Fatal(err)
	}
	bad := []string{`{"data":null,"trades":[]}`, `{"data":[],"count":3,"limit":10,"next_cursor":"LTE="}`, `[{"id":"t"}]`}
	for name, value := range fields {
		for _, replacement := range []string{"null", `""`} {
			fields[name] = json.RawMessage(replacement)
			row, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			bad = append(bad, "["+string(row)+"]")
		}
		fields[name] = value
	}
	for _, invalid := range []string{`{}`, strings.Replace(maker, `"10"`, `null`, 1), strings.Replace(maker, `"0.5"`, `""`, 1)} {
		bad = append(bad, "["+strings.Replace(valid, "[]", "["+invalid+"]", 1)+"]")
	}
	for _, body := range bad {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
		out := Page[Trade]{NextCursor: "old"}
		if err := c.GetTradesPage(t.Context(), nil, &out); err == nil || out.NextCursor != "old" {
			t.Errorf("accepted or replaced output on %s: %+v %v", body, out, err)
		}
	}
}

func TestTradeFiltersAndUnixEpoch(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("id") != "t" || q.Has("maker_address") || q.Get("before") != "0" || q.Get("after") != "0" {
			t.Error("unexpected query", q)
		}
		_, _ = fmt.Fprint(w, `[]`)
	})
	for _, params := range []TradeParams{{ID: " "}, {MakerAddress: "not-address"}, {Market: "bad"}, {AssetID: " "}, {After: -1}, {Before: -5}} {
		if _, err := c.GetTrades(t.Context(), &params); err == nil {
			t.Error("invalid trade filter", params)
		}
	}
	params := TradeParams{ID: "t", BeforeSet: true, AfterSet: true}
	if err := c.GetTradesPage(t.Context(), &params, &Page[Trade]{}); err != nil {
		t.Fatal(err)
	}
}

func TestPlacementGatewayAndReceiptDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		unknown bool
	}{
		{502, "<html>Bad Gateway</html>", true}, {504, "", true},
		{503, `{"code":"SERVICE_UNAVAILABLE","error":"rejected"}`, false},
		{200, `{"success":true,"takingAmount":"bad","orderID":"new","status":"matched"}`, true},
	} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.body)
		})
		req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
		if err := c.SignOrder(&req.Order); err != nil {
			t.Fatal(err)
		}
		out := PostOrderResponse{OrderID: "previous"}
		err := c.PostOrder(t.Context(), &req, &out)
		if err == nil || errors.Is(err, ErrOrderResultUnknown) != tc.unknown || out.OrderID != "previous" {
			t.Fatal(tc, out, err)
		}
		if tc.status == 200 {
			var detail *OrderReceiptError
			if !errors.As(err, &detail) || detail.OrderID != "new" {
				t.Fatal("lost diagnostic order ID", err)
			}
		} else {
			var api *APIError
			if !errors.As(err, &api) || api.StatusCode != tc.status || string(api.Body) != tc.body {
				t.Fatal("lost gateway error", err)
			}
		}
	}
}
