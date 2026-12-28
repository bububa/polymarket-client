# Relayer Integration

The Relayer API submits pre-signed `SAFE`, `SAFE-CREATE`, `PROXY`, `WALLET`, and `WALLET-CREATE` transactions to Polygon on the user's behalf, plus Deposit Wallet session-key authorizations/revocations.

## Direct Relayer Usage

```go
import "github.com/bububa/polymarket-client/relayer"

relayerClient := relayer.New(relayer.Config{
    Credentials: &relayer.Credentials{
        APIKey:  "your-relayer-api-key",
        Address: "0xYourWalletAddress",
    },
})

var req relayer.SubmitTransactionRequest
err := relayerClient.SafeSubmitTransactionRequest(ctx, signer, &relayer.SafeSubmitTransactionArgs{
    ChainID: clob.PolygonChainID,
    Transactions: []relayer.SafeTransaction{
        {To: "0xTarget", Operation: relayer.OperationCall, Data: "0x...", Value: "0"},
    },
}, &req)

var resp relayer.SubmitTransactionResponse
err = relayerClient.SubmitTransaction(ctx, &req, &resp)
// Poll WaitTransaction with resp.TransactionID until STATE_MINED / STATE_CONFIRMED:
var tx relayer.Transaction
err = relayerClient.WaitTransaction(ctx, resp.TransactionID, 2*time.Second, &tx)
```

## Through CLOB Client (Recommended for Deposit Wallets, CTF & V2 Positions)

```go
clobClient := clob.NewClient("",
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID),
    clob.WithRelayerClient(relayerClient),
)

var deployResp relayer.SubmitTransactionResponse
err := clobClient.DeployDepositWallet(ctx, &deployResp)

// Derive Deposit Wallet address (ERC-1967 Beacon by default; or auto-detect on-chain)
beaconAddr, _ := clob.DeriveDepositWalletAddress(signer.Address(), clob.PolygonChainID)
resolvedAddr, _ := clobClient.ResolveDepositWalletAddress(ctx, signer.Address())
_ = beaconAddr
_ = resolvedAddr

// Deploy a Gnosis Safe via SAFE-CREATE (EIP-712 CreateProxy)
var safeResp relayer.SubmitTransactionResponse
err = relayerClient.DeploySafe(ctx, signer, &relayer.SafeCreateSubmitTransactionArgs{
    ChainID: clob.PolygonChainID,
}, &safeResp)
```

## Querying Transactions & Wallet Deployment

```go
// By ID
tx := relayer.Transaction{TransactionID: "tx-id"}
err := relayerClient.GetTransaction(ctx, &tx)
fmt.Println(tx.TransactionHash, tx.ProxyAddress)

// Recent transactions (requires auth)
txs, err := relayerClient.GetRecentTransactions(ctx)

// Check Safe (default) or Deposit Wallet deployment
safeDeployed := relayer.SafeDeployedResponse{Address: "0xSafe"}
err = relayerClient.IsDeployed(ctx, &safeDeployed)

walletDeployed := relayer.SafeDeployedResponse{Address: "0xDepositWallet"}
err = relayerClient.IsDeployed(ctx, &walletDeployed, relayer.NonceTypeWallet)
```
