package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/cli"
)

func TestVersion(t *testing.T) {
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"version"})

	require.NoError(t, cmd.Execute())
	require.NotEmpty(t, bytes.TrimSpace(out.Bytes()))
}

func TestUnknownCommand(t *testing.T) {
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"nope"})

	require.ErrorContains(t, cmd.Execute(), `unknown command "nope"`)
}

func TestLsNeedsJSON(t *testing.T) {
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"ls"})

	require.ErrorContains(t, cmd.Execute(), "ls needs --json")
}

func TestListSaysWhichFixtureItCannotRead(t *testing.T) {
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"list", "--fixture", "testdata/missing.json"})

	require.ErrorContains(t, cmd.Execute(), "reading testdata/missing.json")
}

func TestModalIsAFlagOfTheListAndTheRoot(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"list", "--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out bytes.Buffer
			cmd := cli.New()
			cmd.SetOut(&out)
			cmd.SetArgs(args)

			require.NoError(t, cmd.Execute())
			require.Contains(t, out.String(), "--modal")
		})
	}
}

func TestHoldFocusIsHidden(t *testing.T) {
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--help"})

	require.NoError(t, cmd.Execute())
	require.NotContains(t, out.String(), "hold-focus")
}

func TestWatcherInboxDoesNotStartWatcher(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("REX_BIN_DIR", "")
	t.Setenv("PATH", "")

	inbox, err := cli.NewInbox(t.TempDir())
	require.NoError(t, err)
	require.NotNil(t, inbox)
}

func TestABadConfigIsReportedBeforeRex(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "agent-inbox"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "agent-inbox", "config.toml"), []byte("sort =\n"), 0o600))
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("REX_BIN_DIR", "")
	t.Setenv("PATH", "")
	var out bytes.Buffer
	cmd := cli.New()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"new", "--prompt", "hi"})

	require.ErrorContains(t, cmd.Execute(), "config.toml")
}
