package polyhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// DefaultMaxResponseBytes caps HTTP response bodies at 32 MiB to prevent OOM
	// on malformed or unbounded responses.
	DefaultMaxResponseBytes int64 = 32 << 20
)

type AuthLevel int

const (
	AuthNone AuthLevel = iota
	AuthL1
	AuthL2
)

type HeaderFunc func(ctx context.Context, method, path string, body []byte, level AuthLevel, nonce *int64) (map[string]string, error)

// HeaderWriterFunc writes authentication headers directly into dst without allocating
// an intermediate map[string]string on every request.
type HeaderWriterFunc func(ctx context.Context, dst http.Header, method, path string, body []byte, level AuthLevel, nonce *int64) error

type Client struct {
	BaseURL      string
	HTTPClient   *http.Client
	UserAgent    string
	Headers      HeaderFunc
	WriteHeaders HeaderWriterFunc
	// BeforeSend runs after request preparation, immediately before http.Client.Do.
	BeforeSend       func()
	OnResponse       func(*http.Response)
	MaxResponseBytes int64
}

var errMissingResponse = errors.New("incomplete HTTP response after request write")

// SubmissionError marks a lost response or unreadable 2xx/5xx receipt without
// hiding the transport error or reclassifying local errors and HTTP rejections.
func SubmissionError(err, unknown error) error {
	if errors.Is(err, errMissingResponse) {
		return fmt.Errorf("%w: %w", unknown, err)
	}
	return err
}

type APIError struct {
	StatusCode          int
	Code                string
	Message             string
	Parameter           string
	Retryable           bool
	TraceID             string
	RetryAfter          time.Duration
	RetryAfterSeconds   int
	ExpectedHeartbeatID string
	Body                []byte
	RequestBody         []byte
}

func (e *APIError) Error() string {
	switch {
	case e.Code != "" && e.Message != "":
		return fmt.Sprintf("polymarket API error: status %d (%s): %s", e.StatusCode, e.Code, e.Message)
	case e.Message != "":
		return fmt.Sprintf("polymarket API error: status %d: %s", e.StatusCode, e.Message)
	case e.Code != "":
		return fmt.Sprintf("polymarket API error: status %d (%s)", e.StatusCode, e.Code)
	default:
		return fmt.Sprintf("polymarket API error: status %d", e.StatusCode)
	}
}

func (e *APIError) HTTPStatus() int { return e.StatusCode }

// Fresh replaces a caller-owned response only after a successful decode.
// Maps, slices and omitted fields must never carry over from a previous request.
func Fresh[T any](out *T) responseDecoder {
	var zero T
	return Seeded(out, zero)
}

// Seeded retains only identifiers that also serve as request inputs.
func Seeded[T any](out *T, seed T) responseDecoder {
	return func(payload []byte) error {
		if len(bytes.TrimSpace(payload)) != 0 {
			if err := json.Unmarshal(payload, &seed); err != nil {
				return fmt.Errorf("decode response: %w", err)
			}
		}
		*out = seed
		return nil
	}
}

type responseDecoder func([]byte) error

func (c *Client) GetJSON(ctx context.Context, path string, query url.Values, auth AuthLevel, out any) error {
	return c.DoJSON(ctx, http.MethodGet, path, query, nil, auth, nil, out)
}

func (c *Client) PostJSON(ctx context.Context, path string, body any, auth AuthLevel, out any) error {
	return c.DoJSON(ctx, http.MethodPost, path, nil, body, auth, nil, out)
}

func (c *Client) PostJSONWithHeaders(ctx context.Context, path string, body any, extraHeaders map[string]string, auth AuthLevel, out any) error {
	return c.DoJSONWithHeaders(ctx, http.MethodPost, path, nil, body, extraHeaders, auth, nil, out)
}

func (c *Client) DeleteJSON(ctx context.Context, path string, body any, auth AuthLevel, out any) error {
	return c.DoJSON(ctx, http.MethodDelete, path, nil, body, auth, nil, out)
}

func (c *Client) DoJSON(ctx context.Context, method, path string, query url.Values, body any, auth AuthLevel, nonce *int64, out any) error {
	return c.DoJSONWithHeaders(ctx, method, path, query, body, nil, auth, nonce, out)
}

func (c *Client) DoJSONWithHeaders(ctx context.Context, method, path string, query url.Values, body any, extraHeaders map[string]string, auth AuthLevel, nonce *int64, out any) error {
	requestBody, err := marshalBody(body)
	if err != nil {
		return err
	}
	fullURL := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		fullURL = strings.TrimRight(c.BaseURL, "/") + path
	}
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	var bodyReader io.Reader
	if len(requestBody) > 0 {
		bodyReader = bytes.NewReader(requestBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if len(requestBody) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range extraHeaders {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
	if c.WriteHeaders != nil {
		if err := c.WriteHeaders(ctx, req.Header, method, path, requestBody, auth, nonce); err != nil {
			return err
		}
	} else if c.Headers != nil {
		headers, err := c.Headers(ctx, method, path, requestBody, auth, nonce)
		if err != nil {
			return err
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = NewDefaultHTTPClient()
	}
	// A server can consume a submission and close before sending headers.
	// Trace writes so that a dial failure is still clearly pre-submission.
	var wroteRequest atomic.Bool
	if method == http.MethodPost {
		trace := &httptrace.ClientTrace{
			WroteRequest: func(httptrace.WroteRequestInfo) { wroteRequest.Store(true) },
		}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	}
	if c.BeforeSend != nil {
		c.BeforeSend()
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if wroteRequest.Load() {
			return fmt.Errorf("%w: perform request: %w", errMissingResponse, err)
		}
		return fmt.Errorf("perform request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if c.OnResponse != nil {
		c.OnResponse(resp)
	}
	payload, err := ReadResponseBody(resp.Body, c.MaxResponseBytes)
	if err != nil {
		readErr := fmt.Errorf("read response: %w", err)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			readErr = fmt.Errorf("%w: %w", NewAPIError(resp, payload, requestBody), readErr)
		}
		if method == http.MethodPost && (resp.StatusCode/100 == 2 || resp.StatusCode/100 == 5) {
			return fmt.Errorf("%w: %w", errMissingResponse, readErr)
		}
		return readErr
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		api := NewAPIError(resp, payload, requestBody)
		// The proxy can deliver its own error page after losing the venue's
		// receipt. Only classify responses to the actual request, never an
		// APIError from a signing callback that ran before submission.
		if method == http.MethodPost && resp.StatusCode/100 == 5 && api.Code == "" {
			if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout || !json.Valid(payload) {
				return fmt.Errorf("%w: %w", errMissingResponse, api)
			}
		}
		return api
	}
	if decode, ok := out.(responseDecoder); ok {
		return decode(payload)
	}
	if out == nil || len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	switch target := out.(type) {
	case *int64:
		parsed, err := strconv.ParseInt(strings.TrimSpace(string(payload)), 10, 64)
		if err != nil {
			return fmt.Errorf("decode integer response: %w", err)
		}
		*target = parsed
		return nil
	case *string:
		var decoded string
		if err := json.Unmarshal(payload, &decoded); err == nil {
			*target = decoded
		} else {
			*target = strings.TrimSpace(string(payload))
		}
		return nil
	case *[]byte:
		*target = append((*target)[:0], payload...)
		return nil
	default:
		if err := json.Unmarshal(payload, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
		return nil
	}
}

// ReadResponseBody reads r up to maxBytes (defaulting to DefaultMaxResponseBytes
// when maxBytes <= 0) and returns an error if the response body exceeds the limit.
func ReadResponseBody(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return data, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("response body exceeds limit of %d bytes", maxBytes)
	}
	return data, nil
}

func marshalBody(body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	switch typed := body.(type) {
	case []byte:
		return typed, nil
	case string:
		return []byte(typed), nil
	default:
		payload, err := json.Marshal(typed)
		if err != nil {
			return nil, fmt.Errorf("marshal request body: %w", err)
		}
		return payload, nil
	}
}

// NewAPIError constructs a structured APIError from an HTTP response, parsing
// Retry-After headers and standard Polymarket error JSON fields.
func NewAPIError(resp *http.Response, body, requestBody []byte) *APIError {
	statusCode := 0
	var retryAfterHeader string
	if resp != nil {
		statusCode = resp.StatusCode
		retryAfterHeader = strings.TrimSpace(resp.Header.Get("Retry-After"))
	}
	err := &APIError{
		StatusCode:  statusCode,
		Body:        bytes.Clone(body),
		RequestBody: bytes.Clone(requestBody),
	}
	if retryAfterHeader != "" {
		if d, secs, ok := parseRetryAfter(retryAfterHeader, time.Now()); ok {
			err.RetryAfter = d
			err.RetryAfterSeconds = secs
		}
	}
	var payload struct {
		Error             any    `json:"error"`
		ErrorMsg          string `json:"error_msg"`
		Message           string `json:"message"`
		Code              string `json:"code"`
		Parameter         string `json:"parameter"`
		Retryable         bool   `json:"retryable"`
		TraceID           string `json:"trace_id"`
		RetryAfterSeconds int    `json:"retry_after_seconds"`
		HeartbeatID       string `json:"heartbeat_id"`
	}
	if json.Unmarshal(body, &payload) == nil {
		err.Code = strings.TrimSpace(payload.Code)
		err.Parameter = strings.TrimSpace(payload.Parameter)
		err.Retryable = payload.Retryable
		err.TraceID = strings.TrimSpace(payload.TraceID)
		err.ExpectedHeartbeatID = strings.TrimSpace(payload.HeartbeatID)
		if payload.RetryAfterSeconds > 0 {
			err.RetryAfterSeconds = payload.RetryAfterSeconds
			if err.RetryAfter == 0 {
				err.RetryAfter = time.Duration(payload.RetryAfterSeconds) * time.Second
			}
		}
		switch {
		case payload.Error != nil:
			err.Message = strings.TrimSpace(fmt.Sprint(payload.Error))
		case payload.ErrorMsg != "":
			err.Message = strings.TrimSpace(payload.ErrorMsg)
		case payload.Message != "":
			err.Message = strings.TrimSpace(payload.Message)
		}
		if err.Code == "" && statusCode != http.StatusBadRequest && isSnakeCaseErrorCode(err.Message) {
			err.Code = err.Message
		}
	}
	if err.TraceID == "" && resp != nil {
		err.TraceID = strings.TrimSpace(resp.Header.Get("X-Request-ID"))
	}
	if err.Message == "" {
		err.Message = strings.TrimSpace(string(body))
	}
	return err
}

// isSnakeCaseErrorCode reports whether s is a pure lower-case or upper-case
// snake_case identifier (matching ^(?:[a-z][a-z0-9]*(?:_[a-z0-9]+)*|[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*)$).
func isSnakeCaseErrorCode(s string) bool {
	if len(s) == 0 {
		return false
	}
	var upper bool
	switch {
	case s[0] >= 'a' && s[0] <= 'z':
		upper = false
	case s[0] >= 'A' && s[0] <= 'Z':
		upper = true
	default:
		return false
	}
	prevUnderscore := false
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			if prevUnderscore || i == len(s)-1 {
				return false
			}
			prevUnderscore = true
			continue
		}
		prevUnderscore = false
		if c >= '0' && c <= '9' {
			continue
		}
		if upper {
			if c < 'A' || c > 'Z' {
				return false
			}
		} else {
			if c < 'a' || c > 'z' {
				return false
			}
		}
	}
	return true
}

func parseRetryAfter(value string, now time.Time) (time.Duration, int, bool) {
	if secs, err := strconv.Atoi(value); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, secs, true
	}
	if t, err := http.ParseTime(value); err == nil {
		d := t.Sub(now)
		if d < 0 {
			d = 0
		}
		return d, int((d + time.Second - 1) / time.Second), true
	}
	return 0, 0, false
}
