package ws

import "testing"

var benchBookPayload = []byte(`{"event_type":"book","asset_id":"12345678901234567890","market":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","bids":[{"price":"0.49","size":"120.5"},{"price":"0.48","size":"250.0"},{"price":"0.47","size":"500.0"}],"asks":[{"price":"0.51","size":"95.0"},{"price":"0.52","size":"300.0"},{"price":"0.53","size":"600.0"}],"timestamp":"1760000000000","hash":"0xdeadbeef","epoch":"ep-1","seq":42,"min_order_size":"5","tick_size":"0.01","neg_risk":false,"last_trade_price":"0.50"}`)

func BenchmarkWSDecodeBook(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		events := decodeSingleObject(benchBookPayload)
		if len(events) != 1 || events[0].err != nil {
			b.Fatalf("decode failed: %+v", events)
		}
	}
}
