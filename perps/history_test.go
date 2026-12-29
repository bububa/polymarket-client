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
		{name: "null record", body: `{"data":[null],"more":true,"cursor":"next"}`},
		{name: "empty record", body: `{"data":[{}],"more":true,"cursor":"next"}`},
		{name: "missing continuation cursor", body: `{"data":[],"more":true}`},
		{name: "repeated continuation cursor", body: `{"data":[],"more":true,"cursor":"opaque+"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			c := perps.New(perps.Config{Host: srv.URL})
			out := perps.BookHistoryPage{More: true, Cursor: "prior"}
			if err := c.GetBookHistory(t.Context(), &perps.BookHistoryParams{Cursor: "opaque+"}, &out); err == nil {
				t.Fatal("accepted malformed book history page")
			}
			if out.Cursor != "prior" || !out.More {
				t.Fatalf("invalid book history page overwrote output: %+v", out)
			}
			trades := perps.HistoryPage[perps.Trade]{More: true, Cursor: "prior"}
			if err := c.GetRecentTrades(t.Context(), &perps.HistoryParams{Cursor: "opaque+"}, &trades); err == nil {
				t.Fatal("accepted malformed trade history page")
			}
			if trades.Cursor != "prior" || !trades.More {
				t.Fatalf("invalid trade history page overwrote output: %+v", trades)
			}
		})
	}
}

func TestBookHistoryRequiresCompleteSnapshots(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, row string
		valid     bool
	}{
		{name: "null", row: `null`},
		{name: "missing timestamp", row: `{"bids":[],"asks":[]}`},
		{name: "missing asks", row: `{"timestamp":0,"bids":[]}`},
		{name: "null bids", row: `{"timestamp":0,"bids":null,"asks":[]}`},
		{name: "zero timestamp and empty sides", row: `{"timestamp":0,"bids":[],"asks":[]}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"data":[`+tc.row+`],"more":true,"cursor":"next"}`)
			}))
			defer srv.Close()
			client := perps.New(perps.Config{Host: srv.URL})
			out := perps.BookHistoryPage{Data: []perps.BookSnapshot{{Timestamp: 42}}, More: true, Cursor: "prior"}
			err := client.GetBookHistory(t.Context(), &perps.BookHistoryParams{Cursor: "prior"}, &out)
			if tc.valid {
				if err != nil || out.Cursor != "next" || !out.More || len(out.Data) != 1 || out.Data[0].Timestamp != 0 ||
					out.Data[0].Bids == nil || out.Data[0].Asks == nil {
					t.Fatalf("valid book history = %+v, %v", out, err)
				}
			} else if err == nil || out.Cursor != "prior" || !out.More || len(out.Data) != 1 || out.Data[0].Timestamp != 42 {
				t.Fatalf("invalid book history changed output: %+v, %v", out, err)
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
			_, _ = io.WriteString(w, `{"data":[{"trade_id":1,"instrument_id":7,"side":"long","price":"2","quantity":"1","timestamp":1500,"settlement":false,"hash":"0x"}],"more":true,"cursor":"`+token+`"}`)
		case token:
			_, _ = io.WriteString(w, `{"data":[{"trade_id":2,"instrument_id":7,"side":"short","price":"2","quantity":"1","timestamp":1500,"settlement":false,"hash":"0x"}],"more":false}`)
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

func TestRecentTradesRejectsInvalidRowsBeforeAdvancing(t *testing.T) {
	t.Parallel()
	const valid = `{"trade_id":0,"instrument_id":0,"side":"long","price":"2","quantity":"1","timestamp":0,"settlement":false,"hash":"0x"}`
	for _, tc := range []struct{ name, row string }{
		{"incomplete trade", `{"trade_id":1,"instrument_id":0}`},
		{"different instrument", `{"trade_id":1,"instrument_id":7,"side":"long","price":"2","quantity":"1","timestamp":0,"settlement":false,"hash":"0x"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"data":[`+valid+`,`+tc.row+`],"more":true,"cursor":"next"}`)
			}))
			defer srv.Close()
			c := perps.New(perps.Config{Host: srv.URL})
			out := perps.HistoryPage[perps.Trade]{Data: []perps.Trade{{TradeID: 42}}, Cursor: "prior"}
			err := c.GetRecentTrades(t.Context(), &perps.HistoryParams{Cursor: "prior"}, &out)
			if err == nil || out.Cursor != "prior" || out.More || len(out.Data) != 1 || out.Data[0].TradeID != 42 {
				t.Fatalf("invalid trade page changed output: %+v, %v", out, err)
			}
		})
	}
}

func TestFundingHistoryRequiresRatesAndTimestamps(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, row string
		valid     bool
	}{
		{name: "missing rate", row: `{"timestamp":0}`},
		{name: "null timestamp", row: `{"funding_rate":"0","timestamp":null}`},
		{name: "explicit zeros", row: `{"funding_rate":"0","timestamp":0}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"data":[`+tc.row+`],"more":true}`)
			}))
			defer srv.Close()
			c := perps.New(perps.Config{Host: srv.URL})
			out := perps.HistoryPage[perps.FundingRate]{Data: []perps.FundingRate{{Timestamp: 42}}, Cursor: "prior"}
			err := c.GetFundingHistory(t.Context(), &perps.HistoryParams{}, &out)
			if tc.valid {
				if err != nil || out.Cursor != "" || !out.More || len(out.Data) != 1 ||
					out.Data[0].FundingRate != "0" || out.Data[0].Timestamp != 0 {
					t.Fatalf("valid funding page = %+v, %v", out, err)
				}
			} else if err == nil || out.Cursor != "prior" || out.More || len(out.Data) != 1 || out.Data[0].Timestamp != 42 {
				t.Fatalf("invalid funding page changed output: %+v, %v", out, err)
			}
		})
	}
}
