package polybolt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.uber.org/atomic"

	"github.com/bububa/polymarket-client/clob"
)

const (
	defaultAckTimeout = 30 * time.Second
	// MaxControlFrameBytes is the maximum outbound JSON size for a single PolyBolt
	// subscribe/unsubscribe frame before automatic chunking (matching official ts-sdk).
	MaxControlFrameBytes = 60_000
	// DefaultControlFrameInterval is the minimum interval between outbound PolyBolt
	// control frames (auth, subscribe, unsubscribe, ping) to avoid rate_limited errors.
	DefaultControlFrameInterval = 110 * time.Millisecond
	// DefaultReadLimit is the default maximum WebSocket message size (1 MiB),
	// overriding coder/websocket's 32 KiB default so 64 KB snapshots and esports docs succeed.
	DefaultReadLimit int64 = 1 << 20
	// DefaultPingInterval is the default JSON ping interval when StaleTimeout is active.
	DefaultPingInterval = 30 * time.Second
)

// Config configures a PolyBolt WebSocket client.
type Config struct {
	// URL overrides DefaultURL ("wss://ws-live-v2.polymarket.com/ws").
	URL string
	// Credentials supplies CLOB API credentials for gated channels.
	Credentials *clob.Credentials
	// AccessToken supplies an Identity Provider Access Token instead of CLOB Credentials.
	AccessToken string
	// ChainlinkAPIKey is required when subscribing to Chainlink-served feeds (including TWAP).
	ChainlinkAPIKey string
	// DialOptions passes custom WebSocket dial options.
	DialOptions *websocket.DialOptions
	// ReadLimit overrides DefaultReadLimit (1 MiB) for inbound WebSocket frames.
	ReadLimit int64
	// AutoReconnect controls automatic reconnection on transient disconnects (default true).
	AutoReconnect *bool
	// StaleTimeout forces reconnect when no frames arrive for the given duration (disabled when <= 0).
	StaleTimeout time.Duration
	// StaleCheckInterval configures how often StaleTimeout is evaluated.
	StaleCheckInterval time.Duration
	// PingInterval controls automatic {"op":"ping"} keepalive frames.
	// When 0 and StaleTimeout > 0, defaults to min(DefaultPingInterval, StaleTimeout/2).
	// Set to a negative duration to disable automatic JSON pings.
	PingInterval time.Duration
	// AckTimeout controls how long Authenticate/Subscribe/Unsubscribe/Ping wait for server acks (default 30s).
	AckTimeout time.Duration
	// ControlFrameInterval sets the minimum spacing between outbound control frames
	// (default 110ms, matching ts-sdk). Set to a negative duration to disable pacing.
	ControlFrameInterval time.Duration
	// MaxControlFrameBytes overrides the 60,000-byte auto-splitting threshold for
	// outbound subscribe/unsubscribe batches (defaults to MaxControlFrameBytes).
	MaxControlFrameBytes int
	// DrainingDelayFn overrides the 0-10s uniform random delay used after a 4003 draining close.
	DrainingDelayFn func() time.Duration
	// ReconnectBackoffFn optionally overrides the reconnect backoff calculation for attempt n (0-indexed).
	ReconnectBackoffFn func(attempt int) time.Duration
	// OnConnected fires once when the first connection succeeds.
	OnConnected func()
	// OnReconnected fires after each automatic reconnect succeeds.
	OnReconnected func()
	// OnDisconnected fires when disconnected and not reconnecting.
	OnDisconnected func()
}

// Client is a reconnecting WebSocket client for Polymarket's PolyBolt live data streams.
// Unlike legacy RTDS, PolyBolt does not use a client text PING heartbeat loop; the server
// sends standard WebSocket pings every 25 seconds.
type Client struct {
	url                  string
	creds                *clob.Credentials
	accessToken          string
	chainlinkAPIKey      string
	dialOpts             *websocket.DialOptions
	readLimit            int64
	autoReconnect        bool
	staleTimeout         time.Duration
	staleCheckInterval   time.Duration
	pingInterval         time.Duration
	ackTimeout           time.Duration
	controlFrameInterval time.Duration
	maxControlFrameBytes int
	drainingDelayFn      func() time.Duration
	backoffFn            func(attempt int) time.Duration
	onConnected          func()
	onReconnected        func()
	onDisconnected       func()

	ctx    context.Context
	cancel context.CancelFunc

	conn                 *atomic.Pointer[websocket.Conn]
	closed               *atomic.Bool
	connected            *atomic.Bool
	reconnecting         *atomic.Bool
	reconnectRequested   *atomic.Bool
	reconnectDraining    *atomic.Bool
	disconnectedNotified *atomic.Bool
	lastDataAt           *atomic.Int64
	ridSeq               *atomic.Uint64

	events chan *Envelope
	errs   chan error

	lifecycleMu     sync.Mutex
	reconnectDone   chan struct{} // protected by lifecycleMu, closed after replay or terminal failure
	connCancel      context.CancelFunc
	wg              sync.WaitGroup
	writeMu         sync.Mutex
	lastControlSent time.Time
	authMu          sync.RWMutex

	pendingMu sync.Mutex
	pending   map[string]*pendingAck

	subsMu       sync.Mutex
	subs         map[string]Subscription
	inflightSubs map[string]int
}

type authBody struct {
	APIKey      string `json:"apiKey,omitempty"`
	Secret      string `json:"secret,omitempty"`
	Passphrase  string `json:"passphrase,omitempty"`
	AccessToken string `json:"accessToken,omitempty"`
}

type authFrame struct {
	Op              string   `json:"op"`
	RID             string   `json:"rid"`
	Auth            authBody `json:"auth"`
	ChainlinkAPIKey string   `json:"chainlink_api_key,omitempty"`
}

type pingFrame struct {
	Op  string `json:"op"`
	RID string `json:"rid"`
}

type subscriptionFrame struct {
	Op            string         `json:"op"`
	RID           string         `json:"rid"`
	Subscriptions []Subscription `json:"subscriptions"`
}

type inboundFrame struct {
	Message  string          `json:"message,omitempty"`
	Op       string          `json:"op"`
	RID      string          `json:"rid"`
	Provider Provider        `json:"provider"`
	Code     string          `json:"code"`
	Status   int             `json:"status"`
	Nonce    string          `json:"nonce"`
	V        int             `json:"v"`
	Channel  Channel         `json:"channel"`
	Seq      int64           `json:"seq"`
	TS       int64           `json:"ts"`
	Snapshot bool            `json:"snapshot"`
	Dropped  int64           `json:"dropped"`
	Payload  json.RawMessage `json:"payload"`
}

type pendingAck struct {
	expected int
	acks     []Ack
	err      error
	done     chan struct{}
}

// New creates a PolyBolt WebSocket client.
func New(cfg Config) *Client {
	if strings.TrimSpace(cfg.URL) == "" {
		cfg.URL = DefaultURL
	}
	autoReconnect := true
	if cfg.AutoReconnect != nil {
		autoReconnect = *cfg.AutoReconnect
	}
	ackTimeout := cfg.AckTimeout
	if ackTimeout <= 0 {
		ackTimeout = defaultAckTimeout
	}
	controlFrameInterval := cfg.ControlFrameInterval
	if controlFrameInterval == 0 {
		controlFrameInterval = DefaultControlFrameInterval
	} else if controlFrameInterval < 0 {
		controlFrameInterval = 0
	}
	maxControlFrameBytes := cfg.MaxControlFrameBytes
	if maxControlFrameBytes <= 0 {
		maxControlFrameBytes = MaxControlFrameBytes
	}
	readLimit := cfg.ReadLimit
	if readLimit <= 0 {
		readLimit = DefaultReadLimit
	}
	pingInterval := cfg.PingInterval
	if pingInterval == 0 && cfg.StaleTimeout > 0 {
		pingInterval = cfg.StaleTimeout / 2
		if pingInterval > DefaultPingInterval {
			pingInterval = DefaultPingInterval
		}
	} else if pingInterval < 0 {
		pingInterval = 0
	}
	drainingDelay := cfg.DrainingDelayFn
	if drainingDelay == nil {
		drainingDelay = func() time.Duration {
			return rand.N(10 * time.Second)
		}
	}
	backoffFn := cfg.ReconnectBackoffFn
	if backoffFn == nil {
		backoffFn = defaultBackoff
	}

	ctx, cancel := context.WithCancel(context.Background())
	var credsCopy *clob.Credentials
	if cfg.Credentials != nil {
		c := *cfg.Credentials
		credsCopy = &c
	}
	return &Client{
		url:                  strings.TrimSpace(cfg.URL),
		creds:                credsCopy,
		accessToken:          strings.TrimSpace(cfg.AccessToken),
		chainlinkAPIKey:      strings.TrimSpace(cfg.ChainlinkAPIKey),
		dialOpts:             cfg.DialOptions,
		readLimit:            readLimit,
		autoReconnect:        autoReconnect,
		staleTimeout:         cfg.StaleTimeout,
		staleCheckInterval:   cfg.StaleCheckInterval,
		pingInterval:         pingInterval,
		ackTimeout:           ackTimeout,
		controlFrameInterval: controlFrameInterval,
		maxControlFrameBytes: maxControlFrameBytes,
		drainingDelayFn:      drainingDelay,
		backoffFn:            backoffFn,
		onConnected:          cfg.OnConnected,
		onReconnected:        cfg.OnReconnected,
		onDisconnected:       cfg.OnDisconnected,

		ctx:                  ctx,
		cancel:               cancel,
		conn:                 atomic.NewPointer[websocket.Conn](nil),
		closed:               atomic.NewBool(false),
		connected:            atomic.NewBool(false),
		reconnecting:         atomic.NewBool(false),
		reconnectRequested:   atomic.NewBool(false),
		reconnectDraining:    atomic.NewBool(false),
		disconnectedNotified: atomic.NewBool(false),
		lastDataAt:           atomic.NewInt64(0),
		ridSeq:               atomic.NewUint64(0),

		events:       make(chan *Envelope, 256),
		errs:         make(chan error, 32),
		pending:      make(map[string]*pendingAck),
		subs:         make(map[string]Subscription),
		inflightSubs: make(map[string]int),
	}
}

// URL returns the configured PolyBolt WebSocket URL.
func (c *Client) URL() string { return c.url }

// Events returns decoded PolyBolt data envelopes (snapshots and live updates).
func (c *Client) Events() <-chan *Envelope { return c.events }

// Errors returns asynchronous transport, close, and server error acknowledgements.
func (c *Client) Errors() <-chan error { return c.errs }

// IsConnected reports whether a WebSocket connection is currently active.
func (c *Client) IsConnected() bool {
	return !c.closed.Load() && c.conn.Load() != nil
}

// Connect opens the PolyBolt WebSocket connection and authenticates when credentials
// or an access token are configured. If subscriptions were previously registered on
// this client, Connect replays them automatically after authentication.
func (c *Client) Connect(ctx context.Context) error {
	c.authMu.RLock()
	token := c.accessToken
	c.authMu.RUnlock()
	if c.creds != nil && token != "" {
		return errors.New("polybolt: configure either Credentials or AccessToken, not both")
	}
	return c.dialAndStart(ctx, false)
}

func (c *Client) dialAndStart(ctx context.Context, isReconnect bool) error {
	if c.closed.Load() {
		return errors.New("polybolt: client is closed")
	}
	conn, resp, err := websocket.Dial(ctx, c.url, c.dialOpts)
	if err != nil {
		closeErr := &CloseError{Code: websocket.CloseStatus(err), Operation: "dial", Err: err}
		if resp != nil {
			closeErr.HTTPStatus = resp.StatusCode
			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
				closeErr.RetryAfter = parseRetryAfterHeader(resp.Header.Get("Retry-After"))
			}
		}
		return closeErr
	}
	if c.readLimit > 0 {
		conn.SetReadLimit(c.readLimit)
	}

	c.lifecycleMu.Lock()
	if c.closed.Load() || c.ctx.Err() != nil {
		c.lifecycleMu.Unlock()
		_ = conn.CloseNow()
		return errors.New("polybolt: client is closed")
	}
	connCtx, connCancel := context.WithCancel(c.ctx)
	oldConn := c.conn.Swap(conn)
	oldCancel := c.connCancel
	c.connCancel = connCancel
	c.disconnectedNotified.Store(false)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.readLoop(connCtx, conn)
	}()
	c.lifecycleMu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	if oldConn != nil {
		_ = oldConn.CloseNow()
	}

	c.authMu.RLock()
	hasToken := c.accessToken != ""
	c.authMu.RUnlock()
	if c.creds != nil || hasToken {
		if err := c.Authenticate(ctx); err != nil {
			c.detachConn(conn)
			return err
		}
	}

	if isReconnect || c.hasSubscriptions() {
		if err := c.replaySubscriptions(ctx); err != nil {
			c.detachConn(conn)
			return fmt.Errorf("polybolt: replay subscriptions: %w", err)
		}
	}

	c.lifecycleMu.Lock()
	if c.closed.Load() || c.ctx.Err() != nil || c.conn.Load() != conn {
		c.lifecycleMu.Unlock()
		return errors.New("polybolt: connection closed before ready")
	}
	if c.staleTimeout > 0 {
		c.lastDataAt.Store(time.Now().UnixNano())
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.staleWatchdog(connCtx, conn)
		}()
	}
	if c.pingInterval > 0 {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.pingLoop(connCtx, conn)
		}()
	}
	c.finishReconnectLocked()
	reconnected := !c.connected.CompareAndSwap(false, true)
	c.lifecycleMu.Unlock()

	if reconnected {
		if c.onReconnected != nil {
			go c.onReconnected()
		}
	} else {
		if c.onConnected != nil {
			go c.onConnected()
		}
	}
	return nil
}

func (c *Client) hasSubscriptions() bool {
	c.subsMu.Lock()
	n := len(c.subs)
	c.subsMu.Unlock()
	return n > 0
}

func (c *Client) detachConn(conn *websocket.Conn) {
	c.lifecycleMu.Lock()
	var connCancel context.CancelFunc
	if c.conn.CompareAndSwap(conn, nil) {
		connCancel = c.connCancel
		c.connCancel = nil
	}
	c.lifecycleMu.Unlock()
	if connCancel != nil {
		connCancel()
	}
	_ = conn.CloseNow()
}

// Close closes the active WebSocket connection, stops background workers, and waits for them to exit.
func (c *Client) Close() error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	c.cancel()
	c.lifecycleMu.Lock()
	conn := c.conn.Swap(nil)
	connCancel := c.connCancel
	c.connCancel = nil
	c.notifyDisconnectedLocked()
	c.lifecycleMu.Unlock()
	if connCancel != nil {
		connCancel()
	}
	c.failAllPending(errors.New("polybolt: client closed"))
	if conn != nil {
		_ = conn.CloseNow()
	}
	c.wg.Wait()
	return nil
}

// Authenticate sends the PolyBolt auth frame and waits for the server's authed acknowledgement.
func (c *Client) Authenticate(ctx context.Context) error {
	c.authMu.RLock()
	token := c.accessToken
	c.authMu.RUnlock()
	if c.creds == nil && token == "" {
		return errors.New("polybolt: credentials or access token required to authenticate")
	}
	if c.creds != nil && token != "" {
		return errors.New("polybolt: cannot combine CLOB credentials with access token")
	}
	return c.sendAuthFrame(ctx, c.creds, token)
}

// SetAccessToken updates the stored Identity Provider access token without sending a frame.
// Use this after a non-retryable 1008 (CloseTokenExpired) disconnect before calling Connect
// again on the same client while retaining tracked subscriptions.
func (c *Client) SetAccessToken(token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("polybolt: access token is required")
	}
	if c.creds != nil {
		return errors.New("polybolt: cannot set access token when CLOB credentials are configured")
	}
	c.authMu.Lock()
	c.accessToken = token
	c.authMu.Unlock()
	return nil
}

// RenewAccessToken sends an in-place {"op":"auth"} frame with a refreshed Identity
// Provider access token on the active connection and updates the stored token on success
// without triggering a 1008 disconnect.
func (c *Client) RenewAccessToken(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("polybolt: access token is required")
	}
	if c.creds != nil {
		return errors.New("polybolt: cannot renew access token when CLOB credentials are configured")
	}
	if err := c.sendAuthFrame(ctx, nil, token); err != nil {
		return err
	}
	c.authMu.Lock()
	c.accessToken = token
	c.authMu.Unlock()
	return nil
}

func (c *Client) sendAuthFrame(ctx context.Context, creds *clob.Credentials, token string) error {
	rid := c.nextRID("auth")
	frame := authFrame{
		Op:              "auth",
		RID:             rid,
		ChainlinkAPIKey: c.chainlinkAPIKey,
	}
	if creds != nil {
		frame.Auth = authBody{
			APIKey:     creds.Key,
			Secret:     creds.Secret,
			Passphrase: creds.Passphrase,
		}
	} else {
		frame.Auth = authBody{
			AccessToken: token,
		}
	}

	acks, err := c.sendAndWait(ctx, rid, 1, false, &frame)
	if err != nil {
		return err
	}
	if len(acks) == 0 {
		return errors.New("polybolt: empty auth acknowledgement")
	}
	if acks[0].Op == "error" {
		return ackToError(acks[0])
	}
	if acks[0].Op != "authed" {
		return fmt.Errorf("polybolt: unexpected auth ack op %q", acks[0].Op)
	}
	return nil
}

// Ping sends an application-level {"op":"ping"} frame and waits for {"op":"pong"}.
func (c *Client) Ping(ctx context.Context) error {
	rid := c.nextRID("ping")
	acks, err := c.sendAndWait(ctx, rid, 1, false, &pingFrame{
		Op:  "ping",
		RID: rid,
	})
	if err != nil {
		return err
	}
	if len(acks) == 0 || acks[0].Op != "pong" {
		if len(acks) > 0 && acks[0].Op == "error" {
			return ackToError(acks[0])
		}
		return errors.New("polybolt: unexpected ping response")
	}
	return nil
}

// Subscribe validates and subscribes to one or more PolyBolt (channel, filter) items in a single batch frame.
// It waits for server acknowledgements and returns the accepted Ack entries (which include the actual served Provider).
// If any item is rejected by the server (e.g., 4010 chainlink_key_required), the connection stays open and the
// corresponding *ErrorAck is returned alongside any accepted acks.
func (c *Client) Subscribe(ctx context.Context, subs ...Subscription) ([]Ack, error) {
	if len(subs) == 0 {
		return nil, errors.New("polybolt: at least one subscription is required")
	}
	normalized := make([]Subscription, len(subs))
	for i := range subs {
		if err := ValidateSubscription(&subs[i]); err != nil {
			return nil, err
		}
		normalized[i] = normalizeSubscription(&subs[i])
	}
	return c.subscribeBatch(ctx, normalized)
}

// SubscribeRaw sends a subscription batch without client-side filter validation.
// Prefer Subscribe for standard integrations.
func (c *Client) SubscribeRaw(ctx context.Context, subs ...Subscription) ([]Ack, error) {
	if len(subs) == 0 {
		return nil, errors.New("polybolt: at least one subscription is required")
	}
	return c.subscribeBatch(ctx, subs)
}

func (c *Client) subscribeBatch(ctx context.Context, subs []Subscription) ([]Ack, error) {
	c.subsMu.Lock()
	batchNewKeys := make(map[string]struct{}, len(subs))
	for i := range subs {
		k := subscriptionKey(&subs[i])
		if _, exists := c.subs[k]; !exists {
			batchNewKeys[k] = struct{}{}
		}
	}
	additional := 0
	for k := range batchNewKeys {
		if c.inflightSubs[k] == 0 {
			additional++
		}
	}
	inflightOnly := 0
	for k := range c.inflightSubs {
		if _, exists := c.subs[k]; !exists {
			inflightOnly++
		}
	}
	total := len(c.subs) + inflightOnly + additional
	if total > MaxSubscriptions {
		c.subsMu.Unlock()
		return nil, fmt.Errorf("polybolt: subscription limit exceeded (%d > %d)", total, MaxSubscriptions)
	}
	reserved := make([]string, 0, len(batchNewKeys))
	for k := range batchNewKeys {
		c.inflightSubs[k]++
		reserved = append(reserved, k)
	}
	c.subsMu.Unlock()
	reservedSet := make(map[string]struct{}, len(reserved))
	for _, k := range reserved {
		reservedSet[k] = struct{}{}
	}
	defer func() {
		if len(reservedSet) == 0 {
			return
		}
		c.subsMu.Lock()
		for k := range reservedSet {
			if c.inflightSubs[k] <= 1 {
				delete(c.inflightSubs, k)
			} else {
				c.inflightSubs[k]--
			}
		}
		c.subsMu.Unlock()
	}()

	batches := splitSubscriptionBatches("subscribe", subs, c.maxControlFrameBytes)
	var accepted []Ack
	var errs []error
	for _, batch := range batches {
		rid := c.nextRID("sub")
		acks, err := c.sendAndWait(ctx, rid, len(batch), true, &subscriptionFrame{
			Op:            "subscribe",
			RID:           rid,
			Subscriptions: batch,
		})

		if len(acks) > 0 {
			c.subsMu.Lock()
			for i, ack := range acks {
				if ack.Op == "error" {
					if err != nil && i == len(acks)-1 && isFrameLevelErrorAck(ack) {
						continue
					}
					errs = append(errs, ackToError(ack))
					continue
				}
				if ack.Op == "subscribed" {
					accepted = append(accepted, ack)
					if i < len(batch) {
						k := subscriptionKey(&batch[i])
						c.subs[k] = batch[i]
						if _, ok := reservedSet[k]; ok {
							if c.inflightSubs[k] <= 1 {
								delete(c.inflightSubs, k)
							} else {
								c.inflightSubs[k]--
							}
							delete(reservedSet, k)
						}
					}
				}
			}
			c.subsMu.Unlock()
		}
		if err != nil {
			errs = append(errs, err)
			break
		}
	}
	if len(errs) == 1 {
		return accepted, errs[0]
	}
	return accepted, errors.Join(errs...)
}

// Unsubscribe unsubscribes from one or more (channel, filter) items, splitting across
// multiple control frames if the serialized batch exceeds MaxControlFrameBytes.
func (c *Client) Unsubscribe(ctx context.Context, subs ...Subscription) ([]Ack, error) {
	if len(subs) == 0 {
		return nil, errors.New("polybolt: at least one subscription is required")
	}
	normalized := make([]Subscription, len(subs))
	for i := range subs {
		normalized[i] = normalizeSubscription(&subs[i])
	}
	batches := splitSubscriptionBatches("unsubscribe", normalized, c.maxControlFrameBytes)
	var removed []Ack
	var errs []error
	for _, batch := range batches {
		rid := c.nextRID("unsub")
		acks, err := c.sendAndWait(ctx, rid, len(batch), true, &subscriptionFrame{
			Op:            "unsubscribe",
			RID:           rid,
			Subscriptions: batch,
		})
		if len(acks) > 0 {
			c.subsMu.Lock()
			for i, ack := range acks {
				if ack.Op == "error" {
					if err != nil && i == len(acks)-1 && isFrameLevelErrorAck(ack) {
						continue
					}
					errs = append(errs, ackToError(ack))
					continue
				}
				if ack.Op == "unsubscribed" {
					removed = append(removed, ack)
					if i < len(batch) {
						delete(c.subs, subscriptionKey(&batch[i]))
					}
				}
			}
			c.subsMu.Unlock()
		}
		if err != nil {
			errs = append(errs, err)
			break
		}
	}
	if len(errs) == 1 {
		return removed, errs[0]
	}
	return removed, errors.Join(errs...)
}

func (c *Client) replaySubscriptions(ctx context.Context) error {
	c.subsMu.Lock()
	subs := make([]Subscription, 0, len(c.subs))
	for _, sub := range c.subs {
		subs = append(subs, sub)
	}
	c.subsMu.Unlock()
	if len(subs) == 0 {
		return nil
	}
	var errs []error
	for _, batch := range splitSubscriptionBatches("subscribe", subs, c.maxControlFrameBytes) {
		rid := c.nextRID("replay")
		acks, err := c.sendAndWait(ctx, rid, len(batch), false, &subscriptionFrame{
			Op:            "subscribe",
			RID:           rid,
			Subscriptions: batch,
		})
		for i, ack := range acks {
			if ack.Op != "error" {
				continue
			}
			if err != nil && i == len(acks)-1 && isFrameLevelErrorAck(ack) {
				continue
			}
			errAck := ackToError(ack)
			if isPermanentPerItemErrorAck(ack) {
				if i < len(batch) {
					c.subsMu.Lock()
					delete(c.subs, subscriptionKey(&batch[i]))
					c.subsMu.Unlock()
				}
				c.sendErr(errAck)
				continue
			}
			errs = append(errs, errAck)
		}
		if err != nil {
			errs = append(errs, err)
			return errors.Join(errs...)
		}
	}
	return errors.Join(errs...)
}

func splitSubscriptionBatches(op string, subs []Subscription, maxBytes int) [][]Subscription {
	if len(subs) == 0 {
		return nil
	}
	if maxBytes <= 0 {
		return [][]Subscription{subs}
	}
	// Exact envelope overhead for {"op":"<op>","rid":"replay-99999999","subscriptions":[]}.
	const baseOverhead = len(`{"op":"","rid":"replay-99999999","subscriptions":[]}`)
	envelopeOverhead := baseOverhead + len(op)

	var batches [][]Subscription
	start := 0
	currentBytes := envelopeOverhead
	for i := range subs {
		itemBytes, err := json.Marshal(&subs[i])
		itemLen := len(itemBytes)
		if err != nil {
			itemLen = 0
		}
		added := itemLen
		if i > start {
			added++ // comma separator
		}
		if i > start && currentBytes+added > maxBytes {
			batches = append(batches, subs[start:i])
			start = i
			currentBytes = envelopeOverhead + itemLen
		} else {
			currentBytes += added
		}
	}
	if start < len(subs) {
		batches = append(batches, subs[start:])
	}
	return batches
}

// Only new subscription changes wait for reconnect. Authentication and replay
// themselves must be able to write before the connection is marked ready.
func (c *Client) sendAndWait(ctx context.Context, rid string, expected int, waitForReady bool, frame any) ([]Ack, error) {
	p := &pendingAck{
		expected: expected,
		acks:     make([]Ack, 0, expected),
		done:     make(chan struct{}),
	}

	ackDeadline := time.Now().Add(c.ackTimeout)
	var writeCtx context.Context
	var writeCancel context.CancelFunc
	if dl, ok := ctx.Deadline(); !ok || dl.After(ackDeadline) {
		writeCtx, writeCancel = context.WithDeadline(ctx, ackDeadline)
	} else {
		writeCtx, writeCancel = context.WithCancel(ctx)
	}
	defer writeCancel()
	stopClientCancel := context.AfterFunc(c.ctx, writeCancel)
	defer stopClientCancel()

	var conn *websocket.Conn
	for {
		c.writeMu.Lock()
		if c.controlFrameInterval > 0 && !c.lastControlSent.IsZero() {
			if wait := c.controlFrameInterval - time.Since(c.lastControlSent); wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
				case <-writeCtx.Done():
					timer.Stop()
					c.writeMu.Unlock()
					if c.ctx.Err() != nil {
						return nil, errors.New("polybolt: client closed")
					}
					return nil, fmt.Errorf("polybolt: waiting to send %s: %w", rid, writeCtx.Err())
				}
			}
		}
		// A reconnect can start while pacing. Release the writer for auth and
		// replay, then recheck pacing on the new socket before registering a waiter.
		c.lifecycleMu.Lock()
		conn = c.conn.Load()
		ready := c.reconnectDone
		c.lifecycleMu.Unlock()
		if !waitForReady || ready == nil {
			break
		}
		c.writeMu.Unlock()
		select {
		case <-ready:
		case <-writeCtx.Done():
			return nil, fmt.Errorf("polybolt: waiting for reconnect: %w", writeCtx.Err())
		}
	}
	if conn == nil {
		c.writeMu.Unlock()
		return nil, errors.New("polybolt: websocket is not connected")
	}
	c.pendingMu.Lock()
	c.pending[rid] = p
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, rid)
		c.pendingMu.Unlock()
	}()
	err := wsjson.Write(writeCtx, conn, frame)
	if err == nil {
		c.lastControlSent = time.Now()
	}
	c.writeMu.Unlock()
	if err != nil {
		if c.ctx.Err() != nil {
			return nil, errors.New("polybolt: client closed")
		}
		return nil, fmt.Errorf("polybolt: write frame: %w", err)
	}

	select {
	case <-p.done:
		return p.acks, p.err
	case <-writeCtx.Done():
		if c.ctx.Err() != nil {
			return nil, errors.New("polybolt: client closed")
		}
		return nil, fmt.Errorf("polybolt: waiting for ack %s: %w", rid, writeCtx.Err())
	}
}

func (c *Client) readLoop(ctx context.Context, conn *websocket.Conn) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			c.handleConnectionFailure(conn, "read", err)
			return
		}
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) == 0 {
			continue
		}
		c.lastDataAt.Store(time.Now().UnixNano())

		var frame inboundFrame
		if err := json.Unmarshal(trimmed, &frame); err != nil {
			c.sendErr(fmt.Errorf("polybolt: decode frame: %w", err))
			continue
		}
		if frame.Op != "" {
			c.handleAck(Ack{
				Op:       frame.Op,
				Channel:  frame.Channel,
				RID:      frame.RID,
				Provider: frame.Provider,
				Code:     frame.Code,
				Message:  frame.Message,
				Status:   frame.Status,
				Nonce:    frame.Nonce,
			})
			continue
		}

		env := &Envelope{
			V:        frame.V,
			Channel:  frame.Channel,
			Seq:      frame.Seq,
			TS:       frame.TS,
			Snapshot: frame.Snapshot,
			Dropped:  frame.Dropped,
			Payload:  frame.Payload,
		}
		select {
		case c.events <- env:
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *Client) handleAck(ack Ack) {
	if ack.RID != "" {
		c.pendingMu.Lock()
		if p, ok := c.pending[ack.RID]; ok {
			p.acks = append(p.acks, ack)
			if ack.Op == "error" && isFrameLevelErrorAck(ack) {
				p.err = ackToError(ack)
				delete(c.pending, ack.RID)
				close(p.done)
				c.pendingMu.Unlock()
				return
			}
			if len(p.acks) >= p.expected {
				delete(c.pending, ack.RID)
				close(p.done)
			}
			c.pendingMu.Unlock()
			return
		}
		c.pendingMu.Unlock()
	}
	if ack.Op == "error" {
		c.sendErr(ackToError(ack))
	}
}

func isFrameLevelErrorAck(ack Ack) bool {
	if ack.Channel == "" {
		return true
	}
	switch ack.Code {
	case ErrorCodeBadOp, ErrorCodeRateLimited, ErrorCodeSubLimit,
		ErrorCodeAuthRequired, ErrorCodeAuthExpired, ErrorCodeAuthUnavailable,
		ErrorCodeAuthInvalid, ErrorCodeAuthAttempts:
		return true
	default:
		return false
	}
}

func isPermanentPerItemErrorAck(ack Ack) bool {
	switch ack.Code {
	case ErrorCodeBadFilter, ErrorCodeBadChannel,
		ErrorCodeChainlinkKeyRequired, ErrorCodeProviderRequired, ErrorCodeChainlinkNotEntitled:
		return true
	}
	switch ack.Status {
	case StatusChainlinkKeyRequired, StatusProviderRequired, StatusChainlinkNotEntitled:
		return true
	}
	return false
}

func isNonRetryableAuthError(err error) bool {
	var errAck *ErrorAck
	if !errors.As(err, &errAck) {
		return false
	}
	switch errAck.Code {
	case ErrorCodeAuthInvalid, ErrorCodeAuthExpired, ErrorCodeAuthAttempts,
		ErrorCodeAuthRequired, ErrorCodeBadOp:
		return true
	default:
		return false
	}
}

func parseRetryAfterHeader(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if secs, err := strconv.Atoi(value); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if ts, err := http.ParseTime(value); err == nil {
		if d := time.Until(ts); d > 0 {
			return d
		}
	}
	return 0
}

func (c *Client) failAllPending(err error) {
	c.pendingMu.Lock()
	for rid, p := range c.pending {
		p.err = err
		close(p.done)
		delete(c.pending, rid)
	}
	c.pendingMu.Unlock()
}

func (c *Client) handleConnectionFailure(conn *websocket.Conn, operation string, err error) {
	if err == nil || c.closed.Load() || c.ctx.Err() != nil {
		return
	}
	closeErr := &CloseError{
		Code:      websocket.CloseStatus(err),
		Operation: operation,
		Err:       err,
	}

	c.lifecycleMu.Lock()
	if c.closed.Load() || c.ctx.Err() != nil {
		c.lifecycleMu.Unlock()
		return
	}
	if !c.conn.CompareAndSwap(conn, nil) {
		c.lifecycleMu.Unlock()
		return
	}
	connCancel := c.connCancel
	c.connCancel = nil
	willReconnect := c.autoReconnect && c.connected.Load() && closeErr.ShouldReconnect()
	if willReconnect {
		if c.reconnectDone == nil {
			c.reconnectDone = make(chan struct{})
		}
	} else {
		c.notifyDisconnectedLocked()
	}
	c.lifecycleMu.Unlock()

	if connCancel != nil {
		connCancel()
	}
	_ = conn.CloseNow()
	c.failAllPending(closeErr)
	c.sendErr(closeErr)
	if !willReconnect {
		return
	}
	c.requestReconnect(closeErr.IsDraining())
}

func (c *Client) requestReconnect(draining bool) {
	if draining {
		c.reconnectDraining.Store(true)
	}
	c.reconnectRequested.Store(true)
	c.lifecycleMu.Lock()
	if c.closed.Load() || c.ctx.Err() != nil {
		c.lifecycleMu.Unlock()
		return
	}
	if !c.reconnecting.CompareAndSwap(false, true) {
		c.lifecycleMu.Unlock()
		return
	}
	c.wg.Add(1)
	c.lifecycleMu.Unlock()
	go func() {
		defer c.wg.Done()
		c.reconnectLoop()
	}()
}

func (c *Client) reconnectLoop() {
	attempt := 0
	var minNextDelay time.Duration
	for {
		if c.closed.Load() || c.ctx.Err() != nil {
			c.reconnecting.Store(false)
			return
		}
		c.reconnectRequested.Store(false)
		var delay time.Duration
		if c.reconnectDraining.Swap(false) {
			delay = c.drainingDelayFn()
		} else {
			delay = c.backoffFn(attempt)
		}
		if minNextDelay > 0 {
			jitter := rand.N(250 * time.Millisecond)
			retryDelay := minNextDelay + jitter
			if retryDelay > delay {
				delay = retryDelay
			}
			minNextDelay = 0
		}
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-c.ctx.Done():
				timer.Stop()
				c.reconnecting.Store(false)
				return
			case <-timer.C:
			}
		}

		c.subsMu.Lock()
		subCount := len(c.subs)
		c.subsMu.Unlock()
		dialTimeout := 15*time.Second + time.Duration(subCount)*c.controlFrameInterval
		dialCtx, cancel := context.WithTimeout(c.ctx, dialTimeout)
		err := c.dialAndStart(dialCtx, true)
		cancel()
		if err != nil {
			if c.closed.Load() || c.ctx.Err() != nil {
				c.reconnecting.Store(false)
				return
			}
			c.sendErr(err)
			if isNonRetryableAuthError(err) {
				c.lifecycleMu.Lock()
				c.notifyDisconnectedLocked()
				c.lifecycleMu.Unlock()
				c.reconnecting.Store(false)
				return
			}
			var closeErr *CloseError
			if errors.As(err, &closeErr) {
				if !closeErr.ShouldReconnect() {
					c.lifecycleMu.Lock()
					c.notifyDisconnectedLocked()
					c.lifecycleMu.Unlock()
					c.reconnecting.Store(false)
					return
				}
				if closeErr.RetryAfter > 0 {
					minNextDelay = closeErr.RetryAfter
				}
			}
			attempt++
			continue
		}
		if c.reconnectRequested.Load() {
			attempt = 0
			continue
		}
		c.reconnecting.Store(false)
		if !c.reconnectRequested.Swap(false) || !c.reconnecting.CompareAndSwap(false, true) {
			return
		}
		attempt = 0
	}
}

func (c *Client) staleWatchdog(ctx context.Context, conn *websocket.Conn) {
	if c.staleTimeout <= 0 {
		return
	}
	interval := c.staleCheckInterval
	if interval <= 0 {
		interval = c.staleTimeout / 2
		if interval <= 0 {
			interval = c.staleTimeout
		}
		if interval > 30*time.Second {
			interval = 30 * time.Second
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.conn.Load() != conn {
				return
			}
			last := c.lastDataAt.Load()
			if last == 0 {
				continue
			}
			if time.Since(time.Unix(0, last)) > c.staleTimeout {
				c.handleConnectionFailure(conn, "stale", fmt.Errorf("no messages for %s", c.staleTimeout))
				return
			}
		}
	}
}

func (c *Client) pingLoop(ctx context.Context, conn *websocket.Conn) {
	if c.pingInterval <= 0 {
		return
	}
	ticker := time.NewTicker(c.pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.conn.Load() != conn || c.closed.Load() {
				return
			}
			pingCtx, cancel := context.WithTimeout(ctx, c.ackTimeout)
			err := c.Ping(pingCtx)
			cancel()
			if err != nil && ctx.Err() == nil && !c.closed.Load() {
				c.sendErr(fmt.Errorf("polybolt: keepalive ping: %w", err))
			}
		}
	}
}

func (c *Client) finishReconnectLocked() {
	if c.reconnectDone != nil {
		close(c.reconnectDone)
		c.reconnectDone = nil
	}
}

func (c *Client) notifyDisconnectedLocked() {
	c.finishReconnectLocked()
	if !c.connected.Load() || c.onDisconnected == nil || !c.disconnectedNotified.CompareAndSwap(false, true) {
		return
	}
	go c.onDisconnected()
}

func (c *Client) nextRID(prefix string) string {
	return prefix + "-" + strconv.FormatUint(c.ridSeq.Inc(), 10)
}

func (c *Client) sendErr(err error) {
	select {
	case c.errs <- err:
	default:
	}
}

func ackToError(ack Ack) *ErrorAck {
	return &ErrorAck{
		Code:    ack.Code,
		Message: ack.Message,
		Status:  ack.Status,
		Channel: ack.Channel,
		RID:     ack.RID,
	}
}

func defaultBackoff(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	maxDelay := time.Second << min(attempt, 5)
	if maxDelay > 30*time.Second {
		maxDelay = 30 * time.Second
	}
	return rand.N(maxDelay)
}
