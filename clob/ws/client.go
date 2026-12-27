package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.uber.org/atomic"

	"github.com/bububa/polymarket-client/clob"
)

const (
	// DefaultHost is the production CLOB WebSocket host.
	DefaultHost       = "wss://ws-subscriptions-clob.polymarket.com"
	DefaultSportsHost = "wss://sports-api.polymarket.com"
	// DefaultHeartbeatInterval is the documented Market/User channel heartbeat interval.
	DefaultHeartbeatInterval = 10 * time.Second
	// DefaultReadLimit is the default maximum WebSocket message size (16 MiB),
	// overriding coder/websocket's 32 KiB default so large initial_dump book snapshots succeed.
	DefaultReadLimit int64 = 16 << 20
)

type Callback func()

// Client is a reconnecting WebSocket client for CLOB market and user streams.
type Client struct {
	host       string
	sportsHost string
	url        *atomic.String

	dialOpts  *websocket.DialOptions
	readLimit int64
	creds     *clob.Credentials

	conn                  *atomic.Pointer[websocket.Conn]
	closed                *atomic.Bool
	connected             *atomic.Bool
	ctx                   context.Context
	cancel                context.CancelFunc
	events                chan Event
	errs                  chan error
	autoReconnect         bool
	heartbeatInterval     time.Duration
	staleTimeout          time.Duration
	staleCheckInterval    time.Duration
	maxConnectionLifetime time.Duration
	orderBookInitialDump  bool
	marketLevel           int
	betaEndpoint          bool
	lastDataAt            *atomic.Int64
	reconnecting          *atomic.Bool
	reconnectRequested    *atomic.Bool
	disconnectedNotified  *atomic.Bool
	isSports              *atomic.Bool

	onConnected    Callback
	onReconnected  Callback
	onDisconnected Callback

	lifecycleMu          sync.Mutex
	connCancel           context.CancelFunc
	wg                   sync.WaitGroup
	writeMu              sync.Mutex
	marketOpMu           sync.Mutex
	marketMu             sync.Mutex
	marketSubs           marketSubscriptionState
	initialMarketSubSent bool

	userOpMu           sync.Mutex
	userSubsMu         sync.Mutex
	userMarkets        map[string]int
	userAllSubs        int
	initialUserSubSent bool
}

type userSubscriptionFrame struct {
	Type      Channel      `json:"type,omitempty"`
	Auth      *clob.WSAuth `json:"auth,omitempty"`
	Markets   []string     `json:"markets,omitempty"`
	Operation string       `json:"operation,omitempty"`
}

type marketSubscriptionFeature uint8

const (
	marketFeatureOrderBook marketSubscriptionFeature = iota
	marketFeaturePrices
	marketFeatureLastTradePrice
	marketFeatureTickSizeChange
	marketFeatureMidpoints
	marketFeatureBestBidAsk
	marketFeatureNewMarkets
	marketFeatureMarketResolutions
)

type marketSubscriptionState struct {
	assets map[string]map[marketSubscriptionFeature]int
}

type marketSubscriptionFrame struct {
	Type                 Channel  `json:"type,omitempty"`
	Operation            string   `json:"operation,omitempty"`
	AssetIDs             []string `json:"assets_ids,omitempty"`
	InitialDump          *bool    `json:"initial_dump,omitempty"`
	Level                int      `json:"level,omitempty"`
	CustomFeatureEnabled *bool    `json:"custom_feature_enabled,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

func newMarketSubscriptionState() marketSubscriptionState {
	return marketSubscriptionState{
		assets: make(map[string]map[marketSubscriptionFeature]int),
	}
}

func (f marketSubscriptionFeature) supportsInitialDump() bool {
	return f == marketFeatureOrderBook
}

func (f marketSubscriptionFeature) requiresCustom() bool {
	switch f {
	case marketFeatureBestBidAsk, marketFeatureNewMarkets, marketFeatureMarketResolutions:
		return true
	default:
		return false
	}
}

func (s *marketSubscriptionState) featureCount(assetID string, feature marketSubscriptionFeature) int {
	refs := s.assets[assetID]
	if refs == nil {
		return 0
	}
	return refs[feature]
}

func (s *marketSubscriptionState) increment(assetID string, feature marketSubscriptionFeature) {
	refs := s.assets[assetID]
	if refs == nil {
		refs = make(map[marketSubscriptionFeature]int)
		s.assets[assetID] = refs
	}
	refs[feature]++
}

func (s *marketSubscriptionState) decrement(assetID string, feature marketSubscriptionFeature) {
	refs := s.assets[assetID]
	if refs == nil || refs[feature] == 0 {
		return
	}
	if refs[feature] == 1 {
		delete(refs, feature)
	} else {
		refs[feature]--
	}
	if len(refs) == 0 {
		delete(s.assets, assetID)
	}
}

func (s *marketSubscriptionState) assetActive(assetID string) bool {
	return len(s.assets[assetID]) > 0
}

func (s *marketSubscriptionState) assetActiveExcludingFeature(assetID string, feature marketSubscriptionFeature) bool {
	for existingFeature, count := range s.assets[assetID] {
		if existingFeature != feature && count > 0 {
			return true
		}
	}
	return false
}

func (s *marketSubscriptionState) assetCustomActive(assetID string) bool {
	for feature, count := range s.assets[assetID] {
		if count > 0 && feature.requiresCustom() {
			return true
		}
	}
	return false
}

func (s *marketSubscriptionState) activeCount() int {
	return len(s.assets)
}

func (s *marketSubscriptionState) activeAssetIDs() []string {
	ids := make([]string, 0, len(s.assets))
	for id, refs := range s.assets {
		if len(refs) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (s *marketSubscriptionState) initialDumpActive() bool {
	for _, refs := range s.assets {
		if refs[marketFeatureOrderBook] > 0 {
			return true
		}
	}
	return false
}

func (s *marketSubscriptionState) customActive() bool {
	for _, refs := range s.assets {
		for feature, count := range refs {
			if count > 0 && feature.requiresCustom() {
				return true
			}
		}
	}
	return false
}

// New creates a CLOB WebSocket client.
func New(opts ...Option) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	clt := &Client{
		host:                 DefaultHost,
		sportsHost:           DefaultSportsHost,
		readLimit:            DefaultReadLimit,
		ctx:                  ctx,
		cancel:               cancel,
		events:               make(chan Event, 256),
		errs:                 make(chan error, 16),
		autoReconnect:        true,
		heartbeatInterval:    DefaultHeartbeatInterval,
		orderBookInitialDump: true,

		url:                  atomic.NewString(""),
		conn:                 atomic.NewPointer[websocket.Conn](nil),
		lastDataAt:           atomic.NewInt64(0),
		connected:            atomic.NewBool(false),
		reconnecting:         atomic.NewBool(false),
		reconnectRequested:   atomic.NewBool(false),
		disconnectedNotified: atomic.NewBool(false),
		closed:               atomic.NewBool(false),
		isSports:             atomic.NewBool(false),

		marketSubs:  newMarketSubscriptionState(),
		userMarkets: make(map[string]int),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(clt)
		}
	}
	return clt
}

// Host returns the configured WebSocket host.
func (c *Client) Host() string { return c.host }

// MarketURL returns the market-channel WebSocket URL.
func (c *Client) MarketURL() string {
	if c.betaEndpoint {
		return c.host + "/beta/ws/market"
	}
	return c.host + "/ws/market"
}

// UserURL returns the user-channel WebSocket URL.
func (c *Client) UserURL() string {
	if c.betaEndpoint {
		return c.host + "/beta/ws/user"
	}
	return c.host + "/ws/user"
}

// SportsURL returns the public sports-channel WebSocket URL.
func (c *Client) SportsURL() string { return c.sportsHost + "/ws" }

// ConnectMarket opens the market-channel WebSocket.
func (c *Client) ConnectMarket(ctx context.Context) error {
	if err := c.validateMarketLevel(); err != nil {
		return err
	}
	c.isSports.Store(false)
	return c.connect(ctx, c.MarketURL())
}

// ConnectUser opens the authenticated user-channel WebSocket.
func (c *Client) ConnectUser(ctx context.Context) error {
	c.isSports.Store(false)
	return c.connect(ctx, c.UserURL())
}

// ConnectSports opens the public sports-channel WebSocket.
func (c *Client) ConnectSports(ctx context.Context) error {
	c.isSports.Store(true)
	return c.connect(ctx, c.SportsURL())
}

func (c *Client) validateMarketLevel() error {
	if c.marketLevel != 0 && (c.marketLevel < 1 || c.marketLevel > 3) {
		return fmt.Errorf("polymarket: invalid market level %d (must be 1, 2, or 3)", c.marketLevel)
	}
	return nil
}

func (c *Client) connect(ctx context.Context, url string) error {
	if c.closed.Load() {
		return errors.New("polymarket: websocket client is closed")
	}
	c.url.Store(url)

	conn, _, err := websocket.Dial(ctx, url, c.dialOpts)
	if err != nil {
		return newConnectionError("dial", err)
	}
	if c.readLimit > 0 {
		conn.SetReadLimit(c.readLimit)
	}

	marketReplayed, userReplayed, replayErr := c.replaySubscriptions(ctx, conn)
	if replayErr != nil {
		_ = conn.CloseNow()
		return replayErr
	}

	c.lifecycleMu.Lock()
	if c.closed.Load() || c.ctx.Err() != nil {
		c.lifecycleMu.Unlock()
		_ = conn.CloseNow()
		return errors.New("polymarket: websocket client is closed")
	}

	c.marketMu.Lock()
	c.initialMarketSubSent = marketReplayed
	c.marketMu.Unlock()
	c.userSubsMu.Lock()
	c.initialUserSubSent = userReplayed
	c.userSubsMu.Unlock()

	connCtx, connCancel := context.WithCancel(c.ctx)
	oldConn := c.conn.Swap(conn)
	oldCancel := c.connCancel
	c.connCancel = connCancel

	c.disconnectedNotified.Store(false)
	reconnected := !c.connected.CompareAndSwap(false, true)
	c.startConnectionLoopsLocked(connCtx, conn)
	c.lifecycleMu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	if oldConn != nil {
		_ = oldConn.CloseNow()
	}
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

// startConnectionLoopsLocked launches per-connection background workers tracked by c.wg.
// Caller must hold c.lifecycleMu and verify !c.closed.Load().
func (c *Client) startConnectionLoopsLocked(connCtx context.Context, conn *websocket.Conn) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.readLoop(connCtx, conn)
	}()
	if c.heartbeatInterval > 0 && !c.isSports.Load() {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.heartbeat(connCtx, conn)
		}()
	}
	if c.staleTimeout > 0 {
		c.markDataActive()
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.staleWatchdog(connCtx, conn)
		}()
	}
	if c.maxConnectionLifetime > 0 {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.lifetimeWatchdog(connCtx, conn)
		}()
	}
}

// replaySubscriptions snapshots active market and user subscriptions under short locks
// and writes the replay frames onto conn outside of all state mutexes.
func (c *Client) replaySubscriptions(ctx context.Context, conn *websocket.Conn) (marketReplayed, userReplayed bool, err error) {
	c.marketMu.Lock()
	ids := c.marketSubs.activeAssetIDs()
	var customEnabled *bool
	var initialDump *bool
	if len(ids) > 0 {
		if c.marketSubs.customActive() {
			customEnabled = boolPtr(true)
		}
		initialDump = c.replayInitialDump()
	}
	c.marketMu.Unlock()

	if len(ids) > 0 {
		if err := c.sendMarketSubscriptionOn(ctx, conn, ids, "", initialDump, customEnabled); err != nil {
			return false, false, fmt.Errorf("polymarket: replay websocket market subscription: %w", err)
		}
		marketReplayed = true
	}

	c.userSubsMu.Lock()
	hasUser := len(c.userMarkets) > 0 || c.userAllSubs > 0
	var markets []string
	if hasUser && c.userAllSubs == 0 {
		markets = make([]string, 0, len(c.userMarkets))
		for m := range c.userMarkets {
			markets = append(markets, m)
		}
		sort.Strings(markets)
	}
	c.userSubsMu.Unlock()

	if hasUser {
		if err := c.sendUserSubscriptionOn(ctx, conn, markets, ""); err != nil {
			return marketReplayed, false, fmt.Errorf("polymarket: replay websocket user subscription: %w", err)
		}
		userReplayed = true
	}

	return marketReplayed, userReplayed, nil
}

// Close closes the active connection, cancels all per-connection workers, and waits for them to exit.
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
	if conn != nil {
		_ = conn.CloseNow()
	}
	c.wg.Wait()
	return nil
}

// IsConnected reports whether a WebSocket connection is currently attached.
func (c *Client) IsConnected() bool {
	return !c.closed.Load() && c.conn.Load() != nil
}

// Events returns decoded CLOB WebSocket events.
func (c *Client) Events() <-chan Event { return c.events }

// Errors returns asynchronous connection and decode errors.
func (c *Client) Errors() <-chan error { return c.errs }

// SubscribeOrderBook subscribes to order book snapshots and deltas for asset IDs.
func (c *Client) SubscribeOrderBook(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureOrderBook, assetIDs)
}

// UnsubscribeOrderBook unsubscribes from order book events for asset IDs.
func (c *Client) UnsubscribeOrderBook(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureOrderBook, assetIDs)
}

// SubscribeLastTradePrice subscribes to last-trade-price events for asset IDs.
func (c *Client) SubscribeLastTradePrice(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureLastTradePrice, assetIDs)
}

// SubscribePrices subscribes to price change events for asset IDs.
func (c *Client) SubscribePrices(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeaturePrices, assetIDs)
}

// UnsubscribePrices unsubscribes from price change events for asset IDs.
func (c *Client) UnsubscribePrices(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeaturePrices, assetIDs)
}

// SubscribeTickSizeChange subscribes to tick-size-change events for asset IDs.
func (c *Client) SubscribeTickSizeChange(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureTickSizeChange, assetIDs)
}

// UnsubscribeTickSizeChange unsubscribes from tick-size-change events for asset IDs.
func (c *Client) UnsubscribeTickSizeChange(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureTickSizeChange, assetIDs)
}

// SubscribeMidpoints subscribes to midpoint events for asset IDs.
func (c *Client) SubscribeMidpoints(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureMidpoints, assetIDs)
}

// UnsubscribeMidpoints unsubscribes from midpoint events for asset IDs.
func (c *Client) UnsubscribeMidpoints(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureMidpoints, assetIDs)
}

// SubscribeBestBidAsk subscribes to best bid/ask events for asset IDs.
func (c *Client) SubscribeBestBidAsk(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureBestBidAsk, assetIDs)
}

// UnsubscribeBestBidAsk unsubscribes from best bid/ask events for asset IDs.
func (c *Client) UnsubscribeBestBidAsk(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureBestBidAsk, assetIDs)
}

// UnsubscribeLastTradePrice unsubscribes from last-trade-price events for asset IDs.
func (c *Client) UnsubscribeLastTradePrice(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureLastTradePrice, assetIDs)
}

// SubscribeNewMarkets subscribes to new market listing events.
func (c *Client) SubscribeNewMarkets(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureNewMarkets, assetIDs)
}

// UnsubscribeNewMarkets unsubscribes from new market listing events.
func (c *Client) UnsubscribeNewMarkets(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureNewMarkets, assetIDs)
}

// SubscribeMarketResolutions subscribes to market resolution events.
func (c *Client) SubscribeMarketResolutions(ctx context.Context, assetIDs []string) error {
	return c.subscribeMarketAssets(ctx, marketFeatureMarketResolutions, assetIDs)
}

// UnsubscribeMarketResolutions unsubscribes from market resolution events.
func (c *Client) UnsubscribeMarketResolutions(ctx context.Context, assetIDs []string) error {
	return c.unsubscribeMarketAssets(ctx, marketFeatureMarketResolutions, assetIDs)
}

// SubscribeUserEvents subscribes to all user order and trade events for markets.
func (c *Client) SubscribeUserEvents(ctx context.Context, markets []string) error {
	return c.addUserAndSend(ctx, markets)
}

// UnsubscribeUserEvents unsubscribes from user events for markets.
func (c *Client) UnsubscribeUserEvents(ctx context.Context, markets []string) error {
	return c.removeUserAndSend(ctx, markets)
}

// SubscribeOrders subscribes to user order status events for markets.
func (c *Client) SubscribeOrders(ctx context.Context, markets []string) error {
	return c.SubscribeUserEvents(ctx, markets)
}

// UnsubscribeOrders unsubscribes from user order events for markets.
func (c *Client) UnsubscribeOrders(ctx context.Context, markets []string) error {
	return c.UnsubscribeUserEvents(ctx, markets)
}

// SubscribeTrades subscribes to user trade events for markets.
func (c *Client) SubscribeTrades(ctx context.Context, markets []string) error {
	return c.SubscribeUserEvents(ctx, markets)
}

// UnsubscribeTrades unsubscribes from user trade events for markets.
func (c *Client) UnsubscribeTrades(ctx context.Context, markets []string) error {
	return c.UnsubscribeUserEvents(ctx, markets)
}

// RefreshOrderBook requests a fresh snapshot for an active order book without
// changing any helper's subscription count. Ignore changes until the book arrives.
// If the second write fails the caller can retry with a fresh context.
func (c *Client) RefreshOrderBook(ctx context.Context, assetID string) error {
	assetID = strings.TrimSpace(assetID)
	c.marketOpMu.Lock()
	defer c.marketOpMu.Unlock()
	c.marketMu.Lock()
	active := c.marketSubs.featureCount(assetID, marketFeatureOrderBook) > 0
	var custom *bool
	if c.marketSubs.customActive() {
		custom = boolPtr(true)
	}
	c.marketMu.Unlock()
	if !active {
		return errors.New("polymarket: order book is not subscribed")
	}
	conn := c.conn.Load()
	ids := []string{assetID}
	if err := c.sendMarketSubscriptionOn(ctx, conn, ids, "unsubscribe", nil, nil); err != nil {
		return err
	}
	return c.sendMarketSubscriptionOn(ctx, conn, ids, "subscribe", nil, custom)
}

func (c *Client) subscribeMarketAssets(ctx context.Context, feature marketSubscriptionFeature, assetIDs []string) error {
	ids := canonicalStrings(assetIDs)
	if len(ids) == 0 {
		return nil
	}

	c.marketOpMu.Lock()
	defer c.marketOpMu.Unlock()

	c.marketMu.Lock()
	firstSubscribe := !c.initialMarketSubSent
	newIDs := make([]string, 0, len(ids))
	customEnableIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if !c.marketSubs.assetActive(id) {
			newIDs = append(newIDs, id)
		}
		if feature.requiresCustom() && !c.marketSubs.assetCustomActive(id) {
			customEnableIDs = append(customEnableIDs, id)
		}
	}

	operation := "subscribe"
	frameIDs := unionSortedStrings(newIDs, customEnableIDs)
	var initialDump *bool
	var customFeatureEnabled *bool
	if (feature.requiresCustom() || c.marketSubs.customActive()) && len(frameIDs) > 0 {
		customFeatureEnabled = boolPtr(true)
	}
	if firstSubscribe {
		operation = ""
		frameIDs = ids
		initialDump = c.marketInitialDump(feature, true)
		if feature.requiresCustom() {
			customFeatureEnabled = boolPtr(true)
		} else {
			customFeatureEnabled = nil
		}
	}
	c.marketMu.Unlock()

	if len(frameIDs) > 0 {
		if err := c.sendMarketSubscription(ctx, frameIDs, operation, initialDump, customFeatureEnabled); err != nil {
			return err
		}
	}

	c.marketMu.Lock()
	if firstSubscribe && len(frameIDs) > 0 {
		c.initialMarketSubSent = true
	}
	for _, id := range ids {
		c.marketSubs.increment(id, feature)
	}
	c.marketMu.Unlock()
	return nil
}

func (c *Client) unsubscribeMarketAssets(ctx context.Context, feature marketSubscriptionFeature, assetIDs []string) error {
	ids := canonicalStrings(assetIDs)
	if len(ids) == 0 {
		return nil
	}

	c.marketOpMu.Lock()
	defer c.marketOpMu.Unlock()

	c.marketMu.Lock()
	wasCustomActive := c.marketSubs.customActive()
	removedIDs := make([]string, 0, len(ids))
	decrementIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		count := c.marketSubs.featureCount(id, feature)
		if count == 0 {
			continue
		}
		decrementIDs = append(decrementIDs, id)
		if count == 1 {
			if !c.marketSubs.assetActiveExcludingFeature(id, feature) {
				removedIDs = append(removedIDs, id)
			}
		}
	}
	c.marketMu.Unlock()
	if len(decrementIDs) == 0 {
		return nil
	}

	if len(removedIDs) > 0 {
		if err := c.sendMarketSubscription(ctx, removedIDs, "unsubscribe", nil, nil); err != nil {
			return err
		}
	}

	c.marketMu.Lock()
	for _, id := range decrementIDs {
		c.marketSubs.decrement(id, feature)
	}
	var disableCustomAsset string
	if wasCustomActive && !c.marketSubs.customActive() {
		if remaining := c.marketSubs.activeAssetIDs(); len(remaining) > 0 {
			disableCustomAsset = remaining[0]
		}
	}
	c.marketMu.Unlock()

	if disableCustomAsset != "" {
		// CLOB applies connection-level custom_feature_enabled in place on a subscribe
		// update frame even for an already-subscribed asset.
		if err := c.sendMarketSubscription(ctx, []string{disableCustomAsset}, "subscribe", nil, boolPtr(false)); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) marketInitialDump(feature marketSubscriptionFeature, include bool) *bool {
	if !include || !feature.supportsInitialDump() {
		return nil
	}
	initialDump := c.orderBookInitialDump
	return &initialDump
}

func (c *Client) replayInitialDump() *bool {
	if !c.marketSubs.initialDumpActive() {
		return nil
	}
	initialDump := c.orderBookInitialDump
	return &initialDump
}

func (c *Client) sendMarketSubscription(ctx context.Context, assetIDs []string, operation string, initialDump *bool, customFeatureEnabled *bool) error {
	conn := c.conn.Load()
	if conn == nil {
		return errors.New("polymarket: websocket is not connected")
	}
	return c.sendMarketSubscriptionOn(ctx, conn, assetIDs, operation, initialDump, customFeatureEnabled)
}

func (c *Client) sendMarketSubscriptionOn(ctx context.Context, conn *websocket.Conn, assetIDs []string, operation string, initialDump *bool, customFeatureEnabled *bool) error {
	if conn == nil {
		return errors.New("polymarket: websocket is not connected")
	}
	if err := c.validateMarketLevel(); err != nil {
		return err
	}
	frame := marketSubscriptionFrame{
		Operation:            operation,
		AssetIDs:             assetIDs,
		CustomFeatureEnabled: customFeatureEnabled,
	}
	if operation == "" {
		frame.Type = ChannelMarket
		frame.InitialDump = initialDump
	}
	if operation != "unsubscribe" && c.marketLevel > 0 {
		frame.Level = c.marketLevel
	}
	return c.writeJSON(ctx, conn, frame)
}

func (c *Client) writeJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return wsjson.Write(ctx, conn, v)
}

func (c *Client) writeText(ctx context.Context, conn *websocket.Conn, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return conn.Write(ctx, websocket.MessageText, payload)
}

func (c *Client) addUserAndSend(ctx context.Context, rawMarkets []string) error {
	markets := canonicalStrings(rawMarkets)

	c.userOpMu.Lock()
	defer c.userOpMu.Unlock()

	c.userSubsMu.Lock()
	firstSub := !c.initialUserSubSent
	var sendMarkets []string
	var sendOp string
	shouldSend := false
	if firstSub {
		shouldSend = true
		sendMarkets = markets
		sendOp = ""
	} else if len(markets) == 0 {
		if c.userAllSubs == 0 && len(c.userMarkets) > 0 {
			existing := make([]string, 0, len(c.userMarkets))
			for m := range c.userMarkets {
				existing = append(existing, m)
			}
			sort.Strings(existing)
			shouldSend = true
			sendMarkets = existing
			sendOp = "unsubscribe"
		}
	} else if c.userAllSubs == 0 {
		newMarkets := make([]string, 0, len(markets))
		for _, m := range markets {
			if c.userMarkets[m] == 0 {
				newMarkets = append(newMarkets, m)
			}
		}
		if len(newMarkets) > 0 {
			shouldSend = true
			sendMarkets = newMarkets
			sendOp = "subscribe"
		}
	}
	c.userSubsMu.Unlock()

	if shouldSend {
		if err := c.sendUserSubscriptionOn(ctx, c.conn.Load(), sendMarkets, sendOp); err != nil {
			return err
		}
	}

	c.userSubsMu.Lock()
	if firstSub {
		c.initialUserSubSent = true
	}
	if len(markets) == 0 {
		c.userAllSubs++
	} else {
		for _, m := range markets {
			c.userMarkets[m]++
		}
	}
	c.userSubsMu.Unlock()
	return nil
}

func (c *Client) removeUserAndSend(ctx context.Context, rawMarkets []string) error {
	markets := canonicalStrings(rawMarkets)

	c.userOpMu.Lock()
	defer c.userOpMu.Unlock()

	c.userSubsMu.Lock()
	if len(markets) == 0 {
		if c.userAllSubs == 0 {
			c.userSubsMu.Unlock()
			return nil
		}
		var remaining []string
		if c.userAllSubs == 1 && len(c.userMarkets) > 0 {
			remaining = make([]string, 0, len(c.userMarkets))
			for m := range c.userMarkets {
				remaining = append(remaining, m)
			}
			sort.Strings(remaining)
		}
		c.userSubsMu.Unlock()

		if len(remaining) > 0 {
			if err := c.sendUserSubscriptionOn(ctx, c.conn.Load(), remaining, "subscribe"); err != nil {
				return err
			}
		}
		c.userSubsMu.Lock()
		c.userAllSubs--
		c.userSubsMu.Unlock()
		return nil
	}

	removed := make([]string, 0, len(markets))
	decrement := make([]string, 0, len(markets))
	for _, m := range markets {
		count := c.userMarkets[m]
		if count == 0 {
			continue
		}
		decrement = append(decrement, m)
		if count == 1 {
			removed = append(removed, m)
		}
	}
	shouldSend := c.userAllSubs == 0 && len(removed) > 0
	c.userSubsMu.Unlock()

	if len(decrement) == 0 {
		return nil
	}
	if shouldSend {
		if err := c.sendUserSubscriptionOn(ctx, c.conn.Load(), removed, "unsubscribe"); err != nil {
			return err
		}
	}

	c.userSubsMu.Lock()
	for _, m := range decrement {
		if c.userMarkets[m] <= 1 {
			delete(c.userMarkets, m)
		} else {
			c.userMarkets[m]--
		}
	}
	c.userSubsMu.Unlock()
	return nil
}

func (c *Client) sendUserSubscriptionOn(ctx context.Context, conn *websocket.Conn, markets []string, operation string) error {
	if conn == nil {
		return errors.New("polymarket: websocket is not connected")
	}
	if operation == "" {
		auth, err := c.wsAuth()
		if err != nil {
			return err
		}
		return c.writeJSON(ctx, conn, userSubscriptionFrame{
			Type:    ChannelUser,
			Auth:    &auth,
			Markets: markets,
		})
	}
	return c.writeJSON(ctx, conn, userSubscriptionFrame{
		Markets:   markets,
		Operation: operation,
	})
}

func (c *Client) wsAuth() (clob.WSAuth, error) {
	if c.creds == nil {
		return clob.WSAuth{}, errors.New("polymarket: websocket user subscriptions require credentials")
	}
	return clob.WSAuth{
		APIKey:     c.creds.Key,
		Secret:     c.creds.Secret,
		Passphrase: c.creds.Passphrase,
	}, nil
}

func (c *Client) readLoop(ctx context.Context, conn *websocket.Conn) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			c.handleConnectionFailure(conn, "read", err)
			return
		}
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) > 0 {
			c.markDataActive()
		}
		if bytes.EqualFold(trimmed, []byte("PONG")) {
			continue
		} else if bytes.EqualFold(trimmed, []byte("PING")) {
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.writeText(writeCtx, conn, []byte("pong"))
			cancel()
			if err != nil {
				c.handleConnectionFailure(conn, "pong", err)
				return
			}
			continue
		}
		events := decodeEvents(data)
		for _, event := range events {
			if event.err != nil {
				c.sendErr(event.err)
				continue
			}
			select {
			case c.events <- event.event:
			case <-c.ctx.Done():
				return
			}
		}
	}
}

func (c *Client) staleWatchdog(ctx context.Context, conn *websocket.Conn) {
	if c.staleTimeout <= 0 {
		return
	}
	interval := c.staleCheckInterval
	if interval <= 0 {
		interval = defaultStaleCheckInterval(c.staleTimeout)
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
			if age := time.Since(time.Unix(0, last)); age > c.staleTimeout {
				c.handleConnectionFailure(
					conn,
					"stale",
					fmt.Errorf("no messages for %s", c.staleTimeout),
				)
				return
			}
		}
	}
}

func (c *Client) lifetimeWatchdog(ctx context.Context, conn *websocket.Conn) {
	if c.maxConnectionLifetime <= 0 {
		return
	}
	timer := time.NewTimer(c.maxConnectionLifetime)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	backoff := time.Second
	for {
		if ctx.Err() != nil || c.closed.Load() || c.conn.Load() != conn {
			return
		}
		targetURL := c.url.Load()
		if targetURL == "" {
			return
		}
		dialCtx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
		err := c.rotateConnection(dialCtx, conn, targetURL)
		cancel()
		if err == nil {
			return
		}
		if ctx.Err() != nil || c.closed.Load() || c.ctx.Err() != nil || c.conn.Load() != conn {
			return
		}
		c.sendErr(newConnectionError("max_lifetime", err))
		retryTimer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			retryTimer.Stop()
			return
		case <-retryTimer.C:
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func (c *Client) rotateConnection(ctx context.Context, oldConn *websocket.Conn, targetURL string) error {
	if c.closed.Load() || c.ctx.Err() != nil {
		return errors.New("polymarket: websocket client is closed")
	}
	newConn, _, err := websocket.Dial(ctx, targetURL, c.dialOpts)
	if err != nil {
		return err
	}
	if c.readLimit > 0 {
		newConn.SetReadLimit(c.readLimit)
	}

	marketReplayed, userReplayed, replayErr := c.replaySubscriptions(ctx, newConn)
	if replayErr != nil {
		_ = newConn.CloseNow()
		return replayErr
	}

	c.lifecycleMu.Lock()
	if c.closed.Load() || c.ctx.Err() != nil || c.conn.Load() != oldConn {
		c.lifecycleMu.Unlock()
		_ = newConn.CloseNow()
		return nil
	}

	if !c.conn.CompareAndSwap(oldConn, newConn) {
		c.lifecycleMu.Unlock()
		_ = newConn.CloseNow()
		return nil
	}
	c.marketMu.Lock()
	c.initialMarketSubSent = marketReplayed
	c.marketMu.Unlock()
	c.userSubsMu.Lock()
	c.initialUserSubSent = userReplayed
	c.userSubsMu.Unlock()

	connCtx, connCancel := context.WithCancel(c.ctx)
	oldCancel := c.connCancel
	c.connCancel = connCancel

	c.disconnectedNotified.Store(false)
	c.startConnectionLoopsLocked(connCtx, newConn)
	c.lifecycleMu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	_ = oldConn.CloseNow()
	if c.onReconnected != nil {
		go c.onReconnected()
	}
	return nil
}

func (c *Client) markDataActive() {
	c.lastDataAt.Store(time.Now().UnixNano())
}

func defaultStaleCheckInterval(timeout time.Duration) time.Duration {
	interval := timeout / 2
	if interval <= 0 {
		return timeout
	}
	if interval < time.Second {
		return interval
	}
	if interval > 30*time.Second {
		return 30 * time.Second
	}
	return interval
}

func (c *Client) heartbeat(ctx context.Context, conn *websocket.Conn) {
	if c.heartbeatInterval <= 0 {
		return
	}
	ticker := time.NewTicker(c.heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.conn.Load() != conn {
				return
			}
			writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.writeText(writeCtx, conn, []byte("PING"))
			cancel()
			if err != nil {
				c.handleConnectionFailure(conn, "ping", err)
				return
			}
		}
	}
}

func (c *Client) sendErr(err error) {
	select {
	case c.errs <- err:
	default:
	}
}

type decodedEvent struct {
	event Event
	err   error
}

func decodeEvents(data []byte) []decodedEvent {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var raw []json.RawMessage
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return []decodedEvent{{err: fmt.Errorf("polymarket: decode websocket event array: %w", err)}}
		}
		out := make([]decodedEvent, 0, len(raw))
		for _, msg := range raw {
			out = append(out, decodeSingleObject(msg)...)
		}
		return out
	}
	return decodeSingleObject(trimmed)
}

type eventFrameHeader struct {
	EventType          EventType       `json:"event_type"`
	PriceChanges       json.RawMessage `json:"price_changes"`
	GameID             json.RawMessage `json:"gameId"`
	LeagueAbbreviation string          `json:"leagueAbbreviation"`
}

func rawJSONPresent(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func decodeSingleObject(raw []byte) []decodedEvent {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var header eventFrameHeader
	if err := json.Unmarshal(trimmed, &header); err != nil {
		if bytes.Contains(trimmed, []byte(`"event_type"`)) {
			return []decodedEvent{{err: err}}
		}
		return nil
	}
	if header.EventType != "" {
		hasPriceChanges := rawJSONPresent(header.PriceChanges)
		if header.EventType == EventTypePriceChange && hasPriceChanges {
			var batch PriceChangeBatchEvent
			if err := json.Unmarshal(trimmed, &batch); err != nil {
				return []decodedEvent{{err: err}}
			}
			if len(batch.PriceChanges) == 0 {
				return nil
			}
			out := make([]decodedEvent, len(batch.PriceChanges))
			for i := range batch.PriceChanges {
				change := &batch.PriceChanges[i]
				change.BaseEvent = batch.BaseEvent
				if change.Market == "" {
					change.Market = batch.Market
				}
				if change.Timestamp.IsZero() {
					change.Timestamp = batch.Timestamp
				}
				out[i] = decodedEvent{event: change}
			}
			return out
		}
		event, err := decodeEventWithType(trimmed, header.EventType, hasPriceChanges)
		return []decodedEvent{{event: event, err: err}}
	}

	if rawJSONPresent(header.GameID) || header.LeagueAbbreviation != "" {
		var update SportsResultUpdate
		if err := json.Unmarshal(trimmed, &update); err != nil {
			return []decodedEvent{{err: err}}
		}
		return []decodedEvent{{event: &update}}
	}
	return nil
}

func canonicalStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func unionSortedStrings(a, b []string) []string {
	if len(a) == 0 {
		return canonicalStrings(b)
	}
	if len(b) == 0 {
		return canonicalStrings(a)
	}
	merged := make([]string, 0, len(a)+len(b))
	merged = append(merged, a...)
	merged = append(merged, b...)
	return canonicalStrings(merged)
}
