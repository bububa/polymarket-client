package shared

import (
	"encoding/json"
	"testing"
)

func BenchmarkSharedFlexMarshalUnmarshal(b *testing.B) {
	type sample struct {
		ID    Int     `json:"id"`
		Price Float64 `json:"price"`
		Seq   Uint64  `json:"seq"`
		Name  String  `json:"name"`
	}
	in := sample{ID: 42, Price: 0.625, Seq: 987654321, Name: "polymarket"}
	raw := []byte(`{"id":"42","price":"0.625","seq":"987654321","name":"polymarket"}`)
	var out sample
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.Marshal(&in); err != nil {
			b.Fatal(err)
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			b.Fatal(err)
		}
	}
}
