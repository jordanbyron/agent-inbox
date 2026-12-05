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

## Config

`~/.config/agent-inbox/config.toml`:

```toml
sort = "default"            # or "activity"
group_by = "step"           # what splits the finished agents: or "repo", "harness", "none"
fold_working = false        # agents at work go under Working
reap = false                # delete families settled for 14 days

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
```

The new-agent form only lists harnesses whose `start` program is on `PATH`.
Reap skips pinned and snoozed families, and any worktree with uncommitted or
unpushed work.

[CONTRIBUTING.md](CONTRIBUTING.md) covers working on agent-inbox, and
[docs/rex-quirks.md](docs/rex-quirks.md) logs Rex and harness quirks we ran into.
