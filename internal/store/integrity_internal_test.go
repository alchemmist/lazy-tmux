package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

func TestIndependentSessionKeys(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	names := []string{"a b", "a_b", "a/b", "A_B", "=a_b"}
	for _, name := range names {
		snap := sampleSnapshot(name, time.Now())
		snap.Windows[0].Panes[0].Scrollback = &snapshot.ScrollbackRef{Content: name}
		if err := s.SaveSession(snap); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteSession(names[0]); err != nil {
		t.Fatal(err)
	}
	for _, name := range names[1:] {
		snap, err := s.LoadSession(name)
		if err != nil || snap.SessionName != name ||
			snap.Windows[0].Panes[0].Scrollback.Content != name {
			t.Fatalf("lost %q: %+v %v", name, snap, err)
		}
	}
}

func TestLegacyOwnerCheckedBeforeMutation(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	if err := s.ensureLayout(); err != nil {
		t.Fatal(err)
	}
	path, pathErr := s.SessionPath("a_b")
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	if err := writeJSONAtomic(path, sampleSnapshot("a b", time.Now())); err != nil {
		t.Fatal(err)
	}
	_, loadErr := s.LoadSession("a_b")
	for _, err := range []error{loadErr, s.SaveSession(sampleSnapshot("a_b", time.Now())), s.DeleteSession("a_b")} {
		if !errors.Is(err, ErrOwnerMismatch) {
			t.Fatal("wrong owner not rejected", err)
		}
	}
	if _, err := s.LoadSession("a b"); err != nil {
		t.Fatal(err)
	}
}

func TestOutOfOrderCaptureAndUnpublishedHistory(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	now := time.Now()
	current := sampleSnapshot("work", now)
	current.Windows[0].Panes[0].Scrollback = &snapshot.ScrollbackRef{Content: "first"}
	if err := s.SaveSession(current); err != nil {
		t.Fatal(err)
	}
	older := sampleSnapshot("work", now.Add(-time.Hour))
	if err := s.SaveSession(older); !errors.Is(err, ErrOutdatedCapture) {
		t.Fatal(err)
	}
	if _, err := s.SaveLayoutCheckpoint(current, "current"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveLayoutCheckpoint(older, "older"); !errors.Is(err, ErrStaleRestore) {
		t.Fatal(err)
	}
	// Simulate interruption between history creation and JSON rename.
	current.Windows[0].Panes[0].Scrollback.Content = "not committed"
	_, entries, err := s.planScrollbackUnlocked(&current)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := s.writeHistory(entries)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSession("work")
	if err != nil || got.Windows[0].Panes[0].Scrollback.Content != "first" {
		t.Fatal("mixed history", err)
	}
	if err = s.SaveSession(got); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("orphaned generation", err)
	}
}

func TestIndexRecoveryPreviewAndBackup(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir())
	if err := s.SaveSession(sampleSnapshot("recover", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.indexPath(), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, err := s.RebuildIndex(false); err != nil || len(r) != 1 {
		t.Fatal(r, err)
	}
	if _, err := s.ListRecords(); err == nil {
		t.Fatal("preview changed index")
	}
	if _, err := s.RebuildIndex(true); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(s.indexPath() + ".*.bak")
	if err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	if raw, readErr := os.ReadFile(paths[0]); readErr != nil || string(raw) != "broken" {
		t.Fatal("missing backup", readErr)
	}
	if r, listErr := s.ListRecords(); listErr != nil || len(r) != 1 ||
		r[0].SessionName != "recover" {
		t.Fatal(r, listErr)
	}
}

func TestLegacyReadFailuresBlockFallback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := New(dir)
	snap := sampleSnapshot("a b", time.Now())
	for _, sub := range []string{sessionsDirName, filepath.Join("recovery", "layouts")} {
		path := filepath.Join(dir, sub, "a_b.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CheckRestoreCheckpoint(snap); err == nil {
		t.Fatal("ignored malformed legacy checkpoint")
	}
	if _, err := s.LoadSession(snap.SessionName); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("ignored malformed legacy snapshot", err)
	}
	if err := s.SaveSession(snap); err == nil {
		t.Fatal("published over unknown legacy owner")
	}
}
