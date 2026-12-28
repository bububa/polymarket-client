package polybolt

import (
	"encoding/json"
	"testing"
)

func BenchmarkPolyBoltDecodeCryptoPoint(b *testing.B) {
	env := &Envelope{
		V:       1,
		Channel: ChannelPriceCrypto,
		Seq:     101,
		TS:      1765000000000,
		Payload: json.RawMessage(`{"symbol":"btcusd","value":"95000.25","full_accuracy_value":"95000.25","timestamp":1765000000000,"source":"chainlink","received_at":1765000000100,"is_carried_forward":false}`),
	}
	var out CryptoPoint
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := env.DecodeCryptoPoint(&out); err != nil {
			b.Fatal(err)
		}
	}
}
