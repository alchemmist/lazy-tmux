# Session lifecycle

One Go executable, no application server. Each invocation constructs its own state. [CLI handlers](../cmd/lazy-tmux/main.go) parse flags and [configuration](development.md#configuration); [app.New](../internal/app/app.go) connects a tmux subprocess client, file store, enabled integration registry (also the restore resolver) and picker caches. The daemon runs the same bulk save in a loop; interactive commands do not call it.

| Question | Authority |
| --- | --- |
| Is it running? | The selected tmux server. [SessionID](../internal/tmux/session.go) compares literal names; lookup failures are not absence. IDs identify live instances, not persisted sessions. |
| What can we reconstruct? | Complete [snapshot](../internal/snapshot/types.go), with window/pane indices, layout, focus, paths, commands and optional sidecars. Not process memory. [Storage](storage.md) distinguishes catalog records from recipes and checkpoints. |
| Which conversation? | [Agent evidence](integrations.md), not a directory match or picker badge. Live process argv/PID and live status are excluded from pane JSON; AgentSession can persist argv. Treat snapshots and terminal output as sensitive. |
| Which target did the user pick? | [Picker](picker.md) selects a session and optional window. Selecting a window does not restrict reconstruction to that window. |

## Capture

[save](../cmd/lazy-tmux/save.go) prioritizes `--all`, then a nonblank `--session`, else the current session. In [Client.captureSession](../internal/tmux/client.go), resolve the live ID, stamp capture time **before** listing panes, join tmux format fields with a process snapshot, acknowledge ready restored panes on capture and derive focus. Change format, field splitting, `parseCapturedPanes` and [acknowledgement offsets](../internal/tmux/restore_pending.go) together. Process discovery includes platform-specific [Linux](../internal/tmux/process_argv_linux.go) and [Darwin](../internal/tmux/process_argv_darwin.go) argv readers (`/proc/<pid>/cmdline` versus `kern.procargs2`).

`CurrentCmd` comes from tmux; `RestoreCmd` initially comes from a **heuristic**. `loadProcessSnapshot` indexes `ps` PID, parent, state and command. `foregroundCommand` considers descendants of the pane PID in PID order, preferring non-shell candidates over foreground shells. Within the candidate set it prefers roots marked `+`, but can fall back to a root without `+`. Do not treat this as proof of foreground ownership. Extend [process tree tests](../internal/tmux/client_internal_test.go) with unrelated panes and nested commands when changing it.

`App.saveSession` enriches before scrollback. For unverified Pi it waits 250 ms and tries one fresh capture, accepting it only through `samePiPanes`. Enrichment failure attempts a layout checkpoint and returns an error, not a complete save. Optional shell history skips panes with a restore command or non-shell current command; a capture error aborts publication. `SaveSessionChecked` handles publication.

`SaveAll` shares an integration scope but refreshes processes per session. [Bounded workers](../internal/app/parallel.go) (up to four) retain result order. It counts successes, ignores superseded captures without counting them, and joins other errors. Bulk-only `protectPiOnShutdown` rejects replacing prior Pi at the same window/pane coordinates with a bare shell. A deliberate single save can replace it. [Sleep](../internal/app/app_crud.go) requires single-save success, rechecks the ID, then kills by ID. A failed kill can leave **both** a valid save and a live session.

## Restore

1. `App.restoreSession` looks up the literal name. Live-only needs no disk recipe. Live plus saved still loads the snapshot; `ErrSessionExists` from tmux is tolerated, not a request to overwrite the running layout. For an absent session check checkpoint freshness; explicit last-good only waives `ErrStaleRestore`.
2. [Client.RestoreSession](../internal/tmux/client.go) sorts windows and panes, resolves unflushed Pi references, creates a marked first session, reconciles the server's first window index and populates pane counts and layouts. Only after all windows exist does it replay scrollback and commands per window, then select focus. Cancellation checks between operations are not rollback.
3. The session marker `@lazy_tmux_incomplete` clears after settling. An interrupted build can leave a marked live session; [inspect before retrying](symptoms.md). This differs from [per-pane pending intent](../internal/tmux/restore_pending.go): stage a token and original agent recipe before send-keys so a capture during startup can retain identity until acknowledgement or fresh evidence. Clearing the session marker does not prove agent readiness.
4. The saved path marks access (missing record tolerated) before optional handoff. A late error need not mean creation failed. Inside tmux handoff switches, synchronizing size for new targets on the CLI restore path. Outside, only interactive selection permits attach. `wakeup` rejects already-running sessions and never switches; `bootstrap` with empty/`last` uses `LatestRecord` (newest capture, not last picker access), doing nothing if not found.

## Replay policy

Treat snapshots as executable input. `checkedRestoreCommand` asks the resolver before falling back to normalized saved/current commands. A resolution error sends a quoted diagnostic instead of replaying the rejected command. For successful resolution, test the trimmed **full command** before adding the agent token wrapper. Anchored Go regex deny matches win; omitted allowlist permits otherwise, explicit `[]` permits nothing. `htop` does not match `htop -d 5`. Skipping a command need not fail the restore.

`restore_timeout` is a settle budget starting before layout, not a subprocess deadline. Nonpositive disables waiting; the first second (or shorter budget) is grace, remaining time can poll expected executables. Expiry is not an error. When changing this path compare prediction and actual replay, [resolver tests](../internal/tmux/resolver_internal_test.go), [real tmux tests](../internal/tmux/integration_test.go) and [integrity regressions](../internal/app/integrity_internal_test.go).

## Autosave

[Daemon CLI](../cmd/lazy-tmux/daemon.go) handles interrupt/TERM through context. [RunDaemon](../internal/app/daemon.go) takes a nonblocking flock in `XDG_RUNTIME_DIR` or the OS temp directory, keyed by socket path (fallback `default`), not data directory. It saves immediately, then on ticker, stays silent on successful cycles and reports the count and error to stderr on failure before continuing. Cancellation does not interrupt an ongoing SaveAll. A leftover lock filename alone does not mean a daemon runs. Ensure a positive interval for the ticker.
