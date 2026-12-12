---
name: agent-inbox-adopt
description: Adopt the current coding agent session into agent-inbox so it is tracked, restorable, and has full inbox controls. Use when the user asks to adopt, register, import, or pull this agent run into agent-inbox.
---

# Adopt this agent into agent-inbox

Bring the running agent session under `agent-inbox`'s management using the
`agent-inbox adopt` CLI.

## Steps

1. Confirm `agent-inbox` is available (`command -v agent-inbox`). If it is not
   on `PATH`, tell the user and stop.

2. Check whether this session is already running inside a Rex block:

   ```sh
   printf 'REX_BLOCK=%s\n' "${REX_BLOCK:-}"
   ```

3. Run the right adoption mode:

   - **Inside Rex (`$REX_BLOCK` is non-empty)** — promote this block in place:

     ```sh
     agent-inbox adopt
     ```

     - Pass `--name "<short name>"` if the user asked for a specific name.
     - If `agent-inbox` says the block is not a recognized agent (for example,
       a harness that does not report OSC 7501 status), re-run with
       `--harness <claude|codex|agy|cursor>`.
     - If `agent-inbox` reports the block is already tracked, report its name
       and ID to the user and stop. Do not pass `--resume` unless the user
       asked to import a different session into a new tab.

   - **Outside Rex (`$REX_BLOCK` is empty)** — resume this session in a new
     Rex tab:

     ```sh
     agent-inbox adopt --resume --harness <claude|codex|agy|cursor> --cwd "$PWD" --show
     ```

     - Match `--harness` to the current harness (`claude`, `codex`, `agy`, or
       `cursor`).
     - Pass `--session-id <id>` only if you know the exact conversation ID or
       discovery fails; otherwise `agent-inbox` looks up the active/latest
       session in `--cwd`.
     - Pass `--name "<short name>"` if the user requested one, and `--session`
       if they named a target Rex session.
     - After `agent-inbox adopt` succeeds, tell the user the session is now
       open in Rex and that they can exit this old terminal so two processes
       are not attached to the same conversation.

4. Report the `adopted <name> (<id>)` output back to the user. If the agent is
   working in a linked git worktree, note that `agent-inbox` now owns that
   worktree and branch (branch PR scanning works, and `delete`/`reap` will
   clean it up when settled).
