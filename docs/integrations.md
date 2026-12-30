# Agent integrations

A command name identifies a **provider**, not a conversation. Two panes in the same directory can belong to different sessions. Never pick the newest transcript, replay an unverified launch command, or treat a saved status as live activity.

## Setup and diagnostics

[Configuration](../internal/config/config.go) enables all four providers by default. `[integrations].enabled` controls the registry; each `[integrations.<name>]` has `enabled` and `home`. Set `home` to the directory the client actually uses. `session_dir` is Pi-only: it is accepted (and ignored) under Codex and Antex for config compatibility, but only Pi's value is applied, defaulting from `PI_CODING_AGENT_DIR` and `PI_CODING_AGENT_SESSION_DIR`.

| Provider | Identity source | Resume form |
| --- | --- | --- |
| [Codex](../internal/integration/codex/codex.go) | `hooks.json` in `~/.codex` by default | `codex resume ID` |
| [Claude Code](../internal/integration/claude/claude.go) | `settings.json` in `~/.claude` by default | `claude --resume ID` |
| [Antex](../internal/tmux/antex_binding.go) | Client publishes `@antex_binding`; no setup command | `antex resume ID` |
| [Pi](../internal/integration/pi/pi.go) | Explicit session file or verified `@lazy_tmux_pi_binding`, checked against the JSONL header | `pi --session FILE` |

```sh
lazy-tmux integrations setup codex    # or claude, pi
lazy-tmux integrations doctor
lazy-tmux agent-session --agent codex --pane %3
```

[Setup](../internal/integration/setup/setup.go) merges owned hooks, backs up changed nonempty files and preserves unrelated entries. Review and trust hooks in the client. [Doctor](../cmd/lazy-tmux/integrations.go) checks installation and live panes, not client trust. For Claude and Codex, `doctor` follows config symlinks outside the agent home, including links into a dotfiles repository. A dangling link counts as not installed. Installation and removal still refuse external links. `doctor` compares configured hook commands against the [stable executable](../internal/integration/setup/executable.go), probes versions and then lists live panes. It skips setup checks for Antex (`integration_installed=false` is expected) and can fail if no tmux server is available. `agent-session` prints a verified ID; the pane defaults to `TMUX_PANE`.

[Normal tmux workflows](../cmd/lazy-tmux/pi_setup.go) automatically install the [embedded Pi extension](../internal/integration/setup/pi-extension.ts) as `extensions/lazy-tmux-pi.ts`. Restart existing clients or `/reload` when idle. Append `--uninstall` to a setup command to remove managed entries. [Pi uninstall](../internal/integration/setup/pi.go) also blocks automatic reinstall until explicit setup.

`claude-hooks` forwards to `integrations setup claude`. Distinguish [hook dispatch](../cmd/lazy-tmux/hook.go): `agent` handles ownership events, `claude-status` attempts a status file write under the data directory (write failures ignored), and `theme` edits TOML. [antex-fork](../cmd/lazy-tmux/antex_fork.go) captures a matching pane and opens a new window running `antex fork` in its current directory; it is not snapshot restore.

When debugging broken hooks after an upgrade, check the installed executable path. `StableExecutable` prefers a stable link (including Homebrew's `bin` over versioned Cellar paths) only when it points to the same file as the running binary. An installation checked with a different development build can report a mismatch.

## Identity and picker status

Codex and Claude send JSON to `lazy-tmux hook agent`. [SessionStart](../internal/tmux/agent_hook.go) establishes `@lazy_tmux_agent_binding`; subsequent events update the matching owner and session, and `SessionEnd` closes it. Subagent events are ignored. [Capture](../internal/tmux/agent_binding.go) checks pane, socket, foreground ancestry, PID and start time. [AgentSession](../internal/snapshot/types.go) stores versioned identity, home, cwd, resume argv and provenance. Process arguments and live status fields on `Pane` are transient.

Each [registry scope](../internal/integration/registry.go) shares one [live capture](../internal/tmux/agent_status.go) across non-Pi providers. [LiveStatus](../internal/integration/agent/live_status.go) requires one owner matching kind, ID and home, then checks cwd. Pending and manual identities do not qualify. Antex additionally checks the [rollout header and events](../internal/integration/antex/status.go). [Pi status](../internal/integration/pi/status.go) independently matches file, ID and cwd. Ambiguity yields unknown. The [picker](../internal/app/app_picker.go) shows the highest-priority pane per window: pending, decision, error, needs setup, working, input, idle, none.

**Pi badge limitation (inferred from source):** [applyPiBinding](../internal/tmux/pi_binding.go) removes `pi.session_id` and sets `LiveStatusID`. The full picker can inspect a pane without save enrichment, but Pi `Status` requires `pi.session_id` in metadata. A missing badge therefore need not mean idle. The [window status test](../internal/app/window_status_regression_internal_test.go) supplies the ID explicitly; also test the raw inspection path when changing this contract.

## Save, restore and recovery

- [Save](../internal/app/app.go) uses `EnrichForSave`, not best-effort `Enrich`. Enabled agents need a verified resume command. Failure checkpoints the layout separately, preserves the last complete snapshot and prevents [sleep](../internal/app/app_crud.go) from killing the session. Review the checkpoint before using `lazy-tmux restore -session NAME -last-good`. This allows an older snapshot, not an identity mismatch.
- `ResolveChecked` prefers the provider's `RestoreDecision` when available, otherwise `RestoreCommand`. [tmux](../internal/tmux/client.go) reports disabled or unverified agents in the pane instead of launching a fresh conversation. The table shows resume forms, not literal [policy inputs](architecture.md#replay-policy). For example Pi resolves to a `cd … && env …` command before token wrapping. [Startup](../internal/tmux/restore_pending.go) stores intent in `@lazy_tmux_restore_pending` and passes `LAZY_TMUX_RESTORE_TOKEN` to the client. A matching acknowledgement prevents a later capture from reusing that intent.
- Before Pi's first message, the extension can save a private seed in `lazy-tmux-recovery` under its home. [Restore](../internal/tmux/pi_binding.go) prefers the original if later written; a mismatching original never falls back to the seed.
- Preview a [saved-pane repair](../internal/store/agent_repair.go) with `lazy-tmux integrations repair --session work --window 1 --pane 0 --agent codex --id ID`. Use saved indices, not tmux pane IDs. See [repair limits and backup semantics](storage.md#distinguish-incomplete-saves-from-incomplete-restores) before applying, especially for Pi.

## Add a provider

1. Add the kind, [command detection](../internal/integration/detect.go), config defaults and registration in [`buildRegistry`](../internal/app/app.go). First match wins.
2. Implement [Integration](../internal/integration/integration.go). Return unprefixed capture keys; the registry stores `<name>.<key>`. Validate [identity and resume shape](../internal/integration/agent/session.go), constrain [launch options](../internal/integration/agent/argv.go), and return an error from `RestoreDecision` on uncertainty. An empty successful command permits generic fallback.
3. Wire ownership checks, setup and diagnostics. Implement `StatusReporter` for live activity; use [StatusScoper](../internal/integration/status_snapshot.go) only for the shared capture source.

## Regression tests

Run `go test ./internal/integration/... ./internal/tmux ./internal/app ./internal/store ./cmd/lazy-tmux`. Cover wrong owners, duplicate IDs, disabled providers, failed saves and exact resume arguments. [Make targets](../Makefile): `make integration-test` uses Podman and includes the [offline Pi round trip](../scripts/e2e-pi-restore.sh); `make real-agent-test` requires [dedicated marked Codex and Claude homes and pinned versions](../internal/tmux/real_agents_integration_test.go).

History: inspect `git show 5bc6697` for live ownership, `git show d6eb4c7` for incomplete-save protection and `git show d5d07e7` for unflushed Pi recovery.
