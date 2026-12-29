package perps

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bububa/polymarket-client/perps/internal/signing"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const stage4Secret = "stage-four-fixture-secret"

func stage4Credentials() *Credentials {
	return &Credentials{Proxy: testProxy, Secret: stage4Secret}
}

func jsonTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func checkStage4Request(t *testing.T, r *http.Request, method, path string, private bool, query string) {
	t.Helper()
	if r.Method != method || r.URL.Path != path || r.URL.RawQuery != query {
		t.Errorf("request = %s %s, want %s %s (query %q)", r.Method, r.URL, method, path, query)
	}
	proxy, secret := r.Header.Get(proxyHeader), r.Header.Get(secretHeader)
	if private && (proxy != testProxy || secret != stage4Secret) {
		t.Error("missing proxy authentication")
	}
	if !private && (proxy != "" || secret != "") {
		t.Error("unexpected proxy authentication")
	}
}

func checkAccountOp(t *testing.T, data apitypes.TypedData, name string, args []any) {
	t.Helper()
	encoded, err := signing.Pack([]any{name, args})
	if err != nil {
		t.Fatal(err)
	}
	want := crypto.Keccak256Hash(encoded).Hex()
	if data.PrimaryType != "Op" || data.Message["data"] != want || data.Domain.VerifyingContract != "" ||
		data.Domain.ChainId == nil || (*big.Int)(data.Domain.ChainId).Cmp(big.NewInt(137)) != 0 {
		t.Fatalf("%s typed data = %+v", name, data)
	}
}

// stage4Route checks the request and lets the caller assert the decoded result.
type stage4Route struct {
	name, method, path, query string
	private                   bool
	body, response            string
	call                      func(*testing.T, *Client)
}

func testStage4Routes(t *testing.T, routes []stage4Route) {
	t.Helper()
	for _, tt := range routes {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkStage4Request(t, r, tt.method, tt.path, tt.private, tt.query)
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != tt.body {
					t.Errorf("request body = %q, %v; want %q", body, err, tt.body)
				}
				_, _ = fmt.Fprint(w, tt.response)
			}))
			defer server.Close()
			tt.call(t, New(Config{Host: server.URL, Credentials: stage4Credentials()}))
		})
	}
}

func stage4Read[T any](call func(context.Context, *Client, *T) error, valid func(T) bool) func(*testing.T, *Client) {
	return func(t *testing.T, client *Client) {
		t.Helper()
		var result T
		if err := call(t.Context(), client, &result); err != nil || !valid(result) {
			t.Fatalf("response = %+v, %v", result, err)
		}
	}
}
