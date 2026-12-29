package clob

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestOrderErrorCode(t *testing.T) {
	// Compare the returned strings with the Python SDK's normalization
	// vocabulary. The balance message may carry per-wallet details.
	for _, tc := range []struct {
		status, message string
		success         bool
		want            OrderResponseErrorCode
	}{
		{"live", "", true, ""},
		{"matched", "", true, ""},
		{"delayed", "", true, ""},
		{"unmatched", "invalid nonce", true, "unmatched"},
		{"", "the market is not yet ready to process new orders", false, "market_not_ready"},
		{"canceled", "order rejected: not enough balance / allowance: available 0", false, "not_enough_balance"},
		{"", "invalid nonce", false, "invalid_nonce"},
		{"", "invalid expiration", false, "invalid_expiration"},
		{"", "invalid post-only order: order crosses book", false, "post_only_would_cross"},
		{"", "post-only mode: only post-only orders and cancels are allowed", true, "post_only_mode"},
		{"canceled", "order couldn't be fully filled. FOK orders are fully filled or killed.", true, "fok_not_filled"},
		{"", "no orders found to match with FAK order. FAK orders are partially filled or killed if no match is found.", false, "fak_not_filled"},
		{"canceled", "", true, "canceled"},
		{"canceled", "order was canceled while held", false, "canceled"},
		{"live", "", false, "unknown"},
		{"live", "new venue reason", true, "unknown"},
		{"", "invalid nonce suffix", false, "unknown"},
		{" UNMATCHED ", "", false, "unknown"},
		{"live", " ", true, "unknown"},
		{"LIVE", "", true, "unknown"},
		{" live ", "", true, "unknown"},
	} {
		order := PostOrderResponse{OrderID: "id", Status: tc.status, Success: tc.success, ErrorMsg: tc.message}
		if got := order.ErrorCode(); got != tc.want || order.IsAccepted() != (tc.want == OrderErrorNone) {
			t.Errorf("status %q message %q success %t: got %q, want %q", tc.status, tc.message, tc.success, got, tc.want)
		}
	}
	var missing *PostOrderResponse
	if missing.ErrorCode() != OrderErrorUnknown {
		t.Fatal("nil receipt reported as accepted")
	}
	incomplete := PostOrderResponse{Success: true, Status: "live"}
	if incomplete.ErrorCode() != OrderErrorUnknown {
		t.Fatal("accepted missing order ID")
	}
}

func TestOrderErrorCodePreservesReceipts(t *testing.T) {
	const rejected = `{"success":true,"orderID":"X","status":"canceled","errorMsg":"invalid expiration","makingAmount":"9007199254740993","takingAmount":"0","tradeIDs":["t"],"transactionsHashes":["h"]}`
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/order":
			_, _ = fmt.Fprint(w, rejected)
		case "/orders":
			_, _ = fmt.Fprint(w, `[{"success":true,"orderID":"ok","status":"live"},`+rejected+`,{"success":false,"orderID":"","status":"","errorMsg":"not enough balance / allowance"}]`)
		default:
			t.Errorf("unexpected path %s", r.URL)
		}
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	var out PostOrderResponse
	if err := c.PostOrder(t.Context(), &req, &out); err != nil {
		t.Fatal(err)
	}
	if out.ErrorCode() != OrderErrorInvalidExpiration || out.ErrorMsg != "invalid expiration" || out.Status != "canceled" || !out.Success || out.OrderID != "X" {
		t.Fatalf("%+v", out)
	}
	payload, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatal(err)
	}
	var original map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rejected), &original); err != nil {
		t.Fatal(err)
	}
	if len(fields) != len(original) {
		t.Fatalf("changed fields: %s", payload)
	}
	for name, value := range original {
		if string(fields[name]) != string(value) {
			t.Errorf("%s changed: %s", name, payload)
		}
	}
	batch, err := c.PostOrders(t.Context(), []PostOrderRequest{req, req, req})
	if err != nil || len(batch) != 3 {
		t.Fatal(batch, err)
	}
	for i, want := range []OrderResponseErrorCode{OrderErrorNone, OrderErrorInvalidExpiration, OrderErrorInsufficientBalance} {
		if got := batch[i].ErrorCode(); got != want {
			t.Errorf("order %d: got %q, want %q", i, got, want)
		}
	}
}

func TestOrderHTTPErrorDoesNotReplaceReceipt(t *testing.T) {
	c := migrationClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, `{"code":"VENUE_REJECTED","error":"invalid nonce"}`)
	})
	req := PostOrderRequest{Owner: "k", OrderType: GTC, Order: SignedOrder{TokenID: "42", MakerAmount: "100", TakerAmount: "200", Side: Buy}}
	if err := c.SignOrder(&req.Order); err != nil {
		t.Fatal(err)
	}
	out := PostOrderResponse{OrderID: "old", Status: "live", Success: true}
	err := c.PostOrder(t.Context(), &req, &out)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "VENUE_REJECTED" || out.OrderID != "old" || out.ErrorCode() != OrderErrorNone {
		t.Fatal(err, out)
	}
}
