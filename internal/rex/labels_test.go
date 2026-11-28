package rex_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

func TestAgentLabel(t *testing.T) {
	label := rex.AgentLabel("abc123")
	require.Equal(t, "agent-inbox:abc123", label)

	id, ok := rex.ParseAgentLabel(label)
	require.True(t, ok)
	require.Equal(t, "abc123", id)
}

func TestParseAgentLabel(t *testing.T) {
	cases := []struct {
		name   string
		label  string
		wantID string
		wantOK bool
	}{
		{name: "launched agent", label: "agent-inbox:abc123", wantID: "abc123", wantOK: true},
		{name: "id containing colon", label: "agent-inbox:a:b", wantID: "a:b", wantOK: true},
		{name: "prefix with empty id", label: rex.AgentLabelPrefix, wantID: "", wantOK: false},
		{name: "parked inbox", label: rex.ParkedLabel, wantID: "", wantOK: false},
		{name: "unrelated label", label: "shell", wantID: "", wantOK: false},
		{name: "empty label", label: "", wantID: "", wantOK: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, ok := rex.ParseAgentLabel(c.label)
			require.Equal(t, c.wantOK, ok)
			require.Equal(t, c.wantID, id)
		})
	}
}
