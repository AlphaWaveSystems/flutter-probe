# Design note: a held device session in probe-mcp (FP-186)

Status: first slice implemented (`session_open`, `session_step`, `session_close`).

## Problem

`run_script` and `run_tests` start a new `probe test` process per call: a new connection, a new
handshake, no variables carried over, and the agent cannot look at the screen between two steps.
Maestro's MCP holds one session per device so an agent taps, inspects and asserts step by step.
Only the `studio_*` tools reuse a connection today, and that one belongs to a running Probe Studio.

## Design

A session is a `probelink` connection plus a `runner.Executor`, owned by the `probe-mcp` process.

- **Connect once.** `session_open(host, port, token)` dials the agent, runs the version handshake the
  CLI runs, and returns a `session_id`.
- **Run steps.** `session_step(session_id, step)` parses the text with the strict ProbeScript parser
  (wrapped in a throw-away test body), then runs the steps on the held connection through the same
  executor `probe test` uses. Variables, the selector cache and reconnect handling live as long as
  the session. A failed step is reported and the session stays open.
- **Close.** `session_close` hangs up. The server's shutdown (stdio end, HTTP stop) closes all.
- **One session per device.** Keyed by agent address (`host:port`); a second open for the same
  address is refused with the existing id. At most 8 sessions per server.
- **Timeouts.** A step is bounded by `timeout_seconds` (default 30, max 300). A session closes
  itself after `idle_seconds` without a step (default 600, max 3600), so a forgotten session does
  not keep the agent port held. Steps of one session are serialized.
- **Token handling.** The token is an argument of `session_open` only. It is registered with
  `sysdialog.NoteSecret`, never echoed, and every output of every later call (step output, errors,
  agent text such as a widget tree dump) goes through `sysdialog.ScrubKnown`. It is not written to
  disk. The server never lists tokens.
- **Output.** The executor prints to stdout. In the stdio server stdout is the JSON-RPC channel, so
  a step runs with `os.Stdout` swapped for a pipe (the server writes through the file it took at
  start) and the printed text, capped at 64 KB, is the tool result.

## Not in this slice

- Connecting by device id (port forward and token read, as `studio_connect` and `probe test` do):
  needs that logic moved out of `internal/cli` into a shared package. Until then use host, port and
  token (a phone on the network, or a port forwarded by hand).
- Steps that need device control (`restart the app`, `clear app data`, system dialogs, device
  settings, permissions): the session has no device context, so they fail with an error.
- A structured result per step (verdict, screenshot after the step), a `session_list` tool, and
  automatic reconnect reporting.
- Verified against a fake agent connection in unit tests; not run against a device yet.

## Parity with the Studio tools

| Need | Studio tools | Held session |
|---|---|---|
| Connection owner | a running Probe Studio (`PROBE_STUDIO_AUTOMATION=1`) | the `probe-mcp` process |
| Connect | `studio_connect` (device id or host/port/token) | `session_open` (host/port/token only) |
| Run steps | `studio_run_file` (a file) or `studio_run_script` (inline steps), polled with `studio_run_state` | `session_step` (one step or a few, answer at once) |
| Screenshot, tree | `studio_screenshot`, `studio_widget_tree` | `session_step` with `take a screenshot` / `dump the widget tree` |
| Cancel | `studio_cancel` | the step timeout; `session_close` |
| Needs a window | yes | no |
