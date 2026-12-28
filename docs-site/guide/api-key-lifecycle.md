# API Key Lifecycle

## Creating

Use L1 auth to create a new API key:

```go
var creds clob.Credentials
err := client.CreateAPIKey(ctx, nonce, &creds)
```

Store `Key`, `Secret`, and `Passphrase` securely — the secret is only returned once.

## Deriving (Recovery)

If you have the original nonce, you can derive an existing key:

```go
var creds clob.Credentials
err := client.DeriveAPIKey(ctx, nonce, &creds)
```

## Listing All Keys

Requires L2 auth:

```go
keys, err := client.GetAPIKeys(ctx)
```

## Deleting

`DeleteAPIKey` revokes the **currently authenticated** API key (using the key configured in `WithCredentials`):

```go
err := client.DeleteAPIKey(ctx)
```

## API Key Rotation

```text
1. Create new API key (L1)
2. Update your application with the new credentials
3. Delete the old API key (L2, authenticated with the OLD key you want to revoke)
```

:::warning
Never commit API secrets to version control. Use environment variables or a secrets manager.
:::
