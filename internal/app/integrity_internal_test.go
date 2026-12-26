package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/config"
	"github.com/alchemmist/lazy-tmux/internal/snapshot"
	"github.com/alchemmist/lazy-tmux/internal/store"
	"github.com/alchemmist/lazy-tmux/internal/testutil"
	"github.com/alchemmist/lazy-tmux/internal/tmux"
)

func TestRejectStaleRename(t *testing.T) {
	t.Parallel()
	a, _ := newTestApp(t)
	snap := snapshot.SessionSnapshot{SessionName: "old", CapturedAt: time.Now()}
	if err := a.store.SaveSession(snap); err != nil {
		t.Fatal(err)
	}
	snap.CapturedAt = snap.CapturedAt.Add(time.Minute)
	if _, err := a.store.SaveLayoutCheckpoint(snap, "unverified"); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameSession("old", "renamed"); !errors.Is(err, store.ErrStaleRestore) {
		t.Fatal(err)
	}
}

func TestSleepLiteralName(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	testutil.IsolatedTmux(t)
	a, _ := newTestApp(t)
	testutil.Tmux(t, "new-session", "-d", "-s", "abc", "-n", "normal")
	testutil.Tmux(t, "new-session", "-d", "-s", "=abc", "-n", "literal")
	testutil.Tmux(t, "new-session", "-d", "-s", "a|b")
	if id, err := a.tmux.SessionID("a|b"); err != nil || id == "" {
		t.Fatal(id, err)
	}
	before, err := a.tmux.SessionID("abc")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Sleep("=abc"); err != nil {
		t.Fatal(err)
	}
	if after, lookupErr := a.tmux.SessionID(
		"abc",
	); lookupErr != nil || after == "" ||
		after != before {
		t.Fatal("wrong session killed", after, lookupErr)
	}
	if snap, loadErr := a.store.LoadSession(
		"=abc",
	); loadErr != nil ||
		snap.Windows[0].Name != "literal" {
		t.Fatal(snap, loadErr)
	}
}

func TestDensePaneRoundTrip(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	testutil.IsolatedTmux(t)
	a, _ := newTestApp(t)
	testutil.Tmux(t, "new-session", "-d", "-s", "dense", "-c", t.TempDir())
	for range 5 {
		testutil.Tmux(t, "split-window", "-d", "-t", "dense", "-c", t.TempDir())
		testutil.Tmux(t, "select-layout", "-t", "dense", "tiled")
	}
	paths := func() string {
		return testutil.Tmux(
			t,
			"list-panes",
			"-t",
			"dense",
			"-F",
			"#{pane_index}:#{pane_current_path}",
		)
	}
	want := paths()
	if err := a.Sleep("dense"); err != nil {
		t.Fatal(err)
	}
	testutil.Tmux(t, "set-option", "-g", "pane-base-index", "1")
	if err := a.Wakeup("dense"); err != nil {
		t.Fatal(err)
	}
	if got := paths(); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestIncompleteRestoreExcludedFromBulkSave(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	testutil.IsolatedTmux(t)
	a, _ := newTestApp(t)
	testutil.Tmux(t, "new-session", "-ds", "good")
	for _, name := range []string{"broken1", "broken2"} {
		snap := snapshot.SessionSnapshot{
			SessionName: name,
			Windows: []snapshot.Window{
				{Name: "broken", Layout: "invalid-layout", Panes: []snapshot.Pane{{}}},
			},
		}
		if err := a.store.SaveSession(snap); err != nil {
			t.Fatal(err)
		}
		if err := a.Restore(name, false); err == nil {
			t.Fatal("expected layout failure")
		}
		if err := a.Restore(name, false); !errors.Is(err, tmux.ErrIncompleteRestore) {
			t.Fatal("retry", err)
		}
	}
	saved, err := a.SaveAll()
	if saved != 1 || err == nil || !strings.Contains(err.Error(), "broken1") ||
		!strings.Contains(err.Error(), "broken2") {
		t.Fatal(saved, err)
	}
	if err := a.DeleteSession("broken1"); err != nil {
		t.Fatal(err)
	}
	if id, err := a.tmux.SessionID("broken1"); id != "" || err != nil {
		t.Fatal(id, err)
	}
}

func TestScrollbackAndKillFailuresPreserveSnapshot(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	testutil.IsolatedTmux(t)
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Scrollback.Enabled = true
	testutil.Tmux(t, "new-session", "-ds", "history")
	testutil.Tmux(t, "send-keys", "-t", "history", "echo sentinel", "Enter")
	a := New(cfg)
	if err := a.SaveSession("history"); err != nil {
		t.Fatal(err)
	}
	before, err := a.store.LoadSession("history")
	if err != nil || before.Windows[0].Panes[0].Scrollback == nil {
		t.Fatal("no initial history", err)
	}
	cfg.TmuxBin = filepath.Join(t.TempDir(), "tmux-wrapper")
	script := "#!/bin/sh\ncase $1 in capture-pane|kill-window) exit 1;; esac\nexec tmux \"$@\"\n"
	if err = os.WriteFile(cfg.TmuxBin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a = New(cfg)
	if err = a.Sleep("history"); err == nil || !a.tmux.SessionExists("history") {
		t.Fatal("sleep did not fail safely", err)
	}
	if err = a.DeleteWindow("history", 0); err == nil {
		t.Fatal("kill failure ignored")
	}
	after, err := a.store.LoadSession("history")
	if err != nil || !before.CapturedAt.Equal(after.CapturedAt) ||
		after.Windows[0].Panes[0].Scrollback.Content != before.Windows[0].Panes[0].Scrollback.Content {
		t.Fatal("snapshot changed", err)
	}
}
