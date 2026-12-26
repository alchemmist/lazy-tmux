package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/alchemmist/lazy-tmux/internal/app"
	"github.com/alchemmist/lazy-tmux/internal/config"
	"github.com/alchemmist/lazy-tmux/internal/store"
)

func runPicker(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(cmdPicker, flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	fzfEngine := flags.Bool("fzf-engine", false, "use fzf engine instead of built-in TUI")
	windows := flags.Bool("windows", false, "fzf engine: pick a window instead of a session")
	sessionsOnly := flags.Bool("sessions-only", false, "open the fast sessions-only TUI")
	startNext := flags.Bool("start-next", false, "start on the next session")
	sessionSort := flags.String("session-sort", "", "session sort keys: field[:asc|desc],...")
	windowSort := flags.String("window-sort", "", "window sort keys: field[:asc|desc],...")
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
			pickerHelp(stdout)

			return 0
		}

		writeErr(stderr, fmt.Errorf("parse flags: %w", err))

		return 1
	}

	err = validatePickerEngineFlags(*fzfEngine, *windows, *sessionsOnly, *startNext)
	if err != nil {
		writeErr(stderr, err)

		return 1
	}

	cfg, ok := loadConfig(stderr)
	if !ok {
		return 1
	}

	applyDirBinOverrides(flags, &cfg, dataDir, tmuxBin)

	if flagPassed(flags, "restore-timeout") {
		cfg.RestoreTimeout = *restoreTimeout
	}

	sortOpts, err := app.ParsePickerSortOptions(*sessionSort, *windowSort)
	if err != nil {
		writeErr(stderr, fmt.Errorf("parse sort options: %w", err))

		return 1
	}

	err = prepareValidated(flags, stderr)
	if err != nil {
		writeErr(stderr, err)

		return 1
	}
	tmuxApp := app.New(cfg)

	return runPickerMode(tmuxApp, *fzfEngine, *windows, *sessionsOnly, *startNext, sortOpts, stderr)
}

func runPickerMode(
	tmuxApp *app.App,
	fzfEngine, windows, sessionsOnly, startNext bool,
	sortOpts app.PickerSortOptions,
	stderr io.Writer,
) int {
	if fzfEngine {
		return runFZFPicker(tmuxApp, windows, sortOpts, stderr)
	}
	if sessionsOnly {
		initialOffset := 0
		if startNext {
			initialOffset = 1
		}

		return runQuickSessionPicker(tmuxApp, initialOffset, stderr)
	}

	return runTUIPicker(tmuxApp, sortOpts, stderr)
}

func validatePickerEngineFlags(fzfEngine, windows, sessionsOnly, startNext bool) error {
	if windows && !fzfEngine {
		return errWindowsRequiresFzf
	}
	if sessionsOnly && fzfEngine {
		return errSessionsOnlyRequiresTUI
	}
	if startNext && !sessionsOnly {
		return errStartNextRequiresTUI
	}

	return nil
}

func runQuickSessionPicker(
	tmuxApp *app.App,
	initialOffset int,
	stderr io.Writer,
) int {
	session, err := tmuxApp.SelectQuickSessionWithTUI(initialOffset)
	if err != nil {
		writeErr(stderr, fmt.Errorf("select session: %w", err))

		return 1
	}

	err = tmuxApp.OpenQuickSession(session)
	err = recoverPickerTarget(tmuxApp, app.PickerTarget{SessionName: session}, err)
	if err != nil {
		writeErr(stderr, fmt.Errorf("restore target: %w", err))

		return 1
	}

	return 0
}

func runTUIPicker(tmuxApp *app.App, sortOpts app.PickerSortOptions, stderr io.Writer) int {
	for {
		target, err := tmuxApp.SelectTargetWithTUISorted(sortOpts)
		if err != nil {
			writeErr(stderr, fmt.Errorf("select target: %w", err))

			return 1
		}

		cancelled, err := tmuxApp.RestoreTargetAnimated(target)
		err = recoverPickerTarget(tmuxApp, target, err)
		if err != nil {
			writeErr(stderr, fmt.Errorf("restore target: %w", err))

			return 1
		}

		if cancelled {
			continue
		}

		return 0
	}
}

func runFZFPicker(
	tmuxApp *app.App,
	windows bool,
	sortOpts app.PickerSortOptions,
	stderr io.Writer,
) int {
	var (
		target app.PickerTarget
		err    error
	)

	if windows {
		target, err = tmuxApp.SelectTargetWithFZFSorted(sortOpts)
	} else {
		var session string

		session, err = tmuxApp.SelectWithFZFSorted(sortOpts)
		target = app.PickerTarget{SessionName: session}
	}

	if err != nil {
		writeErr(stderr, fmt.Errorf("select target: %w", err))

		return 1
	}

	err = tmuxApp.RestoreTargetInteractive(target)
	err = recoverPickerTarget(tmuxApp, target, err)
	if err != nil {
		writeErr(stderr, fmt.Errorf("restore target: %w", err))

		return 1
	}

	return 0
}

// Recovery is interactive only: never consume a piped answer or silently roll back.
func recoverPickerTarget(tmuxApp *app.App, target app.PickerTarget, restoreErr error) error {
	if !errors.Is(restoreErr, store.ErrStaleRestore) {
		return restoreErr
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return restoreErr
	}
	defer func() { _ = tty.Close() }()
	if !confirmLastGood(tty, tty, target.SessionName) {
		return restoreErr
	}

	err = tmuxApp.RestoreTargetInteractiveLastGood(target)
	if err != nil {
		return fmt.Errorf("restore last complete snapshot: %w", err)
	}

	return nil
}

func confirmLastGood(input io.Reader, output io.Writer, name string) bool {
	_, err := fmt.Fprintf(
		output,
		"\n%q: latest capture is incomplete. Restore the last complete snapshot? "+
			"Newer changes may be missing. [y/N] ",
		name,
	)
	if err != nil {
		return false
	}
	line, err := bufio.NewReader(input).ReadString('\n')

	return err == nil && strings.EqualFold(strings.TrimSpace(line), "y")
}

func pickerHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `Usage: lazy-tmux picker [flags]

Open session picker and restore selected session

Flags:
  -data-dir         snapshot directory
  -fzf-engine       use fzf engine instead of built-in TUI
  -windows          fzf engine: pick a window instead of a session
  -restore-timeout  max wait for restored pane commands to start (0 disables)
  -sessions-only    open the fast sessions-only TUI
  -start-next       start the sessions-only picker on the next session
  -session-sort     session sort keys: field[:asc|desc],...
  -window-sort      window sort keys: field[:asc|desc],...
  -tmux-bin         tmux binary
`)
}
