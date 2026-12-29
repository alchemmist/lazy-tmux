# First checks by symptom

These are implementation paths, not incident reports. For known regressions see [history](decisions.md). Before changing data, preserve the live workspace and copy the data directory with writers paused. Inspect output locally; even diagnostics may include private paths.

| Observation | First useful check | Reference |
| --- | --- | --- |
| `unknown keys`, `invalid regular expression`, `duplicate modifier`, setting ignored | Check `LAZY_TMUX_CONFIG` and `lazy-tmux config show`. Expect a source comment and rendered values on success; missing file means defaults. Compare explicit flags in the binding. | [Configuration](development.md#configuration) |
| `daemon already running` in tmux | The generated binding displays this on **any** nonzero daemon exit. Inspect `/tmp/lazy-tmux.log` if using that binding; separate config or Pi errors from lock contention. Do not unlink a held lock. | [setup](../cmd/lazy-tmux/setup.go) · [lock](architecture.md#autosave) |
| `no running tmux sessions found or all saves superseded` | Check `tmux list-sessions` on the same socket and binary. Zero writes can also mean a concurrent save won. A nonzero exit with `saved N` can mean other sessions succeeded. | [Capture](architecture.md#capture) |
| `changed from Pi to shell` | Compare prior Pi coordinates with current panes. Keep the saved copy unless replacement really is intended. | [Shutdown guard](architecture.md#capture) |
| `layout saved ... resumable snapshot not updated` or `refusing stale restore` | Inspect checkpoint reason, verify agent ownership and resave while live. If offline, distinguish an older complete save from no recipe at all. | [Last-good limits](storage.md#distinguish-incomplete-saves-from-incomplete-restores) |
| `incomplete restore` | This is a **live marker**, not a stale disk recipe. Inspect the partial server state. Picker session deletion also removes the stored snapshot. | [Partial restore](storage.md#distinguish-incomplete-saves-from-incomplete-restores) |
| `list` empty or corrupt despite files, bootstrap does nothing | Confirm data directory, then preview `lazy-tmux list -rebuild-index`. Compare names and counts before considering apply. | [Index recovery](storage.md#recover-a-missing-or-corrupt-index) |
| `snapshot filename belongs to another session` | Compare embedded name with requested literal name. Never infer ownership from a legacy filename. | [Keys](storage.md#files-and-ownership) |
| Layout restored without command or still starting | Distinguish silent regex exclusion from a pane diagnostic (`automatic resume skipped`). Timeout is not readiness. | [Command selection](architecture.md#replay-policy) · [identity](integrations.md#identity-and-picker-status) |
| No shell history | Check shell eligibility and capture flags, then sidecar existence. Missing logs are tolerated; tty lookup/write failure during replay is also best-effort. | [Publication](storage.md#publication-order-and-failure-boundaries) · [restoreWindowScrollback](../internal/tmux/client.go) |
| `agent-session` fails or badge missing | Run `lazy-tmux integrations doctor`; installed hooks do not establish client trust or a unique live owner. Check provider home and client reload. | [Diagnostics](integrations.md#setup-and-diagnostics) |
| `inspect claude: read hooks: ... path escapes from parent` | Check whether `settings.json` links outside the configured home. `Check` reads through `os.OpenRoot`; distinguish containment errors from invalid JSON. Reported in [#373](https://github.com/alchemmist/lazy-tmux/issues/373), not a confirmed fix. | [Hook inspection](../internal/integration/setup/setup.go) |
| Repair rejects `--sessionID` from help | `repairIntegration` parses `--id`, not the usage string. Preview before applying. | [Saved repair](storage.md#distinguish-incomplete-saves-from-incomplete-restores) |
| Restore succeeds but terminal stays outside tmux | Expected for CLI restore; use interactive selection with terminal stdout for attach. | [Script compatibility](decisions.md#keep-scripted-restore-nonblocking) |
| Missing live-only rows, disabled TUI or incompatible flags | Check build tag and engine; default fzf data differs from window selection. | [Variants](picker.md#variants) |
| `window renamed; save warning` | Inspect the live name before retrying. Mutation preceded persistence. | [CRUD](picker.md#actions-and-crud) |
| Tests green but no live coverage | Re-run targeted tests with `-v -count=1` and inspect skips and isolation gates. | [Validation](development.md#validation) |
