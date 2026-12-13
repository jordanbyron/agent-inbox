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

Then run `agent-inbox` in a Rex pane. There is nothing else to do: it puts
its actions in Rex's config, and the Agent Inbox commands are in Rex's
palette with `cmd+i` opening their menu. The list says so once.

## Rex actions

agent-inbox installs its actions the first time it runs, and brings them up
to date after each upgrade. It writes two things beside Rex's `init.lua`:

- `agent_inbox.lua`, the actions themselves. agent-inbox owns this file and
  rewrites it after each upgrade, then has Rex reload its config.
- A block in `init.lua`, between `-- >>> agent-inbox >>>` and
  `-- <<< agent-inbox <<<`, that loads the file. agent-inbox rewrites only
  what is between those two lines.

The keys are yours. The install puts a few under the block to start you off,
and never touches them again:

```lua
rex.bind("cmd+i", "agent_inbox_menu")
-- rex.bind("cmd+shift+i", "agent_inbox_modal")
-- rex.bind("left", agent_inbox.left_arrow)
```

A snippet pasted from an older `agent-inbox lua` is replaced by the block,
with the keys you chose kept. Before it changes `init.lua`, agent-inbox has
Rex load a copy of the result, and it keeps the old file as
`init.lua.agent-inbox.bak`. It won't edit an `init.lua` whose agent-inbox
lines it can't tell from yours, such as a pasted snippet you have edited;
`agent-inbox lua status` says which lines are in the way.

Only a binary from Homebrew or `go install` installs unasked. A build in a
checkout offers to with `I` in the list, or does it when told:

```
agent-inbox lua status
agent-inbox lua install [--dry-run]     --dry-run shows the diff
agent-inbox lua uninstall [--dry-run]   leaves your keys, and stays uninstalled
agent-inbox lua                         the actions as a snippet, to keep by hand
```

After an uninstall nothing is installed again until you run
`agent-inbox lua install`. Setting `rex_actions = false` in the config also
stops the installs and the updates.

## Commands

```
agent-inbox                 the list
agent-inbox --modal         the list, closes on Esc or when you pick an agent
agent-inbox new             the new-agent form, or flags for scripts
agent-inbox open|snooze|wake|pin|settle|restore|alias|link|pr|delete [AGENT]
agent-inbox ls --json       the rows, for other tools
agent-inbox reap [--dry-run]
agent-inbox lua install     Rex actions, in init.lua and kept current
agent-inbox watch           the watcher; other commands start it for you
```

A verb with no agent acts on the agent in the current Rex block. Settling or
snoozing closes an agent's tab, and waking or restoring brings it back. Only
a settle moves an agent to Settled: one whose tab closes any other way, by
hand or with its Rex session, stays where it was, marked closed, until you
open it again or settle it.

## Keys

`j` `k` move, `Enter` shows the agent, `n` starts a new one, `/` filters and
`q` quits. In the new-agent form, type the prompt and press `Ctrl-S`. Before
that, `Tab` and `←` `→` pick a recent directory, and `Tab` and `←` `→` again a
recent harness, model and effort; or type a few letters on either to find one,
past picks first.
[docs/keybindings.md](docs/keybindings.md) lists them all, the form's too, and
says what the list's colors mean.

### Subscription usage

The form's title row shows how much of its subscription the chosen harness
has used, `5h 12% · 7d 41% used`, from what it last reported. Codex writes
it in its session logs. Claude Code hands it only to its status line, so
save it from your status line script for the form to read:

```bash
input=$(cat)
limits=$(echo "$input" | jq -c '.rate_limits // empty')
[ -n "$limits" ] && echo "$limits" > ~/.claude/rate_limits.json.tmp && mv ~/.claude/rate_limits.json.tmp ~/.claude/rate_limits.json
```

agy and Cursor keep no record of it, so the row stays empty for them.

## Config

`~/.config/agent-inbox/config.toml`:

```toml
sort = "default"            # or "activity"
fold_working = false        # agents at work go under Working
reap = false                # delete families settled for 14 days
rex_actions = true          # install the Rex actions, and keep them current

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
default_effort = "high"     # to name; claude, codex and cursor are read from their settings
worktree = false            # for a harness that makes its own checkout

[harnesses.prguide]         # checks out each pull request itself; the prompt is the PR
app      = "prguide"
start    = ["prguide", "start", "--here", "--session", "{session_id}", "{prompt}"]
resume   = ["prguide", "start", "--here", "--session", "{session_id}"]
worktree = false
```

The new-agent form only lists harnesses whose `start` program is on `PATH`.
A harness with `worktree = false` never gets a worktree: the form leaves the
toggle out, and `agent-inbox new --worktree` with it is an error.
Reap skips pinned and snoozed families, and any worktree with uncommitted or
unpushed work.

[CONTRIBUTING.md](CONTRIBUTING.md) covers working on agent-inbox, and
[docs/rex-quirks.md](docs/rex-quirks.md) logs Rex and harness quirks we ran into.
