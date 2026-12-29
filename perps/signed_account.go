package perps

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/bububa/polymarket-client/perps/internal/signing"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

type signedAccountBody struct {
	Operation signedAccountOperation `json:"op,omitzero"`
	Signature string                 `json:"sig,omitempty"`
	Salt      *uint64                `json:"salt,omitempty"`
	Timestamp int64                  `json:"ts,omitempty"`
	Label     string                 `json:"label,omitempty"`
}

type signedAccountOperation struct {
	Type string `json:"type,omitempty"`
	Args any    `json:"args,omitempty"`
}

type operationStatus struct {
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

func accountSigningSalt(ctx context.Context, signer Signer) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if signer == nil || signer.Address() == (common.Address{}) {
		return 0, errors.New("perps: account operation signer is required")
	}
	var entropy [8]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return 0, fmt.Errorf("perps: generate account operation salt: %w", err)
	}
	return binary.BigEndian.Uint64(entropy[:]), nil
}

func prepareAccountOp(
	ctx context.Context, signer Signer, body *signedAccountBody, args []any,
) (json.RawMessage, error) {
	compact, err := signing.Pack([]any{body.Operation.Type, args})
	if err != nil {
		return nil, err
	}
	data := proxyTypedData(polygonID, "Op", []apitypes.Type{{Name: "data", Type: "bytes32"}},
		apitypes.TypedDataMessage{"data": crypto.Keccak256Hash(compact).Hex()}, *body.Salt, body.Timestamp)
	return signAccountBody(ctx, signer, body, &data)
}

func signAccountBody(
	ctx context.Context, signer Signer, body *signedAccountBody, data *apitypes.TypedData,
) (json.RawMessage, error) {
	signature, err := signer.SignTypedData(ctx, data)
	if err != nil {
		return nil, fmt.Errorf("perps: sign %s: %w", body.Operation.Type, err)
	}
	if signature == "" {
		return nil, errors.New("perps: signer returned an empty signature")
	}
	body.Signature = signature
	return json.Marshal(body)
}

func receiptRejection(status operationStatus) *APIError {
	if status.Status == "err" && status.Error != "" {
		return &APIError{StatusCode: http.StatusOK, Code: status.Error}
	}
	return nil
}

func indeterminateAccountRejection(code string) bool {
	switch code {
	case "signature_already_used", "service_unavailable", "internal_error":
		return true
	default:
		return false
	}
}

func submitAccountWrite[T any](
	ctx context.Context, c *Client, method, path string, payload json.RawMessage, out *T, unknown error,
) error {
	err := signedRequest(ctx, c, method, path, []byte(payload), out, unknown)
	if api, ok := errors.AsType[*APIError](err); ok && api.StatusCode == http.StatusRequestTimeout &&
		!errors.Is(err, unknown) {
		return fmt.Errorf("%w: %w", unknown, err)
	}
	return err
}
