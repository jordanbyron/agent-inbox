package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jordanbyron/agent-inbox/internal/config"
	"github.com/jordanbyron/agent-inbox/internal/harness"
	"github.com/jordanbyron/agent-inbox/internal/newagent"
	"github.com/jordanbyron/agent-inbox/internal/pulls"
	"github.com/jordanbyron/agent-inbox/internal/rex"
	"github.com/jordanbyron/agent-inbox/internal/snapshot"
	"github.com/jordanbyron/agent-inbox/internal/state"
	"github.com/jordanbyron/agent-inbox/internal/triage"
	"github.com/jordanbyron/agent-inbox/internal/verbs"
	"github.com/jordanbyron/agent-inbox/internal/worktree"
)

type inboxOpener func(ctx context.Context) (*verbs.Inbox, error)

func verbCommands(open inboxOpener) []*cobra.Command {
	return []*cobra.Command{
		newNewCommand(open),
		newAdoptCommand(open),
		newOpenCommand(open),
		newDetachCommand(open),
		newSnoozeCommand(open),
		newWakeCommand(open),
		newPinCommand(open),
		newSettleCommand(open),
		newRestoreCommand(open),
		newAliasCommand(open),
		newLinkCommand(open),
		newPullRequestCommand(open),
		newDeleteCommand(open),
	}
}

// openInbox is where every verb gets its Inbox, and makes sure the watcher
// is running, since a verb's change reaches the list only through it.
func openInbox(ctx context.Context) (*verbs.Inbox, error) {
	// The watcher reads the config too, so a bad one is reported here, at
	// once, rather than seconds later as a watcher that did not start.
	if _, err := loadConfig(); err != nil {
		return nil, err
	}
	srv, err := watchedServer(ctx)
	if err != nil {
		return nil, err
	}
	return newInbox(srv)
}

func loadConfig() (config.Config, error) {
	path, err := config.Path()
	if err != nil {
		return config.Config{}, err
	}
	return config.Load(path)
}

func newInbox(srv server) (*verbs.Inbox, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding the home directory: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding this binary: %w", err)
	}
	store := state.New(srv.dir)
	inbox := &verbs.Inbox{
		Store:  store,
		Rex:    srv.rex,
		Config: cfg,
		Git:    worktree.ExecGit{},
		GH:     pulls.GH{},
		System: verbs.ExecSystem{},
		Now:    time.Now,
		Snapshot: func() (snapshot.Snapshot, error) {
			var snap snapshot.Snapshot
			if _, err := store.ReadSnapshot(&snap); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return snapshot.Snapshot{}, err
			}
			return snap, nil
		},
		Getenv: os.Getenv,
		Home:   home,
		Files:  harness.OSReader{},
		Form:   inRexEnv(exe, "new"),
		Parked: inRexEnv(exe),
	}
	if srv.rex != nil {
		inbox.Layers = srv.rex
	}
	return inbox, nil
}

// inRexEnv runs this binary with args. Rex starts a pane's command in its
// own environment, so the variables that choose the config and state go along.
func inRexEnv(exe string, args ...string) []string {
	var env []string
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	command := slices.Concat([]string{exe}, args)
	if env == nil {
		return command
	}
	return slices.Concat([]string{"env"}, env, command)
}

func newNewCommand(open inboxOpener) *cobra.Command {
	var req verbs.StartRequest
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Start an agent in a new Rex tab; without --prompt, choose in the form",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in, onTerminal := terminalIn(cmd)
			if req.Prompt == "" && !onTerminal {
				return errors.New("new needs --prompt when it is not on a terminal")
			}
			// The form may be in a Rex layer, which would close on an error
			// before it could be read, a bad config.toml's among them.
			hold := func(err error) error {
				if req.Prompt == "" {
					holdOnError(cmd, in, err)
				}
				return err
			}
			inbox, err := open(cmd.Context())
			if err != nil {
				return hold(err)
			}
			// The form hides Worktree from a harness that makes its own
			// checkout, so it starts from the config's default alone.
			worktreeGiven := cmd.Flags().Changed("worktree")
			if !worktreeGiven {
				req.Worktree = inbox.Config.Worktree.Default
			}
			if !cmd.Flags().Changed("session") {
				pane, ok, err := rex.FindPane(cmd.Context(), inbox.Rex, inbox.Getenv)
				if err != nil {
					return hold(err)
				}
				if ok {
					req.Session = pane.SessionID
				}
			}
			if req.Prompt != "" {
				if !worktreeGiven {
					if req.Worktree, err = inbox.WorktreeByDefault(req.Harness); err != nil {
						return err
					}
				}
				_, err := start(cmd, inbox, req)
				return err
			}
			if !cmd.Flags().Changed("cwd") {
				req.Dir = ""
			}
			fitForm(cmd.Context(), inbox)
			opts, err := formOptions(cmd.Context(), inbox, req, cmd.OutOrStdout())
			if err != nil {
				return hold(err)
			}
			for {
				result, ok, err := newagent.Run(cmd.Context(), opts)
				if err != nil || !ok {
					return err
				}
				a, err := startFromForm(cmd, inbox, result, req)
				switch {
				case err == nil:
					return nil
				case a.Key != "":
					holdOnError(cmd, in, err)
					return err
				}
				// Nothing started, so the form comes back as it was, to fix
				// what failed and try again.
				opts.Again, opts.Problem = &result, err.Error()
			}
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&req.Prompt, "prompt", "", "what to ask the agent")
	flags.StringVar(&req.Harness, "harness", "", "the harness to start (default: the first, claude)")
	flags.StringVar(&req.Name, "name", "", "the agent's name (default: from the prompt)")
	flags.StringVar(&req.Dir, "cwd", ".", "the directory to start in (the form defaults to the one last chosen in it)")
	flags.StringVar(&req.Session, "session", "", "the Rex session's id or label (default: this pane's, else a new one)")
	flags.StringVar(&req.Model, "model", "", "the model, as the harness lists them")
	flags.StringVar(&req.Effort, "effort", "", "the effort, as the harness lists them")
	flags.StringVar(&req.Permissions, "permissions", "", "the permission mode, as the harness lists them")
	flags.BoolVar(&req.Worktree, "worktree", true, "make a worktree when the directory is in a git repository (default from the config)")
	flags.BoolVar(&req.Show, "show", false, "show the new tab")
	return cmd
}

func start(cmd *cobra.Command, inbox *verbs.Inbox, req verbs.StartRequest) (verbs.Agent, error) {
	a, err := inbox.Start(cmd.Context(), req)
	if a.Key != "" {
		say(cmd, "started %s (%s)", a.Name, a.Key)
	}
	return a, err
}

// startFromForm starts what the form chose. Its Agent has no Key when
// nothing started.
func startFromForm(cmd *cobra.Command, inbox *verbs.Inbox, result newagent.Result, flags verbs.StartRequest) (verbs.Agent, error) {
	if err := remember(inbox, result); err != nil {
		return verbs.Agent{}, err
	}
	// A root left untrusted only means the harness asks again, so the
	// agent starts anyway.
	trustErr := trustRoot(inbox, result)
	req := fromForm(result, flags)
	// The form's Rex layer is blank until the agent starts, which a fetch
	// can make seconds.
	say(cmd, "%s", inbox.Starting(cmd.Context(), req))
	a, err := start(cmd, inbox, req)
	return a, errors.Join(trustErr, err)
}

func newAdoptCommand(open inboxOpener) *cobra.Command {
	var req verbs.AdoptRequest
	cmd := &cobra.Command{
		Use:   "adopt [BLOCK]",
		Short: "Bring an existing agent run under agent-inbox's management",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				if req.Block != "" {
					return errors.New("cannot give both a block argument and --block")
				}
				req.Block = args[0]
			}
			inbox, err := open(cmd.Context())
			if err != nil {
				return err
			}
			if req.Block == "" && !cmd.Flags().Changed("session") {
				pane, ok, err := rex.FindPane(cmd.Context(), inbox.Rex, inbox.Getenv)
				if err != nil && !errors.Is(err, rex.ErrNotFound) {
					return err
				}
				if ok {
					req.DefaultSession = pane.SessionID
				}
			}
			a, err := inbox.Adopt(cmd.Context(), req)
			if a.Key != "" {
				say(cmd, "adopted %s (%s)", a.Name, a.Key)
			}
			return err
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&req.Block, "block", "", "promote this Rex block in place (default: $REX_BLOCK when it runs an agent)")
	flags.BoolVar(&req.Resume, "resume", false, "resume an existing or exited session in a new Rex tab")
	flags.StringVar(&req.Harness, "harness", "", "the harness (inferred for a Rex block; default: the first, claude, for --resume)")
	flags.StringVar(&req.SessionID, "session-id", "", "the harness's conversation id (default: discovered from the harness)")
	flags.StringVar(&req.Dir, "cwd", "", "the agent's working directory (default: the block's directory, or . for --resume)")
	flags.StringVar(&req.Name, "name", "", "the agent's name (default: inferred from its title, branch or directory)")
	flags.StringVar(&req.Session, "session", "", "the Rex session's id or label for a resumed tab (implies --resume)")
	flags.BoolVar(&req.Show, "show", false, "show the adopted agent's tab")
	return cmd
}

func newOpenCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:   "open [AGENT]",
		short: "Show an agent's tab, re-attaching or restoring it first if it has none",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, err := inbox.Open(ctx, t)
			return "showing " + a.Name, err
		},
	})
}

func newDetachCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:   "detach [AGENT]",
		short: "Hide an agent's tab while keeping it running in the background",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, err := inbox.Detach(ctx, t)
			return "detached " + a.Name, err
		},
	})
}

func newSnoozeCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:        "snooze [AGENT] DURATION",
		short:      "Snooze an agent: 15m, 1h, tomorrow, until-pr, until-woken, or a time such as fri 5pm",
		takesValue: true,
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, text string) (string, error) {
			s, err := triage.ParseSnooze(text, inbox.Now())
			if err != nil {
				return "", err
			}
			a, watched, err := inbox.Snooze(ctx, t, s)
			if err != nil {
				return "", err
			}
			switch s.Kind {
			case triage.SnoozeUntilWoken:
				return "snoozed " + a.Name + " until woken", nil
			case triage.SnoozeUntilPR:
				return "snoozed " + a.Name + " until " + watchedPRPhrase(watched), nil
			default:
				return "snoozed " + a.Name + " until " + s.Until.Format("Mon Jan 2 15:04"), nil
			}
		},
	})
}

func watchedPRPhrase(prs []state.PullRequest) string {
	names := make([]string, len(prs))
	for i, pr := range prs {
		if pr.Number != 0 {
			names[i] = fmt.Sprintf("#%d", pr.Number)
		} else {
			names[i] = pr.URL
		}
	}
	if len(names) == 1 {
		return "PR " + names[0] + " changes"
	}
	return "PRs " + strings.Join(names, ", ") + " change"
}

func newWakeCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:   "wake [AGENT]",
		short: "Wake a snoozed agent, or restore a settled one",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, restored, err := inbox.Wake(ctx, t)
			if restored {
				return "restored " + a.Name, err
			}
			return "woke " + a.Name, err
		},
	})
}

func newPinCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:   "pin [AGENT]",
		short: "Pin an agent, or unpin it",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, pinned, err := inbox.TogglePin(ctx, t)
			if !pinned {
				return "unpinned " + a.Name, err
			}
			return "pinned " + a.Name, err
		},
	})
}

func newSettleCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:   "settle [AGENT]",
		short: "Close an agent's tab and settle it",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, err := inbox.Settle(ctx, t)
			return "settled " + a.Name, err
		},
	})
}

func newRestoreCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:   "restore [AGENT]",
		short: "Resume a settled agent in a new tab",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, err := inbox.Restore(ctx, t)
			return "restored " + a.Name, err
		},
	})
}

func newAliasCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:        "alias [AGENT] NAME",
		short:      "Name an agent in the inbox; an empty name clears it",
		takesValue: true,
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, name string) (string, error) {
			a, err := inbox.Alias(ctx, t, name)
			if strings.TrimSpace(name) == "" {
				return "cleared the alias of " + a.Name, err
			}
			return "aliased " + a.Key + " to " + a.Name, err
		},
	})
}

func newLinkCommand(open inboxOpener) *cobra.Command {
	return verbCommand(open, verbSpec{
		use:        "link [AGENT] PR",
		short:      "Link a pull request by hand: a link, owner/repo#n or #n; empty clears it",
		takesValue: true,
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, input string) (string, error) {
			a, url, err := inbox.Link(ctx, t, input)
			if url == "" {
				return "cleared the link of " + a.Name, err
			}
			return "linked " + a.Name + " to " + url, err
		},
	})
}

func newPullRequestCommand(open inboxOpener) *cobra.Command {
	var list bool
	var url string
	cmd := verbCommand(open, verbSpec{
		use:   "pr [AGENT]",
		short: "Open an agent's pull request in the browser",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			if list {
				_, prs, err := inbox.PullRequests(ctx, t)
				return pullRequestLines(prs), err
			}
			pr, err := inbox.OpenAgentPullRequest(ctx, t, url)
			return "opening " + pr.URL, err
		},
	})
	cmd.Flags().BoolVar(&list, "list", false, "print its pull requests, a link and a title to a line, instead of opening one")
	cmd.Flags().StringVar(&url, "url", "", "which of its pull requests to open, needed when it has several")
	cmd.MarkFlagsMutuallyExclusive("list", "url")
	return cmd
}

// pullRequestLines is what the Lua snippet reads: a tab between link and
// title, since a title can hold anything but a newline.
func pullRequestLines(prs []state.PullRequest) string {
	lines := make([]string, len(prs))
	for i, pr := range prs {
		lines[i] = pr.URL + "\t" + pr.Title
	}
	return strings.Join(lines, "\n")
}

func newDeleteCommand(open inboxOpener) *cobra.Command {
	var yes bool
	cmd := verbCommand(open, verbSpec{
		use:   "delete [AGENT]",
		short: "Close an agent's family's tabs, remove its worktrees and forget it",
		run: func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, _ string) (string, error) {
			a, members, err := inbox.Delete(ctx, t)
			if members > 1 {
				return fmt.Sprintf("deleted %s and %d more of its family", a.Name, members-1), err
			}
			return "deleted " + a.Name, err
		},
	})
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "delete without asking")
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if yes {
			return nil
		}
		return confirm(cmd, "Delete it, its worktrees and its branches? [y/N] ")
	}
	return cmd
}

// confirm asks on a terminal. Anywhere else there is no one to answer, so
// it refuses rather than guess.
func confirm(cmd *cobra.Command, question string) error {
	in, ok := terminalIn(cmd)
	if !ok {
		return errors.New("not on a terminal: pass --yes to delete without asking")
	}
	_, _ = fmt.Fprint(cmd.ErrOrStderr(), question)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading the answer: %w", err)
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return errors.New("not deleted")
	}
	return nil
}

type verbSpec struct {
	use        string
	short      string
	takesValue bool
	run        func(ctx context.Context, inbox *verbs.Inbox, t verbs.Target, value string) (string, error)
}

func verbCommand(open inboxOpener, spec verbSpec) *cobra.Command {
	var block string
	args := cobra.MaximumNArgs(1)
	if spec.takesValue {
		args = cobra.RangeArgs(1, 2)
	}
	cmd := &cobra.Command{
		Use:   spec.use,
		Short: spec.short,
		Args:  args,
		RunE: func(cmd *cobra.Command, args []string) error {
			t := verbs.Target{Block: block}
			var value string
			if spec.takesValue {
				value, args = args[len(args)-1], args[:len(args)-1]
			}
			if len(args) == 1 {
				t.Key = args[0]
			}
			inbox, err := open(cmd.Context())
			if err != nil {
				return err
			}
			done, err := spec.run(cmd.Context(), inbox, t, value)
			if err != nil {
				return err
			}
			say(cmd, "%s", done)
			return nil
		},
	}
	cmd.Flags().StringVar(&block, "block", "", "aim at the agent in this Rex block (default: $REX_BLOCK)")
	return cmd
}

func say(cmd *cobra.Command, format string, args ...any) {
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), format+"\n", args...)
}
