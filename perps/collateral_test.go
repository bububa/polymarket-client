package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const fundingDestination = "0x9965507D1a55bcC2695C58ba16FB37d819B0A4dc"

func TestWithdrawSignatureOfficialVector(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	// Polymarket py-sdk test_withdraw_signature_matches_typescript_vector.
	args := collateralArgs{
		Account: "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266",
		Token:   clob.ContractAddressPUSD,
		Amount:  "10000000",
		To:      fundingDestination,
	}
	data := withdrawalTypedData(args, 77, 1751500000)
	signature, err := signer.SignTypedData(t.Context(), &data)
	const expected = "0x75b6d0d9572921ed71d2a13fd3585dbd34326d9b503edaca08e3bf72dcd7bb43" +
		"7fe67378df001fc9e4352063a87d9e0a690599bf0ed6849ec00660e6f28cfa1c1b"
	if err != nil || signature != expected {
		t.Fatalf("signature = %s, %v", signature, err)
	}
}

func TestSubmitWithdrawal(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	const timestamp = 1751500000
	params := &WithdrawalParams{Owner: signer, Amount: big.NewInt(10_000_000), To: fundingDestination}
	signed, err := prepareWithdrawal(t.Context(), params, 0, timestamp)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkStage4Request(t, r, http.MethodPost, withdrawPath, false, "")
		var body struct {
			Operation struct {
				Type string         `json:"type,omitempty"`
				Args collateralArgs `json:"args,omitempty"`
			} `json:"op,omitzero"`
			Signature string  `json:"sig,omitempty"`
			Salt      *uint64 `json:"salt,omitempty"`
			Timestamp int64   `json:"ts,omitempty"`
		}
		err := json.NewDecoder(r.Body).Decode(&body)
		want := collateralArgs{Account: signer.Address().Hex(), Token: clob.ContractAddressPUSD, Amount: "10000000", To: fundingDestination}
		if err != nil || body.Operation.Type != "withdraw" || body.Operation.Args != want || body.Signature == "" ||
			body.Salt == nil || *body.Salt != 0 || body.Timestamp != timestamp {
			t.Errorf("withdraw body = %+v, %v", body, err)
		}
		fmt.Fprint(w, `{"status":"ok","withdraw_id":9007199254740993}`)
	}))
	defer server.Close()
	client := New(Config{Host: server.URL, Credentials: stage4Credentials()})
	var receipt CollateralReceipt
	if err := client.SubmitCollateral(t.Context(), signed, &receipt); err != nil ||
		receipt.WithdrawalID == nil || *receipt.WithdrawalID != 9007199254740993 || receipt.TransferID != nil {
		t.Fatalf("receipt = %+v, %v", receipt, err)
	}
}

// recordingAccountSigner records the typed data boundary without changing signing.
type recordingAccountSigner struct {
	Signer
	data apitypes.TypedData
}

func (s *recordingAccountSigner) SignTypedData(ctx context.Context, data *apitypes.TypedData) (string, error) {
	s.data = *data
	return s.Signer.SignTypedData(ctx, data)
}

func TestInternalTransferLostReceiptAndExactReplay(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	proxy := &recordingAccountSigner{Signer: signer}
	const sourceOwner = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
	params := &InternalTransferParams{
		Signer: proxy, Account: sourceOwner, Amount: "250.50000000000000000001", To: fundingDestination, Label: "rebalance-01",
	}
	signed, err := PrepareInternalTransfer(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	fields := []any{sourceOwner, clob.ContractAddressPUSD, params.Amount, fundingDestination}
	checkAccountOp(t, proxy.data, "internalTransfer", fields)

	var calls int
	var firstBody string
	transport := tradeTestTransport(func(r *http.Request) (*http.Response, error) {
		checkStage4Request(t, r, http.MethodPost, internalTransferPath, false, "")
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		calls++
		if calls == 1 {
			firstBody = string(body)
			for _, field := range []string{`"amount":"250.50000000000000000001"`, `"label":"rebalance-01"`,
				`"account":"` + sourceOwner + `"`, `"to":"` + fundingDestination + `"`} {
				if !strings.Contains(firstBody, field) {
					t.Errorf("transfer body missing %s: %s", field, firstBody)
				}
			}
			return nil, io.ErrUnexpectedEOF
		}
		if string(body) != firstBody {
			t.Errorf("replay changed signed bytes")
		}
		return jsonTestResponse(http.StatusOK, `{"status":"ok","transfer_id":9007199254740993}`), nil
	})
	client := New(Config{HTTPClient: &http.Client{Transport: transport}})
	old := uint64(73)
	receipt := CollateralReceipt{WithdrawalID: &old}
	err = client.SubmitCollateral(t.Context(), signed, &receipt)
	if !errors.Is(err, ErrCollateralResultUnknown) || !errors.Is(err, io.ErrUnexpectedEOF) || calls != 1 ||
		receipt.WithdrawalID != &old {
		t.Fatalf("lost receipt = %+v, %v; calls=%d", receipt, err, calls)
	}
	params.Amount = "1" // Preparation already owns the bytes.
	if err := client.SubmitCollateral(t.Context(), signed, &receipt); err != nil || calls != 2 ||
		receipt.WithdrawalID != nil || receipt.TransferID == nil || *receipt.TransferID != 9007199254740993 {
		t.Fatalf("transfer receipt = %+v, %v; calls=%d", receipt, err, calls)
	}
}

func TestCollateralResponseClassification(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := PrepareInternalTransfer(t.Context(), &InternalTransferParams{
		Signer: signer, To: fundingDestination, Amount: "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		status  int
		body    string
		code    string
		unknown bool
	}{
		{"address book preflight", 503, `{"status":"err","error":"address_book_unavailable"}`, "address_book_unavailable", false},
		{"generic unavailable", 503, `{"status":"err","error":"service_unavailable"}`, "service_unavailable", true},
		{"request timeout", 408, `{"status":"err","error":"request_timeout"}`, "request_timeout", true},
		{"signature consumed", 422, `{"status":"err","error":"signature_already_used"}`, "signature_already_used", true},
		{"allowlist rejection", 403, `{"status":"err","error":"withdrawal_not_allowlisted"}`, "withdrawal_not_allowlisted", false},
		{"engine rejection", 200, `{"status":"err","error":"insufficient_transfer_balance","transfer_id":77}`, "insufficient_transfer_balance", false},
		{"missing ID", 200, `{"status":"ok"}`, "", true},
		{"wrong ID field", 200, `{"status":"ok","withdraw_id":1}`, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(test.status)
				fmt.Fprint(w, test.body)
			}))
			defer server.Close()
			client := New(Config{Host: server.URL})
			prior := uint64(9)
			out := CollateralReceipt{TransferID: &prior}
			err := client.SubmitCollateral(t.Context(), signed, &out)
			if err == nil || errors.Is(err, ErrCollateralResultUnknown) != test.unknown || out.TransferID != &prior {
				t.Fatalf("receipt = %+v, err = %v", out, err)
			}
			if test.code != "" {
				api, ok := errors.AsType[*APIError](err)
				if !ok || api.Code != test.code || (test.status != 200 && api.RetryAfter != time.Second) {
					t.Fatalf("API error = %+v, %v", api, err)
				}
			}
		})
	}
}

func TestBuildDepositCalls(t *testing.T) {
	amount := big.NewInt(10_000_000)
	params := &DepositParams{Account: fundingDestination, Amount: amount, Allowance: big.NewInt(0)}
	calls, err := BuildDepositCalls(params)
	if err != nil || len(calls) != 2 {
		t.Fatalf("calls = %+v, %v", calls, err)
	}
	if calls[0].Target != clob.ContractAddressPUSD || calls[1].Target != clob.ContractAddressPerpsDeposit ||
		calls[0].Value != "0" || calls[1].Value != "0" {
		t.Fatalf("targets or values = %+v", calls)
	}
	approval := hexutil.MustDecode(calls[0].Data)
	deposit := hexutil.MustDecode(calls[1].Data)
	approved, err := depositABI.Methods["approve"].Inputs.Unpack(approval[4:])
	if err != nil || calls[0].Data[:10] != "0x095ea7b3" || approved[0] != common.HexToAddress(clob.ContractAddressPerpsDeposit) ||
		approved[1].(*big.Int).Cmp(clob.MaxApprovalAmount()) != 0 {
		t.Fatalf("approval = %v, %v", approved, err)
	}
	deposited, err := depositABI.Methods["deposit"].Inputs.Unpack(deposit[4:])
	if err != nil || deposited[0] != common.HexToAddress(clob.ContractAddressPUSD) ||
		deposited[1].(*big.Int).Cmp(amount) != 0 || deposited[2] != common.HexToAddress(fundingDestination) {
		t.Fatalf("deposit = %v, %v", deposited, err)
	}
	params.Allowance = amount
	approvedCalls, err := BuildDepositCalls(params)
	if err != nil || len(approvedCalls) != 1 || approvedCalls[0] != calls[1] {
		t.Fatalf("with allowance = %+v, %v", approvedCalls, err)
	}
	params.Amount = big.NewInt(9_999_999)
	if _, err := BuildDepositCalls(params); err == nil {
		t.Fatal("below-minimum deposit built")
	}
}
