package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

// SaveLayoutCheckpoint deliberately uses a separate schema and directory: a
// partial capture must never be discovered by restore, sleep, or the index.
func (s *Store) SaveLayoutCheckpoint(snap snapshot.SessionSnapshot, reason string) (string, error) {
	type pane struct {
		Index int    `json:"index"`
		Path  string `json:"cwd"`
	}
	type window struct {
		Index  int    `json:"index"`
		Name   string `json:"name"`
		Layout string `json:"layout"`
		Panes  []pane `json:"panes"`
	}
	checkpoint := struct {
		Session    string    `json:"session"`
		CapturedAt time.Time `json:"captured_at"`
		Reason     string    `json:"incomplete_reason"`
		Windows    []window  `json:"windows"`
	}{Session: snap.SessionName, CapturedAt: snap.CapturedAt, Reason: reason, Windows: nil}
	for _, w := range snap.Windows {
		win := window{Index: w.Index, Name: w.Name, Layout: w.Layout, Panes: nil}
		for _, p := range w.Panes {
			win.Panes = append(win.Panes, pane{Index: p.Index, Path: p.CurrentPath})
		}
		checkpoint.Windows = append(checkpoint.Windows, win)
	}
	unlock, err := s.lockSessionMutation(snap.SessionName)
	if err != nil {
		return "", err
	}
	defer unlock()
	dir := filepath.Join(s.baseDir, "recovery", "layouts")
	err = os.MkdirAll(dir, 0o700)
	if err != nil {
		return "", fmt.Errorf("create checkpoint directory: %w", err)
	}
	path, err := s.ownedPath(filepath.Join("recovery", "layouts"), snap.SessionName)
	if err != nil {
		return "", err
	}
	err = s.CheckRestoreCheckpoint(snap)
	if err != nil {
		return path, err
	}
	tmp, err := writeJSONTemp(path, checkpoint, 0o600)
	if err != nil {
		return "", err
	}
	err = os.Rename(tmp, path)
	if err != nil {
		return "", fmt.Errorf("publish checkpoint: %w", err)
	}

	return path, nil
}

var ErrStaleRestore = errors.New("refusing stale restore")

// CheckRestoreCheckpoint prevents an older snapshot from silently presenting a
// shell as the latest saved workspace after agent identity capture failed.
func (s *Store) CheckRestoreCheckpoint(snap snapshot.SessionSnapshot) error {
	path, err := s.ownedPath(filepath.Join("recovery", "layouts"), snap.SessionName)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(
		path,
	) // #nosec G304 -- filename is sanitized under the layout checkpoint directory.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read checkpoint: %w", err)
	}
	var checkpoint struct {
		Session    string    `json:"session"`
		CapturedAt time.Time `json:"captured_at"`
		Reason     string    `json:"incomplete_reason"`
	}
	err = json.Unmarshal(data, &checkpoint)
	if err != nil {
		return fmt.Errorf("read checkpoint %s: %w", path, err)
	}
	if checkpoint.Session != snap.SessionName {
		return ErrOwnerMismatch
	}
	if checkpoint.CapturedAt.After(snap.CapturedAt) {
		return fmt.Errorf(
			"%w: newer incomplete capture at %s; to recover the last complete snapshot explicitly, "+
				"use lazy-tmux restore -last-good -session %q: %s",
			ErrStaleRestore,
			path,
			snap.SessionName,
			checkpoint.Reason,
		)
	}

	return nil
}
