package clob

import (
	"bytes"
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/relayer"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestBuildV2NegRiskRouterTxs(t *testing.T) {
	const (
		eventID   = "0x0211111111111111111111111111111111000300000000000000000000"
		paddedEvt = eventID + "000000"
		condIdx3  = eventID + "0003"
		paddedC3  = condIdx3 + "00"
	)

	client := NewClient("", WithChainID(PolygonChainID))
	amount := big.NewInt(1_000_000)

	// 1. convert via ProtocolEventID vs padded ProtocolEventID vs ConditionID
	var tx1, tx2, tx3 CTFTransaction
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{ProtocolEventID: eventID, ConditionIndex: 3, Amount: amount}, &tx1); err != nil {
		t.Fatalf("BuildV2ConvertTx(eventID): %v", err)
	}
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{ProtocolEventID: paddedEvt, ConditionIndex: 3, Amount: amount}, &tx2); err != nil {
		t.Fatalf("BuildV2ConvertTx(paddedEvt): %v", err)
	}
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{ConditionID: paddedC3, Amount: amount}, &tx3); err != nil {
		t.Fatalf("BuildV2ConvertTx(conditionID): %v", err)
	}
	if !strings.EqualFold(tx1.To.Hex(), ContractAddressRouter) {
		t.Fatalf("convert to = %s, want %s", tx1.To.Hex(), ContractAddressRouter)
	}
	if !bytes.Equal(tx1.Data, tx2.Data) || !bytes.Equal(tx1.Data, tx3.Data) {
		t.Fatalf("convert calldata mismatch across eventID / padded / conditionID inputs")
	}
	wantConvertSel := crypto.Keccak256([]byte("convert(bytes29,uint16,uint256)"))[:4]
	if !bytes.Equal(tx1.Data[:4], wantConvertSel) {
		t.Fatalf("convert selector = %x, want %x", tx1.Data[:4], wantConvertSel)
	}
	unpacked, err := v2NegRiskRouterABI.Methods["convert"].Inputs.Unpack(tx1.Data[4:])
	if err != nil {
		t.Fatalf("unpack convert: %v", err)
	}
	if idx := unpacked[1].(uint16); idx != 3 {
		t.Fatalf("unpacked conditionIndex = %d, want 3", idx)
	}
	if gotAmt := unpacked[2].(*big.Int); gotAmt.Cmp(amount) != 0 {
		t.Fatalf("unpacked amount = %s, want %s", gotAmt, amount)
	}

	// 2. horizontalSplit
	var split1, split2 CTFTransaction
	if err := client.BuildV2HorizontalSplitTx(&V2HorizontalSplitRequest{ProtocolEventID: eventID, Amount: amount}, &split1); err != nil {
		t.Fatalf("BuildV2HorizontalSplitTx(eventID): %v", err)
	}
	if err := client.BuildV2HorizontalSplitTx(&V2HorizontalSplitRequest{ConditionID: condIdx3, Amount: amount}, &split2); err != nil {
		t.Fatalf("BuildV2HorizontalSplitTx(condID): %v", err)
	}
	wantSplitSel := crypto.Keccak256([]byte("horizontalSplit(bytes29,uint256)"))[:4]
	if !bytes.Equal(split1.Data[:4], wantSplitSel) || !bytes.Equal(split1.Data, split2.Data) {
		t.Fatalf("horizontalSplit mismatch: sel=%x", split1.Data[:4])
	}

	// 3. horizontalMerge
	var merge1, merge2 CTFTransaction
	if err := client.BuildV2HorizontalMergeTx(&V2HorizontalMergeRequest{ProtocolEventID: paddedEvt, Amount: amount}, &merge1); err != nil {
		t.Fatalf("BuildV2HorizontalMergeTx(paddedEvt): %v", err)
	}
	if err := client.BuildV2HorizontalMergeTx(&V2HorizontalMergeRequest{ConditionID: paddedC3, Amount: amount}, &merge2); err != nil {
		t.Fatalf("BuildV2HorizontalMergeTx(paddedC3): %v", err)
	}
	wantMergeSel := crypto.Keccak256([]byte("horizontalMerge(bytes29,uint256)"))[:4]
	if !bytes.Equal(merge1.Data[:4], wantMergeSel) || !bytes.Equal(merge1.Data, merge2.Data) {
		t.Fatalf("horizontalMerge mismatch: sel=%x", merge1.Data[:4])
	}

	// 4. Max uint16 index & max uint256 amount + non-zero resolution-chain bytes [27:29]
	const largestEventID = "0x0211111111111111111111111111111111ffff000000000000000000ff"
	var txMax CTFTransaction
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{
		ProtocolEventID: largestEventID,
		ConditionIndex:  65535,
		Amount:          new(big.Int).Set(uint256Max),
	}, &txMax); err != nil {
		t.Fatalf("BuildV2ConvertTx(max): %v", err)
	}
}

func TestBuildV2NegRiskValidation(t *testing.T) {
	const eventID = "0x0211111111111111111111111111111111000300000000000000000000"
	client := NewClient("", WithChainID(PolygonChainID))
	one := big.NewInt(1)

	invalidEventIDs := []string{
		"123",
		eventID + "000001",
		eventID + "000100",
		eventID + "010000",
		strings.Replace(eventID, "0x02", "0x01", 1),
		"0x0211111111111111111111111111111111000300000000000000010000", // non-zero reserved bit
		"0x0211111111111111111111111111111111000100000000000000000000", // arity < 2
	}
	for _, invalid := range invalidEventIDs {
		var tx CTFTransaction
		if err := client.BuildV2ConvertTx(&V2ConvertRequest{ProtocolEventID: invalid, ConditionIndex: 0, Amount: one}, &tx); err == nil {
			t.Fatalf("expected error for invalid eventID %s in convert", invalid)
		}
		if err := client.BuildV2HorizontalSplitTx(&V2HorizontalSplitRequest{ProtocolEventID: invalid, Amount: one}, &tx); err == nil {
			t.Fatalf("expected error for invalid eventID %s in horizontalSplit", invalid)
		}
		if err := client.BuildV2HorizontalMergeTx(&V2HorizontalMergeRequest{ProtocolEventID: invalid, Amount: one}, &tx); err == nil {
			t.Fatalf("expected error for invalid eventID %s in horizontalMerge", invalid)
		}
	}

	var tx CTFTransaction
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{ProtocolEventID: eventID, ConditionIndex: 4, Amount: one}, &tx); err == nil {
		t.Fatal("expected error for conditionIndex > arity")
	}
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{ConditionID: eventID + "0004", Amount: one}, &tx); err == nil {
		t.Fatal("expected error for derived conditionIndex > arity")
	}
	if err := client.BuildV2ConvertTx(&V2ConvertRequest{ProtocolEventID: eventID, ConditionIndex: 0, Amount: new(big.Int).Add(uint256Max, one)}, &tx); err == nil {
		t.Fatal("expected error for amount > uint256Max")
	}
}

func TestV2NegRiskWithDepositWallet(t *testing.T) {
	const condID = "0x02111111111111111111111111111111110003000000000000000000000002"
	signer, err := ParsePrivateKey(depositWalletTestPrivateKey)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	mock := &captureAccountParamsDepositWalletRelayer{paramsNonce: "5"}
	client := NewClient("", WithSigner(signer), WithChainID(PolygonChainID), WithRelayerSubmitter(mock))

	var out relayer.SubmitTransactionResponse
	err = client.V2ConvertWithDepositWallet(
		context.Background(),
		&V2ConvertRequest{ConditionID: condID, Amount: big.NewInt(500_000)},
		&DepositWalletCTFArgs{
			DepositWallet: "0x0000000000000000000000000000000000000002",
			Deadline:      "1760000000",
			SessionSigner: true,
		},
		&out,
	)
	if err != nil {
		t.Fatalf("V2ConvertWithDepositWallet: %v", err)
	}
	if mock.submitted == nil || mock.submitted.Type != relayer.NonceTypeWallet {
		t.Fatalf("expected WALLET submit, got %+v", mock.submitted)
	}
	if !strings.EqualFold(mock.submitted.DepositWalletParams.Calls[0].Target, ContractAddressRouter) {
		t.Fatalf("call target = %s, want Router", mock.submitted.DepositWalletParams.Calls[0].Target)
	}
}
