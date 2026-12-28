package clob

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestNormalizeV2ConditionID(t *testing.T) {
	t.Parallel()

	raw31 := "0x0118c6028f6cd2f391b4ffe4034d47af870000000000000000000000000000"
	got31, err := NormalizeV2ConditionID(raw31)
	if err != nil {
		t.Fatalf("31-byte condition id failed: %v", err)
	}
	raw32 := raw31 + "00"
	got32, err := NormalizeV2ConditionID(raw32)
	if err != nil {
		t.Fatalf("padded 32-byte condition id failed: %v", err)
	}
	if got31 != got32 {
		t.Fatalf("31-byte and padded 32-byte mismatch")
	}

	if _, err := NormalizeV2ConditionID(raw31 + "01"); err == nil {
		t.Fatal("expected error for padded bytes32 with non-zero trailing byte")
	}
	if _, err := NormalizeV2ConditionID(ZeroBytes32); err == nil {
		t.Fatal("expected error for zero condition id")
	}
}

func TestV2PositionBuildersAndApprovals(t *testing.T) {
	t.Parallel()

	client := NewClient("", WithChainID(PolygonChainID))
	condID := "0x0118c6028f6cd2f391b4ffe4034d47af87000000000000000000000000000000"

	var approveRouterTx CTFTransaction
	if err := client.BuildV2ApproveRouterCollateralTx(big.NewInt(1_000_000), &approveRouterTx); err != nil {
		t.Fatalf("BuildV2ApproveRouterCollateralTx failed: %v", err)
	}
	if approveRouterTx.To != common.HexToAddress(ContractAddressPUSD) {
		t.Fatalf("approveRouterTx.To = %s, want pUSD", approveRouterTx.To.Hex())
	}

	var approveExchPosTx CTFTransaction
	if err := client.BuildV2ApproveExchangePositionsTx(true, &approveExchPosTx); err != nil {
		t.Fatalf("BuildV2ApproveExchangePositionsTx failed: %v", err)
	}
	if approveExchPosTx.To != common.HexToAddress(ContractAddressPositionManager) {
		t.Fatalf("approveExchPosTx.To = %s, want PositionManager", approveExchPosTx.To.Hex())
	}

	var approveAutoRedeemTx CTFTransaction
	if err := client.BuildV2ApproveAutoRedeemerTx(true, &approveAutoRedeemTx); err != nil {
		t.Fatalf("BuildV2ApproveAutoRedeemerTx failed: %v", err)
	}
	if approveAutoRedeemTx.To != common.HexToAddress(ContractAddressPositionManager) {
		t.Fatalf("approveAutoRedeemTx.To = %s, want PositionManager", approveAutoRedeemTx.To.Hex())
	}

	var splitTx CTFTransaction
	if err := client.BuildV2SplitPositionTx(&V2SplitPositionRequest{
		ConditionID: condID,
		Amount:      big.NewInt(2_500_000),
	}, &splitTx); err != nil {
		t.Fatalf("BuildV2SplitPositionTx failed: %v", err)
	}
	if splitTx.To != common.HexToAddress(ContractAddressRouter) {
		t.Fatalf("splitTx.To = %s, want Router", splitTx.To.Hex())
	}

	var mergeTx CTFTransaction
	if err := client.BuildV2MergePositionsTx(&V2MergePositionsRequest{
		ConditionID: condID,
		Amount:      big.NewInt(1_000_000),
	}, &mergeTx); err != nil {
		t.Fatalf("BuildV2MergePositionsTx failed: %v", err)
	}
	if mergeTx.To != common.HexToAddress(ContractAddressRouter) {
		t.Fatalf("mergeTx.To = %s, want Router", mergeTx.To.Hex())
	}

	var redeemTx CTFTransaction
	if err := client.BuildV2RedeemPositionTx(&V2RedeemPositionRequest{
		ConditionID:  condID,
		OutcomeIndex: 1,
		Amount:       big.NewInt(1_000_000),
	}, &redeemTx); err != nil {
		t.Fatalf("BuildV2RedeemPositionTx failed: %v", err)
	}
	if redeemTx.To != common.HexToAddress(ContractAddressRouter) {
		t.Fatalf("redeemTx.To = %s, want Router", redeemTx.To.Hex())
	}

	if err := client.BuildV2RedeemPositionTx(&V2RedeemPositionRequest{
		ConditionID:  condID,
		OutcomeIndex: 2,
		Amount:       big.NewInt(1_000_000),
	}, &redeemTx); err == nil {
		t.Fatal("expected error for outcomeIndex=2")
	}
}

func TestV2GetPayoutRPC(t *testing.T) {
	t.Parallel()

	encodedPayout, err := v2PositionManagerABI.Methods["getPayout"].Outputs.Pack(big.NewInt(1_000_000))
	if err != nil {
		t.Fatalf("pack payout: %v", err)
	}

	rpcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any               `json:"id"`
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode rpc: %v", err)
		}
		if req.Method != "eth_call" {
			t.Fatalf("unexpected rpc method %q", req.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  hexutil.Encode(encodedPayout),
		})
	}))
	defer rpcSrv.Close()

	client := NewClient("", WithChainID(PolygonChainID), WithRPCURL(rpcSrv.URL))
	payout, err := client.V2GetPayout(context.Background(), "895257453734540292493143124621755605615887197499956109032745153687078305792", big.NewInt(1_000_000))
	if err != nil {
		t.Fatalf("V2GetPayout failed: %v", err)
	}
	if payout.Cmp(big.NewInt(1_000_000)) != 0 {
		t.Fatalf("payout = %s, want 1000000", payout.String())
	}
}

func TestSignOrderProtocolV2AndSessionSignerEnvelope(t *testing.T) {
	t.Parallel()

	signer, err := ParsePrivateKey("0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}

	baseOrder := func(sigType SignatureType, maker, orderSigner string) SignedOrder {
		return SignedOrder{
			Salt:          123456,
			Maker:         maker,
			Signer:        orderSigner,
			TokenID:       "895257453734540292493143124621755605615887197499956109032745153687078305792",
			MakerAmount:   "5000000",
			TakerAmount:   "10000000",
			Side:          Buy,
			SignatureType: sigType,
			Timestamp:     "1760000000000",
			Metadata:      ZeroBytes32,
			Builder:       ZeroBytes32,
		}
	}

	// EOA v1 vs v2 signatures must differ (domain version "2" vs "3" & CTF Exchange vs ExchangeV3).
	v1Order := baseOrder(SignatureTypeEOA, signer.Address().Hex(), signer.Address().Hex())
	v2Order := baseOrder(SignatureTypeEOA, signer.Address().Hex(), signer.Address().Hex())
	if err := SignOrder(signer, PolygonChainID, &v1Order, WithSignOrderProtocolV2(false)); err != nil {
		t.Fatalf("SignOrder v1 failed: %v", err)
	}
	if err := SignOrder(signer, PolygonChainID, &v2Order, WithSignOrderProtocolV2(true)); err != nil {
		t.Fatalf("SignOrder v2 failed: %v", err)
	}
	if v1Order.Signature == v2Order.Signature {
		t.Fatal("expected Protocol V2 EOA signature to differ from V1 signature")
	}

	// POLY_1271 v2 owner vs session-signer envelope.
	dw := common.HexToAddress("0x1111111111111111111111111111111111111111")
	dwV2Order := baseOrder(SignatureTypePoly1271, dw.Hex(), dw.Hex())
	if err := SignOrder(signer, PolygonChainID, &dwV2Order, WithSignOrderProtocolV2(true)); err != nil {
		t.Fatalf("SignOrder POLY_1271 v2 failed: %v", err)
	}
	sessionV2Order := baseOrder(SignatureTypePoly1271, dw.Hex(), dw.Hex())
	if err := SignOrder(signer, PolygonChainID, &sessionV2Order, WithSignOrderProtocolV2(true), WithSignOrderSessionSigner(true)); err != nil {
		t.Fatalf("SignOrder POLY_1271 v2 session signer failed: %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(sessionV2Order.Signature), "6492649264926492649264926492649264926492649264926492649264926492") {
		t.Fatalf("session signer signature missing ERC-6492 magic suffix: %s", sessionV2Order.Signature)
	}
	decoded, err := hex.DecodeString(strings.TrimPrefix(sessionV2Order.Signature, "0x"))
	if err != nil {
		t.Fatalf("decode session sig: %v", err)
	}
	if len(decoded) <= len(dwV2Order.Signature)/2 {
		t.Fatalf("expected wrapped session signature to be longer than raw deposit wallet signature")
	}
}
