package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/reconcile"
	"github.com/aries1980/lodo/internal/store"
	"github.com/aries1980/lodo/internal/wire"
)

func openE2EStore(t *testing.T, e *e2e) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(filepath.Dir(e.Cred), "lodo.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStateShowVerifyBindAndMismatchGuard(t *testing.T) {
	e := mustE2E(t, e2eOptions{Google: true})
	e.Calendar.SetResolvedID("work@example.com")

	// Empty fresh state shows unbound, then schedule binds automatically.
	code, out, errOut := e.Run("--json", "state", "show")
	if code != 0 {
		t.Fatalf("state show exit=%d stderr=%q", code, errOut)
	}
	var view wire.State
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("state show json: %v\n%s", err, out)
	}
	if view.Status != "unbound" || view.WriteCalendarID != "" {
		t.Fatalf("fresh state show = %+v, want unbound", view)
	}

	if code, _, errOut := e.Run("schedule"); code != 0 {
		t.Fatalf("first schedule exit=%d stderr=%q", code, errOut)
	}

	code, out, errOut = e.Run("--json", "state", "verify")
	if code != 0 {
		t.Fatalf("state verify exit=%d stderr=%q", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("state verify json: %v", err)
	}
	if view.Status != "match" || view.WriteCalendarID != "work@example.com" || len(view.VerifiedBindings) != 1 || view.VerifiedBindings[0].Status != "valid" {
		t.Fatalf("state verify = %+v, want match with 1 valid binding", view)
	}

	// Switching the resolved calendar triggers mismatch guard before any calendar write.
	e.Calendar.ResetWrites()
	e.Calendar.SetResolvedID("personal@example.com")
	if code, _, errOut := e.Run("schedule"); code == 0 || !strings.Contains(errOut, "work@example.com") || !strings.Contains(errOut, "personal@example.com") {
		t.Fatalf("mismatched schedule exit=%d stderr=%q, want mismatch refusal naming both calendars", code, errOut)
	}
	if e.Calendar.WriteCount() != 0 {
		t.Fatalf("mismatched schedule wrote %d events, want 0", e.Calendar.WriteCount())
	}
	if code, _, errOut := e.Run("--json", "state", "verify"); code == 0 || !strings.Contains(errOut, "bound to calendar") {
		t.Fatalf("mismatched verify exit=%d stderr=%q, want non-zero mismatch error", code, errOut)
	}

	// Switching to an explicit calendar.id for B on refresh stops before
	// reconciliation, and switching back to A leaves A's bindings & events intact.
	confBytes, err := os.ReadFile(e.Conf)
	if err != nil {
		t.Fatal(err)
	}
	confB := strings.Replace(string(confBytes), "id: primary", "id: personal@example.com", 1)
	if err := os.WriteFile(e.Conf, []byte(confB), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := e.Run("refresh"); code == 0 || !strings.Contains(errOut, "bound to calendar") {
		t.Fatalf("refresh on calendar B exit=%d stderr=%q, want mismatch refusal", code, errOut)
	}

	// Using the explicit canonical ID for calendar A still works and is a no-op.
	e.Calendar.SetResolvedID("work@example.com")
	confA := strings.Replace(string(confBytes), "id: primary", "id: work@example.com", 1)
	if err := os.WriteFile(e.Conf, []byte(confA), 0o600); err != nil {
		t.Fatal(err)
	}
	e.Calendar.ResetWrites()
	if code, _, errOut := e.Run("schedule"); code != 0 {
		t.Fatalf("schedule back on explicit calendar A exit=%d stderr=%q", code, errOut)
	}
	if e.Calendar.WriteCount() != 0 {
		t.Fatalf("schedule back on A issued %d writes, want 0 (events & bindings intact)", e.Calendar.WriteCount())
	}
}

func TestStateBindLegacyUnboundStore(t *testing.T) {
	e := mustE2E(t, e2eOptions{Google: true})
	e.Calendar.SetResolvedID("work@example.com")

	// Seed a legacy unbound store with one binding whose event exists on the calendar.
	eventID := reconcile.EventID("t-task-uuid", 0)
	start := e2eAt(1, 9, 0)
	end := start.Add(30 * time.Minute)
	e.Calendar.AddEvent(map[string]any{
		"id":      eventID,
		"status":  "confirmed",
		"summary": "Write the milestone note",
		"start":   map[string]any{"dateTime": start.Format(time.RFC3339)},
		"end":     map[string]any{"dateTime": end.Format(time.RFC3339)},
		"extendedProperties": map[string]any{"private": map[string]any{
			"lodo": "true", "task": "t-task-uuid", "block": "0",
		}},
	})
	st := openE2EStore(t, e)
	if err := st.Commit([]store.Binding{{
		TaskID: "t-task-uuid", BlockIndex: 0, EventID: eventID,
		Start: start, End: end, Slots: 2,
	}}, nil, nil, nil); err != nil {
		t.Fatalf("seed legacy binding: %v", err)
	}

	// Schedule refuses unbound non-empty legacy state before touching calendar.
	if code, _, errOut := e.Run("schedule"); code == 0 || !strings.Contains(errOut, "no bound calendar identity") {
		t.Fatalf("unbound schedule exit=%d stderr=%q, want UnboundStateError", code, errOut)
	}
	if e.Calendar.WriteCount() != 0 {
		t.Fatalf("unbound schedule issued %d writes, want 0", e.Calendar.WriteCount())
	}

	// state bind verifies the existing binding and binds cleanly.
	code, out, errOut := e.Run("--json", "state", "bind")
	if code != 0 {
		t.Fatalf("state bind exit=%d stderr=%q", code, errOut)
	}
	var view wire.State
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("state bind json: %v", err)
	}
	if view.Status != "bound" || view.WriteCalendarID != "work@example.com" {
		t.Fatalf("state bind = %+v, want bound to work@example.com", view)
	}
	if code, _, errOut := e.Run("schedule"); code != 0 {
		t.Fatalf("schedule after bind exit=%d stderr=%q", code, errOut)
	}
}

func TestStateBindMissingBindingRequiresForce(t *testing.T) {
	e := mustE2E(t, e2eOptions{Google: true})
	e.Calendar.SetResolvedID("work@example.com")

	st := openE2EStore(t, e)
	start := e2eAt(1, 9, 0)
	if err := st.Commit([]store.Binding{{
		TaskID: "t-missing", BlockIndex: 0, EventID: "lodomissing",
		Start: start, End: start.Add(30 * time.Minute), Slots: 2,
	}}, nil, nil, nil); err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	if code, _, errOut := e.Run("state", "bind"); code == 0 || !strings.Contains(errOut, "--force") {
		t.Fatalf("state bind without --force exit=%d stderr=%q, want --force guidance", code, errOut)
	}
	if code, _, errOut := e.Run("state", "bind", "--force"); code != 0 {
		t.Fatalf("state bind --force exit=%d stderr=%q", code, errOut)
	}
}

func TestKeepPersonalBlockedFromScheduleWritesButAllowedDryRun(t *testing.T) {
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth":
			_, _ = w.Write([]byte("Auth=fake-oauth-token\nExpiry=3600\n"))
		case r.Method == http.MethodPost && r.URL.Path == "/changes":
			_, _ = w.Write([]byte(`{
				"kind": "notes#downSync",
				"toVersion": "v1",
				"truncated": false,
				"nodes": [
					{
						"id": "notes/tm", "kind": "notes#node", "type": "NOTE", "parentId": "root",
						"title": "Time Maps",
						"text": "Deep Work\n  default:: true\n  Mon-Fri 09:00-12:00",
						"timestamps": {"kind":"notes#timestamps","created":"2026-01-01T00:00:00.000000Z","updated":"2026-01-01T00:00:00.000000Z"},
						"isArchived": false, "labelIds": []
					},
					{
						"id": "notes/day", "kind": "notes#node", "type": "LIST", "parentId": "root",
						"title": "Today",
						"timestamps": {"kind":"notes#timestamps","created":"2026-01-01T00:00:00.000000Z","updated":"2026-01-01T00:00:00.000000Z"},
						"isArchived": false, "labelIds": []
					},
					{
						"id": "notes/day/1", "kind": "notes#node", "type": "LIST_ITEM", "parentId": "notes/day",
						"text": "TODO Keep task\nduration:: 30m", "checked": false,
						"timestamps": {"kind":"notes#timestamps","created":"2026-01-01T00:00:00.000000Z","updated":"2026-01-01T00:00:00.000000Z"}
					}
				]
			}`))
		default:
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		}
	}))
	srv.Start()

	e := mustE2E(t, e2eOptions{
		Google: true,
		ConfigExtra: "\nkeep:\n  sync_url: " + srv.URL +
			"\n  auth_url: " + srv.URL + "/auth" +
			"\n  sources:\n    - name: personal-keep\n      backend: keep-personal\n      email: me@gmail.com\n",
	})
	t.Setenv("LODO_KEEP_TOKEN_PERSONAL_KEEP", "fake-master-token")
	t.Setenv("LODO_KEEP_TRUSTED_ORIGINS", srv.URL)

	if code, _, errOut := e.Run("schedule"); code == 0 || !strings.Contains(errOut, "keep-personal") {
		t.Fatalf("schedule with keep-personal exit=%d stderr=%q, want gate refusal", code, errOut)
	}
	if e.Calendar.WriteCount() != 0 {
		t.Fatalf("blocked keep-personal schedule wrote %d events, want 0", e.Calendar.WriteCount())
	}
	if code, out, errOut := e.Run("schedule", "--dry-run"); code != 0 || !strings.Contains(out, "Keep task") {
		t.Fatalf("schedule --dry-run with keep-personal exit=%d out=%q stderr=%q", code, out, errOut)
	}
}
