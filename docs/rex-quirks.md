# Rex quirks

What Rex and the harnesses were seen to do, as opposed to what their docs
say. Each entry was observed on 2026-11-23 with Rex 0.1.0-preview.21 (API
revision 18), Claude Code 2.1.331, Codex 0.165.0 and agy 1.5.14, unless it
or its section says otherwise. Much of it was seen against a server that
reported API revision 10 while the CLI was revision 18. Add the version and
date to anything new.

## The Rex CLI and API

- `rex` is on `PATH` only inside a Rex pane, which also gets `REX_BIN_DIR`.
  [Versions and environment](#versions-and-environment) says where it is
  elsewhere.
- The API describes itself. `rex api list` names every method, `rex api
  describe METHOD` prints its schemas, and `rex api call -s SESSION METHOD
  JSON` calls it. `session.describe_block` lists the methods and events one
  block offers.
- A terminal block's own methods go through `block.method`:
  `rex api call -s SESSION block.method '{"block_id":"…","method":"program_status"}'`.
- Status is per block. `rex api list` has no call that returns every
  block's status, so a watcher asks each block once and then follows the
  block events `program_status_changed` and `program_status_removed`.
- `program_status` returns `records`, each with `state`, `app`,
  `effective_app`, `updated_at` and an `owner` (`pid`, `name`), plus `kind`,
  `msg`, `title` and `id` when the program sent them. The root record has no
  `id`.
- A block's label is set at creation with `rex run --label` or later with
  `session.set_block_label`, and comes back in `session.list_blocks`.
- `rex new LABEL -- COMMAND` makes a session that no window of the app is
  showing, which is a quiet place to run a probe. `rex kill LABEL` removes it.
- A `rex api call` took about 20 ms here.
- `-s` takes a session's id or label and attaches before the call, which
  every session method needs.
- A failed call prints
  `Error: stream response "control-3" failed: MESSAGE (status=404 code=not_found)`
  on stderr. It exits 1 for `bad_request` and `not_supported`, and 3 for
  `not_found`. The CLI's own lookup prints `Error: session target "x" not
  found`, with no code, and also exits 3.
- `rex capture --unwrap` joins soft-wrapped lines, so a long link comes back
  on one line.
- `rex capture` defaults to `--format=text`, which strips OSC 8 hyperlink
  targets and returns only the visible label (so a rendered Markdown link like
  `PR #1156` loses its URL). `--format=vt` with `--trim --unwrap` keeps
  soft-wrapped lines unwrapped, normalizes both BEL- and ST-terminated OSC 8
  hyperlinks to ST (`ESC ] 8 ; params ; URI ESC \`), and emits CSI
  cursor-forward (`ESC [ N C`) for unwritten cell gaps where `--format=text`
  emits spaces. Seen 2026-12-14 with 0.1.0-preview.25 (API revision 24).
- `rex capture --format=html` closes an OSC 8 link's `</a>` inside the first
  span of the next line, so a browser underlines that line's leading spaces
  too. Moving each `</a>` back before the `</div>` ahead of it fixes the
  picture. Seen 2026-12-04 with the CLI at 0.1.0-preview.25.

## What each harness reports

All three report OSC 7501 with no hook or setting.

| | Claude Code | Codex | agy |
|---|---|---|---|
| `app` | `claude-code` | `codex` | `antigravity` |
| At work | `working` | not seen | not seen |
| Permission prompt | `blocked`, `kind: permission`, `msg: "approve Bash: curl -sI https://example.com"` | not seen | not seen |
| After a declined prompt | `idle` | not seen | not seen |
| Startup trust prompt | not seen | no record at all, on "Hooks need review" | `blocked`, `kind: permission`, `msg: "Trust this folder?"` |
| Failed turn | not seen | `error` | not seen |
| Sub-agent | a child record: `id` is the sub-agent's id, `title` its description, `state: working` | not seen | not seen |
| Background shell | a child record like a sub-agent's, with the shell's description as `title` | not seen | not seen |

- A Codex stopped on its hooks prompt has no status record, so it reads as
  `starting` until someone answers.
- Claude Code's status passes through a pty relay unchanged: a session
  attached with `claude-inbox attach` reports the same records, with the
  relay's process as `owner`.
- Claude Code's child records carry nothing that says whether one is a
  sub-agent or a background shell (`run_in_background`), only the id's
  shape: a sub-agent's is `a` and 16 hex digits (`a1b2389aa90b5323d`), a
  shell's `b` and 8 characters (`b0fd2i0fk`), the same id Claude Code shows
  for the background task. A shell a sub-agent starts lands on the parent's
  block too. One block had two sub-agents and three shells open at once.
  Seen 2026-12-05 with Claude Code 2.1.337 and the CLI at 0.1.0-preview.25
  (API revision 24).
- When a background shell ends, Claude Code clears its record
  (`program_status_removed`, reason `clear`); it never reports `done` or
  `idle` for it. A sub-agent's record goes the same way the moment its
  turn ends. One that ended its turn to wait on its own background shell
  was cleared, and was reported `working` again a second later when the
  shell's end woke it. So a finished child is never left behind, and a
  child record from Claude Code is always open work.
- Claude Code draws on the alternate screen (`modes` returns `"screen":
  "alternate"`), so `rex capture` gives the visible screen and little else.
- `cursor-agent` returned empty `program_status` (`records: []`) while its
  `process` block method reported `argv0` ending in `cursor-agent`, `pid`
  and `cwd` (observed on 2026-12-09).

## Session ids

- Claude Code accepts `--session-id UUID` and `--name` at start. For an
  already-running session, it writes `~/.claude/sessions/<pid>.json`
  (`sessionId`, `cwd`, `startedAt`) and transcripts under
  `~/.claude/projects/<encoded-dir>/<session-id>.jsonl`, where characters
  outside `[a-zA-Z0-9-]` become `-` (observed on 2026-12-09).
- Codex has no start flag for a session id or name. `codex resume` takes a
  session id or a session name.
- agy resumes with `--conversation ID` and has no start flag for choosing it.

For Codex and agy the harness learns the id after the start, from the files
each harness writes, matched on the agent's directory and start time:

- Codex writes `~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl`, whose first
  line holds the session's `id`, `cwd` and `timestamp`.
- Codex 0.178.0 (2026-12-16) wrote a Guardian review rollout 14 seconds
  after the conversation in the same directory. Its first line had
  `payload.source` set to `{"subagent":{"other":"guardian"}}`. Picking the
  newest rollout saved the review's id for restore. Exclude subagents
  when looking up the conversation.
- agy writes `~/.gemini/antigravity-cli/log/cli-YYYYMMDD_HHMMSS.log` for
  every run, named for its start in local time, with the workspace and a
  `Created conversation ID` line. Its `conversation_summaries.db` is no use:
  `sqlite3 -readonly` fails to open it, and it leaves `workspace_uris` empty
  for a short conversation.

## Versions and environment

- The CLI and the server it talks to can be different builds. The app's
  bundled `rex` was revision 18, the running server revision 10, and they
  worked together for everything below.
- Inside a pane, `REX_BIN_DIR` pointed at the server's own copy,
  `~/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS`,
  whose `rex version` said revision 10. That is why `FindBinary` tries it
  first.
- Processes started from `init.lua` via `rex.exec` or `rex.exec.start` run in
  the Rex server's environment, which has `HOME` and `REX_SERVER` set, no
  `REX_BIN_DIR`, and no `rex` on `PATH`. On 2026-11-25, build 2116 renamed
  `/Applications/Rex Beta.app` to `/Applications/Rex.app`, breaking every
  `init.lua` helper (`hold-focus`, `snooze`, `pin`, `settle`) that fell back
  to the old bundle path. `FindBinary` now checks the staged server copy under
  `HOME` before `/Applications/Rex.app` and `/Applications/Rex Beta.app`.
- A pane also gets `REX_SESSION` and `REX_BLOCK` as ids (`session:<uuid>`,
  `block:<uuid>`) and `REX_SERVER` as a `unix://` URL of the socket.
- From 0.1.0-preview.23 (API revision 19, seen 2026-11-25) a pane gets
  `REX_BLOCK` but no `REX_SESSION`. `-s` takes a block id and attaches to
  the session holding it, and `session.view` on it returns the real
  `session_id`, which is how `rex.FindPane` learns the session.
- `session.set_window_label` relabels a tab, up to 128 characters; an empty
  label restores the default made from the window's id.
- A terminal block's `command` runs through the user's shell as a login
  shell, which skips `~/.zshrc`. With `~/.local/bin` added to `PATH` only
  there, `claude` failed with `zsh:1: command not found: claude`. The
  option `interactive: true` reads `~/.zshrc` too, and finds it. Seen
  2026-11-28 with server build 2181 (API revision 24). The `new` form's
  layer hit it too: a git checkout hook it set off ran macOS's Ruby 2.6
  and found no `pnpm`, both of which asdf adds in `~/.zshrc`. Seen
  2026-12-03 on 0.1.0-preview.27 (API revision 31).
- `interactive: true` pays full `~/.zshrc` startup on every block (~285 ms
  with oh-my-zsh, asdf, direnv and fzf; longer on heavier dotfiles) and can
  print banners before the program starts. `shell: "none"` still runs
  `login(1)` and prints `Last login:` (~71 ms) unless `login: false` is
  also set (~38 ms). With `shell: "none"` and `login: false`, Rex still sets
  `HOME`, `USER`, `SHELL`, `TERM`, `REX_BLOCK`, `REX_SERVER`, `REX_BIN_DIR`
  and a minimal `PATH` (`REX_BIN_DIR:/usr/bin:/bin:/usr/sbin:/sbin`). Seen
  2026-12-03 on 0.1.0-preview.27 (API revision 31). `agent-inbox` therefore
  uses `shell: "none"` and `login: false` for its own UI blocks (`OpenLayer`,
  `Park`, and the Lua snippet's `running`), caches the user's interactive
  login `PATH` in the state directory, and keeps `interactive: true` only on
  agent windows (`newWindow`).
- `server.status` gives `host_id`, which stays the same across restarts, and
  `instance_id`, which is new for every server process.

## OSC 7501

- The sequence is `ESC ] 7501 ; key=value:key=value ESC \`, and `msg` and
  `title` are base64 (the protocol is at
  https://www.superlogical.com/rex/docs/build/program-status.md). Checked
  from `sh`:
  `printf '\033]7501;state=blocked:kind=permission:app=claude-code:msg=YXBwcm92ZSBCYXNoOiBscw==\033\\'`.
  `program_status` and the event return `msg` decoded:
  `"approve Bash: ls"`.
- `id=task1:progress=40:title=…` makes a child record with an integer
  `progress`. A child with no `app` comes back without one but with the
  root's `effective_app`.
- When a program exits, a `working` root record goes with
  `program_status_removed` and reason `child_exited`. A `done` record stays.
- `state=clear:id=a` removed child `a/b`, and the event listed only `a/b`,
  since `a` had never been reported.
- Closing a block sends no `program_status_removed`. A watcher drops the
  block's records on `block_closed`.

## Events

- Plain `rex events --json` leaves out `block_event`, so it carries no
  status. `--all` adds block events and client events for every session,
  over one connection. `-s` follows one session.
- Each line is `{"type", "payload"}`. Session-scoped events come as
  `session_event` with `payload.session_id` and `payload.event`, and a
  block's own events as a further `block_event` with `block_id`,
  `creator_name`, `name` and `payload`.
- Seen at the top: `session_created` (`session.session_id`,
  `session.label`), `session_destroyed` (`session_id`), `client_joined`
  (`client`), `client_left` (`client_id`).
- Seen in `session_event`: `block_created` and `block_closed` (`block_id`),
  `block_owner_changed` (`block_id`, `owner` or `previous`, `reason`),
  `window_created` (`window_id`, `label`), `window_closed` (`window_id`),
  `window_label_changed` (`window_id`, `label`), `active_window_changed`
  (`window_id`), `session_label_changed` (`label`), `session_view_changed`
  (`revision`), and `client_connected` / `client_disconnected`
  (`client_id`, `principal`).
- Seen in `block_event`: `program_status_changed` (`id`, `""` for the root,
  `record`, `reason: "report"`), `program_status_removed` (`ids`,
  `reason`), `child_exited` (`exit_code`, `error`), `process_changed`,
  `title_changed` and `pwd_changed`.
- `session.focus_block` sends `active_window_changed` and then
  `session_view_changed`. rexuikit saw only the second on revision 7.
- Every CLI call shows up as a `client_joined` and a `client_left`, plus a
  `client_connected` and `client_disconnected` in each session it attaches
  to, and that includes the inbox's own calls.
- `block.close` and a program exiting send `block_closed`, then
  `window_closed` if it was the window's last block. `session.close_window`
  sends `window_closed` first, then `block_closed`.
- `rex kill` sends `block_closed` for each block, then
  `session_destroyed`, with no `window_closed`.
- Relabeling a block sends only `session_view_changed`.
- Not seen: what `rex events` does when the server stops. Its help says it
  runs until the server disconnects, and the client treats any exit it
  didn't cause as the stream ending.

## Block ownership

- A block made by `rex run` or `session.new_window` is owned by the CLI's
  connection (`block_owner_changed`, reason `create`). It is let go when
  that connection closes (reason `disconnect`, no new owner).
- A block made with its session, by `session.create` with
  `initial_windows` or by `rex new`, still names the CLI's client as owner
  after the CLI exits, though `client.list` no longer lists that client.
  `Client.Start` therefore makes an empty session and then a window in it.
- On 2026-11-29 (server 0.1.0-preview.25, Rex for iOS 0.1.1), the iPhone
  app owned both blocks of a tab `agent-inbox new` had made: the agent's,
  from `session.new_window`, and the parked inbox's, from
  `session.new_split`. That was seen after the fact, so it shows the app
  claimed both, not when it did or that the split's block began with no
  owner. It still owned them after its `connection_state` turned `lost`.
- `rex api describe` says `session.own_block` (mode `take`, or `request`
  for blocks with no owner) lets any client claim blocks and
  `session.disown_block` lets them go. Neither was tried, nor whether an
  app still showing a block takes it back once another client takes it
  and leaves.

## Blocks and processes

- `process` returns `child` and `foreground` while the program runs, each
  with a `cwd`. After it exits, in a `--keep-open` block, only `last_exit`
  (`exit_code`, `error`) and `home` are left.
- A block running the default shell has `login` (as root, with no `cwd`) as
  its `child` and the shell as `foreground`.
- `pwd` returns `{"pwd": "file://host/path"}` once the shell has sent OSC 7,
  and `{}` from a plain `sh`.
- A Claude Code agent that opens a sub-agent with a plain `rex split` (seen
  2026-11-28, labelled `opus-5.5-review`) leaves nothing on the new block
  that names the agent that opened it: the `owner` and `creator_name` are
  the app's and the terminal's, as for any pane. Only the tab and the
  working directory tie them, which is what the watcher adopts it by.

## Apps

- Rex.app attaches to every session, even one made with `rex new` that no
  window shows, so `client.list` lists those sessions in its `session_ids`.
  The app also has a second connection with no `info`.
- Remote Control was on for this server (`client.perform` of
  `client.update.status` succeeded), so the refusal wasn't seen again.
  `ErrRemoteControlOff` matches the text claude-inbox recorded on 0.1.0,
  `Rex.app is not accepting actions. Turn on Remote Control in its Settings
  under Rex Server.`; its code is assumed to be `refused`, which
  `client.perform` documents for a declining client.

## Which tab an app shows

Checked by switching the app between two throwaway sessions with
`client.perform` of its own `session.select`, `session.next`,
`session.previous` and `client.tab.next`, while following `rex events
--all --json`.

- No method says. `client.list`, `client.inspect` (whose `actions` list the
  app's actions, none of which report state) and `session.list_clients`
  give the sessions an app is attached to, which for Rex.app is all of
  them.
- A session's `active_window_id` is the server's, not the app's. After
  `client.tab.next` in the app, the app showed the other tab and
  `session.view` still named the first, and no `active_window_changed`
  came. Only server calls such as `session.focus_block` or `new_window`
  with `focus` move it.
- What does follow the app: each time it displays a block it sizes it,
  even at the same size, and that comes out as a `size_changed` block
  event whose payload names the app as `owner` (and its pid under
  `principal`). Every tab change and session change above sent one for
  the block of the tab now showing, and none for the tab left behind.
  Only one-block tabs were tried.
- The first time the app displays a block someone else owns, it takes it
  first (`block_owner_changed`, reason `take`). It keeps ownership after
  it moves on, so ownership says which blocks it has shown, not which it
  shows.
- `client.perform` sends a top-level `client_performed` event with the
  app's `client_id` and the `action`, but not its `args`, so it can't say
  which session was selected.

- A second window of the app (`client.window.new`) sizes its blocks under
  the same client id and pid as the first, and the payload carries only
  `columns`, `rows`, the cell size, `owner` and `principal`. Nothing says
  which of the app's windows sized a block. Checked on 2026-11-23.

The watcher therefore counts a tab as seen while it is the last one an app
sized a block in, and with no `size_changed` from an app yet, nothing is
seen. An app can have several windows of its own, each showing a tab; only
the last one it sized counts, which errs toward Needs you. Auto-settle
waits until every connected app has sized a block since the watcher's
last scan, at startup or after the stream reconnects, since until then a
tab on screen looks like one that isn't. That doesn't cover a tab in an
app's other window, which Rex gives no way to tell apart.

- Rex.app on the Mac stays connected with every window closed, and then
  sizes nothing. If it has no window open when the watcher scans, at
  startup or after a reconnect, it holds auto-settle for every family until
  it opens one or leaves; the watcher logs each family it holds, and again
  when the apps holding it change. If instead it closes its last window
  after it was heard, the tab it last sized still counts as shown, so that
  family alone is held, with nothing logged. Nothing in `client.list` or
  `client.inspect` says the app has no window, and `client.perform` of
  `session.select`, or even `client.window.new`, fails with `Rex has no
  window to act in.` (code `not_supported`). Seen on 2026-11-29 with server
  0.1.0-preview.25 and Rex.app 0.1.0-preview.37.

## The left arrow and the harnesses' agents views

Observed on 2026-11-24 against the same server (API revision 10), with
Claude Code 2.1.331, Codex 0.165.0 and agy 1.5.14, in a throwaway session.

- With an empty composer, Claude Code's last screen line ends in
  `← 4 agents` (after `⏸ manual mode on · ` or `⏵⏵ auto mode on (shift+tab
  to cycle) · `, and `esc to interrupt · ` while it works). Codex's last
  line is `← for agents · ? for shortcuts`. Left then opens each one's own
  agents view, and Esc comes back.
- Both drop the hint once the composer has text, during a permission
  prompt, while the slash menu or a dialog such as `/model` is up (Claude
  Code's `/model` takes ←/→ for effort), and while Codex shows `esc again
  to edit previous message`. Both keep it while the agent works.
- The hint beats an empty composer line as the signal: Claude Code fills an
  empty composer with a placeholder (`Try "edit <filepath> to…"`) or a
  suggested prompt (`commit it`), and shows the hint all the same.
- Both run on the alternate screen, so `format` returns one screen of text,
  about 10 KB for Claude Code at 221 by 51.
- agy shows no such hint, and left at its empty prompt does nothing.
- A `left` binding's `fn(ctx, ev)` runs for `press` and `repeat`, never
  `release`. `ev` holds `action`, `key` (`arrow_left`), `keybinding`
  (`left`), `physical_keybinding` (`[ArrowLeft]`), `mods`, `text`,
  `block_id`, `session_id`, `source` (`input`), `type` (`key`) and the raw
  `payload`; `ctx` held `session_id` and `block_id`. Returning false sent
  the key on: `echo abc`, a press and a repeat, then `X` gave `echo aXbc`.
- A function that raises, or runs past 5 seconds, swallows the key.
  `rex.block.call` doesn't raise: on a bad block it returns nil and the
  error.
- `client.set_script` loads Lua for the calling connection only, and
  `client.key` sends that connection a key, which goes through its script's
  bindings and then the config file's. That runs a binding without
  touching init.lua: load the script and send keys from one `rex do`
  script. `rex.action` in such a script is accepted but not offered.
- Through `client.key`, left with nothing bound, or bound to a function
  that only returns false, took under 0.1 ms. With agent-inbox's check it
  took 0.03 ms in a shell (one `program_status`), 0.1 ms in Codex and 0.33
  to 0.39 ms in Claude Code (`program_status` and `format`). Each is the
  mean of 200 presses.
- Not checked: a key pressed in Rex.app reaching a binding in init.lua,
  since that needs `rex config reload`. `client.keymap` reports a key bound
  to a function as `client.key.forward`, so the app sends it through
  `client.key`, the path measured above.

## Focus after a palette action

Observed on 2026-11-24 with Rex Beta 0.1.0 (2061) and server API revision 18,
with Focus Follows Mouse off.

- Opening a floating layer from a key binding (`left` arrow calling
  `session.new_layer` with `focus = true`) leaves keyboard focus in the new
  modal.
- Opening the same layer from `rex.ui.pick` focuses the new block on the
  server right away, then 164 to 212 ms later Rex.app sends a view change
  that returns focus to the block the palette opened over. Queuing
  `session.select` with `rex.client.queue` did not prevent it.
- Calling `session.focus_block` on the new block after that view change
  moves Rex.app's keyboard focus back into the modal and sticks.
- `init.lua` has no timers (`rex.after`, `rex.every`, `rex.sleep` and
  `rex.wait` are nil, and `rex.on` warns without registering), so the
  snippet starts `agent-inbox hold-focus` with `rex.exec.start(..., { detach = true })`
  to watch for that bounce for up to one second and refocus the target once.

## Option and Ctrl arrows

Observed on 2026-12-03 with the server at 1.0.0, through `rex send-key` in a
throwaway session, read with `od -c` under `stty raw`.

- `alt+left` and `alt+right` arrive as `ESC [1;3D` and `ESC [1;3C`,
  `alt+backspace` as `ESC DEL`, and `alt+b` as `ESC b`. Bubble Tea reads them
  as `alt+left`, `alt+right`, `alt+backspace` and `alt+b`, so the form's word
  keys work; driving the form with them moved and deleted by word.
- Not checked: a physical Option key in Rex.app. Its Option key setting can
  send Alt or type special characters, and only the first reaches the form as
  Alt.

## Floating layer sizes

Observed on 2026-12-04 with the server at 0.1.0-preview.25, through `rex api`
in a throwaway session.

- `session.new_layer`, `session.resize_layer` and `session.view` give a
  layer's bounds only as `[x, y, w, h]` fractions of its window. Nothing in the
  API, nor in an action's `ctx`, says how big a window is in cells or pixels.
- The block method `size` (`com.superlogical.terminal.size`) does say a
  terminal's columns and rows, and its cell size in pixels. So a block learns
  its window's size in cells by dividing its own size by its layer's
  fractions. agent-inbox's form does that to shrink the layer it opens in to
  92 by 26 cells, centered, which is about 0.29 by 0.29 of a 320 by 90 window.
- A client sizes a block to its rect. With no app attached, as in a session
  made with `rex new` for a test, a new layer's block stays 80 by 24 whatever
  its bounds, and `session.resize_layer` changes the bounds without changing
  the block; `com.superlogical.terminal.resize` sets it by hand.
- On 2026-12-12 `size` also answered with the block's `owner` client and
  a `desired` list of each client's `columns` and `rows`; `columns` was the
  owner's. A block the iPhone app owns is then sized to the phone, so
  dividing it by its share of the tab measures the phone's view, not the
  desktop's. Parking the inbox from such a pane (seen as the 50% cap, not
  read off the API) is why `ParkedFraction` ignores tabs under 100
  columns.
- `session.resize_layer` takes the new bounds at once and answers with
  nothing to read. The bounds must fit inside the window.
- Not checked: how Rex.app rounds fractions to cells, and whether it draws a
  border inside or outside a layer's bounds.

## The config file

Observed on 2026-12-03 with the 0.1.0-preview.25 CLI and server (API
revision 24), against a throwaway server started with `rex server run
--listen unix://… --state-dir … --restore=false` and `XDG_CONFIG_HOME` set,
which the CLI then reaches with `REX_SERVER` set to the same address.

- `rex config check --json` reports `path`, `exists`, the `actions` with the
  file and line that defined each, and `diagnostics` (`severity`, `message`
  and sometimes `source`, as `init.lua:3`). It needs no server. The path is
  `REX_CONFIG`, else `rex/init.lua` under `XDG_CONFIG_HOME` or `~/.config`,
  worked out by the CLI from its own environment. A server started with
  `--config`, or with another environment, reads a file the CLI doesn't
  name, and nothing in `server.status` says which: its `config` holds only
  a `generation` and a `hash`.
- `rex config check PATH` loads any file, and exits 1 when a diagnostic is
  an error, with the same JSON on stdout. A file that isn't there is
  `exists: false` with no diagnostics.
- The server doesn't watch the file. An edit did nothing for a minute, until
  `rex config reload`, which is the API's `server.config_reload` and returns
  `generation` and `diagnostics`. Its help says it tells every connected
  client that its keys may have changed; no app was connected to see it. A
  reload with errors keeps the last config that loaded, and one error
  anywhere in `init.lua` fails the whole file.
- The Lua is 5.1, and `require("name")` finds `name.lua` in the directory
  of the path Rex was given. With `init.lua` a symlink into another
  directory, modules are still found beside the link, not beside its target.
  Each load starts fresh: a module changed on disk is read again.
- `pcall(require, "name")` catches a missing module and a syntax error in
  one, which is how agent-inbox's block keeps the rest of `init.lua` loading.
- `rex.bind` to an action nothing defines is not a load error. `rex keymap`
  is where it shows.
- `rex actions` lists the actions of the config the server last loaded, and
  `rex keymap` the keys with the file and line that bound each.

## Cursor on-disk state

Observed on 2026-12-10 with `cursor-agent` 2026.12.10-878bda3.

- `cursor-agent` does not emit OSC 7501; Rex's `program_status` returns
  `{"records":[]}`.
- Chat metadata lives at `~/.cursor/chats/<md5(cwd)>/<chat-id>/meta.json`
  with `cwd`, `createdAtMs`, `title` and `isSubagent` (true for sub-agents,
  which leave `cwd` empty).
- Transcripts live at
  `~/.cursor/projects/<encoded-dir>/agent-transcripts/<chat-id>/<chat-id>.jsonl`.
  While a turn runs, the last line is a `user` or `assistant` entry. When a
  turn ends, Cursor appends `{"type":"turn_ended","status":"success"|"aborted"|"error"}`
  (with `error` text on failure), and removes that trailing line when a new
  turn starts.
- An `AskQuestion` prompt appears as an `assistant` `tool_use` entry named
  `AskQuestion`. Sub-agent transcripts live beside it under
  `subagents/<id>.jsonl` and use the same `turn_ended` convention.
- Tool permission prompts are not recorded on disk: `tool_use` is written
  before approval and no `tool_result` line is logged, so a pending approval
  looks the same on disk as a running tool.

## Subscription usage

Seen on 2026-12-13 with Claude Code 2.1.346, Codex 0.165.0 and agy 1.5.14.
Each harness answers without starting a turn or spending quota.

- Claude Code answers the SDK's `get_usage` control request on
  `claude -p --input-format stream-json --output-format stream-json --verbose`,
  in about 0.7 s, and answers even when stdin closes right after the request.
  Its `rate_limits.limits` list has a `session` and a `weekly` group, plus a
  weekly window per model where the plan has one (`scope.model.display_name`
  "Fable"). `--bare` can't be used: it never reads the OAuth login, so there is
  no subscription to report. `--setting-sources project` loads no user
  settings or hooks, but does load the working directory's `.claude/`
  settings and their hooks, with no trust prompt in `-p` mode, so it has to
  run in a new directory of its own, not a shared one like `/tmp`.
  `--no-session-persistence` leaves no transcript.
- Codex's `codex app-server` answers `account/rateLimits/read` after
  `initialize` and `initialized`, but quits when stdin ends without replying,
  so stdin has to stay open until the reply. A free plan has one 30-day
  window under limit id `codex`.
- agy prints `/usage` as JSON with `agy -p /usage --output-format json`.
  1.5.22 adds `agy usage --json`. It meters Gemini models and Claude and GPT
  models apart, and the group's description lists its models. A bucket no
  model has drawn on resets at `1970-01-01T00:00:00Z`. Every run writes a log
  under `log/` and starts a language server (about 2 s); `--log-file
  /dev/null` keeps the log out.
- Cursor has no usage command that was found.

## Claude Code model aliases

Seen on 2026-12-22 with Claude Code 2.1.355. Under the Claude config
directory, `cache/model-catalog/*-cc.json` has a millisecond `fetchedAt` and
`catalog.config.provider_alias_targets.opus.default` was `claude-opus-5-6`.
The model list also included older Opus versions. The targets can include
`per_provider` overrides, so a gateway can run a different version.

## Not checked yet

- `done`, and the `question` and `auth` kinds, for any harness.
- `working` and `idle` for Codex and agy.
- What `rex capture` returns for agy.
- `claude --resume` in a new block.
