package picker

import (
	"context"
	"errors"

	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

var errTUIDisabled = errors.New("TUI picker disabled in fzf-only build")

type Target struct {
	SessionName string
	WindowIndex *int
}

type QuickSession struct {
	Name     string
	Restored bool
	Current  bool
	Working  bool
}

type Session struct {
	Record   snapshot.Record
	Windows  []snapshot.Window
	Restored bool

	Statuses map[int]WindowStatus
}

type WindowStatus int

const (
	StatusNone WindowStatus = iota
	StatusWorking
	StatusAwaitingDecision
	StatusAwaitingInput
	StatusIdle
	StatusError
	StatusNeedsSetup
	StatusRestorePending
)

// Progress carries either an ordered outline or a replacement for one session.
type Progress struct {
	Status  WindowStatus
	Index   int
	Name    string
	Window  *snapshot.Window
	Outline []Session
	Session *Session
	Err     error
}
type Actions struct {
	Stream        func(context.Context, func(Progress)) error
	DeleteWindow  func(session string, windowIndex int) error
	DeleteSession func(session string) error
	RenameWindow  func(session string, windowIndex int, name string) error
	RenameSession func(session, name string) error
	NewSession    func(name string) error
	NewWindow     func(session, name string) error
	Reload        func() ([]Session, error)
	// Outline is the session index only. The picker draws it immediately and
	// fills windows, then agent status, in the background.
	Outline func() ([]Session, error)
	// RefreshStatuses returns agent activity for sessions that already have windows.
	RefreshStatuses func([]Session) (map[string]map[int]WindowStatus, error)
	Wakeup          func(session string) error
	Sleep           func(session string) error
	SetTheme        func(theme string) error
}
