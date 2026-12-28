package ws

import (
	"strings"
	"time"

	"github.com/bububa/polymarket-client/clob"
	"github.com/coder/websocket"
)

type Option func(*Client)

func WithHost(host string) Option {
	return func(clt *Client) {
		clt.host = strings.TrimRight(strings.TrimSpace(host), "/")
	}
}

func WithSportsHost(host string) Option {
	return func(clt *Client) {
		clt.sportsHost = strings.TrimRight(strings.TrimSpace(host), "/")
	}
}

// WithReadLimit sets the maximum WebSocket message read limit in bytes.
// Defaults to DefaultReadLimit (16 MiB). Set limit <= 0 to keep the default.
func WithReadLimit(limit int64) Option {
	return func(clt *Client) {
		if limit > 0 {
			clt.readLimit = limit
		}
	}
}

// WithDialOptions sets custom dial options for the WebSocket connection.
func WithDialOptions(opts *websocket.DialOptions) Option {
	return func(clt *Client) {
		clt.dialOpts = opts
	}
}

func WithCredentials(cred *clob.Credentials) Option {
	return func(clt *Client) {
		clt.creds = cred
	}
}

func WithAutoReconnect(v bool) Option {
	return func(clt *Client) {
		clt.autoReconnect = v
	}
}

// WithHeartbeatInterval sets the text PING interval for Market/User channels.
// Set interval <= 0 to disable heartbeat.
func WithHeartbeatInterval(interval time.Duration) Option {
	return func(clt *Client) {
		clt.heartbeatInterval = interval
	}
}

// WithOrderBookInitialDump controls the initial_dump flag on order book
// subscriptions. It defaults to true.
func WithOrderBookInitialDump(initialDump bool) Option {
	return func(clt *Client) {
		clt.orderBookInitialDump = initialDump
	}
}

// WithMarketLevel sets the market-channel subscription level (1, 2, or 3).
// When zero or unset, the field is omitted and the server defaults to level 2.
func WithMarketLevel(level int) Option {
	return func(clt *Client) {
		clt.marketLevel = level
	}
}

// WithBetaEndpoint selects the CLOB WebSocket v2 beta endpoints
// (/beta/ws/market and /beta/ws/user) instead of /ws/market and /ws/user.
func WithBetaEndpoint(enabled bool) Option {
	return func(clt *Client) {
		clt.betaEndpoint = enabled
	}
}

// WithMaxConnectionLifetime proactively rotates the WebSocket connection after
// it has been open for the given duration (e.g. 23h before the 24h CLOB WS v2
// hard close). Rotation dials a replacement connection before closing the old
// one and replays subscriptions. Set d <= 0 to disable.
func WithMaxConnectionLifetime(d time.Duration) Option {
	return func(clt *Client) {
		clt.maxConnectionLifetime = d
	}
}

// WithStaleTimeout enables stale stream detection.
// When enabled, the client forces a reconnect if no message is received for the
// given duration. Set timeout <= 0 to disable it.
func WithStaleTimeout(timeout time.Duration) Option {
	return func(clt *Client) {
		clt.staleTimeout = timeout
	}
}

// WithStaleCheckInterval sets how often stale stream detection runs.
// Set interval <= 0 to use a default derived from WithStaleTimeout.
func WithStaleCheckInterval(interval time.Duration) Option {
	return func(clt *Client) {
		clt.staleCheckInterval = interval
	}
}

// WithOnConnected sets a callback fired when the WebSocket first connects.
func WithOnConnected(fn func()) Option {
	return func(clt *Client) {
		clt.onConnected = fn
	}
}

// WithOnReconnected sets a callback fired when the WebSocket successfully reconnects.
func WithOnReconnected(fn func()) Option {
	return func(clt *Client) {
		clt.onReconnected = fn
	}
}

// WithOnDisconnected sets a callback fired when the connection drops and will not reconnect
// (because autoReconnect is disabled or the client is closed).
func WithOnDisconnected(fn func()) Option {
	return func(clt *Client) {
		clt.onDisconnected = fn
	}
}
