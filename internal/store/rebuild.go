package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

var errInvalidSnapshot = errors.New("invalid snapshot or conflicting owner")

func addRecord(idx *snapshot.Index, state snapshot.SessionSnapshot, path string) {
	panes := 0
	for _, w := range state.Windows {
		panes += len(w.Panes)
	}
	idx.Sessions[state.SessionName] = snapshot.Record{
		SessionName:  state.SessionName,
		File:         path,
		CapturedAt:   state.CapturedAt.UTC(),
		LastAccessed: idx.Sessions[state.SessionName].LastAccessed,
		Windows:      len(state.Windows),
		Panes:        panes,
	}
}

// RebuildIndex reads only atomically published JSON, never recovery layouts.
// Do not take session locks here: writers acquire those before the index lock.
func (s *Store) RebuildIndex(apply bool) ([]snapshot.Record, error) {
	var records []snapshot.Record
	err := s.withIndexLock(func() error {
		idx, err := s.scanSnapshots()
		if err != nil {
			return err
		}
		records = sortedRecords(idx)
		if !apply {
			return nil
		}
		path := s.indexPath()
		backup := path + "." + time.Now().UTC().Format("20060102T150405.000000000") + ".bak"
		err = os.Link(path, backup)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("backup index: %w", err)
		}

		return writeJSONAtomic(path, idx)
	})

	return records, err
}

func (s *Store) scanSnapshots() (snapshot.Index, error) {
	idx := snapshot.Index{
		Version:  snapshot.FormatVersion,
		Updated:  time.Now().UTC(),
		Sessions: make(map[string]snapshot.Record),
	}
	dir := filepath.Join(s.baseDir, sessionsDirName)
	files, err := os.ReadDir(dir)
	if err != nil {
		return idx, fmt.Errorf("read sessions: %w", err)
	}
	old, _ := s.loadIndexUnlocked()
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, file.Name())
		if !file.Type().IsRegular() {
			return idx, fmt.Errorf("%w: not a regular file: %s", errInvalidSnapshot, path)
		}
		data, readErr := os.ReadFile(
			path,
		) // #nosec G304 -- regular entry from the sessions directory.
		if readErr != nil {
			return idx, fmt.Errorf("read snapshot: %w", readErr)
		}
		err = validateSnapshotVersion(data)
		if err != nil {
			return idx, err
		}
		var state snapshot.SessionSnapshot
		err = json.Unmarshal(data, &state)
		if err != nil {
			return idx, fmt.Errorf("decode %s: %w", path, err)
		}
		name := state.SessionName
		expected, pathErr := s.SessionPath(name)
		if pathErr != nil {
			return idx, pathErr
		}
		if len(state.Windows) == 0 || expected != path {
			return idx, fmt.Errorf("%w: %s", errInvalidSnapshot, path)
		}
		idx.Sessions[name] = old.Sessions[name]
		addRecord(&idx, state, path)
	}

	return idx, nil
}
