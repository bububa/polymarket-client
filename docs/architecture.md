# Architecture

Polymarket Client is a pure-Go SDK wrapping seven Polymarket HTTP APIs (`clob`, `combo`, `relayer`, `data`, `gamma`, `bridge`, `perps`) and four WebSocket APIs (`clob/ws`, `clob/ws/polybolt`, `combo/ws`, `perps/ws`), targeting Polygon mainnet. Applications consume it as a Go module.

## System Context (C4 Level 1)

```mermaid
graph TB
    subgraph "Your Application"
        APP["Your Go Application\n(uses polymarket-client)"]
    end

    subgraph "Polymarket Ecosystem"
        CLOB["CLOB v2 & Protocol V2 API\nclob.polymarket.com\nOrder matching"]
        COMBO["Combos RFQ API\ncombos-rfq-*.polymarket.com\nCombinatorial RFQ & collateral return"]
        RELAYER["Relayer API\nrelayer-v2.polymarket.com\nOn-chain tx submission & session keys"]
        DATA["Data API v2\ndata-api.polymarket.com\nPositions, trades, activity"]
        GAMMA["Gamma API\ngamma-api.polymarket.com\nMarkets, events, search"]
        BRIDGE["Bridge API\nbridge.polymarket.com\nCross-chain bridging"]
        PERPS["Perps API\napi.perpetuals.polymarket.com\nPerps trading, funding & account programs"]
        PERPSWS["Perps WebSocket\nws.perpetuals.polymarket.com/v1/ws\nMarket & account updates, trading commands"]
        WS["CLOB WebSocket\nws-subscriptions-clob.polymarket.com\nMarket, user & sports streams"]
        POLYBOLT["PolyBolt WebSocket\nws-live-v2.polymarket.com/ws\nCrypto, equity, TWAP & esports"]
        COMBOWS["Combos Quoter WebSocket\ncombos-rfq-gateway-quoter.polymarket.com/ws/rfq\nAuthenticated RFQ quoting"]
    end

    subgraph "Blockchain"
        POLY["Polygon\nChain ID 137\npUSD, CTF & Protocol V2 PositionManager"]
        RPC["Polygon RPC\npolygon-rpc.com\nOn-chain reads & direct tx"]
    end

    subgraph "Auth Infrastructure"
        EIP["EIP-712 & HMAC Signing\nL1 wallet signatures\nL2 & Builder HMAC"]
    end

    APP -->|HTTP REST| CLOB
    APP -->|HTTP REST| COMBO
    APP -->|HTTP REST| RELAYER
    APP -->|HTTP REST| DATA
    APP -->|HTTP REST| GAMMA
    APP -->|HTTP REST| BRIDGE
    APP -->|HTTP REST| PERPS
    APP -->|WebSocket| PERPSWS
    APP -->|WebSocket| WS
    APP -->|WebSocket| POLYBOLT
    APP -->|WebSocket| COMBOWS

    APP -->|EIP-712 + HMAC| EIP
    EIP -->|Signatures| CLOB
    EIP -->|Signatures| COMBO
    EIP -->|Signatures| RELAYER

    CLOB -->|CTF / V2 / Wallet batches| RELAYER
    RELAYER -->|Submit tx| POLY
    APP -->|On-chain reads & tx| RPC
```

## Container Diagram (C4 Level 2)

```mermaid
graph TB
    subgraph "polymarket-client Library"
        subgraph "Public Packages"
            CLOBPKG["clob/\nCLOB v2 & Protocol V2 Client"]
            WSPKG["clob/ws/ & clob/ws/polybolt/\nWebSocket & PolyBolt Clients"]
            COMBOPKG["combo/ & combo/ws/\nCombinatorial RFQ Client"]
            RELAYERPKG["relayer/\nRelayer & Session Keys Client"]
            DATAPKG["data/\nData API v2 Client (22 routes)"]
            GAMMAPKG["gamma/\nGamma API Client"]
            BRIDGEPKG["bridge/\nBridge API Client (5 routes)"]
            PERPSPKG["perps/\nPerps HTTP client & deposit call builder"]
            PERPSWSPKG["perps/ws/\nPerps WebSocket client"]
            TYPESPKG["shared/\nShared scalar types\nString, Int, Float64, Decimal, Time"]
        end

        subgraph "Internal Packages"
            POLYHTTP["polyhttp/\nShared HTTP client & APIError"]
            POLYAUTH["polyauth/\nEIP-712 signing & HMAC headers"]
        end

        CLOBPKG -->|uses| POLYHTTP
        CLOBPKG -->|uses| POLYAUTH
        CLOBPKG -->|submits via| RELAYERPKG
        WSPKG -->|uses types| CLOBPKG
        COMBOPKG -->|uses| POLYHTTP
        COMBOPKG -->|uses| POLYAUTH
        RELAYERPKG -->|uses| POLYHTTP
        RELAYERPKG -->|uses| POLYAUTH
        DATAPKG -->|uses| POLYHTTP
        GAMMAPKG -->|uses| POLYHTTP
        BRIDGEPKG -->|uses| POLYHTTP
        PERPSPKG -->|uses| POLYHTTP
        PERPSPKG -->|uses| POLYAUTH
        PERPSPKG -->|uses Polygon contract addresses| CLOBPKG
        PERPSWSPKG -->|uses credentials and signed trades| PERPSPKG
        CLOBPKG -->|uses types| TYPESPKG
    end

    style POLYHTTP fill:#ffd,#stroke:#666
    style POLYAUTH fill:#ffd,#stroke:#666
    style TYPESPKG fill:#ffd,#stroke:#666
```

## Authentication Flow

CLOB uses three-tier authentication with increasing privilege. Perps uses
[proxy credentials and operation-specific signatures](perps-development.md#鉴权签名与资金).

```mermaid
sequenceDiagram
    participant App as Your Application
    participant CLOB as CLOB Client
    participant Auth as polyauth
    participant API as Polymarket API

    %% AuthNone
    rect rgb(220, 255, 220)
    Note over App,API: AuthNone (0) — Public endpoints
    App->>CLOB: GetSimplifiedMarkets(ctx, cursor, &page)
    CLOB->>API: GET /simplified-markets (no auth headers)
    API-->>CLOB: 200 OK
    CLOB-->>App: Page[SimplifiedMarket]
    end

    %% AuthL1
    rect rgb(255, 255, 200)
    Note over App,API: AuthL1 (1) — Wallet-signed (e.g. CreateAPIKey)
    App->>CLOB: CreateAPIKey(ctx, nonce, &creds)
    CLOB->>Auth: WriteL1Headers(dst, signer, chainID, ts, nonce)
    Auth-->>CLOB: POLY_ADDRESS, POLY_SIGNATURE, POLY_TIMESTAMP, POLY_NONCE
    CLOB->>API: POST /auth/api-key (EIP-712 signed headers)
    API-->>CLOB: 200 OK → {apiKey, secret, passphrase}
    CLOB-->>App: Credentials
    end

    %% AuthL2
    rect rgb(255, 200, 200)
    Note over App,API: AuthL2 (2) — Full trading (orders, trades)
    App->>CLOB: PostOrder(ctx, &req, &resp)
    CLOB->>Auth: WriteL2Headers(dst, signer, creds, ts, method, path, body)
    Auth-->>CLOB: POLY_ADDRESS, POLY_SIGNATURE, POLY_TIMESTAMP, POLY_API_KEY, POLY_PASSPHRASE
    CLOB->>API: POST /order (HMAC-SHA256 headers)
    API-->>CLOB: 200 OK → {orderID, status, tradeIDs}
    CLOB-->>App: PostOrderResponse
    end
```

## Package Dependency Graph

```mermaid
graph LR
    subgraph "Public API Surface"
        A["clob/"]
        B["clob/ws/"]
        BP["clob/ws/polybolt/"]
        CB["combo/ & combo/ws/"]
        C["relayer/"]
        D["data/"]
        E["gamma/"]
        F["bridge/"]
        G["shared/"]
    end

    subgraph "Internal"
        H["polyhttp/"]
        I["polyauth/"]
    end

    subgraph "External"
        J["go-ethereum"]
        K["coder/websocket"]
    end

    A --> C
    A --> H
    A --> I
    A --> G
    B --> A
    B --> K
    BP --> A
    BP --> G
    BP --> K
    CB --> A
    CB --> C
    CB --> G
    CB --> H
    CB --> I
    CB --> K
    C --> G
    C --> H
    C --> I
    D --> G
    D --> H
    E --> G
    E --> H
    F --> G
    F --> H
    I --> J
```

## Request Processing Pipeline

Every HTTP request flows through this pipeline:

```mermaid
flowchart LR
    A["Client method\n(e.g. GetClobMarketInfo)"] --> B["Build URL + query params"]
    B --> C["Marshal body\n(if POST/DELETE)"]
    C --> D["Create http.Request"]
    D --> E{"Auth level?"}

    E -->|0 (None)| F["No auth headers"]
    E -->|1 (L1)| G["polyauth.WriteL1Headers()\nEIP-712 signature"]
    E -->|2 (L2)| H["polyauth.WriteL2Headers()\nAPI key + HMAC-SHA256"]

    F --> I["Execute via polyhttp\n(32 MiB bounded read)"]
    G --> I
    H --> I
    I --> J{"Status 2xx?"}
    J -->|2xx| K["Unmarshal JSON\n→ caller out *T"]
    J -->|non-2xx| L["Return *APIError\nwith status, code, RetryAfter"]
```

## Key Type System

Polymarket returns numeric values as both raw JSON numbers **and** decimal strings. The SDK uses shared scalar types from `shared/` to handle these encodings.

```mermaid
classDiagram
    class Decimal {
        +decimal.Decimal
        +UnmarshalJSON(data) error
        +MarshalJSON() []byte, error
    }

    class Float64 {
        <<float64>>
        +UnmarshalJSON(data) error
        +MarshalJSON() []byte, error
    }

    class String {
        <<string>>
        +UnmarshalJSON(data) error
        +MarshalJSON() []byte, error
        +String() string
    }

    class Page~T~ {
        +[]T Data
        +string NextCursor
        +Int Limit
        +Int Count
    }

    Decimal --|> json.Marshaler
    Float64 --|> json.Marshaler
    String --|> json.Marshaler
    Page : Generic CLOB pagination
```

- **`shared.Decimal`** embeds `decimal.Decimal`, reads quoted and native numbers, and writes exact decimal strings.
- **`shared.Float64`** — defined `float64` type accepting both `"0.50"` and `0.50` (rejects `NaN`/`Inf`)
- **`shared.String`** — defined `string` type normalizing strings, numbers, and booleans
- **`shared.Page[T]`** — generic CLOB pagination with `NextCursor`, `Limit`, and `Count` (`data/` uses `data.Page[T]` with nested `Pagination`)

## WebSocket Architecture

```mermaid
stateDiagram-v2
    [*] --> Initializing
    Initializing --> Connecting: ConnectMarket / ConnectUser
    Connecting --> Subscribing: connection opened
    Subscribing --> Receiving: subscription sent
    Receiving --> Receiving: book / price / order / trade
    Receiving --> Reconnecting: connection lost or stale timeout
    Receiving --> Rotating: max connection lifetime
    Rotating --> Receiving: make-before-break swap
    Reconnecting --> Subscribing: reconnected & replayed
    Receiving --> Disconnected: Close() or autoReconnect=false
    Disconnected --> [*]
```

The WebSocket clients (`clob/ws`, `clob/ws/polybolt`, `combo/ws`) use `github.com/coder/websocket` with elevated read limits (`SetReadLimit`), maintain a read loop in a goroutine, and deliver decoded updates through `Events()` and asynchronous errors through `Errors()`. Reconnection in `clob/ws` and `clob/ws/polybolt` is automatic by default with exponential backoff and subscription replay.

## CLOB–Relayer Integration

The CLOB client can optionally be configured with a Relayer client for on-chain CTF, Protocol V2, and Deposit Wallet operations:

```mermaid
sequenceDiagram
    participant User as User App
    participant CLOB as CLOB Client
    participant Relayer as Relayer Client
    participant Polygon as Polygon Network

    User->>CLOB: SubmitRelayerTransaction(ctx, req, &out)
    CLOB->>CLOB: Check relayer client is configured
    CLOB->>Relayer: SubmitTransaction(ctx, req, &out)
    Relayer->>Relayer: Add RELAYER_API_KEY or POLY_BUILDER_* headers
    Relayer->>Polygon: POST /submit
    Polygon-->>Relayer: {transactionID, state}
    Relayer-->>CLOB: SubmitTransactionResponse
    CLOB-->>User: out populated
```

This is configured via `clob.WithRelayerClient(relayerClient)` or `clob.WithRelayerSubmitter(submitter)`. Without it, `SubmitRelayerTransaction` returns `"polymarket: relayer client is not configured"`.
