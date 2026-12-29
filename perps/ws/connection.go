package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type connection struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelCauseFunc
	done   chan struct{}
	events chan Event
	pod    string
	resync bool
	secret string

	mu      sync.Mutex
	lastID  uint64
	pending chan json.RawMessage

	// Protected by mu. The reader stages early updates without blocking ACKs.
	replaying    bool
	replayEvents []Event
	replayLost   bool

	// Protected by mu; reset when an explicit subscription starts again.
	sequences map[string]uint64
}

func newConnection(ctx context.Context, conn *websocket.Conn, buffer int, resync bool) *connection {
	ctx, cancel := context.WithCancelCause(ctx)
	return &connection{
		conn: conn, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		events: make(chan Event, buffer), resync: resync, replaying: resync,
	}
}

func (s *connection) stop(err error) {
	s.cancel(err)
	_ = s.conn.CloseNow()
	<-s.done
}

func (s *connection) request(
	ctx context.Context,
	operation string,
	channels []string,
	timeout time.Duration,
) ([]Ack, error) {
	request := struct {
		ID       uint64   `json:"id,omitempty"`
		Request  string   `json:"req,omitempty"`
		Channels []string `json:"chs,omitempty"`
	}{Request: operation, Channels: channels}
	data, _, err := s.exchange(ctx, operation, timeout, &request.ID, &request)
	if err != nil {
		return nil, err
	}
	acks, commandWide, err := decodeAcks(data, channels)
	if err != nil {
		err = fmt.Errorf("perps ws: %w", err)
		s.cancel(err)
		return nil, err
	}
	if s.secret != "" {
		for i := range acks {
			acks[i].Error = s.redact(acks[i].Error)
			acks[i].Ref = s.redact(acks[i].Ref)
		}
	}
	if commandWide {
		// A rejected replay request did not decide any channel individually.
		// Return the rejection so reconnect can retry the confirmed set.
		return acks, firstRejection(acks)
	}
	return acks, nil
}

// exchange runs under the subscription lock. An uncertain reply invalidates
// the socket so the next connection can replay the confirmed state.
func (s *connection) exchange(
	ctx context.Context, operation string, timeout time.Duration, requestID *uint64, request any,
) (json.RawMessage, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if err := context.Cause(s.ctx); err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	s.lastID++
	*requestID = s.lastID
	reply := make(chan json.RawMessage, 1)
	s.pending = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.pending = nil
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	if err := wsjson.Write(ctx, s.conn, request); err != nil {
		err = fmt.Errorf("perps ws: write %s request: %w", operation, s.redactError(err))
		s.cancel(err)
		return nil, true, err
	}
	var data json.RawMessage
	select {
	case data = <-reply:
	case <-ctx.Done():
		// The reader may have received the acknowledgement just before the
		// deadline or before the connection closed.
		select {
		case data = <-reply:
		default:
			err := ctx.Err()
			if cause := context.Cause(s.ctx); cause != nil {
				err = cause
			}
			err = fmt.Errorf("perps ws: wait for %s acknowledgement: %w", operation, err)
			s.cancel(err)
			return nil, true, err
		}
	}
	return data, true, nil
}

func (s *connection) read(staleTimeout time.Duration) {
	defer close(s.done)
	stale := fmt.Errorf("perps ws: read: %w", context.DeadlineExceeded)
	for {
		// Record the cause on the connection before the read cancellation
		// closes the socket and wakes a concurrent heartbeat write.
		timer := time.AfterFunc(staleTimeout, func() { s.cancel(stale) })
		kind, data, err := s.conn.Read(s.ctx)
		timer.Stop()
		if err != nil {
			s.cancel(fmt.Errorf("perps ws: read: %w", s.redactError(err)))
			return
		}
		if kind != websocket.MessageText {
			s.cancel(errors.New("perps ws: expected a text frame"))
			return
		}
		if err := s.dispatch(data); err != nil {
			s.cancel(s.redactError(err))
			return
		}
	}
}

func (s *connection) dispatch(data []byte) error {
	var msg frame
	if err := json.Unmarshal(data, &msg); err != nil {
		return fmt.Errorf("perps ws: decode frame: %w", err)
	}
	if msg.Channel == "" {
		if msg.ID != nil && *msg.ID != 0 {
			s.deliverAck(*msg.ID, msg.Data)
		}
		return nil
	}
	topic, _, _ := strings.Cut(msg.Channel, "::")
	var event Event
	var err error
	switch t := Topic(topic); {
	case t.private():
		if s.secret == "" {
			return nil
		}
		event, err = decodePrivateEvent(t, &msg)
	case t == TopicBook || t == TopicBBO || t == TopicTrades || t == TopicKlines ||
		t == TopicTickers || t == TopicStatistics:
		event, err = decodeEvent(&msg)
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("perps ws: decode %s update: %w", msg.Channel, err)
	}
	if Topic(topic).private() && topic != string(TopicNotifications) && topic != string(TopicBuilderFills) {
		event = s.checkSequence(&msg, event)
	}
	return s.queueEvent(event)
}

type updateAfterGap struct {
	Event
	marker ResyncEvent
}

func (s *connection) checkSequence(msg *frame, event Event) Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, seen := s.sequences[msg.Channel]
	// TP/SL updates carry order-specific channels. Bound the observations on
	// long-lived connections without mixing sequences from distinct orders.
	if !seen && len(s.sequences) >= defaultBuffer && strings.HasPrefix(msg.Channel, "tpsl::") {
		s.clearSequencesLocked(TopicTPSL)
	}
	if s.sequences == nil {
		s.sequences = make(map[string]uint64)
	}
	sequence := *msg.Sequence
	s.sequences[msg.Channel] = sequence
	if seen && sequence != previous+1 {
		return updateAfterGap{Event: event, marker: ResyncEvent{
			Reason: ResyncSequenceGap, Channel: msg.Channel, Timestamp: *msg.Timestamp,
			Sequence: sequence, PreviousSequence: previous,
		}}
	}
	return event
}

func (s *connection) clearSequencesLocked(topic Topic) {
	delete(s.sequences, string(topic))
	if topic == TopicTPSL {
		for channel := range s.sequences {
			if strings.HasPrefix(channel, "tpsl::") {
				delete(s.sequences, channel)
			}
		}
	}
}

func (s *connection) queueEvent(event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.replaying {
		if len(s.replayEvents) == max(defaultBuffer, cap(s.events)) {
			// Discard the incomplete backlog and keep reading the replay ACK.
			// The event stream will mark the gap before switching to live data.
			s.replayLost = true
			s.replayEvents = nil
		}
		if !s.replayLost {
			s.replayEvents = append(s.replayEvents, event)
		}
		return nil
	}
	// Do not stall ACKs behind the market stream or silently drop updates.
	select {
	case s.events <- event:
		return nil
	default:
		return ErrEventBufferFull
	}
}

// takeReplayEvent switches the reader to the live queue once replay has drained
// or there is no complete backlog left to deliver.
func (s *connection) takeReplayEvent() (Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.replayEvents) == 0 {
		s.replaying = false
		s.replayEvents = nil
		return nil, s.replayLost
	}
	event := s.replayEvents[0]
	s.replayEvents[0] = nil
	s.replayEvents = s.replayEvents[1:]
	return event, false
}

func (s *connection) deliverAck(id uint64, data json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.lastID && s.pending != nil {
		select {
		case s.pending <- data:
		default:
		}
	}
}

func (c *Client) serve(s *connection) error {
	ticker := time.NewTicker(c.heartbeat)
	defer ticker.Stop()

	in := (<-chan Event)(s.events)
	var out chan<- Event
	var next Event
	var afterGap Event
	drainingReplay := s.resync
	sendingReconnectMarker := s.resync
	if drainingReplay {
		// A replay may receive market frames even before its ACK. Send the
		// resync marker first so those frames belong to the new stream.
		marker := ResyncEvent{RejectedSubscriptions: c.replayRejections}
		s.mu.Lock()
		if s.replayLost {
			marker.Reason = ResyncBufferOverflow
		}
		s.mu.Unlock()
		next, out, in = marker, c.events, nil
	}
	for s.ctx.Err() == nil {
		if update, ok := next.(updateAfterGap); ok {
			next, afterGap = update.marker, update.Event
		}
		select {
		case <-s.ctx.Done():
			return context.Cause(s.ctx)
		case <-ticker.C:
			if err := s.ping(c.ackTimeout); err != nil {
				if cause := context.Cause(s.ctx); cause != nil {
					return cause
				}
				return fmt.Errorf("perps ws: heartbeat: %w", err)
			}
		case next = <-in:
			out, in = c.events, nil
		case out <- next:
			if sendingReconnectMarker {
				c.replayRejections = nil
				sendingReconnectMarker = false
			}
			if afterGap != nil {
				next, afterGap = afterGap, nil
				continue
			}
			if drainingReplay {
				event, lost := s.takeReplayEvent()
				if event != nil {
					next = event
					continue
				}
				drainingReplay = false
				if lost {
					c.report(fmt.Errorf("perps ws: restore subscriptions: %w", ErrEventBufferFull))
					if marker, ok := next.(ResyncEvent); !ok || marker.Channel != "" {
						next = ResyncEvent{Reason: ResyncBufferOverflow}
						continue
					}
				}
			}
			out, in = nil, s.events
		}
	}
	return context.Cause(s.ctx)
}

func (s *connection) ping(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageText, []byte(`{"id":0,"req":"post","op":{"type":"ping"}}`))
}
