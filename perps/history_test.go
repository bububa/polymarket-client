package perps_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/bububa/polymarket-client/perps"
)

func TestBookHistoryContinuation(t *testing.T) {
	t.Parallel()
	const token = "opaque+/= value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/v1/info/book-history" || q.Get("instrument_id") != "0" ||
			q.Get("start_timestamp") != "0" || q.Get("end_timestamp") != "90000" ||
			q.Get("depth") != "4" || q.Get("sort") != "asc" {
			t.Errorf("unexpected history request: %s", r.URL)
		}
		switch q.Get("cursor") {
		case "":
			_, _ = io.WriteString(w, `{"data":[{"timestamp":30000,"bids":[],"asks":[]}],"more":true,"cursor":"`+token+`"}`)
		case token:
			_, _ = io.WriteString(w, `{"data":[],"more":false}`)
		default:
			t.Errorf("cursor not preserved: %q", q.Get("cursor"))
			http.Error(w, "invalid cursor", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	end := int64(90000)
	args := perps.BookHistoryParams{EndTimestamp: &end, Depth: 4, Sort: perps.SortAscending}
	c := perps.New(perps.Config{Host: srv.URL})
	var page perps.BookHistoryPage
	if err := c.GetBookHistory(t.Context(), &args, &page); err != nil {
		t.Fatal(err)
	}
	if !page.More || page.Cursor != token || len(page.Data) != 1 {
		t.Fatalf("first page = %+v", page)
	}
	args.Cursor = page.Cursor
	if err := c.GetBookHistory(t.Context(), &args, &page); err != nil {
		t.Fatal(err)
	}
	if page.More || page.Cursor != "" || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("last page did not replace prior output: %+v", page)
	}
}

func TestMalformedHistoryDoesNotReplaceOutput(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		body string
	}{
		{name: "missing more", body: `{"data":[]}`},
		{name: "null data", body: `{"data":null,"more":false}`},
		{name: "missing continuation cursor", body: `{"data":[],"more":true}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			c := perps.New(perps.Config{Host: srv.URL})
			out := perps.BookHistoryPage{More: true, Cursor: "prior"}
			if err := c.GetBookHistory(t.Context(), &perps.BookHistoryParams{}, &out); err == nil {
				t.Fatal("accepted malformed history page")
			}
			if out.Cursor != "prior" || !out.More {
				t.Fatalf("invalid history page overwrote output: %+v", out)
			}
		})
	}
}

func TestRecentTradesContinuation(t *testing.T) {
	t.Parallel()
	const token = "trades+/= opaque"
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/v1/info/trades" || q.Get("instrument_id") != "7" ||
			q.Get("start_timestamp") != "1000" || q.Get("end_timestamp") != "2000" || q.Get("sort") != "asc" {
			t.Errorf("unexpected history request: %s", r.URL)
		}
		switch q.Get("cursor") {
		case "":
			_, _ = io.WriteString(w, `{"data":[{"trade_id":1,"timestamp":1500}],"more":true,"cursor":"`+token+`"}`)
		case token:
			_, _ = io.WriteString(w, `{"data":[{"trade_id":2,"timestamp":1500}],"more":false}`)
		default:
			t.Errorf("cursor not preserved: %q", q.Get("cursor"))
			http.Error(w, "invalid cursor", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	start, end := int64(1000), int64(2000)
	args := perps.HistoryParams{InstrumentID: 7, StartTimestamp: &start, EndTimestamp: &end, Sort: perps.SortAscending}
	c := perps.New(perps.Config{Host: srv.URL})
	var page perps.HistoryPage[perps.Trade]
	if err := c.GetRecentTrades(t.Context(), &args, &page); err != nil {
		t.Fatal(err)
	}
	if !page.More || page.Cursor != token || len(page.Data) != 1 || page.Data[0].TradeID != 1 {
		t.Fatalf("first trades page = %+v", page)
	}
	args.Cursor = page.Cursor
	if err := c.GetRecentTrades(t.Context(), &args, &page); err != nil {
		t.Fatal(err)
	}
	if page.More || page.Cursor != "" || len(page.Data) != 1 || page.Data[0].TradeID != 2 {
		t.Fatalf("last trades page = %+v", page)
	}
	err := c.GetFundingHistory(t.Context(), &args, new(perps.HistoryPage[perps.FundingRate]))
	if err == nil || requests.Load() != 2 {
		t.Fatalf("funding history with a trade cursor made %d total requests, err = %v", requests.Load(), err)
	}
	args.Cursor = ""
	err = c.GetFundingHistory(t.Context(), &args, new(perps.HistoryPage[perps.FundingRate]))
	if err == nil || requests.Load() != 2 {
		t.Fatalf("funding history with a trade sort made %d total requests, err = %v", requests.Load(), err)
	}
}
