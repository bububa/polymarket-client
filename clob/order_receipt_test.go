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
		var making *shared.Decimal = r.MakingAmount
		var taking *Decimal = r.TakingAmount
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
			fmt.Fprint(w, `{}`)
			return
		}
		fmt.Fprint(w, `[{"orderID":"a","success":true,"status":"live","makingAmount":"9007199254740993"},null,{"orderID":"c","success":true,"status":"matched","takingAmount":"0.000001"}]`)
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	old := PostOrderResponse{OrderID: "old"}
	if err := c.PostOrder(t.Context(), &req, &old); !errors.Is(err, ErrOrderResultUnknown) || old.OrderID != "old" {
		t.Fatalf("%+v %v", old, err)
	}
	rows, err := c.PostOrders(t.Context(), []PostOrderRequest{req, req, req})
	if !errors.Is(err, ErrOrderResultUnknown) || !strings.Contains(err.Error(), "order 1") || len(rows) != 3 || !rows[0].IsAccepted() || !rows[2].IsAccepted() || rows[0].MakingAmount.String() != "9007199254740993" || rows[2].TakingAmount.String() != "0.000001" {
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
			fmt.Fprint(w, raw)
		})
		ack := HeartbeatResponse{HeartbeatID: "previous"}
		if err := c.SendHeartbeat(t.Context(), "previous", &ack); err == nil || ack.HeartbeatID != "previous" {
			t.Fatalf("%q: %+v %v", raw, ack, err)
		}
	}
}

func TestPlacementSettlement(t *testing.T) {
	var calls atomic.Int32
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/data/trades" {
			t.Errorf("unexpected %s %v", r.Method, r.URL)
		}
		switch r.URL.Query().Get("id") {
		case "a":
			if calls.Add(1) == 1 {
				fmt.Fprint(w, `{"data":[{"id":"a","status":"MINED","transaction_hash":"replaced"},{"id":"other","status":"CONFIRMED","transaction_hash":"other"}]}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"a","status":"CONFIRMED","transaction_hash":"first"}]}`)
		case "b":
			fmt.Fprint(w, `{"data":[{"id":"b","status":"FAILED","transaction_hash":"failed"}]}`)
		case "c":
			fmt.Fprint(w, `{"data":[{"id":"c","status":"CONFIRMED","transaction_hash":"second"},{"id":"d","status":"CONFIRMED","transaction_hash":"first"}]}`)
		case "missing":
			fmt.Fprint(w, `{"data":[{"id":"missing","status":"CONFIRMED"}]}`)
		case "pending":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected lookup %v", r.URL)
		}
	})
	r := PostOrderResponse{Success: true, OrderID: "order", Status: "matched", TradeIDs: []string{"a", "a", "b", "c", "d"}, TransactionHashes: []string{"early"}}
	hashes, err := c.WaitForOrderFillSettlement(t.Context(), &r)
	if err != nil || !slices.Equal(hashes, []string{"first", "second"}) || calls.Load() != 2 {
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
	r.TradeIDs = nil
	if hashes, err = c.WaitForOrderFillSettlement(t.Context(), &r); err != nil || !slices.Equal(hashes, r.TransactionHashes) {
		t.Fatalf("%v %v", hashes, err)
	}
	r.TradeIDs = []string{"pending"}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, err = c.WaitForOrderFillSettlement(ctx, &r); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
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
		if err != nil || strings.Contains(string(encoded), `"errorMsg"`) != (tc.text != "") {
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
		if err != nil || strings.Contains(string(encoded), `"errorMsg"`) ||
			strings.Contains(string(encoded), `"makingAmount"`) != tc.making || strings.Contains(string(encoded), `"takingAmount"`) != tc.taking {
			t.Fatalf("round trip: %s %v", encoded, err)
		}
	}
}

func TestBatchCountMismatchPreservesServerOrder(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"success":true,"orderID":"returned","status":"live"}]`)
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
	for _, body := range []string{`{"id":"other","status":"LIVE"}`, `{"id":"a"}`, `{}`, `null`, `{"data":null}`, `{"orders":[{}]}`, ""} {
		c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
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
		fmt.Fprint(w, `{"success":true`)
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
