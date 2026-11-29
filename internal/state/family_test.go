package state_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestRoot(t *testing.T) {
	st := &state.State{
		Records: map[string]state.Record{
			"root":   {Name: "root"},
			"child":  {Name: "child", Parent: "root"},
			"grand":  {Name: "grand", Parent: "child"},
			"orphan": {Name: "orphan", Parent: "gone"},
			"loopA":  {Name: "loopA", Parent: "loopB"},
			"loopB":  {Name: "loopB", Parent: "loopA"},
			"lasso":  {Name: "lasso", Parent: "loopA"},
			"self":   {Name: "self", Parent: "self"},
		},
		Adopted: map[string]string{"block:sub": "child", "block:stray": "gone"},
	}

	cases := []struct {
		name string
		key  string
		want string
	}{
		{name: "root returns itself", key: "root", want: "root"},
		{name: "child walks to root", key: "child", want: "root"},
		{name: "grandchild walks to root", key: "grand", want: "root"},
		{name: "missing parent stops at orphan", key: "orphan", want: "orphan"},
		{name: "unknown key returns itself", key: "missing", want: "missing"},
		{name: "two-node cycle returns itself", key: "loopA", want: "loopA"},
		{name: "lasso into cycle returns itself", key: "lasso", want: "lasso"},
		{name: "self-loop returns itself", key: "self", want: "self"},
		{name: "adopted agent walks to its adopter's root", key: "block:sub", want: "root"},
		{name: "adopted by a gone agent returns itself", key: "block:stray", want: "block:stray"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, st.Root(tc.key))
		})
	}
}

func TestFamilyAndFamilies(t *testing.T) {
	t0 := began
	st := &state.State{
		Records: map[string]state.Record{
			"r2":    {Name: "r2", Began: unixtime.At(t0)},
			"r1":    {Name: "r1", Began: unixtime.At(t0)},
			"cLate": {Name: "cLate", Parent: "r1", Began: unixtime.At(t0.Add(2 * time.Minute))},
			"cTieB": {Name: "cTieB", Parent: "r1", Began: unixtime.At(t0.Add(time.Minute))},
			"cTieA": {Name: "cTieA", Parent: "r1", Began: unixtime.At(t0.Add(time.Minute))},
			"grand": {Name: "grand", Parent: "cTieA", Began: unixtime.At(t0.Add(3 * time.Minute))},
			"loopA": {Name: "loopA", Parent: "loopB", Began: unixtime.At(t0)},
			"loopB": {Name: "loopB", Parent: "loopA", Began: unixtime.At(t0)},
		},
		Adopted: map[string]string{"block:sub": "r1"},
	}

	cases := []struct {
		name string
		key  string
		want []string
	}{
		{name: "from root, descendants sorted by began then key", key: "r1", want: []string{"r1", "cTieA", "cTieB", "cLate", "grand", "block:sub"}},
		{name: "from an adopted agent returns its adopter's family", key: "block:sub", want: []string{"r1", "cTieA", "cTieB", "cLate", "grand", "block:sub"}},
		{name: "from grandchild returns full family root first", key: "grand", want: []string{"r1", "cTieA", "cTieB", "cLate", "grand", "block:sub"}},
		{name: "lone root", key: "r2", want: []string{"r2"}},
		{name: "key not in records is a family of one", key: "found", want: []string{"found"}},
		{name: "cyclic record is its own family", key: "loopA", want: []string{"loopA"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, st.Family(tc.key))
		})
	}

	require.Equal(t, [][]string{
		{"loopA"},
		{"loopB"},
		{"r1", "cTieA", "cTieB", "cLate", "grand", "block:sub"},
		{"r2"},
	}, st.Families())

	empty := &state.State{}
	require.Empty(t, empty.Families())
}

func TestName(t *testing.T) {
	st := &state.State{
		Records: map[string]state.Record{
			"titled": {Name: "launched-name", Title: "Harness Title"},
			"named":  {Name: "launched-name"},
		},
		Entries: map[string]triage.Entry{
			"titled": {Alias: "my-alias"},
		},
	}

	cases := []struct {
		name string
		key  string
		want string
	}{
		{name: "alias wins over record label", key: "titled", want: "my-alias"},
		{name: "record label when no alias", key: "named", want: "launched-name"},
		{name: "empty when neither record nor entry", key: "unknown", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, st.Name(tc.key))
		})
	}
}

func TestForget(t *testing.T) {
	st := fullState()

	st.Forget("a1")

	require.NotContains(t, st.Records, "a1")
	require.NotContains(t, st.Entries, "a1")
	require.NotContains(t, st.PullRequests, "a1")
	require.Contains(t, st.Records, "a2")

	// Forgetting on zero-value maps does not panic.
	(&state.State{}).Forget("missing")
}

func TestEditEntry(t *testing.T) {
	st := &state.State{}

	st.EditEntry("a1", func(e *triage.Entry) {
		e.Alias = "flaky"
		e.TogglePin(began)
	})
	require.Equal(t, triage.Entry{Alias: "flaky", PinnedAt: unixtime.At(began)}, st.Entries["a1"])

	st.EditEntry("a1", func(e *triage.Entry) {
		e.Alias = "renamed"
	})
	require.Equal(t, triage.Entry{Alias: "renamed", PinnedAt: unixtime.At(began)}, st.Entries["a1"])
}
