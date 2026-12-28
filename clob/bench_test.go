package clob

import (
	"math/big"
	"testing"
	"time"
)

func BenchmarkSignOrder(b *testing.B) {
	signer, err := ParsePrivateKey("0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	if err != nil {
		b.Fatal(err)
	}
	client := NewClient("", WithSigner(signer))
	salt := big.NewInt(123456789)
	now := time.UnixMilli(1760000000000)
	order := SignedOrder{
		Maker:         signer.Address().Hex(),
		Signer:        signer.Address().Hex(),
		TokenID:       "12345678901234567890",
		MakerAmount:   "50000000",
		TakerAmount:   "100000000",
		Side:          Buy,
		SignatureType: SignatureTypeEOA,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := client.SignOrder(&order, WithSignOrderSalt(salt), WithSignOrderTime(now)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCLOBQueryValues(b *testing.B) {
	params := &TradeParams{
		ID:           "trade-123",
		MakerAddress: "0x1111111111111111111111111111111111111111",
		Market:       "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		AssetID:      "9876543210",
		Before:       1760000000,
		After:        1750000000,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q := params.toQuery()
		if len(q) != 6 {
			b.Fatalf("unexpected query len %d", len(q))
		}
	}
}
