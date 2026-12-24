//go:build !lazy_fzf

package picker

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

var (
	errDeleteWindowUnavailable  = errors.New("delete window not available")
	errDeleteSessionUnavailable = errors.New("delete session not available")
	errRenameWindowUnavailable  = errors.New("rename window not available")
	errRenameSessionUnavailable = errors.New("rename session not available")
	errNewSessionUnavailable    = errors.New("new session not available")
	errNewWindowUnavailable     = errors.New("new window not available")
	errSelectSessionForWindow   = errors.New("select a session to create a window")
	errSelectSessionToWakeup    = errors.New("select a session to wakeup")
	errWakeupUnavailable        = errors.New("wakeup not available")
	errSelectSessionToSleep     = errors.New("select a session to sleep")
	errSleepUnavailable         = errors.New("sleep not available")
)

type markState int

const (
	markNone markState = iota
	markPartial
	markFull
)

func targetKey(session string, windowIndex int) string {
	return session + "\x00" + strconv.Itoa(windowIndex)
}

func (m *pickerModel) sessionWindowIndices(session string) []int {
	for index := range m.sessions {
		if m.sessions[index].Record.SessionName != session {
			continue
		}

		idxs := make([]int, 0, len(m.sessions[index].Windows))
		for _, win := range m.sessions[index].Windows {
			idxs = append(idxs, win.Index)
		}

		return idxs
	}

	return nil
}

func (m *pickerModel) markWindow(target Target) {
	if target.WindowIndex == nil {
		return
	}

	m.marked[targetKey(target.SessionName, *target.WindowIndex)] = struct{}{}
}

func (m *pickerModel) markSession(session string) {
	idxs := m.sessionWindowIndices(session)
	if len(idxs) == 0 {
		return
	}

	unmarkAll := true

	for _, idx := range idxs {
		if _, ok := m.marked[targetKey(session, idx)]; !ok {
			unmarkAll = false

			break
		}
	}

	for _, idx := range idxs {
		key := targetKey(session, idx)
		if unmarkAll {
			delete(m.marked, key)
		} else {
			m.marked[key] = struct{}{}
		}
	}
}

func (m *pickerModel) toggleMark(row pickerRow) {
	if row.synthetic {
		return
	}

	if row.target.WindowIndex == nil {
		m.markSession(row.target.SessionName)

		return
	}

	key := targetKey(row.target.SessionName, *row.target.WindowIndex)
	if _, ok := m.marked[key]; ok {
		delete(m.marked, key)
	} else {
		m.marked[key] = struct{}{}
	}
}

func (m pickerModel) markState(row pickerRow) markState {
	if row.target.WindowIndex != nil {
		if _, ok := m.marked[targetKey(row.target.SessionName, *row.target.WindowIndex)]; ok {
			return markFull
		}

		return markNone
	}

	idxs := m.sessionWindowIndices(row.target.SessionName)
	if len(idxs) == 0 {
		return markNone
	}

	marked := 0

	for _, idx := range idxs {
		if _, ok := m.marked[targetKey(row.target.SessionName, idx)]; ok {
			marked++
		}
	}

	switch {
	case marked == 0:
		return markNone
	case marked == len(idxs):
		return markFull
	default:
		return markPartial
	}
}

type deleteTarget struct {
	name    string
	windows []int
	whole   bool
}
type deleteFinished struct {
	err     error
	refresh bool
}

func (m *pickerModel) commitDelete() tea.Cmd {
	plan, kept, refresh := m.planDelete()
	if len(plan) == 0 {
		m.exitMode()

		return nil
	}
	if m.stopStream != nil {
		m.stopStream()
		m.progress = nil
	}
	m.reloadGeneration++
	m.statusGeneration++
	m.reloadPending = false
	m.loading = false
	m.sessions = kept
	m.clearStatus()
	m.exitMode()
	actions := m.actions
	done := make(chan struct{})
	m.deleting = done
	var result deleteFinished
	go func() {
		defer close(done)
		var errs []error
		for _, t := range plan {
			err := t.execute(actions)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", t.name, err))
			}
		}
		result = deleteFinished{err: errors.Join(errs...), refresh: refresh}
	}()

	return func() tea.Msg {
		<-done

		return result
	}
}

func (m *pickerModel) planDelete() ([]deleteTarget, []Session, bool) {
	marked := m.marked
	var plan []deleteTarget
	kept := make([]Session, 0, len(m.sessions))
	refresh := m.reloadPending
	for _, session := range m.sessions {
		name := session.Record.SessionName
		var indices []int
		for _, w := range session.Windows {
			if _, ok := marked[targetKey(name, w.Index)]; ok {
				indices = append(indices, w.Index)
			}
		}
		if len(indices) == 0 {
			kept = append(kept, session)

			continue
		}
		whole := len(indices) == len(session.Windows) && (m.progress == nil || m.detailed[name])
		plan = append(plan, deleteTarget{name: name, windows: indices, whole: whole})
		if !whole {
			refresh = true
			session.Windows = slices.DeleteFunc(
				slices.Clone(session.Windows),
				func(w snapshot.Window) bool {
					_, ok := marked[targetKey(name, w.Index)]

					return ok
				},
			)
			session.Record.Windows = len(session.Windows)
			kept = append(kept, session)
		}
	}

	return plan, kept, refresh
}

func (t deleteTarget) execute(actions Actions) error {
	if t.whole {
		if actions.DeleteSession == nil {
			return errDeleteSessionUnavailable
		}

		return actions.DeleteSession(t.name)
	}
	if actions.DeleteWindow == nil {
		return errDeleteWindowUnavailable
	}
	sort.Sort(sort.Reverse(sort.IntSlice(t.windows)))
	var errs []error
	for _, idx := range t.windows {
		err := actions.DeleteWindow(t.name, idx)
		if err != nil {
			errs = append(errs, fmt.Errorf("window %d: %w", idx, err))
		}
	}

	return errors.Join(errs...)
}

func (m *pickerModel) renameCurrentWindow() {
	row, ok := m.currentRow()
	if !ok || row.target.WindowIndex == nil {
		m.setStatus("select a window row to rename")

		return
	}

	m.pending = row.target
	m.mode = modeRenameWindow
	m.promptInput = textinput.New()
	m.promptInput.Prompt = fmt.Sprintf("Rename window %s: ", row.windowName)
	m.promptInput.SetValue(row.windowName)
	m.promptInput.CursorEnd()
	m.promptInput.Focus()
	m.resize()
}

func (m *pickerModel) renameCurrentSession() {
	row, ok := m.currentRow()
	if !ok {
		m.setStatus("select a session to rename")

		return
	}

	m.pending = row.target
	m.mode = modeRenameSession
	m.promptInput = textinput.New()
	m.promptInput.Prompt = fmt.Sprintf("Rename session %s: ", row.target.SessionName)
	m.promptInput.SetValue(row.target.SessionName)
	m.promptInput.CursorEnd()
	m.promptInput.Focus()
	m.resize()
}

func (m *pickerModel) newSession() {
	m.pending = Target{}
	m.mode = modeNewSession
	m.promptInput = textinput.New()
	m.promptInput.Prompt = "New session name: "
	m.promptInput.Focus()
	m.resize()
}

func (m *pickerModel) newWindow() {
	row, ok := m.currentRow()
	if !ok || strings.TrimSpace(row.target.SessionName) == "" {
		m.setStatus("select a session to create a window")

		return
	}

	m.pending = row.target
	m.mode = modeNewWindow
	m.promptInput = textinput.New()
	m.promptInput.Prompt = fmt.Sprintf("New window in %s: ", row.target.SessionName)
	m.promptInput.Focus()
	m.resize()
}

func (m pickerModel) handlePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyEsc, keyCtrlC:
		m.promptInput.Blur()
		m.mode = modeBrowse
		m.exitMode()

		return m, nil
	case keyEnter:
		m.commitPrompt()

		m.promptInput.Blur()
		m.mode = modeBrowse
		m.exitMode()

		return m, nil
	}

	var cmd tea.Cmd

	m.promptInput, cmd = m.promptInput.Update(msg)

	return m, cmd
}

func (m *pickerModel) commitPrompt() {
	name := strings.TrimSpace(m.promptInput.Value())

	var (
		err error
		ran bool
	)

	switch m.mode {
	case modeBrowse:
		return
	case modeRenameWindow:
		if name != "" && m.pending.WindowIndex != nil {
			err = m.renameWindow(m.pending.SessionName, *m.pending.WindowIndex, name)
			ran = true
		}
	case modeRenameSession:
		if name != "" {
			err = m.renameSession(m.pending.SessionName, name)
			ran = true
		}
	case modeNewSession:
		if name != "" {
			err = m.createSession(name)
			ran = true
		}
	case modeNewWindow:
		err = m.createWindow(m.pending.SessionName, name)
		ran = true
	}

	if !ran {
		return
	}

	if err != nil {
		m.setStatus(err.Error())
	} else {
		m.clearStatus()
	}

	m.reload()
	m.renderViewport()
}

func (m *pickerModel) renameWindow(session string, windowIndex int, name string) error {
	if m.actions.RenameWindow == nil {
		return errRenameWindowUnavailable
	}

	return m.actions.RenameWindow(session, windowIndex, name)
}

func (m *pickerModel) renameSession(session, name string) error {
	if m.actions.RenameSession == nil {
		return errRenameSessionUnavailable
	}

	return m.actions.RenameSession(session, name)
}

func (m *pickerModel) createSession(name string) error {
	if m.actions.NewSession == nil {
		return errNewSessionUnavailable
	}

	return m.actions.NewSession(name)
}

func (m *pickerModel) createWindow(session, name string) error {
	if m.actions.NewWindow == nil {
		return errNewWindowUnavailable
	}

	if strings.TrimSpace(session) == "" {
		return errSelectSessionForWindow
	}

	return m.actions.NewWindow(session, name)
}

func (m *pickerModel) wakeupSession() error {
	row, ok := m.currentRow()
	if !ok {
		return errSelectSessionToWakeup
	}

	if m.actions.Wakeup == nil {
		return errWakeupUnavailable
	}

	return m.actions.Wakeup(row.target.SessionName)
}

func (m *pickerModel) sleepSession() error {
	row, ok := m.currentRow()
	if !ok {
		return errSelectSessionToSleep
	}

	if m.actions.Sleep == nil {
		return errSleepUnavailable
	}

	return m.actions.Sleep(row.target.SessionName)
}

func (m *pickerModel) reload() {
	if m.stopStream != nil {
		m.stopStream()
		m.progress = nil
		m.reloadPending = false
	}
	m.reloadGeneration++
	m.loading = false
	if m.actions.Reload == nil {
		return
	}

	sessions, err := m.actions.Reload()
	m.applySessionLoadResult(sessions, err, sessionLoadMutation)
}

func (m *pickerModel) applySessionLoadResult(
	sessions []Session,
	err error,
	source sessionLoadSource,
) {
	if err != nil {
		if source == sessionLoadBackground {
			m.setLoaderStatus(err.Error())
		} else {
			m.setStatus(err.Error())
		}

		return
	}
	if source == sessionLoadBackground && m.statusFromLoader {
		m.clearStatus()
	}

	m.sessions = sessions
	m.applyFilter()
	m.ensureCursorVisible()
}

func (m *pickerModel) currentRow() (pickerRow, bool) {
	if len(m.visible) == 0 || m.cursor < 0 || m.cursor >= len(m.visible) {
		return pickerRow{}, false
	}

	return m.visible[m.cursor], true
}

func (m *pickerModel) setStatus(msg string) {
	m.statusMsg = strings.TrimSpace(msg)
	m.statusFromLoader = false
	m.resize()
}

func (m *pickerModel) setLoaderStatus(msg string) {
	m.statusMsg = strings.TrimSpace(msg)
	m.statusFromLoader = true
	m.resize()
}

func (m *pickerModel) clearStatus() {
	m.statusMsg = ""
	m.statusFromLoader = false
	m.resize()
}

func (m *pickerModel) statusHeight() int {
	if m.statusMsg == "" {
		return 0
	}

	return 1
}

func (m *pickerModel) moveNextSelectable() {
	if len(m.visible) == 0 {
		return
	}

	for i := m.cursor + 1; i < len(m.visible); i++ {
		if m.rowSelectable(m.visible[i]) {
			m.cursor = i

			return
		}
	}
}

func (m *pickerModel) movePrevSelectable() {
	if len(m.visible) == 0 {
		return
	}

	for i := m.cursor - 1; i >= 0; i-- {
		if m.rowSelectable(m.visible[i]) {
			m.cursor = i

			return
		}
	}
}
