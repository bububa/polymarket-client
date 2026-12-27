package gamma

import (
	"encoding/json"
	"testing"
)

var benchGammaMarketJSON = []byte(`{"id":999,"question":"Will BTC exceed 100k?","conditionId":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","slug":"btc-100k","version":"v2","resolutionStatus":"active","outcomes":"[\"Yes\",\"No\"]","outcomePrices":"[\"0.62\",\"0.38\"]","positionIds":["1001","1002"],"volume":"125000.50","liquidity":"42000.25","active":true,"closed":false}`)

func BenchmarkGammaMarketUnmarshal(b *testing.B) {
	var m Market
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := json.Unmarshal(benchGammaMarketJSON, &m); err != nil {
			b.Fatal(err)
		}
	}
}
