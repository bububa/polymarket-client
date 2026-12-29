package submission

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

// BoundHTTP keeps the retry deadline active while HTTP waits for a connection
// or stream. Once the transport starts reading the signed body, the original
// caller context governs the response wait. The caller must defer cleanup
// until it has read and closed the response.
func BoundHTTP(ctx context.Context, client *http.Client) (context.Context, *http.Client, func()) {
	deadline, ok := ctx.Value(deadlineKey{}).(time.Time)
	if !ok {
		return ctx, client, func() {}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	var decide sync.Once
	expire := func() { cancel(ErrDeadline) }
	timer := time.AfterFunc(time.Until(deadline), func() { decide.Do(expire) })
	begin := func() error {
		decide.Do(func() {
			timer.Stop()
			if !time.Now().Before(deadline) {
				expire()
			}
		})
		return context.Cause(ctx)
	}
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	bounded := *client
	bounded.Transport = &submissionTransport{transport: transport, begin: begin}
	return ctx, &bounded, func() {
		timer.Stop()
		cancel(nil)
	}
}

type submissionTransport struct {
	transport http.RoundTripper
	begin     func() error
}

func (t *submissionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Body = &submissionBody{ReadCloser: req.Body, begin: t.begin}
	// Do not let the transport reopen a signed retry body after transmission
	// has begun. An unavailable response must be reconciled by the caller.
	req.GetBody = nil
	return t.transport.RoundTrip(req)
}

type submissionBody struct {
	io.ReadCloser
	begin func() error
}

func (b *submissionBody) Read(p []byte) (int, error) {
	if err := b.begin(); err != nil {
		return 0, err
	}
	return b.ReadCloser.Read(p)
}
