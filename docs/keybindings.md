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
| `u` | wake a snoozed agent, or restore a settled one; on any other row, bring back the one just settled or snoozed |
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
| `R` | relaunch, once a pill says a new agent-inbox is installed |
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

`n` in the list, or `agent-inbox new`. The fields go prompt, Directory, then
Harness, Name, Rex session, Model, Effort, Permissions, Worktree and Start.

| Key | Action |
|---|---|
| `Ctrl-S` | start the agent, from any field |
| `Ctrl-O` | start it and show its tab |
| `Tab` `Shift+Tab` | next / previous field |
| `↓` `↑` | next / previous field; in the prompt, move between its rows (`↑` on the first row stays put) |
| `←` `→` `h` `l` `Space` | change a choice |
| `Enter` | a newline in the prompt; open the picker on Directory; next field elsewhere |
| `Esc` `Ctrl-C` | close the form, asking first when there is a prompt to lose |
| `Ctrl-V` | paste an image from the clipboard into the prompt |

In the prompt and Name, `Ctrl-A` `Ctrl-E` go to the start and end of the line,
`Ctrl-U` `Ctrl-K` delete to them, and `Ctrl-W` deletes the word before the
cursor. `Option-←` `Option-→` (or `Ctrl-←` `Ctrl-→`, `Meta-b` `Meta-f`) move by
word, `Option-Backspace` deletes a word, and `Meta-d` the word after it. The
Option keys need Rex's Option key setting to send Alt; where it types special
characters instead, use the Ctrl forms.

On Directory, `←` `→` step through the directories agents started in lately.
`Enter` opens the picker, which lists `.` (keep this directory), then the
recent ones, then the directory's own; `↓` `Enter` takes the last other
directory. Typing a name matches the recent directories as well as the ones
here, recent first. `→` or `Tab` goes into a directory, `←` or `Backspace`
after a `/` goes up, and `Esc` closes the picker as it was.

The Worktree row names the branch a worktree will be made on. The form
starts on the directory, harness and picks last started from it, except a
permission mode that skips asking (`bypassPermissions`, `danger-full-access`,
`force`), which goes back to the default each time. If the agent fails to
start, the form comes back as you left it with the error at the bottom.
