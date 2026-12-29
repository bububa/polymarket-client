package perps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/bububa/polymarket-client/perps/internal/wire"
)

// TWAP is a live time-weighted order run. Durations and times are in milliseconds.
type TWAP struct {
	ID             uint64       `json:"twid,omitempty"`
	InstrumentID   InstrumentID `json:"iid,omitempty"`
	Buy            bool         `json:"buy,omitempty"`
	Quantity       string       `json:"qty,omitempty"`
	FilledQuantity string       `json:"fill,omitempty"`
	Duration       uint64       `json:"dur,omitempty"`
	Interval       uint64       `json:"ivl,omitempty"`
	Randomize      bool         `json:"rnd,omitempty"`
	SlippageBPS    uint32       `json:"slip_bps,omitempty"`
	MinPrice       string       `json:"min_px,omitempty"`
	MaxPrice       string       `json:"max_px,omitempty"`
	ReduceOnly     bool         `json:"ro,omitempty"`
	Status         string       `json:"st,omitempty"`
	Slices         uint64       `json:"slices,omitempty"`
	SliceCount     uint64       `json:"slice_count,omitempty"`
	StartedAt      int64        `json:"sts,omitempty"`
	EndsAt         int64        `json:"ets,omitempty"`
	CreatedAt      int64        `json:"cts,omitempty"`
	AveragePrice   *string      `json:"avg_px,omitempty"`
	ClientOrderID  string       `json:"coid,omitempty"`
	OrderID        *uint64      `json:"oid,omitempty"`
}

// GetTWAPs lists active TWAPs in ID order. Ended runs are omitted.
func (c *Client) GetTWAPs(ctx context.Context) ([]TWAP, error) {
	raw, err := accountList[json.RawMessage](ctx, c, "twaps", nil)
	if err != nil {
		return nil, err
	}
	runs, err := wire.DecodeRows[TWAP](raw, "TWAP", "twid", "iid", "buy", "qty", "fill", "dur", "ivl", "rnd",
		"slip_bps", "min_px", "max_px", "ro", "st", "slices", "slice_count", "sts", "ets", "cts")
	if err != nil {
		return nil, err
	}
	for i, run := range runs {
		if !validTWAPID(run.ID) {
			return nil, fmt.Errorf("perps: invalid TWAP ID at index %d", i)
		}
	}
	return runs, nil
}

// TWAPAction selects how to change an existing TWAP.
type TWAPAction string

const (
	TWAPPause  TWAPAction = "pause"
	TWAPResume TWAPAction = "resume"
)

// ControlTWAP pauses or resumes a TWAP over HTTP. An in-flight slice may complete.
type ControlTWAP struct {
	ID     uint64
	Action TWAPAction
}

func (p *ControlTWAP) tradeCommand(int64) (tradeOperation, error) {
	if p == nil || !validTWAPID(p.ID) || (p.Action != TWAPPause && p.Action != TWAPResume) {
		return tradeOperation{}, errors.New("invalid TWAP ID or action")
	}
	action := string(p.Action)
	return tradeOperation{
		name: "controlTwap", method: http.MethodPatch, path: "/v1/trade/twaps", deadline: true, httpOnly: true,
		args: map[string]any{"twid": p.ID, "act": action}, positional: []any{p.ID, action},
	}, nil
}

// CancelTWAP cancels a TWAP over HTTP. An in-flight slice may complete.
type CancelTWAP struct {
	ID uint64
}

func (p *CancelTWAP) tradeCommand(int64) (tradeOperation, error) {
	if p == nil || !validTWAPID(p.ID) {
		return tradeOperation{}, errors.New("invalid TWAP ID")
	}
	return tradeOperation{
		name: "cancelTwap", method: http.MethodDelete, path: "/v1/trade/twaps", deadline: true, httpOnly: true,
		args: map[string]uint64{"twid": p.ID}, positional: []any{p.ID},
	}, nil
}

func validTWAPID(id uint64) bool { return id > 0 && id <= 1<<53-1 }
