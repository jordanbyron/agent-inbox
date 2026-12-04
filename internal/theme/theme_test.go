package theme_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/theme"
)

func TestShortenHome(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		home string
		want string
	}{
		{"home itself", "/Users/bo", "/Users/bo", "~"},
		{"under home", "/Users/bo/code/app", "/Users/bo", "~/code/app"},
		{"sibling sharing the prefix", "/Users/bo-other", "/Users/bo", "/Users/bo-other"},
		{"empty home", "/Users/bo/code", "", "/Users/bo/code"},
		{"outside home", "/opt/app", "/Users/bo", "/opt/app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, theme.ShortenHome(tt.dir, tt.home))
		})
	}
}
