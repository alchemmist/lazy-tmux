# Find a concept by name

| Entity or alias | Start here | Source |
| --- | --- | --- |
| `runCLI`, `version`, `help`, `-v` | [Command contract](development.md#commands) | [dispatch](../cmd/lazy-tmux/main.go) |
| `config gen/show`, `LAZY_TMUX_CONFIG`, `XDG_CONFIG_HOME`, `LAZY_TMUX_DATA_DIR`, `data_dir`, `tmux_bin` | [Precedence](development.md#configuration) | [loader](../internal/config/config.go) |
| `setup`, tmux bindings, popup | [Configuration](development.md#configuration) | [printer](../cmd/lazy-tmux/setup.go) |
| `daemon`, `save_interval`, `XDG_RUNTIME_DIR` | [Autosave](architecture.md#autosave) | [lock and loop](../internal/app/daemon.go) |
| `App`, `save`, `SaveAll`, `CaptureSession`, foreground process | [Capture](architecture.md#capture) | [orchestration](../internal/app/app.go) · [Client](../internal/tmux/client.go) |
| `SessionSnapshot`, `Window`, `Pane`, `ScrollbackRef`, v2 | [Schema](storage.md#schema-and-migration) | [wire types](../internal/snapshot/types.go) |
| `list`, `Record`, `Index`, `-rebuild-index`, `LatestRecord` | [Catalog recovery](storage.md#recover-a-missing-or-corrupt-index) | [scan](../internal/store/rebuild.go) |
| `restore`, `bootstrap last`, `wakeup`, `SessionID`, handoff | [Restore](architecture.md#restore) | [lookup](../internal/tmux/session.go) · [app](../internal/app/app.go) |
| `-last-good`, layout checkpoint, `ErrStaleRestore`, `@lazy_tmux_incomplete` | [Partial state](storage.md#distinguish-incomplete-saves-from-incomplete-restores) | [checkpoint](../internal/store/layout.go) |
| `restore_timeout`, `restore_allowlist`, `restore_denylist`, `send-keys` | [Replay](architecture.md#replay-policy) | [client](../internal/tmux/client.go) |
| `sleep`, `forget` (disk), `DeleteSession` (live and disk) | [Mutations](picker.md#actions-and-crud) | [app CRUD](../internal/app/app_crud.go) |
| `picker`, `Target`, `lazy_fzf`, `sessions-only`, `start-next` | [Variants](picker.md#variants) | [flags](../cmd/lazy-tmux/picker.go) · [types](../internal/picker/types.go) |
| Bubble Tea, `Progress`, `streamPicker`, sort, `session_picker` | [State](picker.md#state-and-loading) | [model](../internal/picker/model.go) · [sort](../internal/picker/sort.go) |
| `Registry`, `AgentSession`, `StatusReporter`, `@lazy_tmux_agent_binding` | [Identity](integrations.md#identity-and-picker-status) | [registry](../internal/integration/registry.go) |
| `integrations setup/doctor/repair`, `agent-session`, `TMUX_PANE` | [Diagnostics](integrations.md#setup-and-diagnostics) | [commands](../cmd/lazy-tmux/integrations.go) |
| `claude-hooks` (alias), `hook agent`, `hook claude-status`, `hook theme` | [Hook paths](integrations.md#setup-and-diagnostics) | [alias](../cmd/lazy-tmux/claude_hooks.go) · [hooks](../cmd/lazy-tmux/hook.go) |
| `antex-session`, `antex-fork`, `@antex_binding` | [Antex](integrations.md#setup-and-diagnostics) | [lookup](../cmd/lazy-tmux/antex_session.go) · [fork](../cmd/lazy-tmux/antex_fork.go) |
| Pi, `PI_CODING_AGENT_DIR`, `PI_CODING_AGENT_SESSION_DIR`, `LAZY_TMUX_RESTORE_TOKEN` | [Recovery](integrations.md#save-restore-and-recovery) | [extension](../internal/integration/setup/pi-extension.ts) · [intent](../internal/tmux/restore_pending.go) |
| `ENABLE_INTEGRATION_TESTS`, `IsolatedTmux`, Podman | [Validation](development.md#validation) | [test helpers](../internal/testutil/testutil.go) |
| Quality Graph, Pages, Vite, GoReleaser, AUR, Homebrew | [Delivery](development.md#delivery) | [graph](../qg.yaml) · [workflows](../.github/workflows/) |
