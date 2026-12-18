package rex_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

func TestSessionNamed(t *testing.T) {
	s := rex.Session{ID: "s1", Label: "Main"}
	cases := []struct {
		name string
		arg  string
		want bool
	}{
		{"id", "s1", true},
		{"label", "Main", true},
		{"neither", "other", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, s.Named(tc.arg))
		})
	}
}
