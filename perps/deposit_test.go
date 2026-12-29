package perps_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/bububa/polymarket-client/perps"
	"github.com/bububa/polymarket-client/relayer"
)

func ExampleBuildDepositCalls() {
	// Test fixture: use your configured wallet signer and relayer in production.
	const key = "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const wallet = "0x9965507D1a55bcC2695C58ba16FB37d819B0A4dc"
	owner, err := clob.ParsePrivateKey(key)
	if err != nil {
		panic(err)
	}
	hash := "0x" + strings.Repeat("ab", 32)
	var statusPolls, historyReads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/account/transactions/params":
			if r.URL.Query().Get("type") != "WALLET" || r.URL.Query().Get("address") != owner.Address().Hex() {
				http.Error(w, "wrong wallet nonce request", http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprintf(w, `{"address":%q,"nonce":"9"}`, owner.Address().Hex())
		case "/submit":
			var body relayer.SubmitTransactionRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				body.Type != relayer.NonceTypeWallet || body.Nonce != "9" || body.Signature == "" ||
				body.DepositWalletParams == nil || len(body.DepositWalletParams.Calls) != 2 {
				http.Error(w, "invalid deposit batch", http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprint(w, `{"transactionID":"deposit-1","state":"STATE_NEW"}`)
		case "/v1/account/transactions/deposit-1":
			state := relayer.StateMined
			if statusPolls.Add(1) > 1 {
				state = relayer.StateConfirmed
			}
			_, _ = fmt.Fprintf(w, `{"transaction_id":"deposit-1","transaction_hash":%q,"state":%q}`, hash, state)
		case "/v1/account/deposits":
			if r.URL.Query().Get("hash") != hash || r.Header.Get("polymarket-secret") != "fixture-secret" {
				http.Error(w, "missing deposit history filter or credentials", http.StatusBadRequest)
				return
			}
			if historyReads.Add(1) == 1 {
				_, _ = fmt.Fprint(w, `{"data":[],"more":false}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"hash":%q,"asset":"pUSD","amount":"10","status":"confirmed"}],"more":false}`, hash)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls, err := perps.BuildDepositCalls(&perps.DepositParams{
		Account: owner.Address().Hex(), Amount: big.NewInt(10_000_000), Allowance: big.NewInt(0),
	})
	if err != nil {
		panic(err)
	}
	r := relayer.New(relayer.Config{Host: server.URL})
	walletClient := clob.NewClient("", clob.WithSigner(owner), clob.WithRelayerClient(r))
	var submitted relayer.SubmitTransactionResponse
	err = walletClient.DepositWalletBatch(ctx, &clob.DepositWalletBatchArgs{
		DepositWallet: wallet,
		Deadline:      strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10),
		Calls:         calls,
	}, &submitted)
	if err != nil {
		panic(err)
	}
	status := relayer.AccountTransactionStatus{TransactionID: submitted.TransactionID}
	if err := r.WaitAccountTransaction(ctx, time.Millisecond, &status); err != nil {
		panic(err)
	}
	fmt.Println("Chain:", status.State)

	client := perps.New(perps.Config{
		Host: server.URL, Credentials: &perps.Credentials{Proxy: wallet, Secret: "fixture-secret"},
	})
	filter := &perps.TransferHistoryParams{Hash: status.TransactionHash}
	var history perps.HistoryPage[perps.Deposit]
	if err := client.GetDeposits(ctx, filter, &history); err != nil {
		panic(err)
	}
	fmt.Println("Perps deposits at first read:", len(history.Data))
	if err := client.GetDeposits(ctx, filter, &history); err != nil {
		panic(err)
	}
	fmt.Println("Perps:", history.Data[0].Status)

	// Output:
	// Chain: STATE_CONFIRMED
	// Perps deposits at first read: 0
	// Perps: confirmed
}
