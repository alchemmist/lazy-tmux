package antex

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/integration"
	"github.com/alchemmist/lazy-tmux/internal/snapshot"
)

func writeRollout(t *testing.T, home, date, id, cwd string, mod time.Time) string {
	t.Helper()
	path := filepath.Join(home, "sessions", date, "rollout-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `{"timestamp":"2026-01-01T00:00:00Z","type":"session_meta","payload":{"id":"` +
		id + `","cwd":"` + cwd + `"}}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}

	return path
}

func appendRolloutLine(t *testing.T, path, line string) {
	t.Helper()

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	if _, err := file.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func TestCapturePrefersActivePaneSession(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cwd := "/Users/me/code/proj"
	writeRollout(t, home, "2026/01/03", "newest", cwd, time.Now())

	meta, err := New(home).Capture(snapshot.Pane{
		CurrentPath: cwd,
		CurrentCmd:  "antex",
		Meta: map[string]string{
			"antex.session_id_source": "binding-v1", snapshot.AntexSessionIDMetaKey: "active",
		},
	})
	if err != nil || meta[metaSessionID] != "active" {
		t.Fatalf("Capture() = %v, %v; want active pane session", meta, err)
	}
}

func TestMatchesAndRestore(t *testing.T) {
	t.Parallel()

	i := New(t.TempDir())
	if !i.Matches(snapshot.Pane{CurrentCmd: "antex"}) ||
		!i.Matches(snapshot.Pane{RestoreCmd: "antex resume abc"}) {
		t.Fatal("expected antex commands to match")
	}
	if i.Matches(snapshot.Pane{CurrentCmd: "claude"}) {
		t.Fatal("claude must not match antex integration")
	}
	if got := i.RestoreCommand(
		snapshot.Pane{},
		map[string]string{metaSessionID: "abc"},
	); got != "" {
		t.Fatalf("unverified metadata must not produce a restore command: %q", got)
	}
}

func TestStatusFromRolloutLifecycle(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		event string
		want  integration.Status
	}{
		{name: "working", event: "task_started", want: integration.StatusWorking},
		{name: "completed", event: "task_complete", want: integration.StatusAwaitingInput},
		{name: "aborted", event: "turn_aborted", want: integration.StatusAwaitingInput},
		{
			name:  "approval",
			event: "exec_approval_request",
			want:  integration.StatusAwaitingDecision,
		},
		{name: "input", event: "request_user_input", want: integration.StatusAwaitingInput},
		{name: "error", event: "error", want: integration.StatusError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			path := writeRollout(t, home, "2026/01/03", tc.name, "/workspace", time.Now())
			appendRolloutLine(t, path, `{"type":"event_msg","payload":{"type":"`+tc.event+`"}}`)

			got, ok := testStatusIntegration(home, tc.name).Status(boundStatusPane(home, tc.name))
			if !ok || got != tc.want {
				t.Fatalf("Status() = %v, %v; want %v", got, ok, tc.want)
			}
		})
	}
}

func TestStatusConcurrentReadersShareSessionPath(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/03", "shared", "/workspace", time.Now())
	appendRolloutLine(t, path, `{"type":"event_msg","payload":{"type":"task_started"}}`)
	antexIntegration := testStatusIntegration(home, "shared")
	pane := snapshot.Pane{
		Index:       0,
		CurrentPath: "/workspace",
		CurrentCmd:  "antex",
		RestoreCmd:  "",
		Scrollback:  nil,
		IsActive:    true,
		Meta: map[string]string{
			"antex.session_id_source": "binding-v1",
			"antex.home":              home, "antex.resume_argv": `["antex","resume","shared"]`,
			snapshot.AntexSessionIDMetaKey: "shared",
		},
	}

	errs := make(chan string, 32)
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			status, ok := antexIntegration.Status(pane)
			if !ok || status != integration.StatusWorking {
				errs <- fmt.Sprintf("status=%v ok=%v", status, ok)
			}
		})
	}
	group.Wait()
	close(errs)
	for result := range errs {
		t.Fatal(result)
	}
	if antexIntegration.index.indexBuilds != 1 {
		t.Fatalf("rollout tree scanned %d times, want 1", antexIntegration.index.indexBuilds)
	}
}

func TestScopedStatusValidatesRolloutTreeOnce(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cwd := "/workspace"
	writeRollout(t, home, "2026/01/03", "session", cwd, time.Now())
	base := testStatusIntegration(home, "session")
	pane := snapshot.Pane{
		CurrentPath: cwd,
		CurrentCmd:  "antex",
		Meta: map[string]string{
			"antex.session_id_source": "binding-v1",
			"antex.home":              home, "antex.resume_argv": `["antex","resume","session"]`,
			snapshot.AntexSessionIDMetaKey: "session",
		},
	}

	scoped, ok := base.Scope().(*Integration)
	if !ok {
		t.Fatal("Antex scope has unexpected type")
	}
	for range 20 {
		if _, ok := scoped.Status(pane); !ok {
			t.Fatal("scoped status missing")
		}
	}
	if base.index.validationChecks != 1 {
		t.Fatalf("scope validation checks = %d, want 1", base.index.validationChecks)
	}

	next, ok := base.Scope().(*Integration)
	if !ok {
		t.Fatal("next Antex scope has unexpected type")
	}
	if _, ok := next.Status(pane); !ok {
		t.Fatal("next scoped status missing")
	}
	if base.index.validationChecks != 2 {
		t.Fatalf("next scope validation checks = %d, want 2", base.index.validationChecks)
	}
}

func TestStatusUsesLatestLifecycleEvent(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/03", "active", "/workspace", time.Now())
	appendRolloutLine(t, path, `{"type":"event_msg","payload":{"type":"task_started"}}`)
	appendRolloutLine(t, path, `{"type":"event_msg","payload":{"type":"task_complete"}}`)

	got, ok := testStatusIntegration(home, "active").Status(boundStatusPane(home, "active"))
	if !ok || got != integration.StatusAwaitingInput {
		t.Fatalf("Status() = %v, %v; want awaiting input", got, ok)
	}
}

func TestStatusReadsAcrossLargeRolloutTail(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/03", "active", "/workspace", time.Now())
	appendRolloutLine(t, path, `{"type":"event_msg","payload":{"type":"task_started"}}`)
	appendRolloutLine(t, path, `{"type":"response_item","payload":{"text":"`+
		strings.Repeat("x", int(statusReadBlockSize*2))+`"}}`)

	got, ok := testStatusIntegration(home, "active").Status(boundStatusPane(home, "active"))
	if !ok || got != integration.StatusWorking {
		t.Fatalf("Status() = %v, %v; want working", got, ok)
	}
}

func TestStatusWithoutLifecycleIsIdle(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	writeRollout(t, home, "2026/01/03", "idle", "/workspace", time.Now())

	got, ok := testStatusIntegration(home, "idle").Status(boundStatusPane(home, "idle"))
	if !ok || got != integration.StatusIdle {
		t.Fatalf("Status() = %v, %v; want idle", got, ok)
	}
}

func TestStatusRejectsNonAntexAndMissingSession(t *testing.T) {
	t.Parallel()

	i := New(t.TempDir())

	if _, ok := i.Status(snapshot.Pane{CurrentCmd: "antex"}); ok {
		t.Fatal("Antex pane without a rollout should not have a status")
	}
	if _, ok := i.Status(snapshot.Pane{CurrentCmd: "zsh"}); ok {
		t.Fatal("non-Antex pane should not have a status")
	}
}

func TestStatusDoesNotShareWorkingSessionAcrossPanes(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cwd := "/workspace"
	path := writeRollout(t, home, "2026/01/03", "working", cwd, time.Now())
	appendRolloutLine(t, path, `{"type":"event_msg","payload":{"type":"task_started"}}`)
	registry := integration.NewRegistry(testStatusIntegration(home, "working"))
	panes := []snapshot.Pane{
		{CurrentCmd: "antex", CurrentPath: cwd},
		{
			CurrentCmd:  "antex",
			CurrentPath: cwd,
			Meta: map[string]string{
				"antex.session_id_source":      "binding-v1",
				snapshot.AntexSessionIDMetaKey: " ",
			},
		},
		{
			CurrentCmd:  "antex",
			CurrentPath: cwd,
			Meta: map[string]string{
				"antex.session_id_source":      "binding-v1",
				"antex.home":                   home,
				"antex.resume_argv":            `["antex","resume","working"]`,
				snapshot.AntexSessionIDMetaKey: "working",
			},
		},
	}
	for idx, pane := range panes {
		snap := snapshot.SessionSnapshot{Windows: []snapshot.Window{{Panes: []snapshot.Pane{pane}}}}
		// The bound fixture uses a placeholder ID: it proves status isolation,
		// not save validity. Unbound panes, by contrast, must be rejected.
		if err := registry.EnrichForSave(&snap); idx < 2 && err == nil {
			t.Errorf("unbound pane %d accepted for save", idx)
		}
		pane = snap.Windows[0].Panes[0]
		status, ok := registry.Status(pane)
		if idx < 2 {
			if ok || status != integration.StatusUnknown {
				t.Errorf("unbound pane %d inherited another pane's status: %v, %v", idx, status, ok)
			}
		} else if !ok || status != integration.StatusWorking {
			t.Errorf("bound pane status = %v, %v; want working", status, ok)
		}
	}
}

func boundStatusPane(home, id string) snapshot.Pane {
	return snapshot.Pane{CurrentCmd: "antex", CurrentPath: "/workspace", Meta: map[string]string{
		"antex.session_id_source": "binding-v1", "antex.session_id": id,
		"antex.home": home, "antex.resume_argv": `["antex","resume","` + id + `"]`,
	}}
}

func testStatusIntegration(home, id string) *Integration {
	return New(home).WithStatusLoader(func() ([]snapshot.Pane, error) {
		return []snapshot.Pane{boundStatusPane(home, id)}, nil
	})
}
