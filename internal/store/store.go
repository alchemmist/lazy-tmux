package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

var (
	errEmptySessionName         = errors.New("empty session name")
	errEmptyScrollbackRef       = errors.New("empty scrollback ref")
	errScrollbackRefOutsideBase = errors.New("invalid scrollback ref outside base dir")
	errInvalidScrollbackSession = errors.New("invalid session name for scrollback")
	errPathOutsideBase          = errors.New("invalid path outside base dir")
)

const (
	indexFileName      = "index.json"
	sessionsDirName    = "sessions"
	scrollbackDir      = "scrollback"
	defaultDirPerm     = 0o755
	defaultFilePerm    = 0o644
	scrollbackDirPerm  = 0o700
	scrollbackFilePerm = 0o600
)

type Store struct {
	baseDir     string
	indexMu     sync.Mutex
	sessionsMu  sync.Mutex
	sessionLock map[string]*sync.Mutex
}

func New(baseDir string) *Store {
	return &Store{
		baseDir:     baseDir,
		indexMu:     sync.Mutex{},
		sessionsMu:  sync.Mutex{},
		sessionLock: make(map[string]*sync.Mutex),
	}
}

func DefaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv("LAZY_TMUX_DATA_DIR")); v != "" {
		return v
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ".lazy-tmux"
	}

	return filepath.Join(home, ".local", "share", "lazy-tmux")
}

func (s *Store) SaveSession(sessionSnapshot snapshot.SessionSnapshot) error {
	return s.SaveSessionChecked(sessionSnapshot, nil)
}

// SaveSessionChecked validates replacement under the same lock as the write.
func (s *Store) SaveSessionChecked(
	sessionSnapshot snapshot.SessionSnapshot,
	check func(snapshot.SessionSnapshot) error,
) error {
	if sessionSnapshot.SessionName == "" {
		return errEmptySessionName
	}

	if sessionSnapshot.CapturedAt.IsZero() {
		sessionSnapshot.CapturedAt = time.Now().UTC()
	}

	unlock, err := s.lockSessionMutation(sessionSnapshot.SessionName)
	if err != nil {
		return err
	}
	defer unlock()

	previous, loadErr := s.loadSessionUnlocked(sessionSnapshot.SessionName, false)
	if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
		return loadErr
	}
	if loadErr == nil && previous.CapturedAt.After(sessionSnapshot.CapturedAt) {
		return ErrOutdatedCapture
	}
	if loadErr == nil && check != nil {
		checkErr := check(previous)
		if checkErr != nil {
			return checkErr
		}
	}

	return s.saveSessionUnlocked(sessionSnapshot)
}

func (s *Store) DeleteSession(name string) error {
	if strings.TrimSpace(name) == "" {
		return errEmptySessionName
	}

	unlock, err := s.lockSessionMutation(name)
	if err != nil {
		return err
	}
	defer unlock()

	path, err := s.SessionPath(name)
	if err != nil {
		return err
	}
	_, loadErr := s.loadSessionUnlocked(name, false)
	if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
		return loadErr
	}
	err = os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove session file: %w", err)
	}

	safeName := strings.TrimSuffix(filepath.Base(path), ".json")
	scrollRoot := filepath.Clean(filepath.Join(s.baseDir, scrollbackDir))
	sessionDir := filepath.Clean(filepath.Join(scrollRoot, safeName))

	err = ensureUnderDir(scrollRoot, sessionDir, name)
	if err != nil {
		return err
	}

	err = os.RemoveAll(sessionDir)
	if err != nil {
		return fmt.Errorf("remove scrollback dir: %w", err)
	}

	return s.withIndexLock(func() error {
		idx, err := s.loadIndexUnlocked()
		if err != nil {
			return err
		}

		if idx.Sessions != nil {
			delete(idx.Sessions, name)
		}

		idx.Updated = time.Now().UTC()

		return writeJSONAtomic(s.indexPath(), idx)
	})
}

func (s *Store) LoadSession(name string) (snapshot.SessionSnapshot, error) {
	return s.loadSession(name, true)
}

func (s *Store) LoadSessionMetadata(name string) (snapshot.SessionSnapshot, error) {
	return s.loadSession(name, false)
}

func (s *Store) SessionPath(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errEmptySessionName
	}

	return s.ownedPath(sessionsDirName, name)
}

func (s *Store) SessionExists(name string) (bool, error) {
	if strings.TrimSpace(name) == "" {
		return false, errEmptySessionName
	}

	_, err := s.LoadSessionMetadata(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	return err == nil, err
}

func (s *Store) ListRecords() ([]snapshot.Record, error) {
	idx, err := s.loadIndexUnlocked()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}

		return nil, err
	}

	return sortedRecords(idx), nil
}

func sortedRecords(idx snapshot.Index) []snapshot.Record {
	records := make([]snapshot.Record, 0, len(idx.Sessions))
	for _, r := range idx.Sessions {
		records = append(records, r)
	}

	sort.Slice(records, func(i, j int) bool {
		if records[i].CapturedAt.Equal(records[j].CapturedAt) {
			return records[i].SessionName < records[j].SessionName
		}

		return records[i].CapturedAt.After(records[j].CapturedAt)
	})

	return records
}

func (s *Store) LatestRecord() (snapshot.Record, error) {
	recs, err := s.ListRecords()
	if err != nil {
		return snapshot.Record{}, err
	}

	if len(recs) == 0 {
		return snapshot.Record{}, os.ErrNotExist
	}

	return recs[0], nil
}

func (s *Store) ScrollbackExists(name string) (bool, error) {
	if strings.TrimSpace(name) == "" {
		return false, errEmptySessionName
	}

	path, err := s.SessionPath(name)
	if err != nil {
		return false, err
	}
	safeName := strings.TrimSuffix(filepath.Base(path), ".json")

	scrollRoot := filepath.Clean(filepath.Join(s.baseDir, scrollbackDir))
	sessionDir := filepath.Clean(filepath.Join(scrollRoot, safeName))

	_, err = os.Stat(sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}

		return false, fmt.Errorf("stat scrollback dir: %w", err)
	}

	return true, nil
}

func (s *Store) IndexEntryExists(name string) (bool, error) {
	if strings.TrimSpace(name) == "" {
		return false, errEmptySessionName
	}

	idx, err := s.loadIndexUnlocked()
	if err != nil {
		return false, err
	}

	_, ok := idx.Sessions[name]

	return ok, nil
}

func (s *Store) MarkSessionAccessed(name string, accessTime time.Time) error {
	if strings.TrimSpace(name) == "" {
		return errEmptySessionName
	}

	if accessTime.IsZero() {
		accessTime = time.Now().UTC()
	}

	return s.withIndexLock(func() error {
		idx, err := s.loadIndexUnlocked()
		if err != nil {
			return err
		}

		rec, ok := idx.Sessions[name]
		if !ok {
			return os.ErrNotExist
		}

		rec.LastAccessed = accessTime.UTC()
		idx.Sessions[name] = rec
		idx.Updated = time.Now().UTC()

		return writeJSONAtomic(s.indexPath(), idx)
	})
}

func (s *Store) lockSession(name string) func() {
	s.sessionsMu.Lock()
	lock, ok := s.sessionLock[name]
	if !ok {
		lock = &sync.Mutex{}
		s.sessionLock[name] = lock
	}
	s.sessionsMu.Unlock()

	lock.Lock()

	return lock.Unlock
}

func (s *Store) lockSessionMutation(name string) (func(), error) {
	unlockLocal := s.lockSession(name)

	safeName, err := safeScrollbackSessionName(name)
	if err != nil {
		unlockLocal()

		return nil, err
	}
	lockDir := filepath.Join(s.baseDir, ".session-locks")
	err = os.MkdirAll(lockDir, 0o700)
	if err != nil {
		unlockLocal()

		return nil, fmt.Errorf("create session lock dir: %w", err)
	}
	// Legacy aliases must also serialize against each other during upgrades.
	if len(safeName) > maxReadableName {
		safeName = sanitizeName(name)
	}
	lockPath := filepath.Join(lockDir, safeName+".lock")
	file, err := os.OpenFile( // #nosec G304 -- sanitized lock name under configured data directory
		lockPath,
		os.O_CREATE|os.O_RDWR,
		0o600,
	)
	if err != nil {
		unlockLocal()

		return nil, fmt.Errorf("open session lock: %w", err)
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
	if err != nil {
		_ = file.Close()
		unlockLocal()

		return nil, fmt.Errorf("lock session: %w", err)
	}

	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
		unlockLocal()
	}, nil
}

func (s *Store) withIndexLock(run func() error) error {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()

	err := os.MkdirAll(s.baseDir, defaultDirPerm)
	if err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	lockPath := filepath.Join(s.baseDir, ".index.lock")
	file, err := os.OpenFile( // #nosec G304 -- fixed lock name under the configured data directory
		lockPath,
		os.O_CREATE|os.O_RDWR,
		0o600,
	)
	if err != nil {
		return fmt.Errorf("open index lock: %w", err)
	}
	defer func() { _ = file.Close() }()

	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
	if err != nil {
		return fmt.Errorf("lock index: %w", err)
	}
	defer func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }()

	return run()
}

func (s *Store) loadSession(name string, hydrate bool) (snapshot.SessionSnapshot, error) {
	var out snapshot.SessionSnapshot

	unlock, err := s.lockSessionMutation(name)
	if err != nil {
		return out, err
	}
	defer unlock()

	return s.loadSessionUnlocked(name, hydrate)
}

func (s *Store) loadSessionUnlocked(name string, hydrate bool) (snapshot.SessionSnapshot, error) {
	var out snapshot.SessionSnapshot
	path, err := s.SessionPath(name)
	if err != nil {
		return out, err
	}

	data, err := os.ReadFile(
		path,
	) // #nosec G304 -- sessionPath sanitizes the name under the data dir
	if err != nil {
		return out, fmt.Errorf("read session file: %w", err)
	}

	err = validateSnapshotVersion(data)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	if err != nil {
		return out, fmt.Errorf("unmarshal session: %w", err)
	}

	if out.SessionName != name {
		return out, fmt.Errorf(
			"%w: requested %q, found %q",
			ErrOwnerMismatch,
			name,
			out.SessionName,
		)
	}
	if hydrate {
		err = s.hydrateScrollback(&out)
		if err != nil {
			return out, err
		}
	}

	return out, nil
}

func (s *Store) updateIndex(sessionSnapshot snapshot.SessionSnapshot, path string) error {
	return s.withIndexLock(func() error {
		idx, err := s.loadIndexUnlocked()
		if err != nil {
			return err
		}

		addRecord(&idx, sessionSnapshot, path)
		idx.Updated = time.Now().UTC()

		return writeJSONAtomic(s.indexPath(), idx)
	})
}

func (s *Store) ensureLayout() error {
	err := os.MkdirAll(filepath.Join(s.baseDir, sessionsDirName), defaultDirPerm)
	if err != nil {
		return fmt.Errorf("create sessions dir: %w", err)
	}

	err = os.MkdirAll(filepath.Join(s.baseDir, scrollbackDir), scrollbackDirPerm)
	if err != nil {
		return fmt.Errorf("create scrollback dir: %w", err)
	}

	return nil
}

func (s *Store) loadIndexUnlocked() (snapshot.Index, error) {
	p := s.indexPath()

	fileContent, err := os.ReadFile(p) // #nosec G304 -- fixed index path under the data dir
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return snapshot.Index{
				Version:  snapshot.FormatVersion,
				Updated:  time.Now().UTC(),
				Sessions: map[string]snapshot.Record{},
			}, nil
		}

		return snapshot.Index{}, fmt.Errorf("read index file: %w", err)
	}

	var idx snapshot.Index

	err = json.Unmarshal(fileContent, &idx)
	if err != nil {
		return snapshot.Index{}, fmt.Errorf("decode index: %w", err)
	}

	if idx.Sessions == nil {
		idx.Sessions = map[string]snapshot.Record{}
	}

	if idx.Version == 0 {
		idx.Version = snapshot.FormatVersion
	}

	return idx, nil
}

func (s *Store) indexPath() string {
	return filepath.Join(s.baseDir, indexFileName)
}

var (
	ErrOwnerMismatch   = errors.New("snapshot filename belongs to another session")
	ErrOutdatedCapture = errors.New("refusing to overwrite a newer capture")
)

// Keep simple lowercase names readable. Reserve the hashed namespace and
// encode names that may alias another filename on case-insensitive volumes.
const maxReadableName = 160

func sanitizeName(name string) string {
	if name != "" && len(name) <= maxReadableName &&
		strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_-") == "" {
		return name
	}

	return fmt.Sprintf("~%x", sha256.Sum256([]byte(name)))
}

// Reuse a legacy file only when it explicitly identifies this owner. Never
// adopt a neighbouring snapshot based on its lossy filename alone.
func (s *Store) ownedPath(dir, name string) (string, error) {
	key := sanitizeName(name)
	path := filepath.Join(s.baseDir, dir, key+".json")
	old := legacyName(name)
	if old == key {
		return path, nil
	}
	_, err := os.Stat(path)
	if err == nil {
		return path, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("stat snapshot: %w", err)
	}
	legacy := filepath.Join(s.baseDir, dir, old+".json")
	data, err := os.ReadFile(legacy) // #nosec G304 -- legacyName replaces separators.
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENAMETOOLONG) {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf("read legacy file: %w", err)
	}
	var owner struct {
		Session string `json:"session"`
		Name    string `json:"session_name"`
	}
	err = json.Unmarshal(data, &owner)
	if err != nil {
		return "", fmt.Errorf("decode legacy file %s: %w", legacy, err)
	}
	if owner.Name == name || owner.Session == name {
		return legacy, nil
	}
	if owner.Name == "" && owner.Session == "" {
		return "", ErrOwnerMismatch
	}

	return path, nil
}

func legacyName(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_")

	out := replacer.Replace(strings.TrimSpace(name))
	if out == "" {
		return "session"
	}

	return out
}

type scrollbackEntry struct {
	FileName string
	Content  string
	Ref      string
	Bytes    int
	Lines    int
}

func (s *Store) planScrollbackUnlocked(
	sessionSnapshot *snapshot.SessionSnapshot,
) (string, []scrollbackEntry, error) {
	path, err := s.SessionPath(sessionSnapshot.SessionName)
	if err != nil {
		return "", nil, err
	}
	safeName := strings.TrimSuffix(filepath.Base(path), ".json")
	generation := "gen-" + rand.Text()
	entries := make([]scrollbackEntry, 0)

	for windowIndex := range sessionSnapshot.Windows {
		for pi := range sessionSnapshot.Windows[windowIndex].Panes {
			pane := &sessionSnapshot.Windows[windowIndex].Panes[pi]
			if pane.Scrollback == nil {
				continue
			}

			content := pane.Scrollback.Content
			if strings.TrimSpace(content) == "" {
				pane.Scrollback = nil

				continue
			}

			fileName := fmt.Sprintf(
				"w%d_p%d.log",
				sessionSnapshot.Windows[windowIndex].Index,
				pane.Index,
			)
			ref := filepath.Join(scrollbackDir, safeName, generation, fileName)
			pane.Scrollback.Ref = ref
			pane.Scrollback.Bytes = len(content)
			pane.Scrollback.Lines = countLines(content)
			pane.Scrollback.Content = ""

			entries = append(entries, scrollbackEntry{
				FileName: fileName,
				Content:  content,
				Ref:      ref,
				Bytes:    len(content),
				Lines:    countLines(content),
			})
		}
	}

	return safeName, entries, nil
}

// History is immutable until the JSON rename commits the new references.
func (s *Store) writeHistory(entries []scrollbackEntry) (string, error) {
	if len(entries) == 0 {
		return "", nil
	}
	dir := filepath.Join(s.baseDir, filepath.Dir(entries[0].Ref))
	err := os.MkdirAll(filepath.Dir(dir), scrollbackDirPerm)
	if err != nil {
		return "", fmt.Errorf("create history root: %w", err)
	}
	info, statErr := os.Lstat(filepath.Dir(dir))
	if statErr != nil || !info.IsDir() {
		return "", errInvalidScrollbackSession
	}
	err = os.Mkdir(dir, scrollbackDirPerm)
	if err != nil {
		return "", fmt.Errorf("create history generation: %w", err)
	}
	for _, entry := range entries {
		err := os.WriteFile(
			filepath.Join(dir, entry.FileName),
			[]byte(entry.Content),
			scrollbackFilePerm,
		)
		if err != nil {
			_ = os.RemoveAll(dir)

			return "", fmt.Errorf("write history: %w", err)
		}
	}

	return dir, nil
}

func (s *Store) retireHistory(key, current string) {
	dir := filepath.Join(s.baseDir, scrollbackDir, key)
	if current == "" {
		_ = os.RemoveAll(dir)

		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.Name() != filepath.Base(current) &&
			(strings.HasPrefix(entry.Name(), "gen-") || strings.HasSuffix(entry.Name(), ".log")) {
			_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
		}
	}
}

func (s *Store) hydrateScrollback(sessionSnapshot *snapshot.SessionSnapshot) error {
	baseRoot, err := filepath.Abs(filepath.Clean(filepath.Join(s.baseDir, scrollbackDir)))
	if err != nil {
		return fmt.Errorf("get base root: %w", err)
	}

	for wi := range sessionSnapshot.Windows {
		for pi := range sessionSnapshot.Windows[wi].Panes {
			pane := &sessionSnapshot.Windows[wi].Panes[pi]
			if pane.Scrollback == nil || strings.TrimSpace(pane.Scrollback.Ref) == "" {
				continue
			}

			path, err := safeScrollbackPath(baseRoot, s.baseDir, pane.Scrollback.Ref)
			if err != nil {
				return err
			}

			fileContent, err := os.ReadFile(
				path,
			) // #nosec G304 -- ref validated against the base dir above
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}

				return fmt.Errorf("read scrollback file: %w", err)
			}

			pane.Scrollback.Content = string(fileContent)
			if pane.Scrollback.Bytes == 0 {
				pane.Scrollback.Bytes = len(fileContent)
			}

			if pane.Scrollback.Lines == 0 {
				pane.Scrollback.Lines = countLines(string(fileContent))
			}
		}
	}

	return nil
}

func safeScrollbackPath(baseRoot, baseDir, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errEmptyScrollbackRef
	}

	candidate := filepath.Clean(filepath.Join(baseDir, ref))

	candidateAbs, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("get absolute path: %w", err)
	}

	baseEval, err := filepath.EvalSymlinks(baseRoot)
	if err != nil {
		baseEval = baseRoot
	}

	candidateDirEval, err := filepath.EvalSymlinks(filepath.Dir(candidateAbs))
	if err != nil {
		candidateDirEval = filepath.Dir(candidateAbs)
	}

	candidateEval := filepath.Join(candidateDirEval, filepath.Base(candidateAbs))

	finalEval, err := filepath.EvalSymlinks(candidateEval)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			finalEval = candidateEval
		} else {
			return "", fmt.Errorf("eval symlinks: %w", err)
		}
	}

	rel, err := filepath.Rel(baseEval, finalEval)
	if err != nil {
		return "", fmt.Errorf("get relative path: %w", err)
	}

	if rel == "." {
		return finalEval, nil
	}

	cleanRel := filepath.Clean(rel)
	if filepath.IsAbs(cleanRel) || cleanRel == ".." ||
		strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w: %s", errScrollbackRefOutsideBase, ref)
	}

	return finalEval, nil
}

func safeScrollbackSessionName(sessionName string) (string, error) {
	name := legacyName(sessionName)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("%w: %q", errInvalidScrollbackSession, sessionName)
	}

	if strings.ContainsRune(name, filepath.Separator) {
		return "", fmt.Errorf("%w: %q", errInvalidScrollbackSession, sessionName)
	}

	if filepath.Separator != '/' && strings.Contains(name, "/") {
		return "", fmt.Errorf("%w: %q", errInvalidScrollbackSession, sessionName)
	}

	if filepath.Separator != '\\' && strings.Contains(name, "\\") {
		return "", fmt.Errorf("%w: %q", errInvalidScrollbackSession, sessionName)
	}

	return name, nil
}

func ensureUnderDir(baseDir, child, ref string) error {
	baseAbs, err := filepath.Abs(filepath.Clean(baseDir))
	if err != nil {
		return fmt.Errorf("get base absolute path: %w", err)
	}

	childAbs, err := filepath.Abs(filepath.Clean(child))
	if err != nil {
		return fmt.Errorf("get child absolute path: %w", err)
	}

	rel, err := filepath.Rel(baseAbs, childAbs)
	if err != nil {
		return fmt.Errorf("get relative path: %w", err)
	}

	cleanRel := filepath.Clean(rel)
	if filepath.IsAbs(cleanRel) || cleanRel == ".." ||
		strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("%w: %s", errPathOutsideBase, ref)
	}

	return nil
}

func countLines(s string) int {
	if s == "" {
		return 0
	}

	return strings.Count(s, "\n") + 1
}

func writeJSONAtomic(path string, v any) error {
	tmp, err := writeJSONTemp(path, v, defaultFilePerm)
	if err != nil {
		return err
	}

	err = os.Rename(tmp, path)
	if err != nil {
		return fmt.Errorf("rename tmp file: %w", err)
	}

	return nil
}

func writeJSONTemp(path string, v any, perm os.FileMode) (string, error) {
	jsonData, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal json: %w", err)
	}

	tmp := path + ".tmp"

	err = os.WriteFile(tmp, append(jsonData, '\n'), perm)
	if err != nil {
		return "", fmt.Errorf("write temp file: %w", err)
	}

	return tmp, nil
}

func (s *Store) saveSessionUnlocked(sessionSnapshot snapshot.SessionSnapshot) error {
	sessionSnapshot.Version = snapshot.FormatVersion
	// Planning clears inline content; never mutate the caller's snapshot.
	sessionSnapshot.Windows = slices.Clone(sessionSnapshot.Windows)
	for i := range sessionSnapshot.Windows {
		w := &sessionSnapshot.Windows[i]
		w.Panes = slices.Clone(w.Panes)
		for j := range w.Panes {
			if ref := w.Panes[j].Scrollback; ref != nil {
				copyRef := *ref
				w.Panes[j].Scrollback = &copyRef
			}
		}
	}
	err := s.ensureLayout()
	if err != nil {
		return err
	}

	safeName, entries, err := s.planScrollbackUnlocked(&sessionSnapshot)
	if err != nil {
		return err
	}

	path := filepath.Join(s.baseDir, sessionsDirName, safeName+".json")
	err = backupLegacyAntex(path)
	if err != nil {
		return err
	}

	jsonTmp, err := writeJSONTemp(path, sessionSnapshot, defaultFilePerm)
	if err != nil {
		return err
	}

	defer func() { _ = os.Remove(jsonTmp) }()

	history, err := s.writeHistory(entries)
	if err != nil {
		return err
	}
	err = os.Rename(jsonTmp, path)
	if err != nil {
		if history != "" {
			_ = os.RemoveAll(history)
		}

		return fmt.Errorf("rename tmp file: %w", err)
	}
	s.retireHistory(safeName, history)

	return s.updateIndex(sessionSnapshot, path)
}
