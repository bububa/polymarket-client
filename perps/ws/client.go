package ws

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bububa/polymarket-client/internal/polyhttp"
	"github.com/bububa/polymarket-client/perps"
	"github.com/coder/websocket"
)

// DefaultHost is the production Perps WebSocket endpoint.
const DefaultHost = "wss://ws.perpetuals.polymarket.com/v1/ws"

const (
	defaultHeartbeat = 25 * time.Second
	defaultStale     = 65 * time.Second
	defaultTimeout   = 10 * time.Second
	defaultBuffer    = 256
)

var (
	// ErrClosed means the client was closed permanently.
	ErrClosed = errors.New("perps ws: client is closed")
	// ErrNotConnected means no ready socket is available.
	ErrNotConnected = errors.New("perps ws: client is not connected")
	// ErrEventBufferFull means the consumer fell behind and a resync is needed.
	ErrEventBufferFull = errors.New("perps ws: event buffer is full")
)

// DialError includes exchange diagnostics when a handshake fails.
type DialError struct {
	HTTPStatus int
	Pod        string
	RetryAfter time.Duration
	Err        error
}

func (e *DialError) Error() string { return fmt.Sprintf("perps ws: dial: %v", e.Err) }

// Unwrap exposes the underlying handshake failure.
func (e *DialError) Unwrap() error { return e.Err }

// Client manages a Perps stream. Its methods are safe for concurrent use.
type Client struct {
	host             string
	dialOptions      *websocket.DialOptions
	credentials      *perps.Credentials
	disconnectScope  perps.CancelOnDisconnectScope
	disconnectSigner perps.Signer
	autoReconnect    bool
	dialTimeout      time.Duration
	ackTimeout       time.Duration
	heartbeat        time.Duration
	staleTimeout     time.Duration
	eventBuffer      int

	ctx      context.Context
	cancel   context.CancelFunc
	workers  sync.WaitGroup
	close    sync.Once
	mu       sync.Mutex
	running  bool
	socket   *connection
	wasReady bool

	subscriptionLock chan struct{}
	confirmed        map[string]struct{} // guarded by subscriptionLock
	// The connection worker retains these until it queues a reconnect marker.
	replayRejections []ReplayRejection
	events           chan Event
	errs             chan error
}

// Option configures a WebSocket client at construction.
type Option func(*Client)

// WithHost overrides the WebSocket endpoint, including its path.
func WithHost(host string) Option {
	return func(c *Client) {
		if host = strings.TrimSpace(host); host != "" {
			c.host = host
		}
	}
}

// WithDialOptions configures the WebSocket handshake. Options must not be
// modified while the client is in use.
func WithDialOptions(opts *websocket.DialOptions) Option {
	return func(c *Client) { c.dialOptions = opts }
}

// WithCredentials authenticates each connection before it is made available.
// Create a new client to use rotated credentials.
func WithCredentials(credentials perps.Credentials) Option {
	return func(c *Client) { c.credentials = &credentials }
}

// WithCancelOnDisconnect signs and arms the chosen scope on every connection
// before it becomes ready. The signer must match WithCredentials. Each socket
// starts off; the zero scope leaves the venue default in effect.
func WithCancelOnDisconnect(scope perps.CancelOnDisconnectScope, signer perps.Signer) Option {
	return func(c *Client) {
		c.disconnectScope = scope
		c.disconnectSigner = signer
	}
}

// WithAutoReconnect controls whether the client restores subscriptions after
// a disconnection. It is enabled by default.
func WithAutoReconnect(enabled bool) Option {
	return func(c *Client) { c.autoReconnect = enabled }
}

// WithConnectTimeout sets the timeout for each handshake.
func WithConnectTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		if timeout > 0 {
			c.dialTimeout = timeout
		}
	}
}

// WithAckTimeout sets the timeout for request acknowledgements. A trade still
// pending when its caller stops waiting gets one more interval for a late ACK
// before the connection is closed.
func WithAckTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		if timeout > 0 {
			c.ackTimeout = timeout
		}
	}
}

// WithHeartbeatInterval sets the interval for application-level pings.
func WithHeartbeatInterval(interval time.Duration) Option {
	return func(c *Client) {
		if interval > 0 {
			c.heartbeat = interval
		}
	}
}

// WithStaleTimeout sets how long the client can read no messages before reconnecting.
func WithStaleTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		if timeout > 0 {
			c.staleTimeout = timeout
		}
	}
}

// WithEventBuffer sets the number of updates buffered at each delivery boundary.
// Reconnects reserve at least the default capacity for updates arriving before
// subscription replay completes.
func WithEventBuffer(size int) Option {
	return func(c *Client) {
		if size > 0 {
			c.eventBuffer = size
		}
	}
}

// New creates a client without opening a WebSocket. Call Close once finished.
func New(opts ...Option) *Client {
	c := &Client{
		host: DefaultHost, autoReconnect: true, dialTimeout: defaultTimeout,
		ackTimeout: defaultTimeout, heartbeat: defaultHeartbeat,
		staleTimeout: defaultStale, eventBuffer: defaultBuffer,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.subscriptionLock = make(chan struct{}, 1)
	c.confirmed = make(map[string]struct{})
	c.events = make(chan Event, c.eventBuffer)
	c.errs = make(chan error, 16)
	return c
}

// Connect opens the stream. The context bounds the handshake and any replay;
// after Connect returns, Close controls the stream's lifetime.
func (c *Client) Connect(ctx context.Context) error {
	c.mu.Lock()
	if c.ctx.Err() != nil {
		c.mu.Unlock()
		return ErrClosed
	}
	if c.running {
		connected := c.socket != nil && c.socket.ctx.Err() == nil
		c.mu.Unlock()
		if connected {
			return nil
		}
		return errors.New("perps ws: connection already in progress")
	}
	c.running = true
	c.workers.Add(1)
	c.mu.Unlock()

	socket, err := c.open(ctx)
	if err != nil {
		c.finish()
		return err
	}
	go c.run(socket)
	return nil
}

// Events returns the update stream. It is closed by Close.
func (c *Client) Events() <-chan Event { return c.events }

// Errors returns asynchronous socket errors. Diagnostics may be dropped if the
// channel fills; consume Events to observe resync notifications.
func (c *Client) Errors() <-chan error { return c.errs }

// IsConnected reports whether a ready socket is available.
func (c *Client) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.socket != nil && c.socket.ctx.Err() == nil
}

// Pod reports the optional x-pmp-pod header of the current handshake.
func (c *Client) Pod() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.socket == nil || c.socket.ctx.Err() != nil {
		return ""
	}
	return c.socket.pod
}

// Close stops reconnection, releases pending operations and closes the output channels.
func (c *Client) Close() error {
	c.close.Do(func() {
		c.mu.Lock()
		c.cancel()
		c.mu.Unlock()
		c.workers.Wait()
		close(c.events)
		close(c.errs)
	})
	return nil
}

func (c *Client) finish() {
	c.mu.Lock()
	c.running = false
	c.mu.Unlock()
	c.workers.Done()
}

func (c *Client) lockSubscriptions(ctx context.Context) error {
	select {
	case <-c.ctx.Done():
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	case c.subscriptionLock <- struct{}{}:
	}
	// Cancellation and acquisition may be ready at the same time.
	if c.ctx.Err() != nil {
		c.unlockSubscriptions()
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		c.unlockSubscriptions()
		return err
	}
	return nil
}

func (c *Client) unlockSubscriptions() { <-c.subscriptionLock }

func (c *Client) open(ctx context.Context) (*connection, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	if err := c.lockSubscriptions(ctx); err != nil {
		return nil, err
	}
	defer c.unlockSubscriptions()

	if c.credentials != nil {
		if err := c.credentials.Validate(); err != nil {
			return nil, err
		}
	}
	if c.disconnectScope != "" && c.disconnectScope != perps.CancelOnDisconnectOff {
		if c.credentials == nil {
			return nil, perps.ErrCredentialsRequired
		}
		if c.disconnectSigner == nil ||
			!strings.EqualFold(c.credentials.Proxy, c.disconnectSigner.Address().Hex()) {
			return nil, perps.ErrCredentialMismatch
		}
	}
	dialCtx, cancelDial := context.WithTimeout(ctx, c.dialTimeout)
	conn, resp, err := websocket.Dial(dialCtx, c.host, c.dialOptions)
	cancelDial()
	if err != nil {
		return nil, handshakeError(resp, err)
	}
	conn.SetReadLimit(polyhttp.DefaultMaxResponseBytes)
	c.mu.Lock()
	resync := c.wasReady
	c.mu.Unlock()
	socket := newConnection(c.ctx, conn, c.eventBuffer, resync)
	if resp != nil {
		socket.pod = resp.Header.Get("x-pmp-pod")
	}
	if c.credentials != nil {
		socket.secret = c.credentials.Secret
	}
	go socket.read(c.staleTimeout)

	if c.credentials != nil {
		if err := socket.authenticate(ctx, c.credentials, c.ackTimeout); err != nil {
			socket.stop(err)
			return nil, err
		}
	}

	var restored []Ack
	if len(c.confirmed) != 0 {
		channels := slices.Sorted(maps.Keys(c.confirmed))
		acks, err := c.restoreSubscriptions(ctx, socket, channels)
		if err != nil {
			socket.stop(err)
			return nil, fmt.Errorf("perps ws: restore subscriptions: %w", err)
		}
		restored = acks
	}
	if c.disconnectScope != "" && c.disconnectScope != perps.CancelOnDisconnectOff {
		if err := c.armCancelOnDisconnect(ctx, socket); err != nil {
			socket.stop(err)
			return nil, err
		}
	}
	c.mu.Lock()
	err = ctx.Err()
	if err == nil {
		err = context.Cause(socket.ctx)
	}
	if err != nil {
		c.mu.Unlock()
		socket.stop(err)
		return nil, err
	}
	c.wasReady = true
	c.socket = socket
	c.mu.Unlock()
	for _, ack := range restored {
		if ack.Status == "err" {
			delete(c.confirmed, ack.Channel)
			c.replayRejections = append(c.replayRejections, ReplayRejection{
				Channel: ack.Channel, Error: ack.Error, Ref: ack.Ref,
			})
			c.report(&SubscriptionError{Ack: ack})
		}
	}
	return socket, nil
}

func (c *Client) armCancelOnDisconnect(ctx context.Context, socket *connection) error {
	command := &perps.SetCancelOnDisconnect{Scope: c.disconnectScope}
	trade, err := perps.PrepareTrade(ctx, command, &perps.TradeOptions{Signer: c.disconnectSigner})
	if err != nil {
		return err
	}
	body, err := trade.WebSocketPayload()
	if err != nil {
		return err
	}
	if err := c.submitTrade(ctx, socket, trade, body, new(perps.TradeReceipt)); err != nil {
		return fmt.Errorf("perps ws: arm cancel-on-disconnect: %w", err)
	}
	return nil
}

func (c *Client) restoreSubscriptions(ctx context.Context, socket *connection, channels []string) ([]Ack, error) {
	acks, err := socket.request(ctx, "sub", channels, c.ackTimeout)
	if err != nil {
		if rejection, ok := errors.AsType[*SubscriptionError](err); !ok || transientControlError(rejection.Ack.Error) {
			return nil, err
		}
		if len(channels) > 1 {
			// The gateway rejected the request as a whole. Retry individually
			// to find the rejected channels without losing unrelated ones.
			acks = make([]Ack, 0, len(channels))
			for _, channel := range channels {
				result, err := c.restoreSubscriptions(ctx, socket, []string{channel})
				if err != nil {
					return nil, err
				}
				acks = append(acks, result...)
			}
		}
	}
	for _, ack := range acks {
		if ack.Status == "err" && transientControlError(ack.Error) {
			return nil, &SubscriptionError{Ack: ack}
		}
	}
	return acks, nil
}

func transientControlError(code string) bool {
	switch code {
	case "message_rate_limited", "ip_rate_limited", "action_rate_limited", "rate_limited",
		"internal_error", "service_unavailable":
		return true
	}
	return false
}

func handshakeError(resp *http.Response, cause error) *DialError {
	err := &DialError{Err: cause}
	if resp != nil {
		err.HTTPStatus = resp.StatusCode
		err.Pod = resp.Header.Get("x-pmp-pod")
		err.RetryAfter = polyhttp.NewAPIError(resp, nil, nil).RetryAfter
	}
	return err
}

func (c *Client) run(socket *connection) {
	defer c.finish()
	for {
		err := c.serve(socket)
		socket.stop(err)
		c.mu.Lock()
		c.socket = nil
		c.mu.Unlock()
		if c.ctx.Err() != nil {
			return
		}
		c.report(err)
		if !c.autoReconnect {
			return
		}
		socket = c.reconnect()
		if socket == nil {
			return
		}
	}
}

func (c *Client) reconnect() *connection {
	delay := 100 * time.Millisecond
	var retryAfter time.Duration
	for {
		// Jitter the backoff so clients do not reconnect in lockstep.
		wait := max(retryAfter, delay+rand.N(delay))
		timer := time.NewTimer(wait)
		select {
		case <-c.ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		socket, err := c.open(c.ctx)
		if err == nil {
			return socket
		}
		c.report(err)
		if terminalAuthError(err) {
			return nil
		}
		if rejection, ok := errors.AsType[*perps.TradeRejection](err); ok &&
			!errors.Is(err, perps.ErrTradeResultUnknown) && !transientControlError(rejection.Code) {
			return nil
		}
		delay = min(2*delay, 15*time.Second)
		retryAfter = 0
		if dialErr, ok := errors.AsType[*DialError](err); ok {
			retryAfter = dialErr.RetryAfter
		}
	}
}

func (c *Client) report(err error) {
	select {
	case c.errs <- err:
	default:
	}
}
