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
| `u` | wake a snoozed agent, or restore a settled one |
| `x` | settle: close its tab |
| `d` | show a rexdiff beside the agent; with several open pull requests, pick which layer (`1`–`9`, `d` for the first) |
| `a` | set an alias |
| `o` | open the pull request in the browser |
| `y` | copy the pull request's link |
| `P` | link a pull request by hand (empty clears) |
| `Ctrl-x` | delete the family, its worktrees and branches (asks `y` first) |
| `/` | filter; `Esc` clears |
| `U` | upgrade with Homebrew, once a pill says a new release is out |
| `R` | relaunch, once a pill says a new agent-inbox is installed |
| `q` | quit (`Esc` too, with `--modal`) |
