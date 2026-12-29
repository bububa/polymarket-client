package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bububa/polymarket-client/perps"
)

// AuthError reports rejection of the credentials by the WebSocket venue.
type AuthError struct {
	Code string
}

func (e *AuthError) Error() string { return "perps ws: authentication rejected: " + e.Code }

func (s *connection) authenticate(ctx context.Context, credentials *perps.Credentials, timeout time.Duration) error {
	var request struct {
		ID        uint64 `json:"id,omitempty"`
		Request   string `json:"req,omitempty"`
		Operation struct {
			Type string `json:"type,omitempty"`
			Args struct {
				Proxy  string `json:"proxy,omitempty"`
				Secret string `json:"secret,omitempty"`
			} `json:"args,omitzero"`
		} `json:"op,omitzero"`
	}
	request.Request = "post"
	request.Operation.Type = "auth"
	request.Operation.Args.Proxy = credentials.Proxy
	request.Operation.Args.Secret = credentials.Secret
	data, _, err := s.exchange(ctx, "auth", timeout, &request.ID, &request)
	if err != nil {
		return err
	}
	var ack struct {
		Status string `json:"status,omitempty"`
		Code   string `json:"error,omitempty"`
		Pod    string `json:"pod,omitempty"`
	}
	if err := json.Unmarshal(data, &ack); err != nil {
		return fmt.Errorf("perps ws: decode authentication acknowledgement: %w", s.redactError(err))
	}
	switch {
	case ack.Status == "err" && ack.Code != "":
		return &AuthError{Code: s.redact(ack.Code)}
	case ack.Status != "ok":
		return errors.New("perps ws: invalid authentication acknowledgement")
	}
	if ack.Pod != "" {
		s.pod = s.redact(ack.Pod)
	}
	return nil
}

func (s *connection) redact(value string) string {
	return strings.ReplaceAll(value, s.secret, "[redacted]")
}

func (s *connection) redactError(err error) error {
	if s.secret != "" && strings.Contains(err.Error(), s.secret) {
		return errors.New(s.redact(err.Error()))
	}
	return err
}

func terminalAuthError(err error) bool {
	if errors.Is(err, perps.ErrCredentialsExpired) {
		return true
	}
	if dial, ok := errors.AsType[*DialError](err); ok {
		return dial.HTTPStatus == http.StatusUnauthorized || dial.HTTPStatus == http.StatusForbidden
	}
	if auth, ok := errors.AsType[*AuthError](err); ok {
		switch auth.Code {
		case "message_rate_limited", "rate_limited", "internal_error", "service_unavailable":
			return false
		default:
			return true
		}
	}
	return false
}
