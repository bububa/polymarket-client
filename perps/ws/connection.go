package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bububa/polymarket-client/perps/internal/submission"
	"github.com/coder/websocket"
)

const maxInFlightTrades = 16

type connection struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelCauseFunc
	done   chan struct{}
	events chan Event
	pod    string
	resync bool
	secret string

	mu             sync.Mutex
	lastID         uint64
	pending        map[uint64]pendingRequest
	trades         chan struct{}
	ordinaryTrades chan struct{}
	writer         chan struct{}

	// Protected by mu. The reader stages early updates without blocking ACKs.
	replaying    bool
	replayEvents []Event
	replayLost   bool

	// Protected by mu; reset when an explicit subscription starts again.
	sequences map[string]uint64
}

type pendingRequest struct {
	reply   chan json.RawMessage
	release func()
	timer   *time.Timer
}

func newConnection(ctx context.Context, conn *websocket.Conn, buffer int, resync bool) *connection {
	ctx, cancel := context.WithCancelCause(ctx)
	return &connection{
		conn: conn, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		events: make(chan Event, buffer), resync: resync, replaying: resync,
		pending: make(map[uint64]pendingRequest), trades: make(chan struct{}, maxInFlightTrades),
		ordinaryTrades: make(chan struct{}, maxInFlightTrades-1), writer: make(chan struct{}, 1),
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
	data, _, err := s.exchange(ctx, operation, timeout, &request.ID, &request, nil)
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

// A trade hands its slot to exchange, which retains it until an ACK or socket
// termination even if the caller stops waiting. A trade gets one more timeout
// interval for a late ACK; a control request invalidates the socket immediately.
func (s *connection) exchange(
	ctx context.Context, operation string, timeout time.Duration, requestID *uint64, request any, release func(),
) (json.RawMessage, bool, error) {
	var id uint64
	var attempted bool
	defer func() {
		switch {
		case id == 0:
			if release != nil {
				release()
			}
		case !attempted || release == nil:
			s.mu.Lock()
			s.takePending(id)
			s.mu.Unlock()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	if err := context.Cause(s.ctx); err != nil {
		s.mu.Unlock()
		return nil, false, err
	}
	s.lastID++
	id = s.lastID
	*requestID = id
	reply := make(chan json.RawMessage, 1)
	s.pending[id] = pendingRequest{reply: reply, release: release}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, false, err
	}
	attempted, err = s.write(ctx, payload)
	if err != nil {
		if !attempted {
			return nil, false, err
		}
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
			if release == nil {
				s.cancel(err)
			} else if s.ctx.Err() == nil {
				s.armLateTradeAckTimeout(id, timeout)
			}
			return nil, true, err
		}
	}
	return data, true, nil
}

func (s *connection) armLateTradeAckTimeout(id uint64, timeout time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.pending[id]
	if !ok {
		return
	}
	pending.timer = time.AfterFunc(timeout, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.pending[id]; ok {
			s.cancel(fmt.Errorf("perps ws: no late acknowledgement for trade request %d: %w", id, context.DeadlineExceeded))
		}
	})
	s.pending[id] = pending
}

func (s *connection) read(staleTimeout time.Duration) {
	defer close(s.done)
	defer s.clearPending()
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
		t == TopicTickers || t == TopicStatistics || t == TopicCorporateActions:
		event, err = decodeEvent(&msg)
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("perps ws: decode %s update: %w", msg.Channel, err)
	}
	// TP/SL examples show nonconsecutive sequences on the same account channel.
	if _, resync := event.(ResyncEvent); !resync && Topic(topic).private() &&
		topic != string(TopicNotifications) && topic != string(TopicBuilderFills) && topic != string(TopicTPSL) {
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
	if pending := s.takePending(id); pending.reply != nil {
		pending.reply <- data
	}
}

// takePending removes a request and releases its slot exactly once. Caller holds mu.
func (s *connection) takePending(id uint64) pendingRequest {
	pending := s.pending[id]
	delete(s.pending, id)
	if pending.timer != nil {
		pending.timer.Stop()
	}
	if pending.release != nil {
		pending.release()
	}
	return pending
}

func (s *connection) clearPending() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.pending {
		s.takePending(id)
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
					if marker, ok := next.(ResyncEvent); !ok || marker.Reason != ResyncBufferOverflow {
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
	_, err := s.write(ctx, []byte(`{"id":0,"req":"post","op":{"type":"ping"}}`))
	return err
}

// Serialize application writes before entering the socket writer. Only the
// wait for the writer is governed by the retry budget; after taking it, the
// request context governs the write and acknowledgement.
func (s *connection) write(ctx context.Context, payload []byte) (bool, error) {
	waitCtx, cancelWait := submission.Waiting(ctx)
	select {
	case <-waitCtx.Done():
		cause := context.Cause(waitCtx)
		cancelWait()
		return false, cause
	case s.writer <- struct{}{}:
		cancelWait()
	}
	defer func() { <-s.writer }()
	if err := submission.BeforeSend(ctx); err != nil {
		return false, err
	}
	return true, s.conn.Write(ctx, websocket.MessageText, payload)
}
