package harness_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/harness"
)

func TestStartArgs(t *testing.T) {
	cases := []struct {
		name     string
		template []string
		values   harness.Values
		want     []string
	}{
		{
			name:     "fills every placeholder",
			template: []string{"x", "--id", "{session_id}", "--name", "{name}", "--cd", "{dir}", "--", "{prompt}"},
			values:   harness.Values{SessionID: "s1", Name: "fix-login", Dir: "/repo", Prompt: "fix it"},
			want:     []string{"x", "--id", "s1", "--name", "fix-login", "--cd", "/repo", "--", "fix it"},
		},
		{
			name:     "leaves out a choice set to default with its flag",
			template: []string{"x", "--model", "{model}", "--effort", "{effort}", "--mode", "{permissions}"},
			values:   harness.Values{Model: "default", Effort: "high", Permissions: "default"},
			want:     []string{"x", "--effort", "high"},
		},
		{
			name:     "leaves out an empty value with its flag",
			template: []string{"x", "--name", "{name}", "--", "{prompt}"},
			values:   harness.Values{},
			want:     []string{"x"},
		},
		{
			name:     "keeps a prompt that says default",
			template: []string{"x", "--", "{prompt}"},
			values:   harness.Values{Prompt: "default"},
			want:     []string{"x", "--", "default"},
		},
		{
			name:     "leaves out a value inside a longer argument with its flag",
			template: []string{"x", "-c", "effort={effort}", "-c", "model={model}"},
			values:   harness.Values{Effort: "default", Model: "o9"},
			want:     []string{"x", "-c", "model=o9"},
		},
		{
			name:     "leaves out a flag that carries its own value alone",
			template: []string{"x", "--search", "--model={model}"},
			values:   harness.Values{},
			want:     []string{"x", "--search"},
		},
		{
			name:     "leaves out a bare argument without touching the one before",
			template: []string{"x", "resume", "{session_id}"},
			values:   harness.Values{},
			want:     []string{"x", "resume"},
		},
		{
			name:     "does not expand a placeholder inside a value",
			template: []string{"x", "{prompt}"},
			values:   harness.Values{Prompt: "say {name}", Name: "n"},
			want:     []string{"x", "say {name}"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := harness.Harness{Start: c.template}

			require.Equal(t, c.want, r.StartArgs(c.values))
		})
	}
}

func TestBuiltinStartArgs(t *testing.T) {
	cases := []struct {
		harness string
		values  harness.Values
		want    []string
	}{
		{
			harness: "claude",
			values:  harness.Values{SessionID: "u1", Name: "fix-login", Model: "opus", Effort: "high", Permissions: "plan", Prompt: "-fix it"},
			want: []string{
				"claude", "--session-id", "u1", "--name", "fix-login", "--model", "opus",
				"--effort", "high", "--permission-mode", "plan", "--", "-fix it",
			},
		},
		{
			harness: "claude",
			values:  harness.Values{SessionID: "u1", Name: "n", Model: "default", Effort: "default", Permissions: "default"},
			want:    []string{"claude", "--session-id", "u1", "--name", "n"},
		},
		{
			harness: "codex",
			values:  harness.Values{Name: "n", Model: "gpt-6-luna", Effort: "xhigh", Permissions: "workspace-write", Prompt: "fix it"},
			want: []string{
				"codex", "--model", "gpt-6-luna", "-c", "model_reasoning_effort=xhigh",
				"--sandbox", "workspace-write", "--ask-for-approval", "on-request", "--", "fix it",
			},
		},
		{
			harness: "codex",
			values:  harness.Values{Permissions: "danger-full-access", Prompt: "fix it"},
			want:    []string{"codex", "--sandbox", "danger-full-access", "--ask-for-approval", "never", "--", "fix it"},
		},
		{
			harness: "codex",
			values:  harness.Values{Permissions: "read-only", Prompt: "fix it"},
			want:    []string{"codex", "--sandbox", "read-only", "--ask-for-approval", "on-request", "--", "fix it"},
		},
		{
			harness: "codex",
			values:  harness.Values{Model: "default", Effort: "default", Permissions: "default", Prompt: "fix it"},
			want:    []string{"codex", "--", "fix it"},
		},
		{
			harness: "agy",
			values:  harness.Values{Effort: "low", Permissions: "accept-edits", Prompt: "fix it"},
			want:    []string{"agy", "--effort", "low", "--mode", "accept-edits", "--prompt-interactive", "fix it"},
		},
		{
			harness: "cursor",
			values:  harness.Values{Model: "gpt-6-luna", Permissions: "plan", Prompt: "fix it"},
			want:    []string{"cursor-agent", "--model", "gpt-6-luna", "--mode", "plan", "--", "fix it"},
		},
		{
			harness: "cursor",
			values:  harness.Values{Permissions: "force", Prompt: "fix it"},
			want:    []string{"cursor-agent", "--force", "--", "fix it"},
		},
		{
			harness: "cursor",
			values:  harness.Values{Model: "default", Permissions: "default", Prompt: "fix it"},
			want:    []string{"cursor-agent", "--", "fix it"},
		},
	}
	for _, c := range cases {
		t.Run(c.harness, func(t *testing.T) {
			r, ok := harness.Builtins().Named(c.harness)
			require.True(t, ok)

			require.Equal(t, c.want, r.StartArgs(c.values))
		})
	}
}

func TestPermissionArgs(t *testing.T) {
	expands := map[string][]string{"full": {"--sandbox", "open", "--approve", "never"}}
	cases := []struct {
		name     string
		template []string
		args     map[string][]string
		choice   string
		want     []string
	}{
		{
			name:     "a choice stands for its arguments, in place of the flag pair",
			template: []string{"x", "--mode", "{permissions}", "--", "{prompt}"},
			args:     expands, choice: "full",
			want: []string{"x", "--sandbox", "open", "--approve", "never", "--", "p"},
		},
		{
			name:     "a choice it doesn't list adds nothing",
			template: []string{"x", "--mode", "{permissions}", "--", "{prompt}"},
			args:     expands, choice: "default",
			want: []string{"x", "--", "p"},
		},
		{
			name:     "a flag that carries the choice itself is replaced alone",
			template: []string{"x", "--search", "--mode={permissions}", "--", "{prompt}"},
			args:     expands, choice: "full",
			want: []string{"x", "--search", "--sandbox", "open", "--approve", "never", "--", "p"},
		},
		{
			name:     "without a table the flag pair is filled as before",
			template: []string{"x", "--mode", "{permissions}", "--", "{prompt}"},
			choice:   "full",
			want:     []string{"x", "--mode", "full", "--", "p"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := harness.Harness{Start: c.template, PermissionArgs: c.args}

			require.Equal(t, c.want, r.StartArgs(harness.Values{Permissions: c.choice, Prompt: "p"}))
		})
	}
}

func TestBuiltinResumeArgs(t *testing.T) {
	cases := []struct {
		harness   string
		sessionID string
		want      []string
	}{
		{harness: "claude", sessionID: "u1", want: []string{"claude", "--resume", "u1"}},
		{harness: "codex", sessionID: "c1", want: []string{"codex", "resume", "c1"}},
		{harness: "codex", sessionID: "", want: []string{"codex", "resume", "--last"}},
		{harness: "agy", sessionID: "a1", want: []string{"agy", "--conversation", "a1"}},
		{harness: "agy", sessionID: "", want: []string{"agy", "--continue"}},
		{harness: "cursor", sessionID: "k1", want: []string{"cursor-agent", "--resume", "k1"}},
		{harness: "cursor", sessionID: "", want: []string{"cursor-agent", "--continue"}},
	}
	for _, c := range cases {
		t.Run(c.harness+" "+c.sessionID, func(t *testing.T) {
			r, ok := harness.Builtins().Named(c.harness)
			require.True(t, ok)

			require.Equal(t, c.want, r.ResumeArgs(harness.Values{SessionID: c.sessionID, Name: "n"}))
		})
	}
}

func TestTakesSessionID(t *testing.T) {
	set := harness.Builtins()
	for name, want := range map[string]bool{"claude": true, "codex": false, "agy": false} {
		r, ok := set.Named(name)
		require.True(t, ok)
		require.Equal(t, want, r.TakesSessionID(), name)
	}
}

func TestBuiltinsSessionFinders(t *testing.T) {
	set := harness.Builtins()
	claude, _ := set.Named("claude")
	codex, _ := set.Named("codex")
	agy, _ := set.Named("agy")

	require.Nil(t, claude.Sessions)
	require.Equal(t, harness.CodexSessions{}, codex.Sessions)
	require.Equal(t, harness.AgySessions{}, agy.Sessions)
}

func TestForApp(t *testing.T) {
	set, err := harness.WithBuiltins(map[string]harness.Harness{
		"aider":  {App: "aider", Start: []string{"aider"}, Resume: []string{"aider"}},
		"claude": {App: "claude-code", Start: []string{"my-claude"}, Resume: []string{"my-claude"}},
	})
	require.NoError(t, err)
	cases := []struct {
		app  string
		want string
	}{
		{app: "claude-code", want: "claude"},
		{app: "codex", want: "codex"},
		{app: "antigravity", want: "agy"},
		{app: "aider", want: "aider"},
		{app: "cargo", want: ""},
		{app: "", want: ""},
	}
	for _, c := range cases {
		t.Run(c.app, func(t *testing.T) {
			r, ok := set.ForApp(c.app)

			require.Equal(t, c.want != "", ok)
			require.Equal(t, c.want, r.Name)
		})
	}
	claude, _ := set.ForApp("claude-code")
	require.Equal(t, []string{"my-claude"}, claude.Start)
}

func TestWithBuiltinsGivesTitlesByApp(t *testing.T) {
	set, err := harness.WithBuiltins(map[string]harness.Harness{
		"guided": {App: "claude-code", Start: []string{"guided", "{session_id}"}, Resume: []string{"guided"}},
		"claude": {App: "claude-code", Start: []string{"my-claude"}, Resume: []string{"my-claude"}},
		"aider":  {App: "aider", Start: []string{"aider"}, Resume: []string{"aider"}},
	})
	require.NoError(t, err)
	cases := []struct {
		name string
		want harness.TitleFinder
	}{
		{name: "guided", want: harness.ClaudeTitles{}},
		{name: "claude", want: harness.ClaudeTitles{}},
		{name: "aider", want: nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, ok := set.Named(c.name)

			require.True(t, ok)
			require.Equal(t, c.want, r.Titles)
		})
	}
}

func TestWithBuiltinsChecksPlaceholders(t *testing.T) {
	cases := []struct {
		name    string
		harness harness.Harness
		want    string
	}{
		{
			name:    "in start",
			harness: harness.Harness{App: "x", Start: []string{"x", "--m={size}"}, Resume: []string{"x"}},
			want:    "harnesses.x.start: unknown placeholder {size}",
		},
		{
			name:    "in resume",
			harness: harness.Harness{App: "x", Start: []string{"x"}, Resume: []string{"x", "{path}"}},
			want:    "harnesses.x.resume: unknown placeholder {path}",
		},
		{
			name:    "in mention",
			harness: harness.Harness{App: "x", Start: []string{"x"}, Resume: []string{"x"}, Mention: "@{name}"},
			want:    "harnesses.x.mention: unknown placeholder {name}",
		},
		{
			name: "in permission_args",
			harness: harness.Harness{
				App: "x", Start: []string{"x"}, Resume: []string{"x"},
				PermissionArgs: map[string][]string{"full": {"--dir", "{dir}"}},
			},
			want: "harnesses.x.permission_args.full: unknown placeholder {dir}",
		},
		{
			name:    "no start",
			harness: harness.Harness{App: "x", Resume: []string{"x"}},
			want:    "harnesses.x.start: is empty",
		},
		{
			name:    "no resume",
			harness: harness.Harness{App: "x", Start: []string{"x"}},
			want:    "harnesses.x.resume: is empty",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := harness.WithBuiltins(map[string]harness.Harness{"x": c.harness})

			require.EqualError(t, err, c.want)
		})
	}
}

func TestNewSessionID(t *testing.T) {
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	a, b := harness.NewSessionID(), harness.NewSessionID()

	require.Regexp(t, uuid, a)
	require.NotEqual(t, a, b)
}

func TestMentionFile(t *testing.T) {
	cases := []struct {
		name    string
		mention string
		path    string
		want    string
	}{
		{name: "writes the bare path when the harness has no format", mention: "", path: "/a b/c.go", want: "/a b/c.go"},
		{name: "leaves a space in a plain path mention", mention: "{path}", path: "/a b/c.go", want: "/a b/c.go"},
		{name: "escapes a space in an @ mention", mention: "@{path}", path: "/a b/c.go", want: `@/a\ b/c.go`},
		{name: "writes an @ mention without spaces as is", mention: "@{path}", path: "/a/c.go", want: "@/a/c.go"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, harness.Harness{Mention: tc.mention}.MentionFile(tc.path))
		})
	}
}
