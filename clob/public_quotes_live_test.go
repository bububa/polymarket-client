//go:build live

package clob

import (
	"context"
	"flag"
	"strings"
	"testing"
	"time"
)

var liveTokens = flag.String("live-tokens", "", "two comma-separated active CLOB asset IDs")

// TestLiveBatchQuotes uses only unauthenticated reads. Select liquid tokens
// with a recent trade and both sides of the book.
func TestLiveBatchQuotes(t *testing.T) {
	if *liveTokens == "" {
		t.Skip("provide -live-tokens=A,B")
	}
	ids := strings.Split(*liveTokens, ",")
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Fatal("expected two distinct tokens")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c := NewClient("")
	books, err := c.GetOrderBooksByQuery(ctx, ids)
	if err != nil || len(books) != 2 {
		t.Fatalf("books: %d, %v", len(books), err)
	}
	mids, err := c.GetMidpointsByQuery(ctx, ids)
	if err != nil || len(mids) != 2 {
		t.Fatalf("midpoints: %d, %v", len(mids), err)
	}
	last, err := c.GetLastTradesPricesByQuery(ctx, ids)
	if err != nil || len(last) != 2 {
		t.Fatalf("last trades: %d, %v", len(last), err)
	}
	prices, err := c.GetPricesByQuery(ctx, []string{ids[0], ids[0], ids[1]}, []Side{Buy, Sell, Sell})
	if err != nil || len(prices) != 2 {
		t.Fatalf("prices: %d, %v", len(prices), err)
	}
	for _, id := range ids {
		if string(books[0].AssetID) != id && string(books[1].AssetID) != id {
			t.Errorf("missing book for %s", id)
		}
		if string(last[0].TokenID) != id && string(last[1].TokenID) != id {
			t.Errorf("missing last trade for %s", id)
		}
		if _, ok := mids[id]; !ok {
			t.Errorf("missing midpoint for %s", id)
		}
		if _, ok := prices[id][Sell]; !ok {
			t.Errorf("missing SELL for %s", id)
		}
	}
	if _, ok := prices[ids[0]][Buy]; !ok {
		t.Error("missing BUY")
	}
}
