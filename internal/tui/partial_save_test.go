package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
)

type repairTestClient struct {
	*modelTestClient
	repair func(context.Context, string, string, string) error
}

func (c *repairTestClient) RepairWrite(ctx context.Context, id, step, content string) error {
	if c.repair != nil {
		return c.repair(ctx, id, step, content)
	}
	return nil
}

func partialReloadData(client run.Source, taskID string) Data {
	input := newItemTestInput("Work", "Inbox", "Time Maps")
	content := "TODO Write report\nduration:: 45m"
	data := Data{
		Sources: []run.Source{client},
		Inputs:  map[string]resolve.Input{"Work": input},
		Tasks: []model.Task{{
			ID: taskID, Text: "Write report", Graph: "Work", Duration: 45 * time.Minute,
		}},
		Blocks:       map[string]*graph.Block{taskID: {UUID: taskID, Content: content, Marker: "TODO"}},
		PageOf:       map[string]string{taskID: "Inbox"},
		GraphOf:      map[string]string{taskID: "Work"},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	return data
}

func launchNewTaskSave(t *testing.T, m Model, draft string) (Model, tea.Cmd) {
	t.Helper()
	path := writeTempTask(t, draft)
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, create: req.create}
		}
	}
	next, _ := m.Update(runeKey('n'))
	m = next.(Model)
	if m.state != statePickPage {
		t.Fatalf("state after n = %v, want page picker", m.state)
	}
	next, editorCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if editorCmd == nil {
		t.Fatal("editor not launched")
	}
	next, saveCmd := m.Update(editorCmd())
	m = next.(Model)
	if saveCmd == nil || m.state != stateSaving {
		t.Fatalf("save not launched: state=%v cmd=%v\n%s", m.state, saveCmd != nil, m.View().Content)
	}
	return m, saveCmd
}

func TestDBPartialAppendRecoveredThroughKeysWithGuardedRepair(t *testing.T) {
	var methods []string
	var appendCalls, upsertCalls int
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Method string `json:"method"`
			Args   []any  `json:"args"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatalf("bad request: %v", err)
		}
		methods = append(methods, req.Method)
		switch req.Method {
		case "logseq.Editor.append_block_in_page":
			appendCalls++
			content, _ := req.Args[1].(string)
			body, err := json.Marshal(map[string]string{"uuid": "b-4", "title": content})
			if err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
		case "logseq.Editor.upsert_block_property":
			upsertCalls++
			if upsertCalls == 1 {
				http.Error(w, `{"error":"property unavailable"}`, http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Fatalf("unexpected method %q", req.Method)
		}
	}))
	srv.Start()
	client, err := logseq.NewClientForFlavour(srv.URL+"/api", "tok", srv.Client(), logseq.FlavourDB)
	if err != nil {
		t.Fatalf("NewClientForFlavour: %v", err)
	}
	source := run.Source{Name: "Work", Backend: logseq.BackendDB, Client: client}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"Work": newItemTestInput("Work", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	reloads := 0
	reloadData := partialReloadData(source, "b-4")
	reloadData.Tasks = nil
	reloadData.Blocks = nil
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloads++
		if reloads == 1 {
			return reloadData, nil
		}
		return partialReloadData(source, "b-4"), nil
	})

	m, saveCmd := launchNewTaskSave(t, m, "TODO Write report\nduration:: 45m")
	msg, ok := saveCmd().(saveFinishedMsg)
	if !ok {
		t.Fatal("save command did not return saveFinishedMsg")
	}
	if msg.outcome != saveOutcomePartial || msg.id != "b-4" || msg.err == nil {
		t.Fatalf("save message = %+v, want partial append for b-4", msg)
	}
	if appendCalls != 1 || upsertCalls != 1 {
		t.Fatalf("adapter calls append=%d upsert=%d, want 1/1", appendCalls, upsertCalls)
	}

	next, reloadCmd := m.Update(msg)
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("partial append did not reload")
	}
	if view := m.View().Content; !strings.Contains(view, "Task created; status not synced") {
		t.Fatalf("partial progress missing required message:\n%s", view)
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if m.state != stateSavePartial {
		t.Fatalf("state after partial reload = %v, want partial-save", m.state)
	}
	view := m.View().Content
	for _, want := range []string{"Task created; status not synced", "repair status", "b-4"} {
		if !strings.Contains(view, want) {
			t.Fatalf("partial view missing %q:\n%s", want, view)
		}
	}
	if m.editedContent != "TODO Write report\nduration:: 45m" {
		t.Fatalf("partial draft = %q, want preserved", m.editedContent)
	}

	next, repairCmd := m.Update(runeKey('s'))
	m = next.(Model)
	if repairCmd == nil || m.state != stateSaving {
		t.Fatalf("repair launch: state=%v cmd=%v", m.state, repairCmd != nil)
	}
	if appendCalls != 1 {
		t.Fatalf("repair appended again: appendCalls=%d", appendCalls)
	}
	repairMsg, ok := repairCmd().(repairFinishedMsg)
	if !ok || repairMsg.err != nil {
		t.Fatalf("repair result = %#v", repairMsg)
	}
	if appendCalls != 1 || upsertCalls != 2 {
		t.Fatalf("repair calls append=%d upsert=%d, want 1/2", appendCalls, upsertCalls)
	}
	next, reloadCmd = m.Update(repairMsg)
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("repair success did not reload")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if m.state != stateList {
		t.Fatalf("state after repaired reload = %v, want list", m.state)
	}
	if !strings.Contains(m.View().Content, "Task created; status synced") {
		t.Fatalf("repair completion feedback missing:\n%s", m.View().Content)
	}
	if appendCalls != 1 {
		t.Fatalf("repair sequence created another block: appendCalls=%d", appendCalls)
	}
	if len(methods) != 3 || methods[0] != "logseq.Editor.append_block_in_page" ||
		methods[1] != "logseq.Editor.upsert_block_property" || methods[2] != "logseq.Editor.upsert_block_property" {
		t.Fatalf("adapter methods = %v, want append plus two Status upserts", methods)
	}
}

func TestPartialMissingIDCannotRetryAppend(t *testing.T) {
	appendCalls := 0
	client := &repairTestClient{modelTestClient: &modelTestClient{
		appendBlock: func(context.Context, string, string) (*graph.Block, error) {
			appendCalls++
			return nil, &graph.WriteError{
				Outcome: graph.WriteOutcomePartial,
				Step:    graph.WriteStepStatus,
				Err:     errors.New("logseq api: block was appended, but DB Status sync failed: the app returned no block UUID"),
			}
		},
	}}
	source := run.Source{Name: "Work", Backend: logseq.BackendDB, Client: client}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"Work": newItemTestInput("Work", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return partialReloadData(source, ""), nil
	})
	m, saveCmd := launchNewTaskSave(t, m, "TODO Write report\nduration:: 45m")
	next, reloadCmd := m.Update(saveCmd().(saveFinishedMsg))
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("missing-ID partial did not reload")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if m.state != stateSavePartial {
		t.Fatalf("state = %v, want partial-save", m.state)
	}
	view := m.View().Content
	if !strings.Contains(view, "Task created; status not synced") {
		t.Fatalf("missing-ID partial message missing:\n%s", view)
	}
	if strings.Contains(view, "retry save") || strings.Contains(view, "repair status") {
		t.Fatalf("missing-ID partial offered a write action:\n%s", view)
	}
	for _, key := range []string{"s", "ctrl+s"} {
		var cmd tea.Cmd
		if key == "ctrl+s" {
			var nextModel tea.Model
			nextModel, cmd = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			m = nextModel.(Model)
		} else {
			var nextModel tea.Model
			nextModel, cmd = m.Update(runeKey('s'))
			m = nextModel.(Model)
		}
		if cmd != nil {
			t.Fatalf("%s on missing-ID partial returned command", key)
		}
		if appendCalls != 1 {
			t.Fatalf("%s retried append: appendCalls=%d", key, appendCalls)
		}
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if got := next.(Model); got.state != stateList || got.recovery != nil {
		t.Fatalf("dismiss missing-ID partial: state=%v recovery=%v", got.state, got.recovery != nil)
	}
}

func TestPartialFailedReloadStillRepairsOnlyByID(t *testing.T) {
	appendCalls, repairCalls := 0, 0
	var repairedID, repairedStep string
	client := &repairTestClient{
		modelTestClient: &modelTestClient{
			appendBlock: func(context.Context, string, string) (*graph.Block, error) {
				appendCalls++
				return &graph.Block{UUID: "b-9"}, &graph.WriteError{
					Outcome: graph.WriteOutcomePartial,
					ID:      "b-9",
					Step:    graph.WriteStepStatus,
					Err:     errors.New("block was appended, but DB Status sync failed"),
				}
			},
		},
		repair: func(_ context.Context, id, step, _ string) error {
			repairCalls++
			repairedID, repairedStep = id, step
			return nil
		},
	}
	source := run.Source{Name: "Work", Backend: logseq.BackendDB, Client: client}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"Work": newItemTestInput("Work", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	reloads := 0
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloads++
		if reloads == 1 {
			return Data{}, errors.New("reload offline")
		}
		return partialReloadData(source, "b-9"), nil
	})
	m, saveCmd := launchNewTaskSave(t, m, "TODO Write report\nduration:: 45m")
	next, reloadCmd := m.Update(saveCmd().(saveFinishedMsg))
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("partial save did not attempt reload")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if m.state != stateReloadFailed {
		t.Fatalf("state after failed partial reload = %v, want reload-failed", m.state)
	}
	if view := m.View().Content; !strings.Contains(view, "Task created; status not synced") {
		t.Fatalf("failed partial reload lost the partial message:\n%s", view)
	}
	for _, key := range []string{"s", "ctrl+s"} {
		var cmd tea.Cmd
		if key == "ctrl+s" {
			var nextModel tea.Model
			nextModel, cmd = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			m = nextModel.(Model)
		} else {
			var nextModel tea.Model
			nextModel, cmd = m.Update(runeKey('s'))
			m = nextModel.(Model)
		}
		if cmd != nil || appendCalls != 1 {
			t.Fatalf("%s after failed reload wrote: cmd=%v appends=%d", key, cmd != nil, appendCalls)
		}
	}
	next, reloadCmd = m.Update(runeKey('r'))
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("r after failed partial reload returned no reload")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if m.state != stateSavePartial || appendCalls != 1 {
		t.Fatalf("state after retried reload = %v appends=%d, want partial with one append", m.state, appendCalls)
	}
	next, repairCmd := m.Update(runeKey('s'))
	m = next.(Model)
	if repairCmd == nil {
		t.Fatal("partial view after reload did not offer repair")
	}
	if msg := repairCmd().(repairFinishedMsg); msg.err != nil {
		t.Fatalf("repair failed: %v", msg.err)
	}
	if appendCalls != 1 || repairCalls != 1 || repairedID != "b-9" || repairedStep != graph.WriteStepStatus {
		t.Fatalf("repair calls append=%d repair=%d id=%q step=%q", appendCalls, repairCalls, repairedID, repairedStep)
	}
}

func TestUnknownOutcomePreservesDraftAndRequiresReloadBeforeAppend(t *testing.T) {
	appendCalls := 0
	client := &modelTestClient{
		appendBlock: func(context.Context, string, string) (*graph.Block, error) {
			appendCalls++
			return nil, &graph.WriteError{Outcome: graph.WriteOutcomeUnknown, Err: errors.New("connection reset after request")}
		},
	}
	source := run.Source{Name: "Work", Backend: tasksqlite.Backend, Client: client}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"Work": newItemTestInput("Work", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	reloads := 0
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloads++
		return partialReloadData(source, "existing"), nil
	})
	draft := "TODO Write report\nduration:: 45m"
	m, saveCmd := launchNewTaskSave(t, m, draft)
	next, _ := m.Update(saveCmd().(saveFinishedMsg))
	m = next.(Model)
	if m.state != stateSaveUncertain {
		t.Fatalf("state = %v, want uncertain", m.state)
	}
	view := m.View().Content
	for _, want := range []string{"Save outcome unknown", "reload", "connection reset"} {
		if !strings.Contains(view, want) {
			t.Fatalf("uncertain view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "retry save") {
		t.Fatalf("uncertain view offered append retry:\n%s", view)
	}
	if m.editedContent != draft {
		t.Fatalf("uncertain draft = %q, want preserved", m.editedContent)
	}
	next, cmd := m.Update(runeKey('s'))
	m = next.(Model)
	if cmd != nil || appendCalls != 1 {
		t.Fatalf("s on uncertain save wrote: cmd=%v appends=%d", cmd != nil, appendCalls)
	}
	next, reloadCmd := m.Update(runeKey('r'))
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("r on uncertain save returned no reload command")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if reloads != 1 || appendCalls != 1 {
		t.Fatalf("uncertain reload calls reloads=%d appends=%d, want 1/1", reloads, appendCalls)
	}
	if m.state != stateList {
		t.Fatalf("state after uncertain reload = %v, want list for inspection", m.state)
	}
	if !strings.Contains(m.status, "unknown") && !strings.Contains(m.status, "inspect") {
		t.Fatalf("status after uncertain reload = %q, want inspection guidance", m.status)
	}
	if m.editedContent != draft {
		t.Fatalf("draft lost after uncertain reload: %q", m.editedContent)
	}
	next, cmd = m.Update(runeKey('s'))
	m = next.(Model)
	if cmd != nil && appendCalls != 1 {
		t.Fatalf("list retry after uncertain reload appended: cmd=%v appends=%d", cmd != nil, appendCalls)
	}
	if appendCalls != 1 {
		t.Fatalf("appendCalls = %d, want 1", appendCalls)
	}
}

func TestUnknownOutcomeFailedReloadCannotAppend(t *testing.T) {
	appendCalls, reloads := 0, 0
	client := &modelTestClient{
		appendBlock: func(context.Context, string, string) (*graph.Block, error) {
			appendCalls++
			return nil, &graph.WriteError{Outcome: graph.WriteOutcomeUnknown, Err: errors.New("lost response")}
		},
	}
	source := run.Source{Name: "Work", Backend: tasksqlite.Backend, Client: client}
	data := Data{
		Sources:      []run.Source{source},
		Inputs:       map[string]resolve.Input{"Work": newItemTestInput("Work", "Inbox", "Time Maps")},
		TimeMapsPage: "Time Maps",
		Location:     time.UTC,
	}
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		reloads++
		return Data{}, errors.New("reload offline")
	})
	m, saveCmd := launchNewTaskSave(t, m, "TODO Write report\nduration:: 45m")
	next, _ := m.Update(saveCmd().(saveFinishedMsg))
	m = next.(Model)
	next, reloadCmd := m.Update(runeKey('r'))
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("uncertain save did not reload")
	}
	next, _ = m.Update(reloadCmd())
	m = next.(Model)
	if m.state != stateReloadFailed {
		t.Fatalf("state after failed uncertain reload = %v, want reload-failed", m.state)
	}
	next, cmd := m.Update(runeKey('s'))
	m = next.(Model)
	if cmd != nil || appendCalls != 1 {
		t.Fatalf("s after failed uncertain reload wrote: cmd=%v appends=%d", cmd != nil, appendCalls)
	}
	next, reloadCmd = m.Update(runeKey('r'))
	m = next.(Model)
	if reloadCmd == nil {
		t.Fatal("r after failed uncertain reload returned no reload")
	}
	_ = reloadCmd().(reloadedMsg)
	if appendCalls != 1 || reloads != 2 {
		t.Fatalf("retry reload appended or failed to reload: appends=%d reloads=%d", appendCalls, reloads)
	}
}

func TestSaveFailureNamesActualSource(t *testing.T) {
	data := testData()
	data.Tasks = []model.Task{{ID: "task-1", Text: "Write the note", Duration: 30 * time.Minute}}
	data.GraphOf = map[string]string{"task-1": "Work"}
	data.Sources = []run.Source{{Name: "Work", Backend: tasksqlite.Backend, Client: &modelTestClient{}}}
	m := modelForTest(context.Background(), data, nil)
	next, _ := m.Update(saveFinishedMsg{id: "task-1", content: "TODO Write the note\nduration:: 45m", err: errors.New("disk full")})
	failed := next.(Model)
	if failed.state != stateSaveFailed || len(failed.issues) != 1 {
		t.Fatalf("state=%v issues=%+v, want save failure with one issue", failed.state, failed.issues)
	}
	if failed.issues[0].Context != "Work" {
		t.Fatalf("issue context = %q, want actual source Work", failed.issues[0].Context)
	}
	if !strings.Contains(failed.View().Content, "Work") || !strings.Contains(failed.View().Content, "disk full") {
		t.Fatalf("save failure view did not name source and error:\n%s", failed.View().Content)
	}
}
