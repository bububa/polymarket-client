package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const (
	testProxy = "0x9965507D1a55bcC2695C58ba16FB37d819B0A4dc"
	testOwner = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	testKey   = "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// These vectors are from py-sdk's test_perps_signing_golden.py, generated
// by the official TypeScript SDK.
func TestProxySignatures(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data apitypes.TypedData
		want string
	}{
		{
			createProxyTypedData(137, testProxy, 1752000000000, 4242, 1751500000007),
			"0x64e2d5aef2aeb5e58072ebb63f8419ba0f89d1de34635a007ef648db9e6ac6f301997797def6e6a5b118f09fb1da0e3f58a55c34a871968e13227ae40eabf9341c",
		},
		{
			deleteProxyTypedData(137, testProxy, 55, 1751500000006),
			"0x2f6400725b8af890a69b8c47fe9d2b100d15714a73a13a92b15187909d1c108051dc906b8ec65cfc4d161c579df7b2cb9c6f7efea30dc238cfd7526fd3b797c01c",
		},
	} {
		got, err := signer.SignTypedData(t.Context(), &tc.data)
		if err != nil || got != tc.want {
			t.Fatalf("%s signature = %q, %v", tc.data.PrimaryType, got, err)
		}
	}
}

func TestProxyLifecycle(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	owner := signer.Address().Hex()
	expiry := time.Now().Add(time.Hour).UnixMilli()
	const secret = "mock-proxy-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info/registered":
			if r.Method != http.MethodGet || r.URL.Query().Get("address") != owner ||
				r.Header.Get(secretHeader) != "" {
				t.Error("invalid registration request")
			}
			fmt.Fprint(w, `{"registered":true}`)
		case "/v1/account/credentials":
			if r.Method != http.MethodGet || r.Header.Get(proxyHeader) != testProxy || r.Header.Get(secretHeader) != secret {
				t.Error("invalid credential metadata request")
			}
			fmt.Fprintf(w, `{"address":%q,"keys":[{"proxy":%q,"expiry":%d,"label":"read-only:local"}]}`,
				strings.ToLower(owner), strings.ToLower(testProxy), expiry-1)
		case proxyPath:
			if r.Header.Get(secretHeader) != "" {
				t.Error("signed proxy write sent a secret header")
			}
			var body proxyRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			if body.Operation.Args.Proxy != testProxy || body.Salt == nil {
				t.Errorf("invalid proxy request: %+v", body.Operation)
				return
			}
			var td apitypes.TypedData
			switch r.Method {
			case http.MethodPost:
				if body.Operation.Type != "createProxy" || body.Operation.Args.Owner != owner ||
					body.Operation.Args.Expiry != expiry || body.Label != "read-only:local" || body.Code != "TEST" {
					t.Errorf("create request = %+v", body)
				}
				td = createProxyTypedData(137, testProxy, expiry, *body.Salt, body.Timestamp)
				fmt.Fprintf(w, `{"status":"ok","secret":%q}`, secret)
			case http.MethodDelete:
				if body.Operation.Type != "deleteProxy" || body.Operation.Args.Owner != "" || body.Operation.Args.Expiry != 0 {
					t.Errorf("revoke request = %+v", body)
				}
				td = deleteProxyTypedData(137, testProxy, *body.Salt, body.Timestamp)
				fmt.Fprint(w, `{"status":"ok"}`)
			default:
				t.Errorf("unexpected method %s", r.Method)
				return
			}
			want, err := signer.SignTypedData(r.Context(), &td)
			if err != nil || body.Signature != want {
				t.Errorf("request signature differs from typed data: %v", err)
			}
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := t.Context()
	client := New(Config{Host: srv.URL})
	if registered, err := client.GetRegistration(ctx, owner); err != nil || !registered {
		t.Fatalf("registration = %t, %v", registered, err)
	}
	var created Credentials
	params := CreateProxyParams{Signer: signer, Proxy: testProxy, Expiry: expiry, Label: "read-only:local", Code: "TEST"}
	if err := client.CreateProxy(ctx, &params, &created); err != nil || created.Secret != secret || created.Expiry != expiry {
		t.Fatalf("create credentials: %v", err)
	}
	private := New(Config{Host: srv.URL, Credentials: &created})
	created.Secret = "modified"
	var verified Credentials
	if err := private.ValidateCredentials(ctx, owner, &verified); err != nil ||
		verified.Expiry != expiry-1 || verified.Secret != secret {
		t.Fatalf("validate credentials: %v", err)
	}
	if err := private.ValidateCredentials(ctx, testOwner, &verified); !errors.Is(err, ErrCredentialMismatch) {
		t.Fatalf("unexpected mismatch error: %v", err)
	}
	if err := private.RevokeProxy(ctx, &RevokeProxyParams{Signer: signer, Proxy: testProxy}); err != nil {
		t.Fatal(err)
	}
}

func TestProxyWriteUnknownResult(t *testing.T) {
	signer, err := ParsePrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method {
					t.Errorf("method = %s", r.Method)
				}
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close()
			}))
			defer srv.Close()
			client := New(Config{Host: srv.URL})
			out := Credentials{Secret: "prior"}
			var err error
			if method == http.MethodPost {
				err = client.CreateProxy(t.Context(), &CreateProxyParams{Signer: signer, Proxy: testProxy}, &out)
			} else {
				err = client.RevokeProxy(t.Context(), &RevokeProxyParams{Signer: signer, Proxy: testProxy})
			}
			if !errors.Is(err, ErrProxyResultUnknown) || out.Secret != "prior" {
				t.Fatalf("want unknown result and untouched output, got %v", err)
			}
		})
	}
}

func TestPrivateHTTPCredentialIsolation(t *testing.T) {
	const secret = "mock-header-secret"
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("private request followed a redirect")
	}))
	defer redirect.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info/ping":
			if r.Header.Get(secretHeader) != "" || r.Header.Get(proxyHeader) != "" {
				t.Error("public request sent credentials")
			}
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/v1/account/portfolio":
			http.Redirect(w, r, redirect.URL, http.StatusTemporaryRedirect)
		case "/v1/account/balances":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"error":"unauthorized","message":%q}`, secret)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	c := New(Config{Host: srv.URL, Credentials: &Credentials{Proxy: testProxy, Secret: secret}})
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	var api *APIError
	if err := c.GetPortfolio(ctx, &Portfolio{}); !errors.As(err, &api) || api.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("redirect error = %v", err)
	}
	if _, err := c.GetBalances(ctx); !errors.As(err, &api) ||
		strings.Contains(err.Error(), secret) || strings.Contains(string(api.Body), secret) {
		t.Fatalf("expected redacted authentication error")
	}
	expired := New(Config{Host: srv.URL, Credentials: &Credentials{Proxy: testProxy, Secret: secret, Expiry: 1}})
	if err := expired.GetPortfolio(ctx, &Portfolio{}); !errors.Is(err, ErrCredentialsExpired) {
		t.Fatalf("expired error = %v", err)
	}
	if err := expired.GetPortfolio(ctx, nil); !errors.Is(err, ErrNilOutput) {
		t.Fatalf("nil output error = %v", err)
	}
}
