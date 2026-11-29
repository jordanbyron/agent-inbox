// Package unixtime holds a time kept to the second, as state.json and
// snapshot.json write it.
package unixtime

import (
	"encoding/json"
	"fmt"
	"time"
)

// Time is a time kept to the second. It writes as Unix seconds, the zero
// Time as 0, so a field tagged omitzero leaves it out.
type Time struct{ time.Time }

// At returns t to the second, so a rule that compares two Times reads the
// same before and after a save.
func At(t time.Time) Time {
	return Time{t.Truncate(time.Second)}
}

// MarshalJSON writes t as Unix seconds.
func (t Time) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("0"), nil
	}
	return json.Marshal(t.Unix())
}

// UnmarshalJSON reads Unix seconds, taking 0 as the zero Time.
func (t *Time) UnmarshalJSON(data []byte) error {
	var seconds int64
	if err := json.Unmarshal(data, &seconds); err != nil {
		return fmt.Errorf("reading %s as Unix seconds: %w", data, err)
	}
	*t = Time{}
	if seconds != 0 {
		t.Time = time.Unix(seconds, 0)
	}
	return nil
}
