package ws_test

import (
	"fmt"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/clob/ws"
)

// ExampleClient_RefreshOrderBook keeps independent books for mirrored outcomes.
// Run the handlers on a single consumer and clear books on disconnect.
func ExampleClient_RefreshOrderBook() {
	type book struct {
		levels map[clob.Side]map[clob.Float64]clob.Float64
		last   ws.OrderBookSequence
	}
	books := make(map[string]*book)
	snapshot := func(event ws.BookEvent) {
		seq, ok := event.Sequence()
		previous := books[event.AssetID]
		if ok && previous != nil && previous.last.Epoch == seq.Epoch && previous.last.Value > seq.Value {
			return
		}
		levels := map[clob.Side]map[clob.Float64]clob.Float64{clob.Buy: {}, clob.Sell: {}}
		for _, bid := range event.Bids {
			levels[clob.Buy][bid.Price] = bid.Size
		}
		for _, ask := range event.Asks {
			levels[clob.Sell][ask.Price] = ask.Size
		}
		books[event.AssetID] = &book{levels: levels, last: seq}
	}
	// In a live consumer call client.RefreshOrderBook(ctx, id) and handle errors.
	refresh := func(id string) { fmt.Println("refresh", id) }
	change := func(event ws.PriceChangeEvent) {
		b := books[event.AssetID]
		if b == nil {
			return
		} // Still waiting for the snapshot.
		seq, numbered := event.Sequence()
		if b.last.Epoch != "" {
			if numbered && b.last.Epoch == seq.Epoch && seq.Value <= b.last.Value {
				return
			}
			if !numbered || seq.Epoch != b.last.Epoch || seq.Value != b.last.Value+1 {
				delete(books, event.AssetID)
				refresh(event.AssetID)
				return
			}
		}
		levels := b.levels[event.Side]
		if event.Size == 0 {
			delete(levels, event.Price)
		} else {
			levels[event.Price] = event.Size
		}
		b.last = seq
	}
	snapshot(ws.BookEvent{AssetID: "A", Epoch: "one", Seq: new(clob.Uint64(0))})
	snapshot(ws.BookEvent{AssetID: "B"}) // A snapshot without seq clears the previous counter.
	tick := ws.PriceChangeEvent{AssetID: "A", Side: clob.Buy, Price: 0.5, Size: 2, Epoch: "one", Seq: new(clob.Uint64(1))}
	change(tick)
	tick.Size = 0
	change(tick) // Duplicate.
	fmt.Println(books["A"].levels[clob.Buy][0.5])
	tick.Seq = new(clob.Uint64(3))
	change(tick) // Gap.
	change(tick) // Discard until the next snapshot.
	tick.AssetID = "B"
	change(tick) // First numbered change after an unnumbered snapshot.
	tick.Epoch = "two"
	change(tick) // Publisher restart.
	// Output:
	// 2
	// refresh A
	// refresh B
}
