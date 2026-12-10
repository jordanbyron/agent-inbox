package watcher_test

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/watcher"
)

func TestLabel(t *testing.T) {
	cases := []struct {
		name                                                    string
		alias, harnessTitle, statusTitle, launchName, dir, hrns string
		want                                                    string
	}{
		{
			name:         "alias wins over everything",
			alias:        "my-alias",
			harnessTitle: "Harness title",
			statusTitle:  "Review acme/widgets#9 - Fix it",
			launchName:   "https-github-com-acme-widgets-pull-9",
			dir:          "/r/app",
			hrns:         "claude",
			want:         "my-alias",
		},
		{
			name:         "harness title wins over OSC status title and launch name",
			harnessTitle: "Harness title",
			statusTitle:  "Review acme/widgets#9 - Fix it",
			launchName:   "https-github-com-acme-widgets-pull-9",
			dir:          "/r/app",
			hrns:         "claude",
			want:         "Harness title",
		},
		{
			name:        "OSC status title wins over launch name",
			statusTitle: "Review acme/widgets#9 - Fix it",
			launchName:  "https-github-com-acme-widgets-pull-9",
			dir:         "/r/app",
			hrns:        "prguide",
			want:        "Review acme/widgets#9 - Fix it",
		},
		{
			name:       "launch name wins over directory and harness",
			launchName: "fix-login",
			dir:        "/r/app",
			hrns:       "claude",
			want:       "fix-login",
		},
		{
			name: "directory base name wins over harness",
			dir:  "/r/app",
			hrns: "claude",
			want: "app",
		},
		{
			name: "harness is the last resort",
			hrns: "codex",
			want: "codex",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, watcher.Label(c.alias, c.harnessTitle, c.statusTitle, c.launchName, c.dir, c.hrns))
		})
	}
}

func TestFamiliesKeepsChildWhenRootAbsentFromAgents(t *testing.T) {
	st := &state.State{
		Records: map[string]state.Record{
			"root":  {Name: "root"},
			"child": {Name: "child", Parent: "root"},
		},
	}

	got := watcher.FamilyKeys([]string{"child"}, st)
	require.Equal(t, [][]string{{"child"}}, got)
}

func TestAdopt(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(dir, link))

	agent := watcher.Placed{Key: "a1", Launched: true, Window: "w1", Dir: "/r/app"}
	closedAgent := watcher.Placed{Key: "a1", Launched: true, Dir: "/r/app"}
	second := watcher.Placed{Key: "a2", Launched: true, Window: "w1", Dir: "/r/app"}
	sub := func(window, dir string) watcher.Placed { return watcher.Placed{Key: "sub", Window: window, Dir: dir} }
	cases := []struct {
		name   string
		before map[string]string
		placed []watcher.Placed
		want   map[string]string
	}{
		{name: "in the agent's tab and directory", placed: []watcher.Placed{agent, sub("w1", "/r/app")}, want: map[string]string{"sub": "a1"}},
		{name: "in a directory below it", placed: []watcher.Placed{agent, sub("w1", "/r/app/sub")}, want: map[string]string{"sub": "a1"}},
		{name: "in a sibling that shares its prefix, on its own", placed: []watcher.Placed{agent, sub("w1", "/r/app2")}, want: map[string]string{"sub": ""}},
		{name: "in another tab, on its own", placed: []watcher.Placed{agent, sub("w2", "/r/app")}, want: map[string]string{"sub": ""}},
		{name: "before Rex says where it works", placed: []watcher.Placed{agent, sub("w1", "")}},
		{name: "beside two launched agents, on its own", placed: []watcher.Placed{agent, second, sub("w1", "/r/app")}, want: map[string]string{"sub": ""}},
		{
			name:   "under an agent started in a symlinked directory",
			placed: []watcher.Placed{{Key: "a1", Launched: true, Window: "w1", Dir: link}, sub("w1", filepath.Join(dir, "sub"))},
			want:   map[string]string{"sub": "a1"},
		},
		{name: "taken, it stays when it moves", before: map[string]string{"sub": "a1"}, placed: []watcher.Placed{agent, sub("w2", "/r/other")}, want: map[string]string{"sub": "a1"}},
		{name: "taken, it is on its own once the agent closes", before: map[string]string{"sub": "a1"}, placed: []watcher.Placed{closedAgent, sub("w1", "/r/app")}, want: map[string]string{"sub": ""}},
		{name: "on its own, it stays so when moved into an agent's tab", before: map[string]string{"sub": ""}, placed: []watcher.Placed{agent, sub("w1", "/r/app")}, want: map[string]string{"sub": ""}},
		{
			name:   "on its own, it stays so when one agent is left",
			before: map[string]string{"sub": ""},
			placed: []watcher.Placed{closedAgent, second, sub("w1", "/r/app")},
			want:   map[string]string{"sub": ""},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := &state.State{Adopted: map[string]string{}}
			maps.Copy(st.Adopted, c.before)

			watcher.Adopt(st, c.placed)

			want := map[string]string{}
			maps.Copy(want, c.want)
			require.Equal(t, want, st.Adopted)
		})
	}
}
