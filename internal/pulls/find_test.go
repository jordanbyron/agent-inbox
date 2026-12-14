package pulls_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/unixtime"
)

func TestFindByBranch(t *testing.T) {
	branches := []string{
		"bagtoad/oauth-logout-revocation",
		"fix-percent-encoded-url",
		"bagtoad/expiring-login-tokens",
		"dependabot/go_modules/github.com/charmbracelet/x/ansi-0.11.10",
		"tidy-dev-cli-assessor-prerequisites",
		"no-such-branch-for-agent-inbox",
	}
	var calls [][]string
	var dirs []string
	gh := ghFunc(func(dir string, args []string) ([]byte, error) {
		calls = append(calls, args)
		dirs = append(dirs, dir)
		return []byte(testdata(t, "branches.json")), nil
	})

	found, err := pulls.FindByBranch(t.Context(), gh, "/src/cli", branches)

	require.NoError(t, err)
	pr := func(n int, title string, st state.PRState, h triage.Health) state.PullRequest {
		return state.PullRequest{
			URL: "https://github.com/cli/cli/pull/" + strconv.Itoa(n), Number: n, Title: title,
			State: st, Health: h, Source: state.SourceBranch,
		}
	}
	merged := pr(15145, "chore(deps): Bump github.com/charmbracelet/x/ansi from 0.11.9 to 0.11.10", state.PRStateMerged, triage.HealthUnknown)
	merged.ResolvedAt = unixtime.At(time.Date(2026, 11, 23, 18, 24, 26, 0, time.UTC))
	require.Equal(t, []state.PullRequest{
		pr(15100, "Revoke CLI OAuth tokens on logout", state.PRStateOpen, triage.HealthChangesRequested),
		pr(13788, "fix: preserve percent-encoded path in DisplayURL", state.PRStateOpen, triage.HealthFailing),
		pr(15108, "Default to expiring login tokens", state.PRStateOpen, triage.HealthConflicting),
		merged,
		pr(15149, "Add bug readiness assessment skill", state.PRStateDraft, triage.HealthClean),
	}, found)

	require.Len(t, calls, 1, "every branch goes in one gh call")
	require.Equal(t, []string{"api", "graphql"}, calls[0][:2])
	require.Equal(t, []string{"/src/cli"}, dirs)
	require.Equal(t, "{owner}", fieldValue(calls[0], "owner"))
	require.Equal(t, "{repo}", fieldValue(calls[0], "name"))
	for i, b := range branches {
		require.Equal(t, b, fieldValue(calls[0], "b"+strconv.Itoa(i)))
	}
	query := fieldValue(calls[0], "query")
	for _, field := range []string{"viewer", "state", "isDraft", "closedAt", "statusCheckRollup", "reviewDecision", "mergeable", "mergeStateStatus", "title", "reviewThreads"} {
		require.Contains(t, query, field, "state and health come in the one call")
	}
}

func TestFindByBranchWithNoBranchesAsksNothing(t *testing.T) {
	gh := ghFunc(func(string, []string) ([]byte, error) {
		t.Fatal("asked gh about no branches")
		return nil, nil
	})

	found, err := pulls.FindByBranch(t.Context(), gh, "/src", nil)

	require.NoError(t, err)
	require.Empty(t, found)
}

func TestFindByBranchWhenGHFails(t *testing.T) {
	offline := errors.New("offline")

	_, err := pulls.FindByBranch(t.Context(), replying("", offline), "/src", []string{"main"})

	require.ErrorIs(t, err, offline)
}

func TestFindInText(t *testing.T) {
	link := func(repo string, n int) state.PullRequest {
		return state.PullRequest{URL: "https://github.com/" + repo + "/pull/" + strconv.Itoa(n), Number: n, Source: state.SourceCapture}
	}
	tests := []struct {
		name string
		text string
		want []state.PullRequest
	}{
		{name: "nothing", text: "all done, no links here", want: nil},
		{name: "a bare link", text: "https://github.com/o/r/pull/12", want: []state.PullRequest{link("o/r", 12)}},
		{
			name: "a trailing path",
			text: "see https://github.com/o/r/pull/12/files#diff-1 for the diff",
			want: []state.PullRequest{link("o/r", 12)},
		},
		{
			name: "punctuation after it",
			text: "Opened (https://github.com/jordanbyron/agent-inbox/pull/4). Done.",
			want: []state.PullRequest{link("jordanbyron/agent-inbox", 4)},
		},
		{
			name: "several, de-duplicated in order",
			text: "https://github.com/o/r/pull/2\n✓ Created PR #1 (https://github.com/o/r/pull/1)\nhttps://github.com/o/r/pull/2/checks",
			want: []state.PullRequest{link("o/r", 2), link("o/r", 1)},
		},
		{name: "a dotted repository", text: "https://github.com/o/my.repo_x/pull/7", want: []state.PullRequest{link("o/my.repo_x", 7)}},
		{name: "an issue", text: "https://github.com/o/r/issues/12", want: nil},
		{name: "another host", text: "https://gitlab.com/o/r/-/merge_requests/3413", want: nil},
		{name: "a number running into a word", text: "https://github.com/o/r/pull/12abc", want: nil},
		{
			name: "an OSC 8 hyperlink with a hidden destination",
			text: "Opened \x1b[0m\x1b[38;5;6m\x1b]8;;https://github.com/jordanbyron/parks_genie/pull/1156\x1b\\PR #1156\x1b[0m\x1b]8;;\x1b\\ for review.\r\n",
			want: []state.PullRequest{link("jordanbyron/parks_genie", 1156)},
		},
		{
			name: "an OSC 8 hyperlink terminated by BEL",
			text: "See \x1b]8;;https://github.com/o/r/pull/5\x07PR #5\x1b]8;;\x07",
			want: []state.PullRequest{link("o/r", 5)},
		},
		{
			name: "an OSC 8 hyperlink with params and a trailing path",
			text: "\x1b]8;id=abc;https://github.com/o/r/pull/6/files?a=1&b=2#diff-1\x1b\\PR #6\x1b]8;;\x1b\\",
			want: []state.PullRequest{link("o/r", 6)},
		},
		{
			name: "an OSC 8 hyperlink with another pull request URL in its query string",
			text: "See \x1b]8;;https://github.com/o/r/pull/12?ref=https://github.com/other/project/pull/88\x1b\\PR #12\x1b]8;;\x1b\\ and https://github.com/o/r/pull/15",
			want: []state.PullRequest{link("o/r", 12), link("o/r", 15)},
		},
		{
			name: "interleaved plain URLs and OSC 8 hyperlinks, deduplicated in order",
			text: "https://github.com/o/r/pull/13 and \x1b]8;;https://github.com/o/r/pull/14\x1b\\PR #14\x1b]8;;\x1b\\ and " +
				"\x1b]8;;https://github.com/o/r/pull/13\x1b\\again\x1b]8;;\x1b\\ and https://github.com/o/r/pull/15",
			want: []state.PullRequest{link("o/r", 13), link("o/r", 14), link("o/r", 15)},
		},
		{
			name: "an OSC 8 hyperlink whose visible text is the same URL",
			text: "\x1b]8;;https://github.com/o/r/pull/10\x1b\\https://github.com/o/r/pull/10\x1b]8;;\x1b\\",
			want: []state.PullRequest{link("o/r", 10)},
		},
		{
			name: "an OSC 8 hyperlink whose visible text names another pull request",
			text: "\x1b]8;;https://github.com/o/r/pull/11\x1b\\https://github.com/o/r/pull/12\x1b]8;;\x1b\\",
			want: []state.PullRequest{link("o/r", 11), link("o/r", 12)},
		},
		{
			name: "a plain URL split by SGR styling",
			text: "https://github.com/o/\x1b[0m\x1b[38;5;1mr\x1b[0m/pull/7",
			want: []state.PullRequest{link("o/r", 7)},
		},
		{
			name: "a plain URL separated from the next word by cursor movement",
			text: "https://github.com/o/r/pull/22\x1b[4Cword",
			want: []state.PullRequest{link("o/r", 22)},
		},
		{
			name: "non-pull OSC 8 links and other OSC sequences are ignored",
			text: "\x1b]0;https://github.com/o/r/pull/99\x07" +
				"\x1b]8;;https://github.com/o/r/issues/12\x1b\\issue\x1b]8;;\x1b\\ " +
				"\x1b]8;;https://example.com/?next=https://github.com/o/r/pull/98\x1b\\redirect\x1b]8;;\x1b\\ " +
				"\x1b]8;https://github.com/o/r/pull/97\x1b\\missing-second-semicolon\x1b]8;;\x1b\\",
			want: nil,
		},
		{
			name: "an unterminated OSC 8 sequence",
			text: "\x1b]8;;https://github.com/o/r/pull/44",
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, pulls.FindInText(tt.text))
		})
	}
}

func TestLink(t *testing.T) {
	linked := func(repo string, n int) state.PullRequest {
		return state.PullRequest{URL: "https://github.com/" + repo + "/pull/" + strconv.Itoa(n), Number: n, Source: state.SourceLinked}
	}
	tests := []struct {
		name    string
		input   string
		want    state.PullRequest
		wantErr error
	}{
		{name: "a link", input: "https://github.com/o/r/pull/12", want: linked("o/r", 12)},
		{name: "a link with a trailing path", input: " https://github.com/o/r/pull/12/files\n", want: linked("o/r", 12)},
		{name: "owner/repo#n", input: "cli/cli#15100", want: linked("cli/cli", 15100)},
		{name: "#n in the directory's repository", input: "#4", want: linked("jordanbyron/agent-inbox", 4)},
		{name: "n in the directory's repository", input: "885", want: linked("jordanbyron/agent-inbox", 885)},
		{name: "an issue link", input: "https://github.com/o/r/issues/12", wantErr: pulls.ErrNotALink},
		{name: "another host", input: "https://gitlab.com/o/r/-/merge_requests/4", wantErr: pulls.ErrNotALink},
		{name: "not a number", input: "#12a", wantErr: pulls.ErrNotALink},
		{name: "number zero", input: "#0", wantErr: pulls.ErrNotALink},
		{name: "nothing", input: "  ", wantErr: pulls.ErrNotALink},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gh := ghFunc(func(dir string, args []string) ([]byte, error) {
				require.Equal(t, "/src/agent-inbox", dir)
				require.Equal(t, []string{"repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner"}, args)
				return []byte("jordanbyron/agent-inbox\n"), nil
			})

			got, err := pulls.Link(t.Context(), gh, "/src/agent-inbox", tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestLinkWhenGHCannotNameTheRepository(t *testing.T) {
	noRepo := errors.New("none of the git remotes point to a known GitHub host")

	_, err := pulls.Link(t.Context(), replying("", noRepo), "/tmp", "#4")

	require.ErrorIs(t, err, noRepo)
}
