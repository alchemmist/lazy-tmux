#!/usr/bin/env bash
# Black-box regression: real CLI + tmux + offline Pi. Never use the caller's server.
set -euo pipefail
root=$(mktemp -d /tmp/lzt-e2e.XXXXXX)
unset TMUX TMUX_PANE PI_SESSION_FILE PI_SESSION_ID
export HOME="$root/home" TMUX_TMPDIR="$root/socket" SHELL=/bin/sh PI_OFFLINE=1
export XDG_CONFIG_HOME="$HOME/config" XDG_DATA_HOME="$HOME/data" XDG_RUNTIME_DIR="$root/run"
export PI_CODING_AGENT_DIR="$HOME/pi" PI_CODING_AGENT_SESSION_DIR="$HOME/pi/sessions"
export LAZY_TMUX_CONFIG="$HOME/config.toml" LAZY_TMUX_DATA_DIR="$HOME/store"
mkdir -p "$HOME" "$TMUX_TMPDIR" "$XDG_RUNTIME_DIR"
trap 'tmux kill-server 2>/dev/null || true; rm -rf "$root"' EXIT
lazy-tmux setup >/dev/null
tmux -f /dev/null new-session -d -s work -n shell -c "$HOME"
tmux set-option -s exit-empty off
tmux new-window -d -t '=work:' -n chat -c "$HOME" 'exec pi --no-tools'
binding() { tmux display-message -p -t '=work:chat' '#{@lazy_tmux_pi_binding}'; }
wait_id() { for _ in {1..200}; do if binding | jq -er '.session_id | select(length > 0)'; then return 0; fi; sleep 0.1; done; return 1; }
id=$(wait_id)
lazy-tmux sleep --session work
if tmux has-session -t '=work' 2>/dev/null; then exit 1; fi
lazy-tmux restore --session work --switch=false
test "$(wait_id)" = "$id"
test "$(tmux list-windows -t '=work' -F '#{window_name}')" = $'shell\nchat'
lazy-tmux save --session work
