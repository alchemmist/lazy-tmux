<h2>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/public/assets/logo-white.svg">
    <img src="./docs/public/assets/logo.svg" alt="Favicon Preview" width="60" align="center">
  </picture>
  &nbsp;&nbsp;&nbsp;lazy-tmux
</h2>

[![quality](https://github.com/alchemmist/lazy-tmux/actions/workflows/quality-graph.yml/badge.svg?branch=main)](https://github.com/alchemmist/lazy-tmux/actions/workflows/quality-graph.yml)
[![release](https://img.shields.io/github/v/release/alchemmist/lazy-tmux)](https://github.com/alchemmist/lazy-tmux/releases/latest)
[![homebrew](https://img.shields.io/badge/homebrew-alchemmist%2Ftap%2Flazy--tmux-FBB040?logo=homebrew&logoColor=white)](https://github.com/alchemmist/homebrew-tap)
[![AUR](https://img.shields.io/aur/version/lazy-tmux?logo=archlinux)](https://aur.archlinux.org/packages/lazy-tmux)
[![Docker pulls](https://img.shields.io/docker/pulls/alchemmist/lazy-tmux?logo=docker)](https://hub.docker.com/r/alchemmist/lazy-tmux)
[![Go](https://img.shields.io/github/go-mod/go-version/alchemmist/lazy-tmux?logo=go)](go.mod)
[![license](https://img.shields.io/github/license/alchemmist/lazy-tmux)](LICENSE)
[![platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux-8a8a8a)](https://lazy-tmux.xyz/installation/)

Project architect: [@alchemmist](https://github.com/alchemmist)

Save your tmux sessions, then use the interactive picker to restore just the sessions or windows you need. Snapshots preserve pane layouts, running commands, and optional scrollback history.

![lazy-tmux demo — save, kill-server, and restore via the picker](./docs/public/assets/demo.gif)

For installation, usage, and the full CLI reference, see [lazy-tmux.xyz](https://lazy-tmux.xyz).

### Recovering after an incomplete save

If an agent could not be verified, lazy-tmux keeps the last complete snapshot and records the newer layout separately. Review the checkpoint named in the error. To explicitly accept that newer changes may be missing, run `lazy-tmux restore -session NAME -last-good`. This does not bypass agent identity checks. Interactive pickers offer this recovery with a default-no confirmation. Automatic restores still reject stale snapshots.

Pi normally creates a new history file only on the first conversation message. For an empty interactive session, the managed extension keeps its header and setup entries in a private `lazy-tmux-recovery` directory under the Pi agent home. This leaves Pi's intended file untouched. Restore prefers that original file if Pi subsequently wrote it and verifies its identity; it does not substitute an empty history for a mismatching file. Keep the recovery directory with your Pi data.

Developer documentation: [repository wiki](docs/README.md).
