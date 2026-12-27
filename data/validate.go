package data

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

func validHexID(id string, digits int) bool {
	if len(id) != digits+2 || !strings.HasPrefix(id, "0x") {
		return false
	}
	_, err := hex.DecodeString(id[2:])
	return err == nil
}

// normalizeLookupIDs works on the private copy returned by cleanStringSlice.
func normalizeLookupIDs(ids []string, tokens bool) ([]string, error) {
	seen := make(map[string]bool, len(ids))
	result := ids[:0]
	for _, id := range ids {
		if tokens {
			if strings.Trim(id, "0123456789") != "" {
				return nil, errors.New("data: token_id must be decimal")
			}
			id = strings.TrimLeft(id, "0")
			if id == "" {
				id = "0"
			}
			if len(id) > 78 {
				return nil, errors.New("data: token_id exceeds 78 digits")
			}
		} else {
			id = strings.ToLower(id)
			if !validHexID(id, 62) && !validHexID(id, 64) {
				return nil, errors.New("data: condition must be a 0x-prefixed 31- or 32-byte hex value")
			}
		}
		if !seen[id] {
			result = append(result, id)
			seen[id] = true
		}
	}
	return result, nil
}

func validateRange(start, end int64) error {
	if start < 0 || end < 0 || end != 0 && end < start {
		return errors.New("data: invalid start/end range")
	}
	return nil
}

func validateAmount(kind string, amount *float64) error {
	if kind != "" && kind != "CASH" && kind != "TOKENS" {
		return errors.New("data: invalid filter_type")
	}
	if amount != nil && (*amount < 0 || math.IsNaN(*amount) || math.IsInf(*amount, 0)) {
		return errors.New("data: filter_amount must be non-negative and finite")
	}
	return nil
}

func validateDirection(d SortDirection) error {
	if d != "" && d != SortAsc && d != SortDesc {
		return errors.New("data: invalid sort_direction")
	}
	return nil
}

func (p *PositionParams) validateFilters(user string) error {
	switch p.Status {
	case PositionStatusMergeable, PositionStatusRedeemableLost:
		if user == "" {
			return fmt.Errorf("data: status=%s requires user", p.Status)
		}
	case "", PositionStatusOpen, PositionStatusClosed, PositionStatusRedeemable:
	default:
		return errors.New("data: invalid position status")
	}
	switch p.SortBy {
	case "", "CURRENT_VALUE", "PRICE", "TOKENS", "AVG_PRICE", "UNREALIZED_PNL", "REALIZED_PNL", "TOTAL_PNL", "TIMESTAMP":
	default:
		return errors.New("data: invalid position sort_by")
	}
	if utf8.RuneCountInString(strings.TrimSpace(p.Title)) > 200 {
		return errors.New("data: title exceeds 200 characters")
	}
	if err := validateDirection(p.SortDirection); err != nil {
		return err
	}
	if err := validateAmount(p.FilterType, p.FilterAmount); err != nil {
		return err
	}
	return validateRange(p.Start, p.End)
}

func validateSide(side string) error {
	if side != "" && side != "BUY" && side != "SELL" {
		return errors.New("data: invalid side")
	}
	return nil
}

func (p *TradeParams) validateFilters() error {
	if p.User != "" && strings.TrimSpace(p.User) == "" {
		return errors.New("data: trades user filter is blank")
	}
	if strings.TrimSpace(p.User) == "" && (p.Start != 0 || p.End != 0) {
		return errors.New("data: trades start/end require user")
	}
	if err := validateSide(p.Side); err != nil {
		return err
	}
	if err := validateAmount(p.FilterType, p.FilterAmount); err != nil {
		return err
	}
	return validateRange(p.Start, p.End)
}

func (p *ActivityParams) validateFilters() error {
	if p.SortBy != "" && p.SortBy != "TIMESTAMP" {
		return errors.New("data: activity sort_by must be TIMESTAMP")
	}
	for _, kind := range p.Types {
		switch kind {
		case "TRADE", "SPLIT", "MERGE", "REDEEM", "REWARD", "CONVERSION", "MIGRATION", "DEPOSIT", "WITHDRAWAL", "YIELD",
			"MAKER_REBATE", "TAKER_REBATE", "REFERRAL_REWARD", "TIP", "DIRECTIONAL_SPLIT", "DIRECTIONAL_MERGE", "THRESHOLD_COMPOSE", "THRESHOLD_DECOMPOSE":
		default:
			return fmt.Errorf("data: invalid activity type %q", kind)
		}
	}
	if err := validateSide(p.Side); err != nil {
		return err
	}
	if err := validateDirection(p.SortDirection); err != nil {
		return err
	}
	return validateRange(p.Start, p.End)
}

// A missing filter is optional. An explicitly empty filter must never become
// an unfiltered feed. Count distinct IDs before applying endpoint limits.
func normalizeConditions(values []string) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	ids := cleanStringSlice(values)
	if len(ids) == 0 {
		return nil, errors.New("data: condition filter is empty")
	}
	ids, err := normalizeLookupIDs(ids, false)
	if err != nil {
		return nil, err
	}
	return ids, validateConditionsLimit(ids, MaxConditionsPerQuery)
}

func normalizeEventIDs(values []int) ([]int, error) {
	if values == nil {
		return nil, nil
	}
	if len(values) == 0 {
		return nil, errors.New("data: event_id filter is empty")
	}
	seen := make(map[int]bool)
	ids := make([]int, 0)
	for _, id := range values {
		if id <= 0 {
			return nil, fmt.Errorf("data: event_id must be positive, got %d", id)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
			if len(ids) > MaxConditionsPerQuery {
				return nil, fmt.Errorf("data: at most %d distinct event_ids are allowed", MaxConditionsPerQuery)
			}
		}
	}
	return ids, nil
}
