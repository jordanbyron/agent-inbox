package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/cli"
	"github.com/jordanbyron/agent-inbox/internal/list"
)

func TestAFixtureRewrittenUnderTheListShowsOnReload(t *testing.T) {
	data, err := os.ReadFile("../snapshot/testdata/fixture.json")
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "fixture.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	m, err := cli.FixtureList(path, false)
	require.NoError(t, err)
	var model tea.Model = m
	model, _ = model.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	require.Contains(t, ansi.Strip(model.View().Content), "fix the login redirect loop")

	renamed := []byte(strings.ReplaceAll(string(data), "fix the login redirect loop", "untangle the login redirect"))
	require.NoError(t, os.WriteFile(path, renamed, 0o600))
	model, _ = model.Update(list.ReloadMsg{})

	require.Contains(t, ansi.Strip(model.View().Content), "untangle the login redirect")
}
