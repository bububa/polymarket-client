package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const validBuilderCode = "0x00000000000000000000000000000000000000000000000000000000abcd1234"

func TestBridgeEndpointsBuilderCodeAndPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/deposit":
			if got := r.Header.Get("X-Builder-Code"); got != validBuilderCode {
				t.Fatalf("deposit X-Builder-Code = %q, want %q", got, validBuilderCode)
			}
			var req DepositRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.Address != "0x56687bf447db6ffa42ffe2204a05edaa20f55839" {
				t.Fatalf("address = %q", req.Address)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"address":{"evm":"0xevm","svm":"svm1","btc":"bc1q","tron":"Ttron123"},"note":"ok"}`))
		case "/withdraw":
			override := "0x00000000000000000000000000000000000000000000000000000000deadbeef"
			if got := r.Header.Get("X-Builder-Code"); got != override {
				t.Fatalf("withdraw X-Builder-Code = %q, want %q", got, override)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"address":{"evm":"0xevm","svm":"svm1","btc":"bc1q","tron":"Ttron456"},"note":"withdraw"}`))
		case "/status/EXoZue2avJae1d45B3fVw2unhkrtToSYQqHtHgfZ2cbE":
			q := r.URL.Query()
			if q.Get("limit") != "50" || q.Get("cursor") != "eyJsYXN0SWQiOiI0MiJ9" || q.Get("paginate") != "true" {
				t.Fatalf("status query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"transactions":[{"fromChainId":"1151111081099710","fromTokenAddress":"1111","fromAmountBaseUnit":"13566635","toChainId":"137","toTokenAddress":"0xC011a7E12a19f7B1f670d46F03B03f3342E82DFB","status":"COMPLETED","txHash":"0xhash","createdTimeMs":1757531217339}],"nextCursor":"next-tok"}`))
		case "/status/0xempty":
			_, _ = w.Write([]byte(`{"transactions":[],"nextCursor":null}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL, BuilderCode: validBuilderCode})

	var dep DepositResponse
	if err := client.CreateDepositAddress(context.Background(), "0x56687bf447db6ffa42ffe2204a05edaa20f55839", &dep); err != nil {
		t.Fatal(err)
	}
	if dep.Address.Tron != "Ttron123" || dep.Address.EVM != "0xevm" {
		t.Fatalf("deposit = %+v", dep)
	}

	var wd WithdrawResponse
	override := "0x00000000000000000000000000000000000000000000000000000000deadbeef"
	if err := client.Withdraw(context.Background(), &WithdrawRequest{
		Address:        "0x56687bf447db6ffa42ffe2204a05edaa20f55839",
		ToChainID:      1,
		ToTokenAddress: "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48",
		RecipientAddr:  "0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045",
	}, &wd, override); err != nil {
		t.Fatal(err)
	}
	if wd.Address.Tron != "Ttron456" {
		t.Fatalf("withdraw = %+v", wd)
	}

	paginate := true
	var status StatusResponse
	if err := client.GetStatus(context.Background(), "EXoZue2avJae1d45B3fVw2unhkrtToSYQqHtHgfZ2cbE", &status, StatusParams{
		Limit:    50,
		Cursor:   "eyJsYXN0SWQiOiI0MiJ9",
		Paginate: &paginate,
	}); err != nil {
		t.Fatal(err)
	}
	if len(status.Transactions) != 1 || status.NextCursor == nil || *status.NextCursor != "next-tok" {
		t.Fatalf("status = %+v", status)
	}

	var done StatusResponse
	if err := client.GetStatus(context.Background(), "0xempty", &done); err != nil {
		t.Fatal(err)
	}
	if done.NextCursor != nil {
		t.Fatalf("expected nil nextCursor, got %q", *done.NextCursor)
	}
}

func TestBridgeValidation(t *testing.T) {
	client := New(Config{Host: "https://example.invalid", BuilderCode: "0xshort"})
	var dep DepositResponse
	if err := client.CreateDepositAddress(context.Background(), "0x56687bf447db6ffa42ffe2204a05edaa20f55839", &dep); err == nil || !strings.Contains(err.Error(), "X-Builder-Code") {
		t.Fatalf("expected builder code error, got %v", err)
	}

	okClient := New(Config{Host: "https://example.invalid"})
	var status StatusResponse
	if err := okClient.GetStatus(context.Background(), "", &status); err == nil {
		t.Fatal("expected error for empty address")
	}
	if err := okClient.GetStatus(context.Background(), "0xabc", &status, StatusParams{Limit: 101}); err == nil {
		t.Fatal("expected error for limit > 100")
	}
	f := false
	if err := okClient.GetStatus(context.Background(), "0xabc", &status, StatusParams{Paginate: &f}); err == nil {
		t.Fatal("expected error for paginate=false")
	}
	if err := okClient.CreateDepositAddress(context.Background(), "   ", &dep); err == nil {
		t.Fatal("expected error for empty address on CreateDepositAddress")
	}
	var qr QuoteResponse
	if err := okClient.GetQuote(context.Background(), &QuoteRequest{}, &qr); err == nil {
		t.Fatal("expected error for missing required fields on GetQuote")
	}
	var wr WithdrawResponse
	if err := okClient.Withdraw(context.Background(), &WithdrawRequest{Address: "0xabc"}, &wr); err == nil {
		t.Fatal("expected error for missing required fields on Withdraw")
	}
	if err := okClient.GetQuote(context.Background(), &QuoteRequest{
		FromAmountBaseUnit: "100",
		FromChainID:        -1,
		ToChainID:          137,
		FromTokenAddress:   "0x1",
		ToTokenAddress:     "0x2",
		RecipientAddress:   "0x3",
	}, &qr); err == nil {
		t.Fatal("expected error for negative FromChainID on GetQuote")
	}
	if err := okClient.Withdraw(context.Background(), &WithdrawRequest{
		Address:        "0xabc",
		ToChainID:      -137,
		ToTokenAddress: "0x1",
		RecipientAddr:  "0x2",
	}, &wr); err == nil {
		t.Fatal("expected error for negative ToChainID on Withdraw")
	}
	if err := okClient.GetSupportedAssets(context.Background(), nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetSupportedAssets(nil) = %v, want ErrNilOutput", err)
	}
	if err := okClient.GetQuote(context.Background(), &QuoteRequest{
		FromAmountBaseUnit: "100",
		FromChainID:        1,
		ToChainID:          137,
		FromTokenAddress:   "0x1",
		ToTokenAddress:     "0x2",
		RecipientAddress:   "0x3",
	}, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("GetQuote(nil out) = %v, want ErrNilOutput", err)
	}
}

func TestBridgeChainIDNullEmptyTrimAndStatuses(t *testing.T) {
	var cid ChainID = 137
	if err := json.Unmarshal([]byte(`null`), &cid); err != nil || cid != 0 {
		t.Fatalf("ChainID(null) = %d, err=%v", cid, err)
	}
	cid = 137
	if err := json.Unmarshal([]byte(`""`), &cid); err != nil || cid != 0 {
		t.Fatalf("ChainID(\"\") = %d, err=%v", cid, err)
	}
	if err := json.Unmarshal([]byte(`"137"`), &cid); err != nil || cid != 137 {
		t.Fatalf("ChainID(\"137\") = %d, err=%v", cid, err)
	}
	if TransactionStatusCompleted != "COMPLETED" || TransactionStatusOriginTxConfirmed != "ORIGIN_TX_CONFIRMED" {
		t.Fatal("unexpected transaction status constants")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status/0xtrimmed" {
			t.Fatalf("unexpected path: %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"transactions":[],"nextCursor":null}`))
	}))
	defer srv.Close()

	client := New(Config{Host: srv.URL})
	var out StatusResponse
	if err := client.GetStatus(context.Background(), "  0xtrimmed  ", &out); err != nil {
		t.Fatal(err)
	}
}
