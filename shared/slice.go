package shared

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Slice decodes JSON arrays whose elements must not be null or empty objects.
// A null array decodes to nil, and [] decodes to a non-nil empty slice.
// Null fields within an element are handled by the element type.
type Slice[T any] []T

// UnmarshalJSON replaces the slice only after every element decodes successfully.
func (s *Slice[T]) UnmarshalJSON(data []byte) error {
	var entries []json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	if entries == nil {
		*s = nil
		return nil
	}

	values := make(Slice[T], len(entries))
	for i, entry := range entries {
		if bytes.Equal(entry, []byte("null")) {
			return fmt.Errorf("polymarket: null array element at index %d", i)
		}
		if entry[0] == '{' && len(bytes.TrimSpace(entry[1:len(entry)-1])) == 0 {
			return fmt.Errorf("polymarket: empty object at array index %d", i)
		}
		if err := json.Unmarshal(entry, &values[i]); err != nil {
			return fmt.Errorf("polymarket: decode array element at index %d: %w", i, err)
		}
	}
	*s = values
	return nil
}
