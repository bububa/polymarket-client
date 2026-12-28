package polyauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestHMACSignaturePreservesSingleQuotesInBody(t *testing.T) {
	secret := base64.URLEncoding.EncodeToString([]byte("test-secret-key"))
	body := []byte(`{"metadata":"Alice's order"}`)

	got, err := HMACSignature(secret, 1713398400, "POST", "/submit", body)
	if err != nil {
		t.Fatalf("HMACSignature: %v", err)
	}

	mac := hmac.New(sha256.New, []byte("test-secret-key"))
	mac.Write([]byte(`1713398400POST/submit{"metadata":"Alice's order"}`))
	want := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	if got != want {
		t.Fatalf("HMACSignature = %q, want %q", got, want)
	}
}

func TestHeadersRejectNilSigner(t *testing.T) {
	if _, err := L1Headers(nil, 137, 1713398400, 0); err == nil {
		t.Fatal("expected L1Headers(nil, ...) to fail")
	}
	if _, err := L2Headers(nil, "k", []byte("s"), "p", 1713398400, "GET", "/", nil); err == nil {
		t.Fatal("expected L2Headers(nil, ...) to fail")
	}
}
