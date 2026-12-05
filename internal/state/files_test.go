package state_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
)

func TestFilePredicates(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name       string
		path       string
		isState    bool
		isSnapshot bool
	}{
		{"state file", filepath.Join(dir, "state.json"), true, false},
		{"snapshot file", filepath.Join(dir, "snapshot.json"), false, true},
		{"state writer's temp file", filepath.Join(dir, ".state.json.123.tmp"), false, false},
		{"snapshot writer's temp file", filepath.Join(dir, ".snapshot.json.123.tmp"), false, false},
		{"lock file", filepath.Join(dir, "state.lock"), false, false},
		{"state suffix", filepath.Join(dir, "state.json.tmp"), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.isState, state.IsStateFile(tt.path))
			require.Equal(t, tt.isSnapshot, state.IsSnapshotFile(tt.path))
		})
	}
}
