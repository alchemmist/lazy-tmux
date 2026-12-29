# Snapshot storage and recovery

**The published session JSON is the restore recipe.** The index helps find it, scrollback files supply optional history, and a newer layout checkpoint warns that the recipe may be stale. Rebuilding the index cannot recover a missing snapshot or turn a checkpoint into one.

## Files and ownership

Resolve the [effective data directory](development.md#configuration) before recovery. Paths below are relative to that directory.

| Relative path | Purpose |
| --- | --- |
| `sessions/<key>.json` | One complete `SessionSnapshot` per saved session. |
| `scrollback/<key>/gen-<random>/w<window>_p<pane>.log` | History for one pane, addressed by the relative `scrollback.ref` in the JSON. |
| `index.json` | `Index.sessions` maps the **literal session name** to a `Record`. |
| `recovery/layouts/<key>.json` | Incomplete capture: session, timestamp, reason, window names/layouts and pane indices/working directories. No resume commands or history. |
| `.session-locks/<lock-name>.lock`, `.index.lock` | Cross-process coordination, not evidence that a writer is currently alive. |

[Store creation modes](../internal/store/store.go) request `0644` for session/index JSON and `0600` for history files and [checkpoints](../internal/store/layout.go), subject to umask. Keep the data directory private: even without scrollback, commands, paths and agent arguments can be sensitive.

Use `Store.SessionPath`, not a path built from the display name. `sanitizeName` keeps names matching `[a-z0-9_-]{1,160}` readable; other names get `~` plus the hex SHA-256 of the original name. For example, new saves of `a b`, `a/b` and `a_b` have distinct keys.

`ownedPath` prefers the current path. If absent, it checks the old lossy spelling (trim whitespace; replace slashes, backslashes, spaces and colons with underscores). It reuses that file **in place** only for a matching embedded `session_name` or checkpoint `session`. A known different owner leaves the new key available; missing ownership, malformed JSON or unexpected read errors block fallback. A missing or overlong legacy path is treated as absent. Loads verify the exact owner again, so a legacy `a_b.json` owned by `a b` cannot be overwritten or deleted as `a_b`.

## Schema and migration

[`snapshot.FormatVersion` is 2](../internal/snapshot/types.go). A snapshot records the capture time, selected window/pane, ordered windows, layouts and panes. Pane `meta` and typed `agent` data persist; process PID/argv, live status fields and `ScrollbackRef.Content` do not. `AgentSession.argv` is a saved resume argument list, not the live process argv.

- [`validateSnapshotVersion`](../internal/store/agent_repair.go) rejects newer snapshot versions on load and rebuild. Older or absent versions can decode; reads do not rewrite them. The next save writes v2. This check is not an index-version or agent-identity check.
- There is no automatic Codex-to-Antex conversion on load. The [agent resolver](../internal/integration/agent/session.go) validates typed identities separately and supports a legacy Antex `binding-v1` with valid fields. A guessed ID alone is not proof of ownership.
- Before replacing JSON, [`backupLegacyAntex`](../internal/store/antex_backup.go) preserves the original once as `<key>.json.pre-binding-v1.bak` if a pane lacks a typed agent and has legacy Antex/Codex/Claude ID metadata or a command whose **first token** passes `agent.Kind`. A Node wrapper alone does not qualify. This is not a backup of every old version or of the referenced history.

## Publication order and failure boundaries

[App.saveSession](../internal/app/app.go) captures tmux, enriches agent identities, then optionally captures scrollback for shell panes without a restore command. Capture or scrollback errors stop the save. Enrichment errors take the separate checkpoint path below.

1. [`SaveSessionChecked`](../internal/store/store.go) fills a missing capture time, takes the per-session mutex and exclusive `flock`, then reads the previous metadata. The lock filename normally uses the legacy spelling so aliases serialize. A strictly newer existing capture yields `ErrOutdatedCapture`. The optional replacement check runs under the same lock: bulk saves reject a saved Pi pane becoming a plain shell at the same indices. `SaveAll` skips outdated captures without counting them; a single save and `Sleep` propagate the error.
2. `saveSessionUnlocked` clones panes and refs, plans nonblank history, and stages JSON as `.json.tmp`. `writeHistory` writes a fresh generation before `os.Rename` publishes the JSON. Until that rename, readers still see the previous references.
3. `retireHistory` removes obsolete generations and legacy logs best-effort, then `updateIndex` takes the index mutex and `flock` and replaces the index via temp file and rename. **An index error can follow a successful snapshot publication.** This is not a multi-file transaction. Deletion likewise removes the snapshot and history before updating the index; it does not remove checkpoints or backups.

Use `LoadSessionMetadata` for inspection only. `LoadSession` hydrates content under the session lock, checks resolved references against the scrollback root and tolerates missing logs. Other read errors propagate. **Do not resave a metadata-only load:** planning drops refs with blank content, and retirement can then remove their logs.

## Recover a missing or corrupt index

`ListRecords` reads the index, not `sessions/`. A missing index looks empty; malformed JSON returns an error. Records contain the path, capture and last-access times, and window/pane counts. Listing sorts newest capture first, then name ascending. `MarkSessionAccessed` changes recency metadata, not capture order.

Pause writers and copy the data directory before repair. Run the [list command](../cmd/lazy-tmux/list.go) against the same directory throughout:

```sh
lazy-tmux list -rebuild-index          # preview names, capture times and counts
lazy-tmux list -rebuild-index -apply   # only after checking the preview
lazy-tmux list                         # verify normal indexed reads
```

[`RebuildIndex`](../internal/store/rebuild.go) scans `sessions/*.json` under the index lock. It never takes session locks: writers take the session lock **before** the index lock. A missing sessions directory, nonregular JSON entry, unreadable or unsupported snapshot, empty window list or owner/path conflict aborts the scan. Inspect the offending file rather than expecting a partial rebuild. Temporary files, backups and recovery layouts are not records. The scan does not verify agent identities or hydrate logs.

Preview does not replace the index. Apply rescans, retains `last_accessed` by name when the old index decodes, hard-links any existing index as `index.json.<UTC timestamp>.bak`, then publishes the replacement. `-apply` alone is rejected.

## Distinguish incomplete saves from incomplete restores

**Incomplete save.** If enrichment fails, the app attempts [`SaveLayoutCheckpoint`](../internal/store/layout.go) and returns an error without replacing the snapshot or index. For unverified Pi it first retries once after 250 ms, checking that the panes still match. [Sleep](../internal/app/app_crud.go) stops on a failed save, leaving the live session available. Fix verification and save again if possible.

`CheckRestoreCheckpoint` rejects a strictly newer checkpoint with `ErrStaleRestore`. This protects offline restore, session rename and the checkpoint itself from older replacements. A complete capture at or after the checkpoint clears the stale condition without deleting the file. If the live session is gone, inspect the path and reason in the error. To explicitly accept losing newer changes:

```sh
lazy-tmux restore -session NAME -last-good
```

[Last-good restore](../cmd/lazy-tmux/restore.go) accepts only the stale-time error. It still needs a complete snapshot and does not bypass unreadable checkpoints, owner mismatch or agent validation. The [picker](../cmd/lazy-tmux/picker.go) asks for explicit confirmation; automatic restores do not opt in.

**Incomplete restore.** A failed [tmux restore](../internal/tmux/client.go) can leave a live session marked `@lazy_tmux_incomplete`. [`SessionID`](../internal/tmux/session.go) reports `ErrIncompleteRestore`; bulk save cannot publish that partial state. Inspect and close the partial **live** session before retrying. Do not use `App.DeleteSession` to preserve the saved copy: explicit deletion removes storage too.

**Wrong saved agent identity.** Preview a targeted [repair](../cmd/lazy-tmux/integrations.go) using the saved indices and a verified ID:

```sh
lazy-tmux integrations repair --session NAME --window 3 --pane 2 --agent codex --id ID
```

The parser uses `--id`; Pi also requires `--file` with an absolute session path. Inspect the printed pane before adding `--apply`. [`RepairAgent`](../internal/store/agent_repair.go) validates a `manual-v1` identity, updates the pane command/path and clears `restore_cmd`. Apply makes a [one-time backup](../internal/atomicfile/backup.go) named `<key>.json.pre-agent-repair.bak` and republishes without advancing capture time. Repair does not clear a stale checkpoint.

**Pi limitation:** `RepairAgent` leaves `pi.*` metadata untouched. [Pi session selection](../internal/integration/pi/pi.go) looks for a file via process argv, metadata or `restore_cmd`, not the repaired typed argv. It then checks identity consistency. A successful write with `--file` is not proof of resumability: missing `pi.session_file` or conflicting ID/path metadata can still prevent restore. Prefer a fresh verified capture while live.

## Changing the store

| If changing… | Preserve and test |
| --- | --- |
| Schema or bindings | Update JSON tags, version policy and resolver together. Exercise [round trips](../internal/snapshot/types_internal_test.go), [legacy fields](../internal/store/antex_migration_internal_test.go), [first backup](../internal/store/antex_backup_internal_test.go) and [repair preview/apply](../internal/store/agent_repair_internal_test.go). For new migrations, seed actual old JSON; `SaveSession` stamps the current version. |
| Paths, locks, history or index | Keep lock order and the JSON publication boundary. Extend [concurrent store tests](../internal/store/store_internal_test.go) and [integrity tests](../internal/store/integrity_internal_test.go) for aliases, malformed legacy files, interrupted writes and rebuild backups. |
| Failure policy | Check [agent save safety](../internal/app/save_agent_safety_internal_test.go), [partial restores and stale rename](../internal/app/integrity_internal_test.go), [CLI validation](../cmd/lazy-tmux/cli_test.go) and [picker consent](../cmd/lazy-tmux/picker_recovery_test.go). |

From the repository root (the last command uses [isolated real tmux](../internal/testutil/testutil.go)):

```sh
go test -race ./internal/snapshot ./internal/store
go test ./cmd/lazy-tmux -run 'TestCLIList|TestConfirmLastGood' -count=1
ENABLE_INTEGRATION_TESTS=true go test ./internal/app -run 'Test(Incomplete|LastGood|ScrollbackAndKill|BulkSaveAfterPi|RejectStaleRename)' -count=1
```

**History to inspect with `git show`:** `615b3cd` introduced v2 typed identities and removed load-time Antex conversion. `9f7d3ce` added the stale-restore check; `74f4512` added explicit last-good recovery. `61c9e56` introduced ownership checks, generation publication and index recovery; `ea3cf76` tightened legacy read failures and explicit partial-session deletion.
