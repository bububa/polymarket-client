package shared

import (
	"encoding/json"
	"testing"
)

func TestSliceDistinguishesMissingRecordsFromNullableFields(t *testing.T) {
	t.Parallel()
	type record struct {
		ID    uint64  `json:"id,omitempty"`
		Value *string `json:"value,omitempty"`
	}
	for _, data := range []string{
		`[{"id":0,"value":null},null]`,
		`[{"id":0,"value":null},{ }]`,
		`[{"id":0,"value":null},{"id":"invalid"}]`,
	} {
		rows := Slice[record]{{ID: 7}}
		if err := json.Unmarshal([]byte(data), &rows); err == nil || len(rows) != 1 || rows[0].ID != 7 {
			t.Fatalf("invalid array %s changed rows: %+v, %v", data, rows, err)
		}
	}
	var rows Slice[record]
	if err := json.Unmarshal([]byte(`[{"id":0,"value":null}]`), &rows); err != nil ||
		len(rows) != 1 || rows[0].ID != 0 || rows[0].Value != nil {
		t.Fatalf("nullable field changed: %+v, %v", rows, err)
	}
	if err := json.Unmarshal([]byte(`[]`), &rows); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("explicit empty array = %+v, %v", rows, err)
	}
	if err := json.Unmarshal([]byte(`null`), &rows); err != nil || rows != nil {
		t.Fatalf("null container = %+v, %v", rows, err)
	}
}
