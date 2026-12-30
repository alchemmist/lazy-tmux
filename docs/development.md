# Change and validation guide

From the repository root, use the toolchain declared in [go.mod](../go.mod). `make build-all` builds `bin/lazy-tmux` and `bin/lazy-tmux-fzf`. Smoke-test with `bin/lazy-tmux help restore` and `bin/lazy-tmux version`; neither should start tmux or install hooks. The [version resolver](../cmd/lazy-tmux/version.go) prefers linker injection, then module version, then development VCS details.

## Commands

Use [save](../cmd/lazy-tmux/save.go) for a flag-driven command or [list](../cmd/lazy-tmux/list.go) for diagnostic output. Register the handler, help callback and usage in [main.go](../cmd/lazy-tmux/main.go). `runCLI` returns 2 for no arguments, 1 for an unknown command and 0 for successful help. Preserve stdout for results and stderr for diagnostics. Keep domain work in [app](../internal/app/app.go), not a second CLI-only implementation.

Validate flags, positional arguments and incompatible options **before** side effects. Check [prepareValidated and preparePi](../cmd/lazy-tmux/pi_setup.go): several commands, even `setup`, can install a managed extension. Do not opt diagnostic paths into this implicitly. Test help forms, invalid input without writes, exit codes, output and partial failures in [CLI tests](../cmd/lazy-tmux/cli_test.go) and [Pi setup tests](../cmd/lazy-tmux/pi_setup_internal_test.go). Update [public CLI reference](src/pages/Cli.tsx), [entities](entities.md) and relevant failure routes.

## Configuration

1. [DefaultConfigPath](../internal/config/config.go) chooses `LAZY_TMUX_CONFIG`, then `XDG_CONFIG_HOME/lazy-tmux/lazy-tmux.toml`, then `~/.config/lazy-tmux/lazy-tmux.toml`. A missing file, even explicitly selected, means defaults. Other read errors, invalid TOML, unknown keys, invalid regexes, theme or navigation modifiers can stop loading.
2. `Default()` uses [DefaultDataDir](../internal/store/store.go): `LAZY_TMUX_DATA_DIR`, otherwise `~/.local/share/lazy-tmux` (`.lazy-tmux` if home unavailable). Pi defaults consult `PI_CODING_AGENT_DIR` and `PI_CODING_AGENT_SESSION_DIR`. TOML overrides defaults, including those from environment. Handlers then apply explicitly visited [flags](../cmd/lazy-tmux/config.go), including false. `lazy-tmux config show` reports source and rendered configuration, not flags of another invocation.
3. For a setting, update typed config, defaults, TOML file struct, `withFile`, validation and consumer. Preserve absent versus zero/false/empty (see [replay policy](architecture.md#replay-policy)). `config gen` writes the embedded [template](../internal/config/default.toml); `show` uses a separate [Render](../internal/config/gen.go). Update both and the [site](src/pages/Configuration.tsx). Test missing/invalid keys, overrides and rendering in [config](../internal/config/config_internal_test.go), [gen](../internal/config/gen_internal_test.go) and [CLI](../cmd/lazy-tmux/config_cmd_test.go) tests.

[setup](../cmd/lazy-tmux/setup.go) prints tmux commands; it does not source them. Its daemon explicitly sets 3m and scrollback, unlike the [example snippet](../examples/tmux.conf.snippet) with 5m and separate bootstrap. Compare actual bindings before blaming TOML. Test changes through the tmux parser as well as shell quoting (`#` and `%` are significant); review [tmux setup examples](src/pages/TmuxSetup.tsx).

## Validation

| Scope | Command and interpretation |
| --- | --- |
| Wiki | `python3 scripts/test_quality_wiki.py` ([limits](maintenance.md)) |
| Go | `go test ./...` and `go test -tags lazy_fzf ./...`; narrow to affected packages during development. `make test test-fzf` adds race detection and JUnit via gotestsum. `make setup-env` installs pinned Go tools. |
| Live tmux | `make integration-test` uses [Podman](../docker/test.Dockerfile). Ordinary tests can skip gated cases. For targeted tests use [IsolatedTmux](../internal/testutil/testutil.go) before mutations: temporary HOME, agent and XDG paths, short socket root, cleared TMUX. Never test kill/restore on a personal server. Real agent tests have [additional gates](../internal/tmux/real_agents_integration_test.go). |
| Compatibility | `make sandbox TMUX_VERSION=3.5a` builds current code for Linux. For broad coverage see [matrix runner](../scripts/quality-graph-tmux-versions.sh), [result comparison](../scripts/tmux_matrix_check.py) and [scheduled verification](../.github/workflows/scheduled-verification.yml). |
| Repository | [make check](../Makefile) includes builds, vet, lint, shell checks, race suites and integration. Not identical to CI. `python3 -m unittest discover -s scripts -p 'test_quality*.py'` exercises Python checks. |

## Delivery

For agent-authored pull requests, follow the [PR workflow](../AGENTS.md#pull-requests).


[Quality Graph](../qg.yaml) declares CI nodes, prerequisites and pinned validation command. Change graph inputs, not generated `quality-graph*.yml` files or [manifest](../.quality-graph/manifest.json) by hand. See [migration history](../.github/quality-graph-migration.md) and [audit notes](../.github/quality-audits.md); use current [audit](../scripts/audit-quality.sh), [diff](../scripts/quality_diff.py) and [performance](../scripts/performance_diff.py) scripts for gate behavior. A historical dependency advisory is not a current audit result.

Public docs use [React routes](src/routes.tsx), not this Markdown. Preserve canonical paths; add the component to the route children, check navigation and SEO, and verify both client navigation and direct page loads. [SSR](src/prerender.tsx) derives paths; [prerender](prerender.mjs) writes per-route HTML after TypeScript and Vite. Use Node 26, `make docs-install docs-build`, then `make docs-preview`. [Pages](../.github/workflows/pages.yml) watches `docs/**` on main (including wiki edits) and publishes `docs/dist`; `public/` is copied, including [installer](public/install.sh). See [recording instructions](tapes/README.md) for GIFs.

For packaging compare [GoReleaser build IDs and archives](../.goreleaser.yaml), installer selection, [AUR](../scripts/aur-update.sh) and [tap correction](../scripts/fix-homebrew-tap.sh). `make dist` is a local snapshot with `--clean`; release targets instead [tag and push](../scripts/release.sh), triggering [publication](../.github/workflows/release.yml). Do not use release targets as validation.
