package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/config"
	"github.com/alchemmist/lazy-tmux/internal/integration"
	"github.com/alchemmist/lazy-tmux/internal/integration/antex"
	"github.com/alchemmist/lazy-tmux/internal/integration/claude"
	"github.com/alchemmist/lazy-tmux/internal/integration/codex"
	"github.com/alchemmist/lazy-tmux/internal/integration/pi"
	"github.com/alchemmist/lazy-tmux/internal/snapshot"
	"github.com/alchemmist/lazy-tmux/internal/store"
	"github.com/alchemmist/lazy-tmux/internal/tmux"
)

const saveAllWorkerLimit = 4

var (
	errPiShutdown          = errors.New("changed from Pi to shell")
	errSessionNameEmpty    = errors.New("session name is empty")
	errWindowNameEmpty     = errors.New("window name is empty")
	errSourceSessionEmpty  = errors.New("source session is empty")
	errWindowNotInSnapshot = errors.New("window not found in snapshot")
	errAlreadyExists       = errors.New("already exists")
	errAlreadyInStorage    = errors.New("already exists in storage")
	errAlreadyAwake        = errors.New("is already awake")
	errNotRunning          = errors.New("is not running")
	errDaemonRunning       = errors.New("daemon already running")
)

type tmuxSessionManager interface {
	ListSessions() ([]string, error)
	SessionsLastAttached() map[string]time.Time
	CurrentSession() (string, error)
	SessionExists(name string) bool
	SessionID(name string) (string, error)
	KillSessionID(sessionID string) error
	SocketPath() string
}

type tmuxSessionCapturer interface {
	InspectSession(name string) (snapshot.SessionSnapshot, error)
	CaptureSession(name string) (snapshot.SessionSnapshot, error)
	CapturePaneScrollback(target string, lines int) (string, error)
}

type tmuxSessionRestorer interface {
	RestoreSession(ctx context.Context, snap snapshot.SessionSnapshot) error
	SwitchClient(target string) error
	SynchronizeWindowSize(target string) error
	AttachSession(target string) error
	InsideTmux() bool
}

type tmuxSessionMutator interface {
	NewSession(name string) error
	NewWindow(session, name string) error
	KillWindow(session string, windowIndex int) error
	KillSession(session string) error
	RenameWindow(session string, windowIndex int, name string) error
	RenameSession(session, name string) error
}

type tmuxClient interface {
	tmuxSessionManager
	tmuxSessionCapturer
	tmuxSessionRestorer
	tmuxSessionMutator
}

type App struct {
	cfg               config.Config
	store             *store.Store
	tmux              tmuxClient
	integrations      *integration.Registry
	pickerCacheMu     sync.Mutex
	pickerCache       map[string]cachedPickerSnapshot
	pickerLoads       map[pickerCacheKey]*pickerSnapshotLoad
	pickerCacheMisses int
}

type cachedPickerSnapshot struct {
	capturedAt time.Time
	file       string
	snapshot   snapshot.SessionSnapshot
}

type pickerCacheKey struct {
	sessionName string
	file        string
	capturedAt  time.Time
}

type pickerSnapshotLoad struct {
	done     chan struct{}
	snapshot snapshot.SessionSnapshot
	err      error
}

func New(cfg config.Config) *App {
	client := tmux.NewClient(config.ExpandHome(cfg.TmuxBin))
	client.SetRestoreTimeout(cfg.RestoreTimeout)
	client.SetRestoreAllowlist(cfg.RestoreAllowlist)
	client.SetRestoreDenylist(cfg.RestoreDenylist)

	registry := buildRegistry(
		cfg.Integrations,
		ClaudeStatusDir(cfg.DataDir),
		client.CapturePiPanes,
		client.CaptureAgentPanes,
	)
	client.SetRestoreResolver(registry)

	return &App{
		cfg:               cfg,
		store:             store.New(cfg.DataDir),
		tmux:              client,
		integrations:      registry,
		pickerCacheMu:     sync.Mutex{},
		pickerCache:       make(map[string]cachedPickerSnapshot),
		pickerLoads:       make(map[pickerCacheKey]*pickerSnapshotLoad),
		pickerCacheMisses: 0,
	}
}

func ClaudeStatusDir(dataDir string) string {
	return filepath.Join(dataDir, "claude-status")
}

func buildRegistry(
	cfg config.IntegrationsConfig,
	statusDir string,
	piStatus pi.StatusLoader,
	agentStatus integration.StatusLoader,
) *integration.Registry {
	if !cfg.Enabled {
		return integration.NewRegistry()
	}

	var items []integration.Integration

	if cfg.Pi.Enabled {
		items = append(items, pi.New(
			config.ExpandHome(cfg.Pi.Home), config.ExpandHome(cfg.Pi.SessionDir),
		).WithStatusLoader(piStatus))
	}
	if cfg.Codex.Enabled {
		items = append(
			items,
			codex.New(config.ExpandHome(cfg.Codex.Home)).WithStatusLoader(agentStatus),
		)
	}
	if cfg.Claude.Enabled {
		items = append(
			items,
			claude.New(config.ExpandHome(cfg.Claude.Home), statusDir).WithStatusLoader(agentStatus),
		)
	}

	if cfg.Antex.Enabled {
		items = append(
			items,
			antex.New(config.ExpandHome(cfg.Antex.Home)).WithStatusLoader(agentStatus),
		)
	}

	return integration.NewRegistry(items...)
}

func (a *App) SaveAll() (int, error) {
	sessions, err := a.tmux.ListSessions()
	if err != nil {
		return 0, fmt.Errorf("list sessions: %w", err)
	}

	integrationScope := a.integrations.Scope()
	// Resolve foreground arguments from a fresh process listing for each session.
	capture := a.tmux.CaptureSession
	errs := parallelMap(sessions, saveAllWorkerLimit, func(session string) error {
		return a.saveSession(session, integrationScope, true, capture)
	})
	saved := 0
	for index, err := range errs {
		if err == nil {
			saved++

			continue
		}
		// A concurrent bulk or manual save already published a newer version.
		// Do not count this pass as a write or allow this exception in Sleep.
		if errors.Is(err, store.ErrOutdatedCapture) {
			errs[index] = nil

			continue
		}
		errs[index] = fmt.Errorf("session %q: %w", sessions[index], err)
	}

	return saved, errors.Join(errs...)
}

func (a *App) SaveSession(session string) error {
	return a.saveSession(session, a.integrations.Scope(), false, a.tmux.CaptureSession)
}

func (a *App) SaveCurrent() error {
	name, err := a.tmux.CurrentSession()
	if err != nil {
		return fmt.Errorf("get current session: %w", err)
	}

	return a.SaveSession(name)
}

func (a *App) Restore(session string, switchClient bool) error {
	return a.RestoreTarget(PickerTarget{SessionName: session}, switchClient)
}

func (a *App) RestoreTarget(target PickerTarget, switchClient bool) error {
	return a.restoreTarget(target, switchClient, false)
}

// RestoreLastGood explicitly accepts an older complete snapshot, never a partial layout.
func (a *App) RestoreLastGood(session string, switchClient bool) error {
	return a.restoreTarget(PickerTarget{SessionName: session}, switchClient, true)
}

func (a *App) Bootstrap(session string) error {
	target := strings.TrimSpace(session)
	if target == "" || target == "last" {
		rec, err := a.store.LatestRecord()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}

			return fmt.Errorf("get latest record: %w", err)
		}

		target = rec.SessionName
	}

	return a.Restore(target, true)
}

func (a *App) ListRecords() ([]snapshot.Record, error) {
	records, err := a.store.ListRecords()
	if err != nil {
		return nil, fmt.Errorf("list records: %w", err)
	}

	return records, nil
}

func (a *App) restoreTarget(target PickerTarget, switchClient, lastGood bool) error {
	preExisted := a.tmux.SessionExists(target.SessionName)
	err := a.restoreSession(context.Background(), target, lastGood)
	if err != nil {
		return err
	}

	if switchClient {
		return a.handoffToTarget(target, false, !preExisted)
	}

	return nil
}

func (a *App) saveSession(
	session string,
	integrationScope *integration.Registry,
	bulk bool,
	capture func(string) (snapshot.SessionSnapshot, error),
) error {
	snap, err := capture(session)
	if err != nil {
		return fmt.Errorf("capture session: %w", err)
	}

	err = integrationScope.EnrichForSave(&snap)
	// Pi publishes its binding separately from the pane process. Re-read both
	// once, but never let a disappearing agent turn into a saved shell.
	if errors.Is(err, pi.ErrUnverified) {
		const bindingRetryDelay = 250 * time.Millisecond
		time.Sleep(bindingRetryDelay)
		retry, captureErr := a.tmux.CaptureSession(session)
		if captureErr == nil && samePiPanes(snap, retry) {
			snap = retry
			err = a.integrations.Scope().EnrichForSave(&snap)
		}
	}
	if err != nil {
		path, checkpointErr := a.store.SaveLayoutCheckpoint(snap, err.Error())
		if checkpointErr != nil {
			return errors.Join(err, fmt.Errorf("save layout checkpoint: %w", checkpointErr))
		}

		return fmt.Errorf("layout saved to %s; resumable snapshot not updated: %w", path, err)
	}

	if a.cfg.Scrollback.Enabled {
		err = a.captureShellScrollback(&snap)
		if err != nil {
			return err
		}
	}
	var check func(snapshot.SessionSnapshot) error
	if bulk {
		check = protectPiOnShutdown(snap)
	}
	err = a.store.SaveSessionChecked(snap, check)
	if err != nil {
		return fmt.Errorf("save session: %w", err)
	}

	return nil
}

func (a *App) restoreSessionForTarget(ctx context.Context, target PickerTarget) error {
	return a.restoreSession(ctx, target, false)
}

func (a *App) restoreSession(ctx context.Context, target PickerTarget, lastGood bool) error {
	session := target.SessionName
	if session == "" {
		return errSessionNameEmpty
	}

	// A live-only target needs a handoff, not a saved restore recipe.
	sessionID, err := a.tmux.SessionID(session)
	if err != nil {
		return fmt.Errorf("lookup session: %w", err)
	}
	if sessionID != "" {
		exists, err := a.store.SessionExists(session)
		if err != nil {
			return fmt.Errorf("check saved session: %w", err)
		}
		if !exists {
			return nil
		}
	}

	snap, err := a.store.LoadSession(session)
	if err != nil {
		return fmt.Errorf("load session: %w", err)
	}

	if sessionID == "" {
		err = a.store.CheckRestoreCheckpoint(snap)
		if err != nil && (!lastGood || !errors.Is(err, store.ErrStaleRestore)) {
			return fmt.Errorf("check restore checkpoint: %w", err)
		}
	}
	err = a.tmux.RestoreSession(ctx, snap)
	if err != nil && !errors.Is(err, tmux.ErrSessionExists) {
		return fmt.Errorf("restore session: %w", err)
	}

	err = a.store.MarkSessionAccessed(session, time.Now().UTC())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("mark session accessed: %w", err)
	}

	return nil
}

func (a *App) handoffToTarget(
	target PickerTarget,
	allowAttach bool,
	synchronizeSize bool,
) error {
	session := target.SessionName

	switchTarget := session
	if target.WindowIndex != nil {
		switchTarget = fmt.Sprintf("%s:%d", session, *target.WindowIndex)
	}

	if a.tmux.InsideTmux() {
		err := a.tmux.SwitchClient(switchTarget)
		if err != nil {
			return fmt.Errorf("switch client: %w", err)
		}
		if synchronizeSize {
			err = a.tmux.SynchronizeWindowSize(switchTarget)
			if err != nil {
				return fmt.Errorf("synchronize window size: %w", err)
			}
		}

		return nil
	}

	if !allowAttach {
		return nil
	}

	err := a.tmux.AttachSession(switchTarget)
	if err != nil {
		return fmt.Errorf("attach session: %w", err)
	}

	return nil
}

func (a *App) captureShellScrollback(snap *snapshot.SessionSnapshot) error {
	lines := a.cfg.Scrollback.Lines
	if lines <= 0 {
		lines = 5000
	}

	for win := range snap.Windows {
		for pi := range snap.Windows[win].Panes {
			pane := &snap.Windows[win].Panes[pi]
			if strings.TrimSpace(pane.RestoreCmd) != "" || !isShellCommandName(pane.CurrentCmd) {
				continue
			}

			target := tmux.PaneTarget(snap.SessionName, snap.Windows[win].Index, pane.Index)

			out, err := a.tmux.CapturePaneScrollback(target, lines)
			if err != nil {
				return fmt.Errorf("capture scrollback %s: %w", target, err)
			}

			out = strings.TrimRight(out, "\n")
			if strings.TrimSpace(out) == "" {
				continue
			}

			pane.Scrollback = &snapshot.ScrollbackRef{
				Content: out + "\n",
				Ref:     "",
				Lines:   0,
				Bytes:   0,
			}
		}
	}

	return nil
}

func isShellCommandName(cmd string) bool {
	fields := strings.Fields(strings.TrimSpace(cmd))
	if len(fields) == 0 {
		return false
	}

	base := strings.TrimPrefix(filepath.Base(fields[0]), "-")
	switch base {
	case "bash", "zsh", "fish", "sh", "ksh":
		return true
	default:
		return false
	}
}

func samePiPanes(before, after snapshot.SessionSnapshot) bool {
	if len(before.Windows) != len(after.Windows) {
		return false
	}
	matcher := pi.New("", "")
	for i, w := range before.Windows {
		next := after.Windows[i]
		if w.Index != next.Index || len(w.Panes) != len(next.Panes) {
			return false
		}
		for j, pane := range w.Panes {
			if !sameCapturePane(matcher, pane, next.Panes[j]) {
				return false
			}
		}
	}

	return true
}

func sameCapturePane(matcher *pi.Integration, before, after snapshot.Pane) bool {
	if before.Index != after.Index || before.ProcessPID <= 0 ||
		before.ProcessPID != after.ProcessPID ||
		before.CurrentPath != after.CurrentPath {
		return false
	}
	if matcher.Matches(before) {
		return matcher.Matches(after) &&
			(before.LiveStatusID == "" || before.LiveStatusID == after.LiveStatusID)
	}

	return before.CurrentCmd == after.CurrentCmd && before.RestoreCmd == after.RestoreCmd
}

// During logout Pi may exit before tmux and the daemon. A fresh capture
// then sees only the parent shell, with no failed integration to retry.
func protectPiOnShutdown(next snapshot.SessionSnapshot) func(snapshot.SessionSnapshot) error {
	shells := make(map[[2]int]bool)
	for _, window := range next.Windows {
		for _, pane := range window.Panes {
			if isShellCommandName(pane.CurrentCmd) && pane.Meta["pi.session_id"] == "" &&
				pane.Agent == nil {
				shells[[2]int{window.Index, pane.Index}] = true
			}
		}
	}
	if len(shells) == 0 {
		return nil
	}

	return func(old snapshot.SessionSnapshot) error {
		for _, window := range old.Windows {
			for _, pane := range window.Panes {
				if !shells[[2]int{window.Index, pane.Index}] {
					continue
				}
				if pane.Meta["pi.session_id"] != "" ||
					(pane.Agent != nil && pane.Agent.Kind == snapshot.AgentPi) {
					return fmt.Errorf(
						"%s:%d.%d %w; keeping previous snapshot; if intentional use lazy-tmux save -session %q",
						old.SessionName,
						window.Index,
						pane.Index,
						errPiShutdown,
						old.SessionName,
					)
				}
			}
		}

		return nil
	}
}
