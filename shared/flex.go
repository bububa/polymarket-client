package shared

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// String accepts JSON strings, numbers, and booleans while preserving a stable string form.
type String string

func (s *String) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*s = ""
		return nil
	}
	if data[0] == '"' {
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			return err
		}
		*s = String(str)
		return nil
	}
	var raw any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	switch v := raw.(type) {
	case json.Number:
		*s = String(v.String())
		return nil
	case bool:
		*s = String(strconv.FormatBool(v))
		return nil
	case string:
		*s = String(v)
		return nil
	default:
		return fmt.Errorf("polymarket: unsupported non-scalar JSON value for String: %s", string(data))
	}
}

func (s String) MarshalJSON() ([]byte, error) { return json.Marshal(string(s)) }
func (s String) String() string               { return string(s) }

// StringSlice accepts JSON arrays, JSON-encoded string arrays, and comma-separated strings.
type StringSlice []string

func (s *StringSlice) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		*s = nil
		return nil
	}
	if data[0] == '[' {
		var values []string
		if err := json.Unmarshal(data, &values); err != nil {
			return err
		}
		*s = values
		return nil
	}
	var values []string
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		*s = nil
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return err
		}
		*s = values
		return nil
	}
	parts := strings.Split(raw, ",")
	values = values[:0]
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	*s = values
	return nil
}

func (s StringSlice) MarshalJSON() ([]byte, error) { return json.Marshal([]string(s)) }

// Float64Slice accepts JSON number arrays and JSON-encoded string arrays.
type Float64Slice []Float64

func (s *Float64Slice) UnmarshalJSON(data []byte) error {
	return decodeFloat64Slice(data, (*[]Float64)(s))
}

// MarketPrices preserves missing observations inside price arrays.
type MarketPrices []*Float64

func (s *MarketPrices) UnmarshalJSON(data []byte) error {
	var values []marketPrice
	if err := decodeFloat64Slice(data, &values); err != nil {
		return err
	}
	if values == nil {
		*s = nil
		return nil
	}
	prices := make(MarketPrices, len(values))
	for i, v := range values {
		prices[i] = v.value
	}
	*s = prices
	return nil
}

type marketPrice struct{ value *Float64 }

func (p *marketPrice) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		if strings.TrimSpace(raw) == "" {
			p.value = nil
			return nil
		}
	}
	return json.Unmarshal(data, &p.value)
}

func decodeFloat64Slice[T Float64 | marketPrice](data []byte, out *[]T) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*out = nil
		return nil
	}
	if data[0] != '[' {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			*out = nil
			return nil
		}
		if !strings.HasPrefix(raw, "[") {
			var values []T
			for part := range strings.SplitSeq(raw, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					var missing T
					if _, ok := any(missing).(marketPrice); ok {
						values = append(values, missing)
					}
					continue
				}
				// Quoting also admits decimal strings such as .5 and +1.
				if part != "null" && part[0] != '"' {
					part = strconv.Quote(part)
				}
				var item T
				if err := json.Unmarshal([]byte(part), &item); err != nil {
					return err
				}
				values = append(values, item)
			}
			*out = values
			return nil
		}
		data = []byte(raw)
	}
	var values []T
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	*out = values
	return nil
}

func (s Float64Slice) MarshalJSON() ([]byte, error) { return json.Marshal([]Float64(s)) }

// Int accepts either a JSON number or a quoted base-10 integer.
type Int int

// Int64 accepts either a JSON number or a quoted base-10 integer.
type Int64 int64

// Uint64 accepts either a JSON number or a quoted base-10 unsigned integer.
type Uint64 uint64

// Decimal accepts JSON numbers and decimal strings without a float64 conversion.
// Empty strings and null decode to zero. Use *Decimal for nullable fields.
type Decimal struct {
	decimal.Decimal
}

func (d *Decimal) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		d.Decimal = decimal.Zero
		return nil
	}

	var text string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		text = strings.TrimSpace(text)
		if text == "" {
			d.Decimal = decimal.Zero
			return nil
		}
	} else {
		text = string(data)
	}

	value, err := decimal.NewFromString(text)
	if err != nil {
		return fmt.Errorf("polymarket: invalid decimal: %w", err)
	}
	d.Decimal = value
	return nil
}

// MarshalJSON always emits a string, regardless of decimal.MarshalJSONWithoutQuotes.
func (d Decimal) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// Float64 accepts either a JSON number or a quoted floating-point number.
type Float64 float64

func (n *Int) UnmarshalJSON(data []byte) error {
	v, err := parseInt64JSON(data)
	if err != nil {
		return err
	}
	if v < math.MinInt || v > math.MaxInt {
		return fmt.Errorf("polymarket: integer %d overflows int", v)
	}
	*n = Int(v)
	return nil
}

func (n Int) MarshalJSON() ([]byte, error) {
	return strconv.AppendInt(make([]byte, 0, 20), int64(n), 10), nil
}

func (n *Int64) UnmarshalJSON(data []byte) error {
	v, err := parseInt64JSON(data)
	if err != nil {
		return err
	}
	*n = Int64(v)
	return nil
}

func (n Int64) MarshalJSON() ([]byte, error) {
	return strconv.AppendInt(make([]byte, 0, 20), int64(n), 10), nil
}

func (n *Uint64) UnmarshalJSON(data []byte) error {
	v, err := parseUint64JSON(data)
	if err != nil {
		return err
	}
	*n = Uint64(v)
	return nil
}

func (n Uint64) MarshalJSON() ([]byte, error) {
	return strconv.AppendUint(make([]byte, 0, 20), uint64(n), 10), nil
}

func (n *Float64) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		*n = 0
		return nil
	}
	var s string
	if data[0] == '"' {
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
	} else {
		s = string(data)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("polymarket: non-finite float value %q", s)
	}
	*n = Float64(v)
	return nil
}

func (n Float64) MarshalJSON() ([]byte, error) {
	v := float64(n)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, fmt.Errorf("polymarket: cannot marshal non-finite Float64 %v", v)
	}
	return strconv.AppendFloat(make([]byte, 0, 24), v, 'f', -1, 64), nil
}

func parseInt64JSON(data []byte) (int64, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		return 0, nil
	}
	var s string
	if data[0] == '"' {
		if err := json.Unmarshal(data, &s); err != nil {
			return 0, err
		}
	} else {
		s = string(data)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, nil
	}
	if !isStrictDecimalNumber(s) {
		return 0, fmt.Errorf("polymarket: invalid integer %q", s)
	}
	rat, ok := new(big.Rat).SetString(s)
	if !ok || !rat.IsInt() {
		return 0, fmt.Errorf("polymarket: invalid integer %q", s)
	}
	bi := rat.Num()
	if !bi.IsInt64() {
		return 0, fmt.Errorf("polymarket: integer %q overflows int64", s)
	}
	return bi.Int64(), nil
}

func parseUint64JSON(data []byte) (uint64, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		return 0, nil
	}
	var s string
	if data[0] == '"' {
		if err := json.Unmarshal(data, &s); err != nil {
			return 0, err
		}
	} else {
		s = string(data)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if v, err := strconv.ParseUint(s, 10, 64); err == nil {
		return v, nil
	}
	if !isStrictDecimalNumber(s) {
		return 0, fmt.Errorf("polymarket: invalid unsigned integer %q", s)
	}
	rat, ok := new(big.Rat).SetString(s)
	if !ok || !rat.IsInt() {
		return 0, fmt.Errorf("polymarket: invalid unsigned integer %q", s)
	}
	bi := rat.Num()
	if bi.Sign() < 0 || !bi.IsUint64() {
		return 0, fmt.Errorf("polymarket: unsigned integer %q overflows uint64", s)
	}
	return bi.Uint64(), nil
}

// isStrictDecimalNumber validates base-10 decimal / scientific notation
// ([+-]?\d+(\.\d+)?([eE][+-]?\d+)?) with bounded exponent (|exp| <= 30)
// before passing to big.Rat.SetString so non-decimal formats ("6/3", "0x10", "1_000")
// and unbounded DoS exponents ("1e100000") are rejected cheaply.
func isStrictDecimalNumber(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
		if i == len(s) {
			return false
		}
	}
	intStart := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == intStart {
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == fracStart {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i == len(s) {
			return false
		}
		expStart := i
		if s[i] == '+' || s[i] == '-' {
			i++
		}
		digitStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == digitStart {
			return false
		}
		exp, err := strconv.Atoi(s[expStart:i])
		if err != nil || exp < -30 || exp > 30 {
			return false
		}
	}
	return i == len(s)
}

// Time accepts RFC3339 strings, date-only strings, Unix seconds, Unix milliseconds, and numeric strings.
type Time time.Time

func TimeFromUnixMilli(v int64) Time {
	return Time(time.UnixMilli(v))
}

func (t *Time) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		*t = Time(time.Time{})
		return nil
	}
	var s string
	if data[0] == '"' {
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
	} else {
		s = string(data)
	}
	parsed, err := ParseTime(s)
	if err != nil {
		return err
	}
	*t = Time(parsed)
	return nil
}

func (t Time) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	buf := make([]byte, 0, len(time.RFC3339Nano)+2)
	buf = append(buf, '"')
	buf = t.Time().AppendFormat(buf, time.RFC3339Nano)
	buf = append(buf, '"')
	return buf, nil
}

func (t Time) MarshalBinary() ([]byte, error) {
	return t.Time().MarshalBinary()
}

func (t *Time) UnmarshalBinary(data []byte) error {
	var tt time.Time
	if err := tt.UnmarshalBinary(data); err != nil {
		return err
	}
	*t = Time(tt)
	return nil
}

func (t Time) Time() time.Time {
	return time.Time(t)
}

func (t Time) IsZero() bool {
	return t.Time().IsZero()
}

// Date accepts a JSON date string in YYYY-MM-DD format.
type Date time.Time

func (d *Date) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) || bytes.Equal(data, []byte(`""`)) {
		*d = Date(time.Time{})
		return nil
	}
	var s string
	if data[0] == '"' {
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
	} else {
		s = string(data)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		*d = Date(time.Time{})
		return nil
	}
	parsed, err := time.Parse("2006-01-02", s)
	if err != nil {
		parsed, err = ParseTime(s)
		if err != nil {
			return err
		}
	}
	*d = Date(parsed)
	return nil
}

func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	buf := make([]byte, 0, 12)
	buf = append(buf, '"')
	buf = d.Time().AppendFormat(buf, "2006-01-02")
	buf = append(buf, '"')
	return buf, nil
}

func (d Date) MarshalBinary() ([]byte, error) {
	return d.Time().MarshalBinary()
}

func (d *Date) UnmarshalBinary(data []byte) error {
	var tt time.Time
	if err := tt.UnmarshalBinary(data); err != nil {
		return err
	}
	*d = Date(tt)
	return nil
}

func (d Date) Time() time.Time {
	return time.Time(d)
}

func (d Date) IsZero() bool {
	return d.Time().IsZero()
}

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,

	// Polymarket / PostgreSQL style:
	// "2024-01-08 22:29:46.138+00" or "2024-01-08 22:29:46Z"
	"2006-01-02 15:04:05.999999999Z07",
	"2006-01-02 15:04:05Z07",

	// Optional variants, useful if API returns +0000 or +00:00.
	"2006-01-02 15:04:05.999999999Z0700",
	"2006-01-02 15:04:05Z0700",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05Z07:00",

	// No-timezone fallbacks.
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// ParseTime parses RFC3339, date-only, Unix seconds, Unix milliseconds, or Unix microseconds values.
func ParseTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		absN := n
		if absN < 0 {
			absN = -absN
		}
		switch {
		case absN >= 1_000_000_000_000_000:
			return time.UnixMicro(n).UTC(), nil
		case absN >= 1_000_000_000_000:
			return time.UnixMilli(n).UTC(), nil
		default:
			return time.Unix(n, 0).UTC(), nil
		}
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("polymarket: unsupported time %q", value)
}
