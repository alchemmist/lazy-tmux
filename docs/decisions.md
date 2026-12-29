# Decisions and regression evidence

Retrospective records of shipped behavior, not proposals. Commit messages explain motivation only where noted. See [current lifecycle](architecture.md) for execution order.

## Keep scripted restore nonblocking

**Implemented.** `a56bd40` documents the regression after #183: restoring from a shell attached and took over the terminal. Reserve outside attach for interactive picks. Keep the distinction between switching and permission to attach in [handoffToTarget](../internal/app/app.go) and [picker callers](../internal/app/app_picker.go); testing only inside tmux misses this regression.

## Filter the resolved command

**Implemented; executable-only matching superseded.** `f6c56f8` introduced opt-in allowlisting. `71d7027` added deny-first exclusions so users need not enumerate every trusted command. `2d5ecacf` moved to full-command regexes; `bc0381c` requires the resolved command to pass. Old executable examples may no longer cover arguments. Keep [config validation](../internal/config/config.go), [template](../internal/config/default.toml) and [replay](architecture.md#replay-policy) aligned. The change in matching scope is evidenced; do not infer a comprehensive security sandbox.

## Separate integration policy from execution

**Implemented with exceptions.** `4724718` replaced a hard-coded resume rule with a registry to support more programs. The original Claude discovery description is historical, not an identity contract. `615b3cd` and `5bdcf03` expanded integration and Pi support. Today [registry policy](../internal/integration/registry.go) is only part of the change surface: [tmux staging](../internal/tmux/restore_pending.go) also handles agent-specific tokens and [app capture](architecture.md#capture) protects Pi on shutdown (`5ca94ed`).

## Protect recoverable state

**Implemented.** `61c9e56` introduced capture ordering, ownership guards, history generations and index recovery. `db7f4bb`, `8dac106` and `ea3cf76` distinguish partial success, diagnostic preview and failure from absence. Preserve [storage safeguards](storage.md) across batch, picker and single-session paths. In particular, do not generalize bulk supersession tolerance to destructive sleep.

**Compatibility record.** `ddb7460` changed [session lookup](../internal/tmux/session.go): tmux 3.5a substitutes underscores for tabs in session listings. Split only the first two printable separators so the name can itself contain a separator. The same commit adjusted scrollback testing to use a login shell. Recheck [version coverage](development.md#validation) before replacing the parser.
