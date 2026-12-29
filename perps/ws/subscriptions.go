package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/bububa/polymarket-client/perps"
)

// Topic is a Perps subscription channel family.
type Topic string

const (
	TopicBook             Topic = "book"
	TopicBBO              Topic = "bbo"
	TopicTrades           Topic = "trades"
	TopicKlines           Topic = "klines"
	TopicTickers          Topic = "tickers"
	TopicStatistics       Topic = "statistics"
	TopicBalances         Topic = "balances"
	TopicPortfolio        Topic = "portfolio"
	TopicOrders           Topic = "orders"
	TopicFills            Topic = "fills"
	TopicFunding          Topic = "funding"
	TopicDeposits         Topic = "deposits"
	TopicWithdrawals      Topic = "withdrawals"
	TopicBackstop         Topic = "backstop"
	TopicTPSL             Topic = "tpsl"
	TopicNotifications    Topic = "notifications"
	TopicBuilderFills     Topic = "builderFills"
	TopicCorporateActions Topic = "corporate-actions"
	TopicTradeHistory     Topic = "trade-history"
)

func (t Topic) private() bool {
	switch t {
	case TopicBalances, TopicPortfolio, TopicOrders, TopicFills, TopicFunding, TopicDeposits,
		TopicWithdrawals, TopicBackstop, TopicTPSL, TopicNotifications, TopicBuilderFills, TopicTradeHistory:
		return true
	default:
		return false
	}
}

// Subscription selects a channel. Private topics take no instrument ID.
// For public topics, InstrumentID may be nil only for all-instrument
// ticker and statistics subscriptions. Depth applies only to
// book subscriptions (0 or 20 for the default depth, or 50); Interval applies
// only to kline subscriptions.
type Subscription struct {
	Topic        Topic
	InstrumentID *perps.InstrumentID
	Depth        int
	Interval     perps.KlineInterval
}

// Ack is the venue's result for a channel in a subscribe or unsubscribe request.
type Ack struct {
	Channel          string `json:"-"`
	Status           string `json:"status,omitempty"`
	Error            string `json:"error,omitempty"`
	Timestamp        *int64 `json:"ts,omitempty"`
	ArrivalTimestamp *int64 `json:"arts,omitempty"`
	Ref              string `json:"ref,omitempty"`
}

// SubscriptionError reports a rejected channel. Subscribe and Unsubscribe
// return the first rejection alongside all ACKs. During reconnect, Errors
// reports each rejected channel.
type SubscriptionError struct {
	Ack Ack
}

func (e *SubscriptionError) Error() string {
	return fmt.Sprintf("perps ws: subscription %s: %s", e.Ack.Channel, e.Ack.Error)
}

// Subscribe subscribes to the requested channels on a connected client.
// The result covers channels sent to the venue, in input order. Duplicates and
// already confirmed subscriptions are skipped. Partial success is retained.
func (c *Client) Subscribe(ctx context.Context, subs ...Subscription) ([]Ack, error) {
	return c.changeSubscriptions(ctx, true, subs)
}

// Unsubscribe removes the requested subscriptions. The result covers
// channels sent to the venue, in input order; unknown channels are skipped.
func (c *Client) Unsubscribe(ctx context.Context, subs ...Subscription) ([]Ack, error) {
	return c.changeSubscriptions(ctx, false, subs)
}

func (s *Subscription) channel() (string, error) {
	if s.Depth != 0 && s.Topic != TopicBook {
		return "", errors.New("perps ws: depth is only valid for book subscriptions")
	}
	if s.Interval != "" && s.Topic != TopicKlines {
		return "", errors.New("perps ws: interval is only valid for kline subscriptions")
	}
	if s.Topic.private() {
		if s.InstrumentID != nil {
			return "", errors.New("perps ws: private subscriptions do not take an instrument id")
		}
		return string(s.Topic), nil
	}
	if s.InstrumentID == nil {
		switch s.Topic {
		case TopicTickers, TopicStatistics:
			return string(s.Topic) + "::all", nil
		default:
			return "", errors.New("perps ws: instrument id is required")
		}
	}
	base := string(s.Topic) + "::" + strconv.FormatUint(uint64(*s.InstrumentID), 10)
	switch s.Topic {
	case TopicBook:
		switch s.Depth {
		case 0, 20:
			return base, nil
		case 50:
			return base + "::50", nil
		default:
			return "", fmt.Errorf("perps ws: invalid book depth %d", s.Depth)
		}
	case TopicKlines:
		if !s.Interval.Valid() {
			return "", fmt.Errorf("perps ws: invalid kline interval %q", s.Interval)
		}
		return base + "::" + string(s.Interval), nil
	case TopicBBO, TopicTrades, TopicTickers, TopicStatistics, TopicCorporateActions:
		return base, nil
	default:
		return "", fmt.Errorf("perps ws: unknown topic %q", s.Topic)
	}
}

func parseChannel(channel string) (Subscription, error) {
	parts := strings.Split(channel, "::")
	if len(parts) < 2 || len(parts) > 3 {
		return Subscription{}, fmt.Errorf("invalid market channel %q", channel)
	}
	sub := Subscription{Topic: Topic(parts[0])}
	if parts[1] != "all" {
		rawID, err := strconv.ParseUint(parts[1], 10, 32)
		if err != nil {
			return Subscription{}, fmt.Errorf("invalid market channel %q: %w", channel, err)
		}
		id := perps.InstrumentID(rawID)
		sub.InstrumentID = &id
	}
	switch sub.Topic {
	case TopicBook:
		sub.Depth = 20
		if len(parts) == 3 {
			switch parts[2] {
			case "20":
			case "50":
				sub.Depth = 50
			default:
				return Subscription{}, fmt.Errorf("invalid market channel %q", channel)
			}
		}
	case TopicKlines:
		if len(parts) != 3 {
			return Subscription{}, fmt.Errorf("invalid market channel %q", channel)
		}
		sub.Interval = perps.KlineInterval(parts[2])
	default:
		if len(parts) != 2 {
			return Subscription{}, fmt.Errorf("invalid market channel %q", channel)
		}
	}
	_, err := sub.channel()
	return sub, err
}

func (c *Client) changeSubscriptions(ctx context.Context, subscribe bool, subs []Subscription) ([]Ack, error) {
	channels := make([]string, 0, len(subs))
	seen := make(map[string]struct{}, len(subs))
	for _, sub := range subs {
		channel, err := sub.channel()
		if err != nil {
			return nil, err
		}
		if sub.Topic.private() && c.credentials == nil {
			return nil, perps.ErrCredentialsRequired
		}
		if _, ok := seen[channel]; !ok {
			channels = append(channels, channel)
			seen[channel] = struct{}{}
		}
	}
	if err := c.lockSubscriptions(ctx); err != nil {
		return nil, err
	}
	defer c.unlockSubscriptions()

	c.mu.Lock()
	socket := c.socket
	c.mu.Unlock()
	if socket == nil || socket.ctx.Err() != nil {
		return nil, ErrNotConnected
	}

	channels = slices.DeleteFunc(channels, func(channel string) bool {
		_, confirmed := c.confirmed[channel]
		return confirmed == subscribe
	})
	if len(channels) == 0 {
		return nil, nil
	}
	operation := "unsub"
	if subscribe {
		operation = "sub"
		socket.mu.Lock()
		for _, channel := range channels {
			if topic := Topic(channel); topic.private() {
				socket.clearSequencesLocked(topic)
			}
		}
		socket.mu.Unlock()
	}
	acks, err := socket.request(ctx, operation, channels, c.ackTimeout)
	if err != nil {
		return acks, err
	}
	for _, ack := range acks {
		if ack.Status == "ok" {
			if subscribe {
				c.confirmed[ack.Channel] = struct{}{}
			} else {
				delete(c.confirmed, ack.Channel)
			}
		}
	}
	return acks, firstRejection(acks)
}

func firstRejection(acks []Ack) error {
	for _, ack := range acks {
		if ack.Status == "err" {
			return &SubscriptionError{Ack: ack}
		}
	}
	return nil
}

func decodeAcks(data json.RawMessage, channels []string) (acks []Ack, commandWide bool, err error) {
	commandWide = bytes.HasPrefix(bytes.TrimSpace(data), []byte("{"))
	if commandWide {
		// A command-wide acknowledgement applies to every requested channel.
		var ack Ack
		if err := json.Unmarshal(data, &ack); err != nil {
			return nil, false, fmt.Errorf("decode subscription acknowledgement: %w", err)
		}
		acks = slices.Repeat([]Ack{ack}, len(channels))
	} else if err := json.Unmarshal(data, &acks); err != nil {
		return nil, false, fmt.Errorf("decode subscription acknowledgement: %w", err)
	}
	if len(acks) != len(channels) {
		return nil, false, fmt.Errorf("subscription acknowledgement has %d results for %d channels", len(acks), len(channels))
	}
	for i := range acks {
		ack := &acks[i]
		switch {
		case ack.Status == "ok" && ack.Error == "":
		case ack.Status == "err" && ack.Error != "":
		default:
			return nil, false, fmt.Errorf("invalid subscription acknowledgement for %s", channels[i])
		}
		ack.Channel = channels[i]
	}
	return acks, commandWide, nil
}
