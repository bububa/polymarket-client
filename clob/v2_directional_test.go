package clob

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestV2DirectionalIDParsingAndValidation(t *testing.T) {
	// Official directional event ID from ts-sdk tests: module 0x04, bucketCount 6, zero reserved bits.
	const eventHex = "0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000"

	eventID, bucketCount, err := NormalizeV2DirectionalEventID(eventHex)
	if err != nil {
		t.Fatalf("NormalizeV2DirectionalEventID(bytes29): %v", err)
	}
	if bucketCount != 6 {
		t.Fatalf("bucketCount = %d, want 6", bucketCount)
	}

	// Zero-padded bytes32 form accepted
	eventID32, bucketCount32, err := NormalizeV2DirectionalEventID(eventHex + "000000")
	if err != nil || eventID32 != eventID || bucketCount32 != 6 {
		t.Fatalf("NormalizeV2DirectionalEventID(bytes32): id=%x buckets=%d err=%v", eventID32, bucketCount32, err)
	}

	// Non-zero trailing bytes rejected
	if _, _, err := NormalizeV2DirectionalEventID(eventHex + "000001"); err == nil {
		t.Fatal("expected error for non-zero padded bytes32 directional event ID")
	}

	// Wrong module byte (0x02 neg-risk) rejected
	if _, _, err := NormalizeV2DirectionalEventID("0x024f3ac2e5a585735d4292855e9eb6b238000600000000000000000000"); err == nil {
		t.Fatal("expected error for non-0x04 module prefix")
	}

	// Non-zero reserved byte [19:27] rejected
	if _, _, err := NormalizeV2DirectionalEventID("0x044f3ac2e5a585735d4292855e9eb6b238000601000000000000000000"); err == nil {
		t.Fatal("expected error for non-zero reserved bits")
	}

	// Bucket count < 2 or > 0x7fff rejected
	if _, _, err := NormalizeV2DirectionalEventID("0x044f3ac2e5a585735d4292855e9eb6b238000100000000000000000000"); err == nil {
		t.Fatal("expected error for bucketCount=1")
	}
	if _, _, err := NormalizeV2DirectionalEventID("0x044f3ac2e5a585735d4292855e9eb6b238800000000000000000000000"); err == nil {
		t.Fatal("expected error for bucketCount=0x8000")
	}

	// Bucket condition (index 2 < 6)
	parsedEv, bc, kind, idx, err := ParseV2DirectionalConditionID(eventHex + "0002")
	if err != nil || parsedEv != eventID || bc != 6 || kind != DirectionalInstrumentBucket || idx != 2 {
		t.Fatalf("bucket condition: ev=%x bc=%d kind=%q idx=%d err=%v", parsedEv, bc, kind, idx, err)
	}

	// Void condition (index == 6)
	_, _, kind, idx, err = ParseV2DirectionalConditionID(eventHex + "000600")
	if err != nil || kind != DirectionalInstrumentVoid || idx != 6 {
		t.Fatalf("void condition: kind=%q idx=%d err=%v", kind, idx, err)
	}

	// Threshold condition (0x8000 | 3 => line 3)
	_, _, kind, idx, err = ParseV2DirectionalConditionID(eventHex + "8003")
	if err != nil || kind != DirectionalInstrumentThreshold || idx != 3 {
		t.Fatalf("threshold condition: kind=%q idx=%d err=%v", kind, idx, err)
	}
	if !IsV2DirectionalConditionID(eventHex + "8001") {
		t.Fatal("expected IsV2DirectionalConditionID=true for threshold line 1")
	}

	// Invalid conditions: bucket index 7 > 6, threshold line 0, threshold line 6 >= 6
	for _, bad := range []string{eventHex + "0007", eventHex + "8000", eventHex + "8006"} {
		if IsV2DirectionalConditionID(bad) {
			t.Fatalf("expected invalid directional condition ID %s", bad)
		}
	}
}

func TestV2DirectionalTxBuildersAndWrappers(t *testing.T) {
	const eventHex = "0x044f3ac2e5a585735d4292855e9eb6b238000600000000000000000000"
	const condHex = eventHex + "8001"

	client := NewClient("", WithChainID(PolygonChainID))
	contracts, err := Contracts(PolygonChainID)
	if err != nil {
		t.Fatalf("Contracts: %v", err)
	}

	// 1. splitDirectional ABI selector & packed arguments
	var splitTx CTFTransaction
	err = client.BuildV2SplitDirectionalTx(&V2SplitDirectionalRequest{
		ConditionID: condHex,
		LowLine:     1,
		HighLine:    4,
		Amount:      big.NewInt(2_500_000),
	}, &splitTx)
	if err != nil {
		t.Fatalf("BuildV2SplitDirectionalTx: %v", err)
	}
	if splitTx.To != contracts.Router {
		t.Fatalf("splitTx.To = %s, want Router %s", splitTx.To.Hex(), contracts.Router.Hex())
	}
	wantSplitSel := crypto.Keccak256([]byte("splitDirectional(bytes29,uint256,uint256,uint256)"))[:4]
	if !bytes.Equal(splitTx.Data[:4], wantSplitSel) {
		t.Fatalf("splitDirectional selector = %x, want %x", splitTx.Data[:4], wantSplitSel)
	}
	vals, err := v2DirectionalRouterABI.Methods["splitDirectional"].Inputs.Unpack(splitTx.Data[4:])
	if err != nil {
		t.Fatalf("unpack splitDirectional: %v", err)
	}
	gotEv := vals[0].([29]byte)
	if "0x"+hex.EncodeToString(gotEv[:]) != eventHex {
		t.Fatalf("unpacked eventId = 0x%x, want %s", gotEv, eventHex)
	}
	if vals[1].(*big.Int).Uint64() != 1 || vals[2].(*big.Int).Uint64() != 4 || vals[3].(*big.Int).Uint64() != 2_500_000 {
		t.Fatalf("unpacked args = %v", vals)
	}

	// 2. mergeDirectional ABI selector & packed arguments
	var mergeTx CTFTransaction
	err = client.BuildV2MergeDirectionalTx(&V2MergeDirectionalRequest{
		ProtocolEventID: eventHex,
		LowLine:         2,
		HighLine:        5,
		Amount:          big.NewInt(1_000_000),
	}, &mergeTx)
	if err != nil {
		t.Fatalf("BuildV2MergeDirectionalTx: %v", err)
	}
	wantMergeSel := crypto.Keccak256([]byte("mergeDirectional(bytes29,uint256,uint256,uint256)"))[:4]
	if !bytes.Equal(mergeTx.Data[:4], wantMergeSel) {
		t.Fatalf("mergeDirectional selector = %x, want %x", mergeTx.Data[:4], wantMergeSel)
	}

	// 3. Line & amount validation guards
	if err := client.BuildV2SplitDirectionalTx(&V2SplitDirectionalRequest{ProtocolEventID: eventHex, LowLine: 0, HighLine: 3, Amount: big.NewInt(1)}, &splitTx); err == nil {
		t.Fatal("expected error for lowLine=0")
	}
	if err := client.BuildV2SplitDirectionalTx(&V2SplitDirectionalRequest{ProtocolEventID: eventHex, LowLine: 3, HighLine: 3, Amount: big.NewInt(1)}, &splitTx); err == nil {
		t.Fatal("expected error for lowLine >= highLine")
	}
	if err := client.BuildV2SplitDirectionalTx(&V2SplitDirectionalRequest{ProtocolEventID: eventHex, LowLine: 1, HighLine: 6, Amount: big.NewInt(1)}, &splitTx); err == nil {
		t.Fatal("expected error for highLine >= bucketCount")
	}
	if err := client.BuildV2MergeDirectionalTx(&V2MergeDirectionalRequest{ConditionID: condHex, ProtocolEventID: eventHex, LowLine: 1, HighLine: 2, Amount: big.NewInt(1)}, &mergeTx); err == nil {
		t.Fatal("expected error when both ConditionID and ProtocolEventID are set")
	}

	// 4. Deposit Wallet execution wrapper submits WALLET batch targeting Router
	signer, err := ParsePrivateKey("0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	var submitted relayer.SubmitTransactionRequest
	relayerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/account/transactions/params":
			_, _ = w.Write([]byte(`{"nonce":"5","address":"0x1111111111111111111111111111111111111111"}`))
		case "/submit":
			if err := json.NewDecoder(r.Body).Decode(&submitted); err != nil {
				t.Fatalf("decode submit: %v", err)
			}
			_, _ = w.Write([]byte(`{"transactionID":"tx-dir-1","state":"STATE_NEW"}`))
		default:
			t.Fatalf("unexpected relayer path %s", r.URL.Path)
		}
	}))
	defer relayerSrv.Close()

	walletClient := NewClient("",
		WithChainID(PolygonChainID),
		WithSigner(signer),
		WithRelayerClient(relayer.New(relayer.Config{Host: relayerSrv.URL})),
	)
	var resp relayer.SubmitTransactionResponse
	err = walletClient.V2MergeDirectionalWithDepositWallet(
		context.Background(),
		&V2MergeDirectionalRequest{ProtocolEventID: eventHex, LowLine: 1, HighLine: 3, Amount: big.NewInt(1_000_000)},
		&DepositWalletCTFArgs{
			DepositWallet: common.HexToAddress("0x2222222222222222222222222222222222222222").Hex(),
			Deadline:      "1893456000",
		},
		&resp,
	)
	if err != nil {
		t.Fatalf("V2MergeDirectionalWithDepositWallet: %v", err)
	}
	if resp.TransactionID != "tx-dir-1" || submitted.Type != relayer.NonceTypeWallet {
		t.Fatalf("unexpected relayer submit: resp=%+v submitted=%+v", resp, submitted)
	}
}
