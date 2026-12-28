package shared

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestDecimalJSON(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`9007199254740993.01234567890123456789`, "9007199254740993.01234567890123456789"},
		{`"9007199254740993.01234567890123456789"`, "9007199254740993.01234567890123456789"},
		{`-4.2e-7`, "-0.00000042"},
		{`" 1.2300 "`, "1.23"},
		{`"\u0031.25"`, "1.25"},
		{`0`, "0"},
		{`"0"`, "0"},
		{`""`, "0"},
		{`"  "`, "0"},
		{`null`, "0"},
	} {
		var got Decimal
		got.Decimal = decimal.NewFromInt(9)
		if err := json.Unmarshal([]byte(tc.raw), &got); err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if !got.Equal(decimal.RequireFromString(tc.want)) {
			t.Errorf("%s: got %s, want %s", tc.raw, got, tc.want)
		}
		encoded, err := json.Marshal(got)
		if err != nil || string(encoded) != `"`+tc.want+`"` {
			t.Errorf("%s encoded as %s: %v", tc.raw, encoded, err)
		}
	}
}

func TestDecimalRejectsInvalidInput(t *testing.T) {
	got := Decimal{Decimal: decimal.NewFromInt(7)}
	for _, raw := range []string{`true`, `{}`, `[]`, `"NaN"`, `"Inf"`, `"12.3.4"`, `"1/3"`, `"null"`} {
		if err := json.Unmarshal([]byte(raw), &got); err == nil || got.String() != "7" {
			t.Errorf("invalid input %s: got %s, err %v", raw, got, err)
		}
	}
}

func TestDecimalOptionalFields(t *testing.T) {
	var fields struct {
		Missing *Decimal `json:"missing,omitempty"`
		Null    *Decimal `json:"null"`
		Empty   *Decimal `json:"empty,omitempty"`
	}
	if err := json.Unmarshal([]byte(`{"null":null,"empty":""}`), &fields); err != nil {
		t.Fatal(err)
	}
	if fields.Missing != nil || fields.Null != nil || fields.Empty == nil || !fields.Empty.IsZero() {
		t.Fatal(fields)
	}
	data, err := json.Marshal(fields)
	if err != nil || string(data) != `{"null":null,"empty":"0"}` {
		t.Fatal(string(data), err)
	}
}

func TestDecimalAlwaysMarshalsAsString(t *testing.T) {
	previous := decimal.MarshalJSONWithoutQuotes
	t.Cleanup(func() { decimal.MarshalJSONWithoutQuotes = previous })
	decimal.MarshalJSONWithoutQuotes = true
	value := Decimal{Decimal: decimal.RequireFromString("1.25")}
	if !value.Mul(decimal.NewFromInt(4)).Equal(decimal.NewFromInt(5)) {
		t.Fatal(value)
	}
	data, err := json.Marshal(&value)
	if err != nil || string(data) != `"1.25"` {
		t.Fatal(string(data), err)
	}
}

func TestFlexibleNumericTypes(t *testing.T) {
	var got struct {
		ID    String  `json:"id"`
		Size  Float64 `json:"size"`
		Count Int     `json:"count"`
		U     Uint64  `json:"u"`
	}
	if err := json.Unmarshal([]byte(`{"id":12345,"size":"12.34","count":"7","u":"99"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID.String() != "12345" {
		t.Fatalf("id = %q", got.ID)
	}
	if float64(got.Size) != 12.34 || int(got.Count) != 7 || uint64(got.U) != 99 {
		t.Fatalf("unexpected numerics: %+v", got)
	}
}

func TestStringPreservesComboBigIntegersAndDecimals(t *testing.T) {
	var got struct {
		PositionID String `json:"position_id"`
		Amount     String `json:"amount"`
	}
	if err := json.Unmarshal([]byte(`{"position_id":1234567890123456789012345678901234567890,"amount":0.450000}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.PositionID != "1234567890123456789012345678901234567890" {
		t.Fatalf("position id = %s", got.PositionID)
	}
	if got.Amount != "0.450000" {
		t.Fatalf("amount = %s", got.Amount)
	}
}

func TestFlexibleSliceTypes(t *testing.T) {
	var got struct {
		Outcomes []string     `json:"outcomes"`
		Prices   Float64Slice `json:"prices"`
		IDs      StringSlice  `json:"ids"`
	}
	if err := json.Unmarshal([]byte(`{
		"outcomes":["Yes","No"],
		"prices":"[\"0.42\",0.58]",
		"ids":"1,2,3"
	}`), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Prices) != 2 || float64(got.Prices[0]) != 0.42 || len(got.IDs) != 3 || got.IDs[2] != "3" {
		t.Fatalf("unexpected slices: %+v", got)
	}
}

func TestFlexibleTimeTypes(t *testing.T) {
	tests := []struct {
		name string
		json string
		want time.Time
	}{
		{
			name: "unix_seconds_string",
			json: `"1713398400"`,
			want: time.Date(2024, 4, 18, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "unix_seconds_number",
			json: `1713398400`,
			want: time.Date(2024, 4, 18, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "unix_millis_string",
			json: `"1713398400000"`,
			want: time.Date(2024, 4, 18, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "unix_millis_number",
			json: `1713398400000`,
			want: time.Date(2024, 4, 18, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "rfc3339",
			json: `"2026-04-25T10:11:12Z"`,
			want: time.Date(2026, 4, 25, 10, 11, 12, 0, time.UTC),
		},
		{
			name: "rfc3339_nano",
			json: `"2026-04-25T10:11:12.123456789Z"`,
			want: time.Date(2026, 4, 25, 10, 11, 12, 123456789, time.UTC),
		},
		{
			name: "postgres_offset_hour",
			json: `"2024-01-08 22:29:46.138+00"`,
			want: time.Date(2024, 1, 8, 22, 29, 46, 138000000, time.UTC),
		},
		{
			name: "postgres_offset_hour_no_fraction",
			json: `"2024-01-08 22:29:46+00"`,
			want: time.Date(2024, 1, 8, 22, 29, 46, 0, time.UTC),
		},
		{
			name: "postgres_offset_colon",
			json: `"2024-01-08 22:29:46.138+00:00"`,
			want: time.Date(2024, 1, 8, 22, 29, 46, 138000000, time.UTC),
		},
		{
			name: "postgres_offset_compact",
			json: `"2024-01-08 22:29:46.138+0000"`,
			want: time.Date(2024, 1, 8, 22, 29, 46, 138000000, time.UTC),
		},
		{
			name: "datetime_without_timezone",
			json: `"2026-04-25 10:11:12"`,
			want: time.Date(2026, 4, 25, 10, 11, 12, 0, time.UTC),
		},
		{
			name: "datetime_without_timezone_fraction",
			json: `"2026-04-25 10:11:12.123"`,
			want: time.Date(2026, 4, 25, 10, 11, 12, 123000000, time.UTC),
		},
		{
			name: "iso_without_timezone",
			json: `"2026-04-25T10:11:12"`,
			want: time.Date(2026, 4, 25, 10, 11, 12, 0, time.UTC),
		},
		{
			name: "iso_without_timezone_fraction",
			json: `"2026-04-25T10:11:12.123"`,
			want: time.Date(2026, 4, 25, 10, 11, 12, 123000000, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Time
			if err := json.Unmarshal([]byte(tt.json), &got); err != nil {
				t.Fatalf("UnmarshalJSON(%s) error = %v", tt.json, err)
			}

			if !got.Time().Equal(tt.want) {
				t.Fatalf("time = %s, want %s", got.Time().Format(time.RFC3339Nano), tt.want.Format(time.RFC3339Nano))
			}
		})
	}
}

func TestFlexibleTimeTypesNullAndEmpty(t *testing.T) {
	tests := []string{
		`null`,
		`""`,
	}

	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			var got Time
			if err := json.Unmarshal([]byte(input), &got); err != nil {
				t.Fatalf("UnmarshalJSON(%s) error = %v", input, err)
			}
			if !got.IsZero() {
				t.Fatalf("time = %s, want zero", got.Time().Format(time.RFC3339Nano))
			}
		})
	}
}

func TestFlexibleDateType(t *testing.T) {
	var got Date
	if err := json.Unmarshal([]byte(`"2026-04-25"`), &got); err != nil {
		t.Fatal(err)
	}

	want := time.Date(2026, 4, 25, 0, 0, 0, 0, time.UTC)
	if !got.Time().Equal(want) {
		t.Fatalf("date = %s, want %s", got.Time().Format("2006-01-02"), want.Format("2006-01-02"))
	}
}

func TestFlexibleScalarEdgeCases(t *testing.T) {
	// Float64 rejects NaN / Inf on both marshal and unmarshal
	for _, raw := range []string{`"NaN"`, `"Inf"`, `"-Inf"`, `"Infinity"`} {
		var f Float64
		if err := json.Unmarshal([]byte(raw), &f); err == nil {
			t.Fatalf("expected Float64.UnmarshalJSON(%s) to fail", raw)
		}
	}
	for _, v := range []Float64{Float64(math.NaN()), Float64(math.Inf(1)), Float64(math.Inf(-1))} {
		if _, err := v.MarshalJSON(); err == nil {
			t.Fatalf("expected Float64.MarshalJSON(%v) to fail", v)
		}
	}

	// Whitespace-only quoted strings decode to zero across numeric and Date types
	var ws struct {
		I Int     `json:"i"`
		J Int64   `json:"j"`
		U Uint64  `json:"u"`
		F Float64 `json:"f"`
		D Date    `json:"d"`
	}
	if err := json.Unmarshal([]byte(`{"i":"   ","j":" ","u":" ","f":"  ","d":"  "}`), &ws); err != nil {
		t.Fatalf("whitespace unmarshal failed: %v", err)
	}
	if ws.I != 0 || ws.J != 0 || ws.U != 0 || ws.F != 0 || !ws.D.IsZero() {
		t.Fatalf("expected all zero values, got %+v", ws)
	}

	// Integral decimal & scientific notation for Int64 / Uint64
	var sci struct {
		A Int64  `json:"a"`
		B Uint64 `json:"b"`
	}
	if err := json.Unmarshal([]byte(`{"a":1e5,"b":1757531217339.0}`), &sci); err != nil {
		t.Fatalf("scientific integer unmarshal failed: %v", err)
	}
	if sci.A != 100000 || sci.B != 1757531217339 {
		t.Fatalf("unexpected scientific integers: %+v", sci)
	}
	var badInt Int64
	if err := json.Unmarshal([]byte(`12.5`), &badInt); err == nil {
		t.Fatal("expected fractional Int64 to fail")
	}

	// String rejects non-scalar objects/arrays
	var s String
	if err := json.Unmarshal([]byte(`{"k":"v"}`), &s); err == nil {
		t.Fatal("expected String.UnmarshalJSON on object to fail")
	}

	// StringSlice rejects malformed JSON array string instead of splitting on comma
	var ss StringSlice
	if err := json.Unmarshal([]byte(`"[1, 2]"`), &ss); err == nil {
		t.Fatalf("expected malformed StringSlice JSON array to fail, got %#v", ss)
	}

	// ParseTime supports space-separated UTC Z and microseconds
	tmZ, err := ParseTime("2024-01-08 22:29:46Z")
	if err != nil || !tmZ.Equal(time.Date(2024, 1, 8, 22, 29, 46, 0, time.UTC)) {
		t.Fatalf("space-Z time = %v, err = %v", tmZ, err)
	}
	tmMicro, err := ParseTime("1713398400123456")
	if err != nil || !tmMicro.Equal(time.UnixMicro(1713398400123456).UTC()) {
		t.Fatalf("microsecond time = %v, err = %v", tmMicro, err)
	}

	// Int64 / Uint64 reject non-decimal big.Rat forms and DoS exponents
	for _, bad := range []string{`"6/3"`, `"0x10"`, `"0b10"`, `"0o10"`, `"1_000"`, `"1p10"`, `"1e100000"`} {
		var bi Int64
		if err := json.Unmarshal([]byte(bad), &bi); err == nil {
			t.Fatalf("expected Int64.UnmarshalJSON(%s) to fail, got %d", bad, bi)
		}
		var bu Uint64
		if err := json.Unmarshal([]byte(bad), &bu); err == nil {
			t.Fatalf("expected Uint64.UnmarshalJSON(%s) to fail, got %d", bad, bu)
		}
	}

	// Date accepts ISO-8601 datetime and epoch ms in addition to YYYY-MM-DD
	var dISO, dMs Date
	if err := json.Unmarshal([]byte(`"2026-12-10T15:30:00Z"`), &dISO); err != nil || dISO.IsZero() {
		t.Fatalf("Date(ISO) = %v, err=%v", dISO, err)
	}
	if err := json.Unmarshal([]byte(`1765324800000`), &dMs); err != nil || dMs.IsZero() {
		t.Fatalf("Date(epoch ms) = %v, err=%v", dMs, err)
	}
}
