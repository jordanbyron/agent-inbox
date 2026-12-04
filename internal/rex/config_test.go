package rex_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/rex"
)

func TestCheckConfig(t *testing.T) {
	t.Run("a file with errors still reports, though rex exits 1", func(t *testing.T) {
		client, calls := fakeRex(t, reply{
			match: "config check", file: "config_check.json",
			stderr: "Error: the configuration has errors", exit: 1,
		})

		config, err := client.CheckConfig(t.Context(), "/tmp/candidate.lua")
		require.NoError(t, err)
		require.Equal(t, rex.Config{
			Path:   "/Users/me/.config/rex/init.lua",
			Exists: true,
			Errors: []string{
				"init.lua:3: attempt to call a non-function object",
				"/Users/me/.config/rex/init.lua at EOF:   syntax error",
			},
		}, config)
		require.Equal(t, []string{"config check --json /tmp/candidate.lua"}, calls())
	})

	t.Run("no path asks about the account's own file", func(t *testing.T) {
		client, calls := fakeRex(t, reply{match: "config check", file: "config_check.json"})

		_, err := client.CheckConfig(t.Context(), "")
		require.NoError(t, err)
		require.Equal(t, []string{"config check --json"}, calls())
	})

	t.Run("a rex with no report is an error", func(t *testing.T) {
		client, _ := fakeRex(t, reply{match: "config check", stderr: `Error: unknown command "config"`, exit: 1})

		_, err := client.CheckConfig(t.Context(), "")
		require.EqualError(t, err, `rex config check: unknown command "config"`)
	})
}

func TestReloadConfig(t *testing.T) {
	client, calls := fakeRex(t, reply{match: "api call server.config_reload", file: "config_reload.json"})

	errs, err := client.ReloadConfig(t.Context())
	require.NoError(t, err)
	require.Equal(t, []string{"/Users/me/.config/rex/init.lua at EOF:   syntax error"}, errs)
	require.Equal(t, []string{"api call server.config_reload"}, calls())
}
