package polyhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewAPIErrorParsesStructuredFieldsAndRetryAfter(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "12")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit exceeded","code":"rate_limited","parameter":"condition","retryable":true,"trace_id":"tr-123","retry_after_seconds":12}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client(), UserAgent: "test"}
	err := c.GetJSON(context.Background(), "/v2/positions", nil, AuthNone, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("StatusCode = %d, want 429", apiErr.StatusCode)
	}
	if apiErr.Code != "rate_limited" {
		t.Fatalf("Code = %q, want rate_limited", apiErr.Code)
	}
	if apiErr.Message != "rate limit exceeded" {
		t.Fatalf("Message = %q, want rate limit exceeded", apiErr.Message)
	}
	if apiErr.Parameter != "condition" {
		t.Fatalf("Parameter = %q, want condition", apiErr.Parameter)
	}
	if !apiErr.Retryable {
		t.Fatal("Retryable = false, want true")
	}
	if apiErr.TraceID != "tr-123" {
		t.Fatalf("TraceID = %q, want tr-123", apiErr.TraceID)
	}
	if apiErr.RetryAfter != 12*time.Second || apiErr.RetryAfterSeconds != 12 {
		t.Fatalf("RetryAfter = %v (%ds), want 12s", apiErr.RetryAfter, apiErr.RetryAfterSeconds)
	}
}

func TestNewAPIErrorParsesBodyRetryAfterAndHeartbeatID(t *testing.T) {
	t.Parallel()

	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Header:     make(http.Header),
	}
	apiErr := NewAPIError(resp, []byte(`{"error_msg":"Invalid Heartbeat ID","code":"INVALID_HEARTBEAT","heartbeat_id":"hb-999","retry_after_seconds":5}`), nil)
	if apiErr.Message != "Invalid Heartbeat ID" {
		t.Fatalf("Message = %q, want Invalid Heartbeat ID", apiErr.Message)
	}
	if apiErr.Code != "INVALID_HEARTBEAT" {
		t.Fatalf("Code = %q, want INVALID_HEARTBEAT", apiErr.Code)
	}
	if apiErr.ExpectedHeartbeatID != "hb-999" {
		t.Fatalf("ExpectedHeartbeatID = %q, want hb-999", apiErr.ExpectedHeartbeatID)
	}
	if apiErr.RetryAfter != 5*time.Second || apiErr.RetryAfterSeconds != 5 {
		t.Fatalf("RetryAfter = %v (%ds), want 5s", apiErr.RetryAfter, apiErr.RetryAfterSeconds)
	}

	// Native Polymarket Gateway envelope with {"code","message","retry_after_seconds"}
	gwErr := NewAPIError(resp, []byte(`{"code":"invalid_cursor","message":"Cursor expired","retry_after_seconds":3}`), nil)
	if gwErr.Code != "invalid_cursor" || gwErr.Message != "Cursor expired" || gwErr.RetryAfterSeconds != 3 {
		t.Fatalf("unexpected gateway APIError: %+v", gwErr)
	}
}

func TestNewAPIErrorPromotesSnakeCaseCodeOnNon400(t *testing.T) {
	t.Parallel()

	resp403 := &http.Response{StatusCode: http.StatusForbidden, Header: make(http.Header)}
	errUpper := NewAPIError(resp403, []byte(`{"error":"NOT_ALLOWED"}`), nil)
	if errUpper.Code != "NOT_ALLOWED" || errUpper.Message != "NOT_ALLOWED" {
		t.Fatalf("403 NOT_ALLOWED: got Code=%q Message=%q", errUpper.Code, errUpper.Message)
	}

	resp429 := &http.Response{StatusCode: http.StatusTooManyRequests, Header: make(http.Header)}
	errLower := NewAPIError(resp429, []byte(`{"error":"rate_limited"}`), nil)
	if errLower.Code != "rate_limited" {
		t.Fatalf("429 rate_limited: got Code=%q", errLower.Code)
	}

	resp400 := &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header)}
	err400 := NewAPIError(resp400, []byte(`{"error":"bad_request"}`), nil)
	if err400.Code != "" {
		t.Fatalf("400 bad_request must not promote Code, got %q", err400.Code)
	}

	errSpace := NewAPIError(resp403, []byte(`{"error":"not allowed"}`), nil)
	if errSpace.Code != "" {
		t.Fatalf("message with spaces must not promote Code, got %q", errSpace.Code)
	}

	errMixed := NewAPIError(resp403, []byte(`{"error":"Mixed_Case"}`), nil)
	if errMixed.Code != "" {
		t.Fatalf("mixed case must not promote Code, got %q", errMixed.Code)
	}
}

func TestClientMaxResponseBytesAndNoConnectionKeepAlive(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Connection") != "" {
			t.Errorf("unexpected Connection header %q", r.Header.Get("Connection"))
		}
		_, _ = w.Write([]byte(`{"data":"0123456789abcdef"}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTPClient: srv.Client(), MaxResponseBytes: 8}
	var out map[string]string
	if err := c.GetJSON(context.Background(), "/test", nil, AuthNone, &out); err == nil {
		t.Fatal("expected error when response body exceeds MaxResponseBytes")
	}
}

func BenchmarkResponseReplacement(b *testing.B) {
	type response struct {
		OrderID  string   `json:"orderID"`
		TradeIDs []string `json:"tradeIDs"`
	}
	payload := []byte(`{"orderID":"order","tradeIDs":["trade"]}`)
	b.Run("in-place", func(b *testing.B) {
		var out response
		for b.Loop() {
			if err := json.Unmarshal(payload, &out); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("fresh", func(b *testing.B) {
		var out response
		for b.Loop() {
			if err := Fresh(&out)(payload); err != nil {
				b.Fatal(err)
			}
		}
	})
}
