package clob

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
)

// The reference file is signed independently by the official Python SDK.
func TestUnifiedSDKProtocolV2Signatures(t *testing.T) {
	raw, err := os.ReadFile("../testdata/golden/polymarket-client/protocol_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]string
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	signer, err := ParsePrivateKey("0x" + strings.Repeat("01", 32))
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient("", WithSigner(signer))
	session := NewClient("", WithSigner(signer), WithSessionSigner(true))
	wallet := "0x" + strings.Repeat("22", 20)
	for _, kind := range []SignatureType{SignatureTypeEOA, SignatureTypeProxy, SignatureTypeGnosisSafe, SignatureTypePoly1271} {
		order := SignedOrder{Maker: wallet, TokenID: "1", MakerAmount: "1000000", TakerAmount: "500000", Side: Buy, Salt: 1, Timestamp: "1790000000000", SignatureType: kind}
		if kind == SignatureTypeEOA {
			order.Maker = signer.Address().Hex()
		}
		if err := c.SignOrder(&order, WithSignOrderProtocolV2(true)); err != nil {
			t.Fatal(err)
		}
		if order.Signature != golden[fmt.Sprintf("order_%d", kind)] {
			t.Errorf("type %d differs from %s", kind, golden["sdk"])
		}
		if kind == SignatureTypePoly1271 {
			dedicated := order
			dedicated.Signature = ""
			if err := session.SignDepositWalletOrder(&dedicated, common.HexToAddress(wallet), WithSignOrderProtocolV2(true)); err != nil {
				t.Fatal(err)
			}
			if dedicated.Signature != golden["session_order"] {
				t.Error("deposit wallet session order differs from SDK")
			}
			if err := session.SignOrder(&order, WithSignOrderProtocolV2(true)); err != nil {
				t.Fatal(err)
			}
			if order.Signature != golden["session_order"] {
				t.Error("session order differs from SDK")
			}
		}
	}
	batch := DepositWalletBatchArgs{DepositWallet: wallet, Nonce: "42", Deadline: "1800000000", Calls: []relayer.DepositWalletCall{
		{Target: "0x" + strings.Repeat("33", 20), Value: "0", Data: "0xdeadbeef"},
		{Target: "0x" + strings.Repeat("44", 20), Value: "0", Data: "0x01020304"},
	}}
	for _, key := range []string{"batch", "session_batch"} {
		client := c
		if key == "session_batch" {
			client = session
		}
		var req relayer.SubmitTransactionRequest
		if err := client.DepositWalletBatchRelayerRequest(t.Context(), &batch, &req); err != nil {
			t.Fatal(err)
		}
		if req.Signature != golden[key] {
			t.Errorf("%s differs from SDK", key)
		}
	}
}
