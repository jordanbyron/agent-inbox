package unixtime_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestAtKeepsWholeSeconds(t *testing.T) {
	require.Equal(t, unixtime.Time{Time: time.Unix(1_790_000_000, 0)}, unixtime.At(time.Unix(1_790_000_000, 999_999_999)))
	require.True(t, unixtime.At(time.Time{}).IsZero())
}

func TestJSON(t *testing.T) {
	type holder struct {
		At unixtime.Time `json:"at,omitzero"`
	}
	cases := []struct {
		name string
		at   unixtime.Time
		json string
	}{
		{name: "a time as Unix seconds", at: unixtime.At(time.Unix(1_790_000_000, 0)), json: `{"at":1790000000}`},
		{name: "the zero time left out", json: `{}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := json.Marshal(holder{At: c.at})
			require.NoError(t, err)
			require.JSONEq(t, c.json, string(data))

			var back holder
			require.NoError(t, json.Unmarshal(data, &back))
			require.Equal(t, c.at, back.At)
		})
	}
}

func TestUnmarshalReadsZeroAsTheZeroTime(t *testing.T) {
	var at unixtime.Time
	require.NoError(t, json.Unmarshal([]byte(`0`), &at))
	require.True(t, at.IsZero())
}

func TestUnmarshalRejectsAString(t *testing.T) {
	var at unixtime.Time
	require.ErrorContains(t, json.Unmarshal([]byte(`"yesterday"`), &at), `reading "yesterday" as Unix seconds`)
}

func TestMarshalWritesWholeSecondsOfATimeNotMadeWithAt(t *testing.T) {
	data, err := json.Marshal(unixtime.Time{Time: time.Unix(1_790_000_000, 500_000_000)})
	require.NoError(t, err)
	require.JSONEq(t, `1790000000`, string(data))
}

func TestTheUnixEpochIsZero(t *testing.T) {
	type holder struct {
		At unixtime.Time `json:"at,omitzero"`
	}
	epoch := unixtime.At(time.Unix(0, 0))
	require.True(t, epoch.IsZero())

	data, err := json.Marshal(holder{At: epoch})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(data))
}

func TestUnmarshalReadsNullAsTheZeroTime(t *testing.T) {
	at := unixtime.At(time.Unix(1_790_000_000, 0))
	require.NoError(t, json.Unmarshal([]byte(`null`), &at))
	require.True(t, at.IsZero())
}
