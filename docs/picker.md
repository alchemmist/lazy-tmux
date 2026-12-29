# Picker internals

[CLI dispatch](../cmd/lazy-tmux/picker.go) chooses a picker. [The app](../internal/app/app_picker.go) supplies data and mutation callbacks through [`picker.Actions`](../internal/picker/types.go). The UI returns a `Target`: a session name and an optional window index. `nil` means the session; `0` is a valid window. [Restore and handoff](../internal/app/app.go) open the session, then switch the tmux client or attach from outside tmux with terminal stdout. A window target selects where to land, not a subset to restore.

## Variants

| `lazy-tmux picker` flags | Data and behavior |
| --- | --- |
| None | Full Bubble Tea tree of saved and live sessions, including live-only sessions. Browse selects windows; action modes also expose session rows. |
| `-sessions-only` | [Quick TUI](../internal/picker/quick.go): live first, then by recency, independent of sort flags. Starts on the current session if present; `-start-next` advances one row with wraparound. `OpenQuickSession` switches directly to live sessions. |
| `-fzf-engine` | [External fzf](../internal/picker/fzf.go): saved session records only. Add `-windows` for windows from the merged live and saved list. Hidden tab-separated fields carry the target independently of display truncation. |

`-windows` requires fzf; `-start-next` requires the quick TUI. A `lazy_fzf` build [disables both TUIs](../internal/picker/picker_enabled_fzf.go); pass `-fzf-engine` explicitly.

**Redirection is not a dry run.** With stdout piped or redirected to a regular file, [fzf selection](../internal/picker/terminal.go) uses `--filter ""` and takes the first output line. Restore can proceed without a prompt even though [AttachSession](../internal/tmux/client.go) skips attachment.

Cancelling the full TUI's [restore animation](../internal/picker/loading.go) returns to selection; the app attempts cleanup only if the session did not already exist. For all variants, `recoverPickerTarget` retries `ErrStaleRestore` against the last complete snapshot only after an explicit `y` on `/dev/tty`. This is not an automatic fallback for `/wake`.

## State and loading

- `SelectTargetWithTUISorted` wires `ChooseTargetWithLoader`. `streamPicker` merges records by name, incorporates newer tmux attachment times and [sorts](../internal/picker/sort.go) the outline. Live window previews can arrive before full details. Sleeping sessions use cached snapshot metadata; live inspection falls back to it if the session disappears.
- Default session order is last-used descending, captured descending, name ascending. Windows default to index then name ascending. Explicit `-session-sort` or `-window-sort` expressions replace the corresponding keys. Do not equate picker order with [index order](storage.md#recover-a-missing-or-corrupt-index).
- `streamDetails` uses [NewSessionInspector](../internal/tmux/client.go) to share one process snapshot per batch, unlike bulk save. Quick working indicators check saved metadata for live sessions, so live-only rows can lack them. See also [Pi status limitations](integrations.md#identity-and-picker-status).
- The [model](../internal/picker/model.go) batches `Progress` messages. Full session details replace previews; later previews cannot overwrite them. [Rows](../internal/picker/rows.go) derive from `sessions`, the fuzzy query and action mode. After a batch, restore focus by target, not cursor position. Without `Stream`, the model can show `Outline` before `Reload` completes.
- Live window status reflects the highest-priority pane status. `RefreshStatuses` polls on a two-second tick without reloading the tree. Separate reload and status generations reject obsolete results. Keep loader errors distinct from action errors so a successful refresh does not erase a mutation warning.

[Snapshot cache](../internal/app/app_picker.go) hits require the same session name, file and capture timestamp. Concurrent loads of the same key share work. A metadata edit that preserves all three can therefore escape detection in the same App instance.

## Actions and CRUD

`/` opens the [command palette](../internal/picker/commands.go). Shortcuts enter the same `actionMode` with a target focused or marked. `Enter` commits or opens a name prompt. `pickerMode` tracks the prompt separately; `pending` holds its target. `Esc` returns to browse. [UI actions](../internal/picker/actions.go) own prompts and marks; [app CRUD](../internal/app/app_crud.go) owns tmux and storage effects.

| Mode | Window / session shortcuts | Effect |
| --- | --- | --- |
| `/new` | `Ctrl+n` / `Alt+n` | Choose an existing session for a window. The synthetic new-session row appears only with an empty query. New sessions are created live and saved; capture or save failure triggers best-effort cleanup. |
| `/rename` | `Ctrl+r` / `Alt+r` | Session rename requires a saved snapshot, checks recovery state, renames live tmux if present, saves the new name, then removes the old record. |
| `/delete` | `Ctrl+d` / `Alt+d` | Shortcuts premark; `Space` toggles. Marking a session covers all loaded windows, even filtered-out ones. `Enter` executes the plan. |
| `/wake`, `/sleep` | `Alt+w`, `Alt+s` | Wake restores without switching. Sleep saves, rechecks the live session ID, then kills by ID. |
| `/theme dark`, `/theme light` | Palette only | `SetTheme` persists the choice before the model applies it. |

Window edits mutate live tmux and then save, or rewrite the sleeping snapshot directly. Offline creation appends at maximum index plus one, not the first gap. A save warning need not mean the live edit failed. Deleting the last window removes storage.

`planDelete` calls `DeleteSession` only if every window is marked and either streaming has ended or that session has full details. Otherwise it deletes individual indices in descending order. The model cancels streaming, removes rows optimistically and runs the plan asynchronously. It blocks further commits, waits on exit and reloads after errors, partial deletions or an interrupted load.

## Changing and testing the picker

For a new action, wire the callback through `Actions` and the app, then update the palette, key dispatch, row eligibility, help and [user guide](src/pages/TuiPicker.tsx). Cover transitions in [model tests](../internal/picker/model_internal_test.go), live/offline effects in [app tests](../internal/app/app_internal_test.go) and real keystrokes in [PTY tests](../internal/app/picker_pty_internal_test.go). Run from the repository root:

```sh
go test -race ./internal/picker ./internal/app ./cmd/lazy-tmux
go test -race -tags lazy_fzf ./internal/picker ./internal/app ./cmd/lazy-tmux
ENABLE_INTEGRATION_TESTS=true go test ./internal/app -run '^TestPickerPTY' -count=1
```

The PTY suite needs tmux. For intentional layout changes only, run `UPDATE_PICKER_SCREENS=1 go test ./internal/picker -run '^TestPickerScreens$'` outside CI and review the [screen fixtures](../internal/picker/testdata/screens/).

**History:** `49ddbb9` introduced streaming; `f0df4d2` moved deletion off the UI loop; `e1dee99` preserved action-row focus during streaming. `ea3cf76` allows explicit deletion of an incomplete restore when tmux returns its session ID. Use `git show <hash>` for the corresponding change.
