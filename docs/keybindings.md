# Keybindings

The list's keys. A chord such as `gg` or `za` is two keys pressed within a
second.

The mouse works too: a click on a row shows that agent, or opens the fold,
as `Enter` would, and the wheel moves the cursor. Hold Shift (Option in some
macOS terminals) to select text instead.

| Key | Action |
|---|---|
| `j` `k` | move down / up |
| `gg` `G` | first / last row |
| `Ctrl-d` `Ctrl-u` | half page down / up (`Ctrl-f` `Ctrl-b` full page) |
| `Enter` `l` | show the agent's tab, or open the fold |
| `Tab` `Shift+Tab` | next / previous section |
| `h` | close the fold |
| `za` `zo` `zc` | toggle / open / close the fold under the cursor |
| `n` | new agent |
| `t` | pin / unpin |
| `s` | snooze: `1` 15m · `2` 1h · `3` tomorrow 9am · `4` until woken · `5` custom · `p` until PR |
| `u` | wake a snoozed agent, or restore a settled or closed one; on any other row, bring back the one just settled or snoozed |
| `x` | settle: close its tab |
| `a` | set an alias |
| `o` | open the pull request in the browser |
| `y` | copy the pull request's link |
| `P` | link a pull request by hand (empty clears) |
| `Ctrl-x` | delete the family, its worktrees and branches (asks `y` first) |
| `/` | filter; `Esc` clears |
| `b` | group by: `s` next step · `r` repository · `h` harness · `n` nothing |
| `f` | show only the repository of the row under the cursor; `f` again or `Esc` shows them all |
| `U` | upgrade with Homebrew, once a pill says a new release is out |
| `I` | dismiss the pill that says the Rex actions were installed, or install them where a pill offers to |
| `q` | quit (`Esc` too, with `--modal`) |

## Reading the list

The agents that have stopped and don't need you sit between Needs you and
Working, split into sections. `b` picks what splits them: the next step each
one wants from you (the default), its repository, its harness, or nothing,
which lists them under one Active heading. A next step, a repository or a
harness folds like any other section; Active, as ever, does not. Grouped by anything but the next step, an agent at work stays
beside the others of its repository or harness, unless `fold_working` put it
under Working. `group_by` in the config sets what the list opens with.

`f` narrows every section to the repository of the row under the cursor, the
pinned, snoozed and settled ones too, and the footer names it until `f` or
`Esc` brings the rest back. It works with any grouping and with `/`.

A row that changes state, or that is new, lights up in the color of where it
went (red needs you, green done, blue otherwise) and fades over three seconds,
with a bar in the left margin for the first half. With no color, the bar alone
marks it.

The age of a row waiting on you (asking, failed, or done in Needs you) warms
as it ages: dim under 5 minutes, yellow from 5, orange from 30, bold red from
2 hours. A working agent's age stays dim. A list narrower than 60 columns
shows only these ages, at the right edge.

A narrow list shows a pull request as its number, in the color of its state,
and one mark for its health: `✗` checks failing, `±` changes requested, `≠`
conflicts, `✓` ready to merge.

## The new-agent form

`n` in the list, or `agent-inbox new`. Under the prompt, one sentence says
what Start will do, each pick in it a field you can land on:

> In ~/code/app, start ✳ claude opus 5.5 · high effort as “Fix it” in this
> session, with default permissions, on a new worktree fix.

The fields go prompt, Directory, the runner (harness, model and effort),
Name, Rex session, Permissions, Worktree and Start, the ones changed most
first. A pick is dim at its default and bright once changed; the focused one
is drawn reversed, which shows without color too. The row under the sentence
holds the focused field's choices. On a narrow terminal the sentence says
less: "here" for this session, no branch, and default permissions left out
until you land on them.

| Key | Action |
|---|---|
| `Ctrl-S` | start the agent, from any field |
| `Ctrl-O` | start it and show its tab |
| `Ctrl-W` | toggle Worktree from any field when the Worktree row is available |
| `Tab` `Shift+Tab` | next / previous field |
| `↓` `↑` | next / previous field; in the prompt, move between its rows (`↑` on the first row stays put) |
| `←` `→` `h` `l` `Space` | change a choice; on Directory and the runner, step through recent ones |
| `Enter` | a newline in the prompt; open the picker on Directory or the drawer on the runner; next field elsewhere |
| `Esc` `Ctrl-C` | close the form, asking first when there is a prompt to lose |
| `Ctrl-V` | paste an image from the clipboard into the prompt |

In the prompt and Name, `Ctrl-A` `Ctrl-E` go to the start and end of the line.
`Ctrl-U` and `Ctrl-K` delete to the start and end of the line.
`Option-←` `Option-→` (or `Ctrl-←` `Ctrl-→`, `Meta-b` `Meta-f`) move by
word, `Option-Backspace` deletes a word, and `Meta-d` the word after it. The
Option keys need Rex's Option key setting to send Alt; where it types special
characters instead, use the Ctrl forms for movement.

On Directory, `←` `→` step through the directories agents started in lately.
Typing a name finds one: a list under the sentence narrows as you type, the
directories picked most often and lately first, then the git repositories
beside them, matched letters underlined. The last part of the path counts
most, so `bil` finds `~/code/billing`. `↑` `↓` move, `Enter` takes the pick,
`Tab` takes it and moves on, `Ctrl-S` takes it and starts, and `Esc` leaves
the directory as it was. Typing `/`, `~` or `.` instead opens the picker on
that path. `Enter` opens the picker, which lists `.` (keep this directory), then the
recent ones, then the directory's own; `↓` `Enter` takes the last other
directory. Typing a name matches the recent directories as well as the ones
here, recent first. `→` or `Tab` goes into a directory, `←` or `Backspace`
after a `/` goes up, and `Esc` closes the picker as it was.

The runner is a harness with its model and effort, chosen as one since a
model belongs to a harness. At their default the model and effort are named
by what the harness will really start on, dim, and the drawer reads
`default (opus 5.5)`. For Claude Code that comes from `ANTHROPIC_MODEL`, the
`model` and `modelSettings` in its managed, project and user settings, and
`CLAUDE_CODE_EFFORT_LEVEL`; for Codex from `model` and `model_reasoning_effort`
in `~/.codex/config.toml`. An alias such as `opus` shows its pinned
version when `ANTHROPIC_DEFAULT_OPUS_MODEL` is set in the environment or
Claude Code settings. Otherwise the form uses the most recently fetched
local Claude Code catalog, including provider overrides. If the catalog
lacks the alias, the form uses the first reply from the newest agent
started on that alias, or shows the bare alias without a matching reply.
What can't be told reads "default model" or "default effort".
`←` `→` on it step through the combinations
started before, most recent first, then each harness's default. Typing finds
any combination the harnesses allow, the ones started before first: each word
may match the harness, model or effort in any order, so `op hi` and `hi op`
both find opus at high effort and `cod` finds Codex at its defaults. The keys
are Directory's. `Enter` with nothing typed opens a drawer with a column each, on the model: `←` `→` move between the
columns, `↑` `↓` change the one you are on, and changing harness keeps the
model and effort only where the new harness offers them. `Enter` or `Esc`
closes it, `Tab` closes it and moves on, and `Ctrl-S` starts from it. So the
usual start is: type the prompt, `Tab` `→` to a recent directory, `Tab` `→` to
a recent runner, `Ctrl-S`; or `Tab`, a few letters of the repository, `Tab`, a
few of the runner, `Ctrl-S`.

The Worktree row names the branch a worktree will be made on. It shows
only in a git repository, and never for a harness set to `worktree = false`.
The form starts on the directory, harness and picks last started from it, except a
permission mode that skips asking (`bypassPermissions`, `danger-full-access`,
`force`), which goes back to the default each time. If the agent fails to
start, the form comes back as you left it with the error under the sentence.
When Start refuses a field, the ✗ and the reason sit under that field's
token.
