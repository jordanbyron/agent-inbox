# agent-inbox

A triage inbox for coding agents (Claude Code, Codex, agy) running in
[Rex](https://www.superlogical.com/rex/docs/). It sorts them into needs you,
active, pinned, snoozed and settled, starts new ones in worktrees, and
follows their pull requests.

![The agent-inbox list in a Rex tab, with three active agents and ten settled](docs/screenshot.png)

## Install

Requires Rex, and `gh` for pull requests.

```
brew trust jordanbyron/tap
brew install jordanbyron/tap/agent-inbox
```

Or from a checkout, `go install ./cmd/agent-inbox`.

## Commands

```
agent-inbox                 the list
agent-inbox --modal         the list, closing on Esc or once it shows an agent
agent-inbox new             the new-agent form, or flags for scripts
agent-inbox open|diff|snooze|wake|pin|settle|restore|alias|link|delete [AGENT]
agent-inbox ls --json       the rows, for other tools
agent-inbox reap [--dry-run]
agent-inbox lua             Rex actions to paste into init.lua
agent-inbox watch           the watcher (started for you)
```

A verb with no agent acts on the agent in the current Rex block. The
snippet's `agent_inbox_menu` action lists the commands in Rex's palette, and
`agent_inbox_modal` shows the list over the current tab and focuses it. If
the list is already open there, behind your work or minimized, it comes
forward instead; pressed inside the list, the action closes it.

A new agent's tab opens with the list parked in a narrow pane on its left.
The agent the tab holds leads that list, under This tab. The modal shows
the whole inbox without that group.
`agent_inbox_beside` parks it the same way in any tab, or removes it.
Settling an agent closes its tab, parked list and all.

`agent-inbox diff`, `d` in the list, or `agent_inbox_diff` opens
[rexdiff](https://github.com/rednafi/rexdiff) on the right of the agent. It
starts on the uncommitted changes if there are any, else on the branch,
compared with the pull request's own base, so a layer of a stack shows only
itself. An agent with several open pull requests, such as one whose
sub-agents each opened a layer from their own worktrees, asks which: the
rexdiff opens in that layer's worktree, and comments sent from it still go
to the agent. `--pr` picks one from the command line. Picking a layer
replaces the rexdiff; otherwise the one opened last is shown again, and
settling closes it with the tab.

## Keys

`j` `k` move, `Enter` shows the agent, `n` starts a new one, `/` filters and
`q` quits. [docs/keybindings.md](docs/keybindings.md) lists them all.

## Config

`~/.config/agent-inbox/config.toml`:

```toml
sort = "default"            # or "activity"
fold_working = false        # agents at work go under Working
reap = false                # delete families settled for 14 days

[worktree]
default = true
path    = "{repo}/.worktrees/{name}"
branch  = "{name}"
base    = "fresh"           # or "head"

[recipes.NAME]              # a harness of your own, or one replacing claude, codex or agy
app     = "my-agent"        # the app its OSC 7501 status names
start   = ["my-agent", "--", "{prompt}"]
resume  = ["my-agent", "--resume", "{session_id}"]
mention = "@{path}"
```

Reap leaves pinned and snoozed families, and any
worktree with uncommitted or unpushed work, alone.

[CONTRIBUTING.md](CONTRIBUTING.md) covers working on agent-inbox, and
[docs/rex-quirks.md](docs/rex-quirks.md) records what Rex and the harnesses
were seen to do.
