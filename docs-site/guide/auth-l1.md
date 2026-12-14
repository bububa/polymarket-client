# L1 Authentication — Wallet Signatures

L1 authentication uses EIP-712 signatures from your Polygon wallet to verify identity.

## When It's Used

- `CreateAPIKey` — generate a new API key
- `DeriveAPIKey` — recover an existing API key

## Setup

Use `clob.ParsePrivateKey` (never import `internal/polyauth`):

```go
import "github.com/bububa/polymarket-client/clob"

signer, err := clob.ParsePrivateKey("your-hex-private-key")
if err != nil {
    panic(err)
}

client := clob.NewClient("",
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID), // 137
)
```

## Creating an API Key

```go
nonce := time.Now().UnixNano()
var creds clob.Credentials
err := client.CreateAPIKey(ctx, nonce, &creds)
// creds.Key, creds.Secret, creds.Passphrase
```

The returned `Credentials` are used for L2 requests (trading).
