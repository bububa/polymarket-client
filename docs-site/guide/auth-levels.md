# Authentication Levels

Polymarket uses three authentication tiers (plus optional Readonly API keys) to control API access:

```mermaid
graph LR
    A["AuthNone (0)"] -->|"Add signer"| B["AuthL1 (1)"]
    B -->|"Add API key + secret + passphrase"| C["AuthL2 (2)"]
```

| Level | Headers Used | Required Setup | Capabilities |
|---|---|---|---|
| **AuthNone (0)** | None | Nothing | Read market data, order books, prices |
| **AuthL1 (1)** | `POLY_ADDRESS`, `POLY_SIGNATURE`, `POLY_TIMESTAMP`, `POLY_NONCE` | `WithSigner(signer)` | Create/derive API keys |
| **AuthL2 (2)** | `POLY_ADDRESS`, `POLY_API_KEY`, `POLY_PASSPHRASE`, `POLY_TIMESTAMP`, `POLY_SIGNATURE` (HMAC-SHA256) | `WithSigner` + `WithCredentials` | Orders, trades, heartbeats, wallet-open-orders, session signers |

## Setting Up Authentication

```go
signer, err := clob.ParsePrivateKey("your-hex-private-key")
if err != nil {
    panic(err)
}

client := clob.NewClient("",
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID), // 137
)

// Step 1: Create API key (L1)
var creds clob.Credentials
err = client.CreateAPIKey(ctx, nonce, &creds)

// Step 2: Use credentials for L2
client = clob.NewClient("",
    clob.WithCredentials(creds),
    clob.WithSigner(signer),
    clob.WithChainID(clob.PolygonChainID),
)
```

See [L1](/guide/auth-l1) and [L2](/guide/auth-l2) guides for details.
