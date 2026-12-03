package triage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/triage"
)

func TestParseSnooze(t *testing.T) {
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		text string
		want triage.Snooze
	}{
		{text: "15m", want: triage.SnoozeFor(now.Add(15 * time.Minute))},
		{text: "1h", want: triage.SnoozeFor(now.Add(time.Hour))},
		{text: "tomorrow", want: triage.SnoozeFor(time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC))},
		{text: "fri 5pm", want: triage.SnoozeFor(time.Date(2026, 11, 27, 17, 0, 0, 0, time.UTC))},
		{text: "until-pr", want: triage.Snooze{Kind: triage.SnoozeUntilPR}},
		{text: "until-woken", want: triage.SnoozeForWoken()},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			got, err := triage.ParseSnooze(c.text, now)
			require.NoError(t, err)
			require.Equal(t, c.want, got)
		})
	}
}

func TestParseSnoozeSaysWhatItReads(t *testing.T) {
	_, err := triage.ParseSnooze("later", time.Now())
	require.ErrorContains(t, err, `can't read "later"`)
}
