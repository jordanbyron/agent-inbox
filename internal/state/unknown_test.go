package state_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
	"github.com/jordanbyron/agent-inbox/internal/unknown"
)

const pr7 = "https://github.com/o/r/pull/7"

var newerBuildUnknowns = [][]string{
	{"last_choices", "worktree"},
	{"runners", "0", "pinned"},
	{"dirs", "0", "pinned"},
	{"ratio"},
	{"note"},
	{"cleared"},
	{"records", "a1", "model"},
	{"records", "a1", "repo"},
	{"records", "a2", "model"},
	{"records", "a2", "repo"},
	{"entries", "a1", "parked_at"},
	{"entries", "a1", "snooze", "reason"},
	{"entries", "a1", "snooze", "prs", pr7, "checks_seen"},
	{"entries", "a1", "review", "severity"},
	{"entries", "a2", "parked_at"},
	{"pull_requests", "a1", "0", "base"},
	{"pull_requests", "a1", "0", "labels"},
	{"pull_requests", "a2", "0", "base"},
}

func TestUpdateKeepsFieldsItDoesNotKnow(t *testing.T) {
	now := time.Unix(1_790_001_000, 0)
	cases := []struct {
		name    string
		change  func(*state.State)
		removes [][]string
	}{
		{name: "nothing changes", change: func(*state.State) {}},
		{
			name: "a record changes",
			change: func(st *state.State) {
				for key, rec := range st.Records {
					rec.Title = "retitled " + key
					st.Records[key] = rec
				}
			},
		},
		{
			name: "a known field is emptied",
			change: func(st *state.State) {
				rec := st.Records["a1"]
				rec.Title = ""
				st.Records["a1"] = rec
			},
			removes: [][]string{{"records", "a1", "title"}},
		},
		{
			name: "a record is added",
			change: func(st *state.State) {
				st.Records["a3"] = state.Record{Harness: "claude", Name: "n", Dir: "/d", RexSession: "work"}
			},
		},
		{
			name: "entries are edited",
			change: func(st *state.State) {
				st.EditEntry("a1", func(e *triage.Entry) { e.Acknowledge(now) })
				st.EditEntry("a2", func(e *triage.Entry) { e.TogglePin(now) })
			},
		},
		{
			name: "an until-pr snooze refreshes its baseline",
			change: func(st *state.State) {
				st.EditEntry("a1", func(e *triage.Entry) {
					e.ObservePRs([]triage.PullRequest{{
						URL:               pr7,
						Known:             true,
						Health:            triage.HealthFailing,
						UnresolvedThreads: 2,
						ReviewActivityAt:  time.Unix(1_790_000_540, 0),
					}}, now)
				})
			},
		},
		{
			name: "pull requests are found again",
			change: func(st *state.State) {
				st.MergePullRequests("a1", []state.PullRequest{
					{URL: pr7, Number: 7, State: state.PRStateMerged, ResolvedAt: unixtime.At(now), Source: state.SourceBranch},
					{URL: "https://github.com/o/r/pull/11", Number: 11, State: state.PRStateOpen, Source: state.SourceCapture},
				})
				st.MergePullRequests("a2", []state.PullRequest{
					{URL: "https://github.com/o/r/pull/9", Number: 9, State: state.PRStateDraft, Source: state.SourceCapture},
				})
			},
		},
		{
			name: "a pull request is linked",
			change: func(st *state.State) {
				st.LinkPullRequest("a1", state.PullRequest{URL: "https://github.com/o/r/pull/10", Number: 10})
			},
		},
		{
			name:   "an agent is adopted",
			change: func(st *state.State) { st.Adopt("block:other", "a2") },
		},
		{
			name:   "the last directory changes",
			change: func(st *state.State) { st.LastDir = "/src/other" },
		},
		{
			name: "the last choices change",
			change: func(st *state.State) {
				st.LastChoices.Model = "sonnet"
			},
		},
		{
			name: "a runner and a directory are picked again",
			change: func(st *state.State) {
				st.Ran(state.Runner{Harness: "claude", Model: "opus", Effort: "high"}, now)
				st.UsedDir("/src/app", now)
			},
		},
		{
			name:    "an agent is forgotten",
			change:  func(st *state.State) { st.Forget("a2") },
			removes: [][]string{{"records", "a2"}, {"entries", "a2"}, {"pull_requests", "a2"}},
		},
	}
	fixture, err := os.ReadFile(filepath.Join("testdata", "newer_build.json"))
	require.NoError(t, err)
	before := decodeExactly(t, fixture)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "state.json")
			require.NoError(t, os.WriteFile(path, fixture, 0o600))
			store := state.New(dir)

			require.NoError(t, store.Update(func(st *state.State) error {
				tc.change(st)
				return nil
			}))

			written, err := os.ReadFile(path)
			require.NoError(t, err)
			after := decodeExactly(t, written)
			for _, p := range tc.removes {
				_, ok := member(after, p)
				require.False(t, ok, "%s is still there", strings.Join(p, "."))
			}
			for _, p := range newerBuildUnknowns {
				if slices.ContainsFunc(tc.removes, func(gone []string) bool { return hasPrefix(p, gone) }) {
					continue
				}
				want, ok := member(before, p)
				require.True(t, ok, "the fixture has no %s", strings.Join(p, "."))
				got, ok := member(after, p)
				require.True(t, ok, "%s was dropped", strings.Join(p, "."))
				require.Equal(t, want, got, strings.Join(p, "."))
			}

			_, err = store.Read()
			require.NoError(t, err)
		})
	}
}

func TestEveryObjectInTheStateFileKeepsFieldsItDoesNotKnow(t *testing.T) {
	keeper := reflect.TypeFor[unknown.Fields]()
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Map, reflect.Slice, reflect.Pointer:
			walk(typ.Elem())
		case reflect.Struct:
			if seen[typ] || typ == reflect.TypeFor[unixtime.Time]() {
				return
			}
			seen[typ] = true
			keeps := false
			for f := range typ.Fields() {
				if f.Type == keeper {
					keeps = true
				} else if f.IsExported() {
					walk(f.Type)
				}
			}
			require.True(t, keeps, "%s has no unknown.Fields, so writing it drops what a newer build added", typ)
		default:
		}
	}
	walk(reflect.TypeFor[state.State]())
}

// decodeExactly keeps numbers as written, so 1.50 and 1.5 compare unequal.
func decodeExactly(t *testing.T, data []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	require.NoError(t, dec.Decode(&v))
	return v
}

func member(v any, path []string) (any, bool) {
	for _, step := range path {
		switch node := v.(type) {
		case map[string]any:
			next, ok := node[step]
			if !ok {
				return nil, false
			}
			v = next
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i >= len(node) {
				return nil, false
			}
			v = node[i]
		default:
			return nil, false
		}
	}
	return v, true
}

func hasPrefix(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}
