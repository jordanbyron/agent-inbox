# agent-inbox

A triage inbox for Claude Code, Codex, agy and Cursor in
[Rex](https://www.superlogical.com/rex/docs/). It sorts agents into needs you,
active, pinned, snoozed and settled. You can start new ones in git worktrees,
and it watches their pull requests.

![agent-inbox in a Rex tab: filtering to a blocked agent and approving it, snoozing another, and starting a new one](docs/demo.gif)

## Install

Requires Rex, and `gh` for pull requests.

```
brew trust jordanbyron/tap
brew install jordanbyron/tap/agent-inbox
```

Or from a checkout, `go install ./cmd/agent-inbox`.

For the nightly build of main plus the pull requests being tried out,
`brew unlink agent-inbox && brew install jordanbyron/tap/agent-inbox-nightly`.

## Commands

```
agent-inbox                 the list
agent-inbox --modal         the list, closes on Esc or when you pick an agent
agent-inbox new             the new-agent form, or flags for scripts
agent-inbox open|snooze|wake|pin|settle|restore|alias|link|delete [AGENT]
agent-inbox pre-review [AGENT]   a second agent reviews its changes first
agent-inbox findings [AGENT]     what the last pre-review found
agent-inbox ls --json       the rows, for other tools
agent-inbox reap [--dry-run]
agent-inbox lua             Rex actions to paste into init.lua
agent-inbox watch           the watcher; other commands start it for you
```

A verb with no agent acts on the agent in the current Rex block. Settling or
snoozing closes an agent's tab, and waking or restoring brings it back.

## Keys

`j` `k` move, `Enter` shows the agent, `n` starts a new one, `/` filters and
`q` quits. In the new-agent form, type the prompt and press `Ctrl-S`. Before
that, `Tab` and `←` `→` pick a recent directory, and `Tab` and `←` `→` again a
recent harness, model and effort; or type a few letters on either to find one,
past picks first.
[docs/keybindings.md](docs/keybindings.md) lists them all, the form's too, and
says what the list's colors mean.

## Pre-review

`v` on an agent that has stopped, or `agent-inbox pre-review`, starts a
second agent in the same directory with a conversation of its own. Its
prompt tells it to review everything since the branch left the default
branch and to change nothing. The list shows it under the agent it reviews,
and it settles and is deleted with that agent. Pre-reviewing again replaces
it.

When the reviewer stops, the watcher saves its reply to
`.agent-inbox/pre-review.md` in that directory and adds the folder to
`.git/info/exclude`, so `git status` stays clean. The row then says how the
pre-review went. If the reviewer found something, the row moves to Needs you
and the watcher types a line pointing at the file into the first agent's
prompt. It never sends it. You send it, change it or delete it.

The reviewer starts in its harness's read-only mode. That is `plan` for
Claude Code and agy, the `read-only` sandbox for Codex and `ask` for Cursor.
Codex's is the only sandbox. In Claude Code's plan mode an edit stops on a
prompt that someone has to approve in the reviewer's tab, which puts the
reviewer in Needs you, but shell commands it takes for read-only run without
one. A harness from the config file has no
such mode unless it sets `review_permissions`, and then the prompt is all
that keeps the reviewer from editing. A reviewer you restore after its tab
closed comes back in its harness's usual mode.

Claude Code and Codex keep the whole reply on disk. For any other harness
the findings are the one screen of the reply that Rex can capture.

## Config

`~/.config/agent-inbox/config.toml`:

```toml
sort = "default"            # or "activity"
fold_working = false        # agents at work go under Working
reap = false                # delete families settled for 14 days

[pre_review]
harness    = ""             # the reviewer's harness; empty is the agent's own
model      = ""             # and its model and effort, as that harness lists them
effort     = ""
auto       = false          # pre-review when an agent stops with new work
max_rounds = 2              # automatic rounds before one comes back clean
hold       = false          # keep the row quiet until the reviewer reports

[worktree]
default = true
path    = "{repo}/.worktrees/{name}"
branch  = "{name}"
base    = "fresh"           # or "head"

[harnesses.NAME]            # add a harness, or override claude, codex, agy or cursor
app     = "my-agent"        # the app its OSC 7501 status names
start   = ["my-agent", "--", "{prompt}"]
resume  = ["my-agent", "--resume", "{session_id}"]
mention = "@{path}"
default_model  = "big"      # what it starts on with no --model, for the form
default_effort = "high"     # to name; claude and codex are read from their settings
review_permissions = "plan" # the permissions choice a pre-reviewer starts with
```

The new-agent form only lists harnesses whose `start` program is on `PATH`.
Reap skips pinned and snoozed families, and any worktree with uncommitted or
unpushed work.

`auto` starts agents, which spend your usage, so it is off until you turn it
on. It skips a reviewer, work it has already pre-reviewed and an agent that
changed nothing. It stops after `max_rounds` pre-reviews in a row that found
something, and `v` starts the count again. With `hold`, the list doesn't mark
an agent unread while its pre-review runs, and failing checks don't move it
to Needs you. The hold ends when the reviewer reports, closes, fails or has
run for 30 minutes.

[CONTRIBUTING.md](CONTRIBUTING.md) covers working on agent-inbox, and
[docs/rex-quirks.md](docs/rex-quirks.md) logs Rex and harness quirks we ran into.
