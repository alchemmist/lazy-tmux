package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/alchemmist/lazy-tmux/internal/app"
	"github.com/alchemmist/lazy-tmux/internal/config"
)

func runRestore(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(cmdRestore, flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	session := flags.String("session", "", "session to restore")
	lastGood := flags.Bool("last-good", false, "accept the last complete snapshot despite a newer incomplete capture")
	switchClient := flags.Bool("switch", true, "switch active client to restored session")
	dataDir := flags.String("data-dir", "", "snapshot directory")
	tmuxBin := flags.String("tmux-bin", "", "tmux binary")
	restoreTimeout := flags.Duration(
		"restore-timeout",
		config.Default().RestoreTimeout,
		"max wait for restored pane commands to start (0 disables)",
	)

	err := flags.Parse(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			restoreHelp(stdout)

			return 0
		}

		writeErr(stderr, fmt.Errorf("parse flags: %w", err))

		return 1
	}

	if strings.TrimSpace(*session) == "" {
		writeErr(stderr, fmt.Errorf("restore %w", errRequiresSession))

		return 1
	}

	cfg, ok := loadConfig(stderr)
	if !ok {
		return 1
	}

	if flagPassed(flags, "data-dir") {
		cfg.DataDir = *dataDir
	}

	if flagPassed(flags, "tmux-bin") {
		cfg.TmuxBin = *tmuxBin
	}

	if flagPassed(flags, "restore-timeout") {
		cfg.RestoreTimeout = *restoreTimeout
	}

	tmuxApp := app.New(cfg)

	restore := tmuxApp.Restore
	if *lastGood {
		restore = tmuxApp.RestoreLastGood
	}
	err = restore(strings.TrimSpace(*session), *switchClient)
	if err != nil {
		writeErr(stderr, fmt.Errorf("restore session: %w", err))

		return 1
	}

	return 0
}

func restoreHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `Usage: lazy-tmux restore [flags]

Restore one session from disk

Flags:
  -data-dir         snapshot directory
  -last-good        accept an older complete snapshot (newer changes may be missing)
  -restore-timeout  max wait for restored pane commands to start (0 disables)
  -session          session to restore
  -switch           switch active client to restored session (default true)
  -tmux-bin         tmux binary
`)
}
