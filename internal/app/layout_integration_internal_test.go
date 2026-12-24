package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alchemmist/lazy-tmux/internal/integration"
	"github.com/alchemmist/lazy-tmux/internal/integration/pi"
	"github.com/alchemmist/lazy-tmux/internal/integration/setup"
	"github.com/alchemmist/lazy-tmux/internal/testutil"
	"github.com/alchemmist/lazy-tmux/internal/tmux"
)

func TestFreshPiSleepWakePreservesBoundConversationAndOtherWindows(t *testing.T) {
	if os.Getenv("ENABLE_REAL_PI_TESTS") != "true" {
		t.Skip("requires real Pi")
	}
	t.Setenv("HOME", t.TempDir())
	testutil.IsolatedTmux(t)
	a, _ := newTestApp(t)
	home := t.TempDir()
	if _, err := setup.EnsurePi(home); err != nil {
		t.Fatal(err)
	}
	a.integrations = integration.NewRegistry(pi.New(home, ""))
	client := tmux.NewClient("tmux")
	client.SetRestoreResolver(a.integrations)
	a.tmux = client
	const session = "lab"
	if err := a.NewSession(session); err != nil {
		t.Fatal(err)
	}
	pane := strings.TrimSpace(
		testutil.Tmux(
			t,
			"new-window",
			"-P",
			"-F",
			"#{pane_id}",
			"-t",
			session,
			"-n",
			"fresh-pi",
			"-c", home,
			"env", "PI_OFFLINE=1", "PI_CODING_AGENT_DIR="+home, "pi", "--no-tools",
		),
	)
	deadline := time.Now().Add(20 * time.Second)
	for strings.TrimSpace(testutil.Tmux(t, "display-message", "-p", "-t", pane, "#{@lazy_tmux_pi_binding}")) == "" {
		if time.Now().After(deadline) {
			t.Fatalf(
				"Pi did not publish its binding: %s",
				testutil.Tmux(t, "capture-pane", "-p", "-t", pane),
			)
		}
		time.Sleep(100 * time.Millisecond)
	}
	var binding struct {
		ID string `json:"session_id"`
	}
	if err := json.Unmarshal(
		[]byte(testutil.Tmux(t, "display-message", "-p", "-t", pane, "#{@lazy_tmux_pi_binding}")),
		&binding,
	); err != nil ||
		binding.ID == "" {
		t.Fatal("missing Pi ID", err)
	}
	if err := a.Sleep(session); err != nil {
		t.Fatal(err)
	}
	if a.tmux.SessionExists(session) {
		t.Fatal("sleep did not close session")
	}
	saved, err := a.store.LoadSession(session)
	if err != nil || len(saved.Windows) != 2 ||
		saved.Windows[1].Panes[0].Meta["pi.session_id"] != binding.ID {
		t.Fatal("snapshot lost conversation", err)
	}
	if err := a.Wakeup(session); err != nil {
		t.Fatal(err)
	}
	target := session + ":fresh-pi"
	for deadline := time.Now().Add(20 * time.Second); ; {
		var restored struct {
			ID string `json:"session_id"`
		}
		raw := testutil.Tmux(t, "display-message", "-p", "-t", target, "#{@lazy_tmux_pi_binding}")
		if json.Unmarshal([]byte(raw), &restored) == nil && restored.ID == binding.ID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("restored Pi never reported original ID", raw)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := a.SaveSession(session); err != nil {
		t.Fatal(err)
	}
}
