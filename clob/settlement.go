package clob

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrOrderFillsFailed means all fills listed at placement failed execution.
var ErrOrderFillsFailed = errors.New("polymarket: all order fills failed")

// WaitForOrderFillSettlement waits for the fills reported at placement only.
// It returns distinct confirmed hashes in trade ID order, skipping failed fills.
// A context without a deadline gets a 30-second timeout. No order is resubmitted.
func (c *Client) WaitForOrderFillSettlement(ctx context.Context, order *PostOrderResponse) ([]string, error) {
	if !order.IsAccepted() {
		return nil, errors.New("polymarket: an accepted order is required")
	}
	if len(order.TradeIDs) == 0 {
		var hashes []string
		for _, hash := range order.TransactionHashes {
			if err := validateSettlementHash(hash); err != nil {
				return nil, err
			}
			if !slices.Contains(hashes, hash) {
				hashes = append(hashes, hash)
			}
		}
		return hashes, nil
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}

	// Presence in settled marks a terminal result. Only failed fills have an empty hash.
	ids := make([]string, 0, len(order.TradeIDs))
	pending := make(map[string]bool, len(order.TradeIDs))
	for _, id := range order.TradeIDs {
		if strings.TrimSpace(id) == "" {
			return nil, errors.New("polymarket: empty trade ID in placement receipt")
		}
		if !pending[id] {
			ids = append(ids, id)
			pending[id] = true
		}
	}
	settled := make(map[string]string, len(pending))
	for len(pending) > 0 {
		for _, id := range ids {
			if !pending[id] {
				continue
			}
			var page Page[Trade]
			if err := c.GetTradesPage(ctx, &TradeParams{ID: id}, &page); err != nil {
				return nil, fmt.Errorf("polymarket: check settlement for %s: %w", id, err)
			}
			for _, trade := range page.Data {
				if !pending[trade.ID] {
					continue
				}
				switch strings.TrimPrefix(trade.Status, "TRADE_STATUS_") {
				case "CONFIRMED":
					if err := validateSettlementHash(trade.TransactionHash); err != nil {
						return nil, fmt.Errorf("confirmed trade %s: %w", trade.ID, err)
					}
					settled[trade.ID] = trade.TransactionHash
				case "FAILED":
					settled[trade.ID] = ""
				default:
					continue // A MINED hash can still change.
				}
				delete(pending, trade.ID)
			}
		}
		if len(pending) > 0 {
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("polymarket: waiting for fills of %s: %w", order.OrderID, ctx.Err())
			case <-time.After(250 * time.Millisecond):
			}
		}
	}

	var hashes []string
	for _, id := range ids {
		if hash := settled[id]; hash != "" && !slices.Contains(hashes, hash) {
			hashes = append(hashes, hash)
		}
	}
	if len(hashes) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrOrderFillsFailed, order.OrderID)
	}
	return hashes, nil
}

func validateSettlementHash(hash string) error {
	if !strings.HasPrefix(hash, "0x") {
		return errors.New("polymarket: missing or invalid transaction hash")
	}
	return ValidateBytes32Hex("transaction hash", hash)
}
