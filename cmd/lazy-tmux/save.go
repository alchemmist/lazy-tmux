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

func runSave(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(cmdSave, flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	all := flags.Bool("all", false, "save all sessions")
	session := flags.String("session", "", "save specific session")
	scrollback := flags.Bool("scrollback", false, "capture shell pane scrollback")
	scrollbackLines := flags.Int(
		"scrollback-lines",
		config.DefaultScrollbackLines,
		"max shell scrollback lines per pane",
	)
	dataDir := flags.String("data-dir", "", "snapshot directory")
	tmuxBin := flags.String("tmux-bin", "", "tmux binary")

	err := flags.Parse(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			saveHelp(stdout)

			return 0
		}

		writeErr(stderr, fmt.Errorf("parse flags: %w", err))

		return 1
	}

	cfg, ok := loadConfig(stderr)
	if !ok {
		return 1
	}

	applyDirBinOverrides(flags, &cfg, dataDir, tmuxBin)

	err = applyScrollbackOverrides(flags, &cfg, scrollback, scrollbackLines)
	if err != nil {
		writeErr(stderr, err)

		return 1
	}

	err = prepareValidated(flags, stderr)
	if err != nil {
		writeErr(stderr, err)

		return 1
	}
	tmuxApp := app.New(cfg)

	switch {
	case *all:
		err = saveAllSessions(tmuxApp, stdout)
	case strings.TrimSpace(*session) != "":
		err = tmuxApp.SaveSession(*session)
	default:
		err = tmuxApp.SaveCurrent()
	}

	if err != nil {
		writeErr(stderr, fmt.Errorf("save session: %w", err))

		return 1
	}

	return 0
}

func saveAllSessions(tmuxApp *app.App, stdout io.Writer) error {
	saved, err := tmuxApp.SaveAll()
	if err != nil {
		return fmt.Errorf("saved %d session(s): %w", saved, err)
	}

	if saved == 0 {
		_, _ = fmt.Fprintln(stdout,
			"no running tmux sessions found or all saves superseded "+
				"(if you do have sessions, set tmux_bin / --tmux-bin to your tmux binary)")
	} else {
		_, _ = fmt.Fprintf(stdout, "saved %d session(s)\n", saved)
	}

	return nil
}

func saveHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `Usage: lazy-tmux save [flags]

Save current or selected sessions

Flags:
  -all              save all sessions
  -data-dir         snapshot directory
  -scrollback       capture shell pane scrollback
  -scrollback-lines int   max shell scrollback lines per pane (default 5000)
  -session         save specific session
  -tmux-bin        tmux binary
`)
}
