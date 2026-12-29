package perps

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrInternalTransfersCannotContinue means a time window could not be narrowed
// without potentially skipping records.
var ErrInternalTransfersCannotContinue = errors.New("perps: cannot continue internal transfer history without skipping records")

// ListInternalTransfers reads a complete time window, newest first, with
// overlapping pages deduplicated by transfer ID. By default the window is the
// past 90 days. To limit the number of rows in memory, use a smaller window.
// On error it returns no result rather than presenting a partial history.
func (c *Client) ListInternalTransfers(ctx context.Context, params *InternalTransfersParams) ([]InternalTransfer, error) {
	var query InternalTransfersParams
	if params != nil {
		query = *params
	}
	now := time.Now().UnixMilli()
	end := now
	if query.EndTimestamp != nil {
		end = *query.EndTimestamp
	}
	const ninetyDaysMillis = (90 * 24 * time.Hour) / time.Millisecond
	start := max(0, now-int64(ninetyDaysMillis))
	if query.StartTimestamp != nil {
		start = *query.StartTimestamp
	}
	if err := validateWindow(&start, &end); err != nil {
		return nil, err
	}

	query.StartTimestamp, query.EndTimestamp = &start, &end
	items := []InternalTransfer{}
	seen := make(map[uint64]struct{})
	for {
		var page HistoryPage[InternalTransfer]
		if err := c.GetInternalTransfers(ctx, &query, &page); err != nil {
			return nil, err
		}
		items = appendUnseenTransfers(items, page.Data, seen)
		if !page.More {
			return items, nil
		}
		if len(page.Data) == 0 {
			return nil, fmt.Errorf("%w: missing boundary record", ErrInternalTransfersCannotContinue)
		}
		last := page.Data[len(page.Data)-1].CreatedTimestamp
		if last < start || last > end {
			return nil, fmt.Errorf("%w: invalid boundary timestamp", ErrInternalTransfersCannotContinue)
		}
		if last < end {
			// The upper bound includes the entire last millisecond.
			end = last
			continue
		}
		if end == start {
			return nil, fmt.Errorf("%w: full millisecond at %d", ErrInternalTransfersCannotContinue, end)
		}
		// Isolate the boundary millisecond so older rows cannot fill the
		// probe page. Move past it only after reading it in full.
		boundary := query
		boundary.StartTimestamp = &end
		if err := c.GetInternalTransfers(ctx, &boundary, &page); err != nil {
			return nil, err
		}
		if page.More {
			return nil, fmt.Errorf("%w: full millisecond at %d", ErrInternalTransfersCannotContinue, end)
		}
		items = appendUnseenTransfers(items, page.Data, seen)
		end--
	}
}

func appendUnseenTransfers(dst, page []InternalTransfer, seen map[uint64]struct{}) []InternalTransfer {
	for _, item := range page {
		if _, exists := seen[item.TransferID]; !exists {
			dst = append(dst, item)
			seen[item.TransferID] = struct{}{}
		}
	}
	return dst
}
