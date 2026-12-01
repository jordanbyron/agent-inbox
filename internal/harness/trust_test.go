package harness_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

// folders is a FolderTrust over a list in memory.
type folders struct {
	listed []string
	err    error
}

func (f *folders) Trusts(_, dir string) (bool, error) {
	return slices.Contains(f.listed, dir), f.err
}

func (f *folders) Trust(_, dir string) error {
	f.listed = append(f.listed, dir)
	return nil
}

func (f *folders) Untrust(_, dir string) error {
	f.listed = slices.DeleteFunc(f.listed, func(listed string) bool { return listed == dir })
	return nil
}

func TestTrustWorktree(t *testing.T) {
	cases := []struct {
		name   string
		listed []string
		want   []string
	}{
		{name: "a trusted root passes its trust on", listed: []string{"/repo"}, want: []string{"/repo", "/repo/.worktrees/a"}},
		{name: "an untrusted root leaves the worktree asking", listed: []string{"/elsewhere"}, want: []string{"/elsewhere"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			trust := &folders{listed: c.listed}

			require.NoError(t, harness.Harness{Trust: trust}.TrustWorktree("/home", "/repo", "/repo/.worktrees/a"))

			require.Equal(t, c.want, trust.listed)
		})
	}
}

func TestTrustWorktreeReportsUnreadableSettings(t *testing.T) {
	trust := &folders{err: errors.New("corrupt settings")}

	err := harness.Harness{Trust: trust}.TrustWorktree("/home", "/repo", "/repo/.worktrees/a")

	require.ErrorContains(t, err, "corrupt settings")
	require.Empty(t, trust.listed)
}

func TestAsksToTrust(t *testing.T) {
	cases := []struct {
		name  string
		trust harness.FolderTrust
		want  bool
	}{
		{name: "a harness without a trust prompt"},
		{name: "an untrusted folder", trust: &folders{}, want: true},
		{name: "a trusted folder", trust: &folders{listed: []string{"/repo"}}},
		{name: "unreadable settings", trust: &folders{err: errors.New("corrupt settings")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, harness.Harness{Trust: c.trust}.AsksToTrust("/home", "/repo"))
		})
	}
}

func TestAHarnessWithoutATrustPromptTrustsNothing(t *testing.T) {
	h := harness.Harness{}

	require.NoError(t, h.TrustFolder("/home", "/repo"))
	require.NoError(t, h.TrustWorktree("/home", "/repo", "/repo/.worktrees/a"))
	require.NoError(t, h.UntrustWorktree("/home", "/repo/.worktrees/a"))
}

func TestOnlyAgyHasATrustPrompt(t *testing.T) {
	for _, h := range harness.Builtins() {
		require.Equal(t, h.Name == "agy", h.Trust != nil, h.Name)
	}
}
