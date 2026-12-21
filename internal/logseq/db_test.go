package logseq_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/logseq"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// dbTreeBody is a DB-graph page tree: titles instead of content, no marker
// field, Status plus namespaced custom properties.
const dbTreeBody = `[
  {
    "uuid": "db-11111111-1111-4111-8111-111111111111",
    "title": "Review the draft",
    "properties": {
      ":logseq.property/status": "Doing",
      ":plugin.property._test_plugin/duration": "30m",
      ":plugin.property._test_plugin/time-map": "deep-work"
    },
    "children": []
  },
  {
    "uuid": "db-22222222-2222-4222-8222-222222222222",
    "title": "Assorted notes",
    "properties": {},
    "children": []
  }
]`

// newStubAppForFlavour runs the minimal API server from client_test.go but
// builds the client with an explicit flavour, so DB write shapes are
// asserted on the flavour that sends them.
func newStubAppForFlavour(t *testing.T, flavour string, route func(call stubCall) (string, int)) (logseq.Client, *[]stubCall) {
	t.Helper()
	var calls []stubCall
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "Bearer "+token {
			http.Error(w, "Access Denied", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api" {
			http.Error(w, "not found", http.StatusNotFound)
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
			t.Fatalf("stub received a request not in the documented call shape: %v (%s)", err, raw)
		}
		calls = append(calls, stubCall{Method: req.Method, Args: req.Args})
		body, status := route(stubCall{Method: req.Method, Args: req.Args})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	srv.Start()

	client, err := logseq.NewClientForFlavour(srv.URL+"/api", token, srv.Client(), flavour)
	if err != nil {
		t.Fatalf("NewClientForFlavour: %v", err)
	}
	return client, &calls
}

func TestDBPagesAcceptTitleRows(t *testing.T) {
	client, _ := newStubApp(t, func(_ stubCall) (string, int) {
		return `[{"title":"Time Maps","uuid":"tm-db","properties":{}}]`, 200
	})
	pages, err := client.Pages(t.Context())
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	if len(pages) != 1 || pages[0].Name != "Time Maps" || pages[0].UUID != "tm-db" {
		t.Fatalf("pages = %+v, want the DB title row normalized", pages)
	}
}

func TestDeleteBlockCallsRemoveBlock(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourFile, func(c stubCall) (string, int) {
		if c.Method != "logseq.Editor.remove_block" {
			t.Fatalf("unexpected method %q", c.Method)
		}
		return "{}", http.StatusOK
	})
	if err := client.DeleteBlock(t.Context(), "b-1"); err != nil {
		t.Fatalf("DeleteBlock: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.remove_block" {
		t.Fatalf("calls = %+v, want one remove_block", *calls)
	}
	args := (*calls)[0].Args
	if len(args) != 1 || args[0] != "b-1" {
		t.Fatalf("remove_block args = %v, want [b-1]", args)
	}
}

func TestDBTreeNormalizesTitleStatusAndNamespacedProps(t *testing.T) {
	client, _ := newStubApp(t, func(_ stubCall) (string, int) {
		return dbTreeBody, 200
	})
	tree, err := client.Tree(t.Context(), "", "2026-10-15")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("tree has %d blocks, want 2", len(tree))
	}
	task := tree[0]
	if task.Marker != "DOING" {
		t.Fatalf("marker = %q, want DOING from Status", task.Marker)
	}
	if task.Content != "Review the draft" {
		t.Fatalf("content = %q, want the DB title", task.Content)
	}
	if task.Properties["duration"] != "30m" || task.Properties["time-map"] != "deep-work" {
		t.Fatalf("properties = %+v, want stripped duration/time-map", task.Properties)
	}
	if _, ok := task.Properties["status"]; ok {
		t.Fatalf("properties = %+v, status must not leak to the resolver", task.Properties)
	}
	if tree[1].Marker != "" {
		t.Fatalf("note marker = %q, want empty", tree[1].Marker)
	}
}

func TestDBTreeAcceptsMarkerPrefixWithoutStatus(t *testing.T) {
	client, _ := newStubApp(t, func(_ stubCall) (string, int) {
		return `[{"uuid":"u1","title":"TODO Write it\nduration:: 30m","properties":{},"children":[]}]`, 200
	})
	tree, err := client.Tree(t.Context(), "", "day")
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(tree) != 1 || tree[0].Marker != "TODO" {
		t.Fatalf("tree = %+v, want TODO from the title prefix", tree)
	}
	if tree[0].Properties["duration"] != "30m" {
		t.Fatalf("properties = %+v, want duration backfilled from the title", tree[0].Properties)
	}
}

func TestDBCreatePageSendsBareName(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
		if c.Method != "logseq.Editor.create_page" {
			t.Fatalf("unexpected method %q", c.Method)
		}
		return `{"title":"Time Maps","uuid":"tm-db"}`, 200
	})
	p, err := client.CreatePage(t.Context(), "Time Maps")
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if p == nil || p.Name != "Time Maps" || p.UUID != "tm-db" {
		t.Fatalf("page = %+v, want the DB title row normalized", p)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %v, want one create_page", *calls)
	}
	if got := (*calls)[0].Args; len(got) != 1 || got[0] != "Time Maps" {
		t.Fatalf("create_page args = %v, want the bare name on DB graphs", got)
	}
}

func TestFileCreatePageKeepsOptions(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourFile, func(c stubCall) (string, int) {
		return `{"name":"time maps","originalName":"Time Maps","uuid":"tm-new"}`, 200
	})
	if _, err := client.CreatePage(t.Context(), "Time Maps"); err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if got := (*calls)[0].Args; len(got) != 3 {
		t.Fatalf("create_page args = %v, want the file 3-arg form", got)
	}
}

func TestAutoDetectsDBBeforeWrites(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourAuto, func(c stubCall) (string, int) {
		switch c.Method {
		case "logseq.Editor.get_page":
			return `{"title":"Time Maps","uuid":"tm-db"}`, http.StatusOK
		case "logseq.Editor.create_page":
			return `{"title":"Another Page","uuid":"new-db"}`, http.StatusOK
		case "logseq.Editor.update_block", "logseq.Editor.upsert_block_property":
			return `{}`, http.StatusOK
		default:
			return "unexpected method", http.StatusNotFound
		}
	})
	if _, err := client.Page(t.Context(), "", "Time Maps"); err != nil {
		t.Fatalf("Page: %v", err)
	}
	if got := client.(interface{ Flavour() string }).Flavour(); got != logseq.FlavourDB {
		t.Fatalf("detected flavour = %q, want db", got)
	}
	if _, err := client.CreatePage(t.Context(), "Another Page"); err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if err := client.UpdateBlock(t.Context(), "u1", "TODO Write it\nduration:: 30m"); err != nil {
		t.Fatalf("UpdateBlock: %v", err)
	}
	if len(*calls) != 4 {
		t.Fatalf("calls = %v, want Page, CreatePage, UpdateBlock, and Status sync", *calls)
	}
	if got := (*calls)[1].Args; len(got) != 1 || got[0] != "Another Page" {
		t.Fatalf("create_page args = %v, want the DB bare-name form", got)
	}
	if got := (*calls)[3].Args; got[1] != "logseq.property/status" || got[2] != "Todo" {
		t.Fatalf("status sync args = %v, want the DB Status upsert", got)
	}
}

func TestAutoDetectsFileBeforeWrites(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourAuto, func(c stubCall) (string, int) {
		switch c.Method {
		case "logseq.Editor.get_page":
			return `{"name":"time maps","originalName":"Time Maps","uuid":"tm-file"}`, http.StatusOK
		case "logseq.Editor.create_page":
			return `{"name":"another page","originalName":"Another Page","uuid":"new-file"}`, http.StatusOK
		case "logseq.Editor.update_block":
			return `{}`, http.StatusOK
		default:
			return "unexpected method", http.StatusNotFound
		}
	})
	if _, err := client.Page(t.Context(), "", "Time Maps"); err != nil {
		t.Fatalf("Page: %v", err)
	}
	if got := client.(interface{ Flavour() string }).Flavour(); got != logseq.FlavourFile {
		t.Fatalf("detected flavour = %q, want file", got)
	}
	if _, err := client.CreatePage(t.Context(), "Another Page"); err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if err := client.UpdateBlock(t.Context(), "u1", "TODO Write it"); err != nil {
		t.Fatalf("UpdateBlock: %v", err)
	}
	if len(*calls) != 3 {
		t.Fatalf("calls = %v, want Page, CreatePage, and UpdateBlock", *calls)
	}
	if got := (*calls)[1].Args; len(got) != 3 {
		t.Fatalf("create_page args = %v, want the file 3-arg form", got)
	}
}

func TestAutoWritesFailWhenFlavourIsUnknown(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourAuto, func(c stubCall) (string, int) {
		if c.Method == "logseq.Editor.get_page" {
			return "null", http.StatusOK
		}
		return `{}`, http.StatusOK
	})
	if _, err := client.Page(t.Context(), "", "Missing"); err != nil {
		t.Fatalf("Page: %v", err)
	}
	if _, err := client.CreatePage(t.Context(), "New"); err == nil {
		t.Fatal("CreatePage succeeded with unknown flavour")
	}
	if _, err := client.AppendBlock(t.Context(), "page", "TODO task"); err == nil {
		t.Fatal("AppendBlock succeeded with unknown flavour")
	}
	if err := client.UpdateBlock(t.Context(), "u1", "TODO task"); err == nil {
		t.Fatal("UpdateBlock succeeded with unknown flavour")
	}
	if _, err := client.InsertBlock(t.Context(), "u1", "window"); err == nil {
		t.Fatal("InsertBlock succeeded with unknown flavour")
	}
	if err := client.SetBlockProperty(t.Context(), "u1", "default", true); err == nil {
		t.Fatal("SetBlockProperty succeeded with unknown flavour")
	}
	if err := client.DeleteBlock(t.Context(), "u1"); err == nil {
		t.Fatal("DeleteBlock succeeded with unknown flavour")
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.get_page" {
		t.Fatalf("calls = %v, want only the read-only Page request", *calls)
	}
}

func TestAutoRejectsConflictingResponseShapes(t *testing.T) {
	client, _ := newStubAppForFlavour(t, logseq.FlavourAuto, func(c stubCall) (string, int) {
		switch c.Method {
		case "logseq.Editor.get_page":
			return `{"title":"Time Maps","uuid":"tm-db"}`, http.StatusOK
		case "logseq.Editor.get_all_pages":
			return `[{"name":"Time Maps","uuid":"tm-file"}]`, http.StatusOK
		default:
			return "unexpected method", http.StatusNotFound
		}
	})
	if _, err := client.Page(t.Context(), "", "Time Maps"); err != nil {
		t.Fatalf("Page: %v", err)
	}
	if _, err := client.Pages(t.Context()); err == nil || !strings.Contains(err.Error(), "mixed graph flavours") {
		t.Fatalf("Pages error = %v, want mixed-flavour rejection", err)
	}
}

func TestPingDetectsDBFlavourForMissingPageBootstrap(t *testing.T) {
	client, _ := newStubAppForFlavour(t, logseq.FlavourAuto, func(c stubCall) (string, int) {
		if c.Method != "logseq.Editor.get_all_pages" {
			t.Fatalf("unexpected method %q", c.Method)
		}
		return `[{"title":"Journal","uuid":"journal-db"}]`, http.StatusOK
	})
	if err := client.Ping(t.Context()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if got := client.(interface{ Flavour() string }).Flavour(); got != logseq.FlavourDB {
		t.Fatalf("detected flavour = %q, want db", got)
	}
}

func TestNewClientForFlavourRejectsUnknown(t *testing.T) {
	if _, err := logseq.NewClientForFlavour("http://127.0.0.1:12315/api", token, nil, "stonetablets"); err == nil {
		t.Fatal("NewClientForFlavour accepted an unknown flavour")
	}
}

func TestDBFlavourBackendIds(t *testing.T) {
	if got := logseq.BackendForFlavour(logseq.FlavourDB); got != logseq.BackendDB {
		t.Fatalf("BackendForFlavour(db) = %q, want %q", got, logseq.BackendDB)
	}
	if got := logseq.BackendForFlavour(logseq.FlavourFile); got != logseq.BackendFile {
		t.Fatalf("BackendForFlavour(file) = %q, want %q", got, logseq.BackendFile)
	}
	if logseq.IsDBBackend(logseq.BackendFile) {
		t.Fatal("IsDBBackend(file) is true")
	}
	if !logseq.IsDBBackend(logseq.BackendDB) {
		t.Fatal("IsDBBackend(db) is false")
	}
}

func TestDBUpdateSyncsStatus(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
		return `{}`, 200
	})
	if err := client.UpdateBlock(t.Context(), "u1", "TODO Write it\nduration:: 30m"); err != nil {
		t.Fatalf("UpdateBlock: %v", err)
	}
	if len(*calls) != 2 {
		t.Fatalf("calls = %v, want update_block plus a Status sync", *calls)
	}
	if (*calls)[0].Method != "logseq.Editor.update_block" {
		t.Fatalf("call 0 = %q, want update_block", (*calls)[0].Method)
	}
	upsert := (*calls)[1]
	if upsert.Method != "logseq.Editor.upsert_block_property" {
		t.Fatalf("call 1 = %q, want upsert_block_property", upsert.Method)
	}
	if upsert.Args[0] != "u1" || upsert.Args[1] != "logseq.property/status" || upsert.Args[2] != "Todo" {
		t.Fatalf("status upsert args = %v, want [u1 logseq.property/status Todo]", upsert.Args)
	}
}

func TestDBStatusSyncFailureReportsPartialUpdate(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
		if c.Method == "logseq.Editor.upsert_block_property" {
			return `{"error":"property unavailable"}`, http.StatusInternalServerError
		}
		return `{}`, http.StatusOK
	})
	err := client.UpdateBlock(t.Context(), "u1", "TODO Write it")
	if err == nil || !strings.Contains(err.Error(), "block content was updated, but DB Status sync failed") {
		t.Fatalf("UpdateBlock error = %v, want an explicit partial-update error", err)
	}
	writeErr, ok := errors.AsType[*graph.WriteError](err)
	if !ok || writeErr.Outcome != graph.WriteOutcomePartial || writeErr.ID != "u1" || writeErr.Step != graph.WriteStepStatus {
		t.Fatalf("UpdateBlock outcome = %#v, want partial status write for u1", writeErr)
	}
	if len(*calls) != 2 || (*calls)[0].Method != "logseq.Editor.update_block" ||
		(*calls)[1].Method != "logseq.Editor.upsert_block_property" {
		t.Fatalf("calls = %v, want content update followed by failing Status sync", *calls)
	}
}

func TestDBAppendSyncsStatus(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantTitle string
		wantMark  string
		want      string
	}{
		{name: "Todo", content: "TODO Write it\nduration:: 30m", wantTitle: "TODO Write it\nduration:: 30m", wantMark: "TODO", want: "Todo"},
		{name: "Doing", content: "DOING Review the draft", wantTitle: "DOING Review the draft", wantMark: "DOING", want: "Doing"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"uuid": "b-1", "title": tc.wantTitle})
			if err != nil {
				t.Fatalf("marshal stub block: %v", err)
			}
			client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
				if c.Method == "logseq.Editor.append_block_in_page" {
					return string(body), http.StatusOK
				}
				return `{}`, http.StatusOK
			})
			block, err := client.AppendBlock(t.Context(), "Time Maps", tc.content)
			if err != nil {
				t.Fatalf("AppendBlock: %v", err)
			}
			if block == nil || block.UUID != "b-1" || block.Marker != tc.wantMark {
				t.Fatalf("block = %+v, want b-1 with marker %q", block, tc.wantMark)
			}
			if len(*calls) != 2 {
				t.Fatalf("calls = %v, want append_block_in_page plus a Status sync", *calls)
			}
			appendCall := (*calls)[0]
			if appendCall.Method != "logseq.Editor.append_block_in_page" {
				t.Fatalf("call 0 = %q, want append_block_in_page", appendCall.Method)
			}
			if len(appendCall.Args) != 3 || appendCall.Args[0] != "Time Maps" || appendCall.Args[1] != tc.content {
				t.Fatalf("append args = %v, want [Time Maps content nil]", appendCall.Args)
			}
			upsert := (*calls)[1]
			if upsert.Method != "logseq.Editor.upsert_block_property" {
				t.Fatalf("call 1 = %q, want upsert_block_property", upsert.Method)
			}
			if len(upsert.Args) != 4 || upsert.Args[0] != "b-1" || upsert.Args[1] != "logseq.property/status" || upsert.Args[2] != tc.want {
				t.Fatalf("status upsert args = %v, want [b-1 logseq.property/status %s nil]", upsert.Args, tc.want)
			}
		})
	}
}

func TestDBAppendPlainBlockSkipsStatusSync(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(_ stubCall) (string, int) {
		return `{"uuid":"b-2","title":"Errands"}`, http.StatusOK
	})
	block, err := client.AppendBlock(t.Context(), "Time Maps", "Errands")
	if err != nil {
		t.Fatalf("AppendBlock: %v", err)
	}
	if block == nil || block.UUID != "b-2" || block.Marker != "" {
		t.Fatalf("block = %+v, want the plain DB block", block)
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.append_block_in_page" {
		t.Fatalf("calls = %v, want a single append on non-task content", *calls)
	}
}

func TestFileAppendSkipsStatusSync(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourFile, func(_ stubCall) (string, int) {
		return `{"uuid":"b-3","content":"TODO Write it","marker":"TODO"}`, http.StatusOK
	})
	block, err := client.AppendBlock(t.Context(), "Time Maps", "TODO Write it")
	if err != nil {
		t.Fatalf("AppendBlock: %v", err)
	}
	if block == nil || block.UUID != "b-3" || block.Marker != "TODO" {
		t.Fatalf("block = %+v, want the file block", block)
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.append_block_in_page" {
		t.Fatalf("calls = %v, want a single append on file graphs", *calls)
	}
}

func TestDBAppendFailureSkipsStatusSync(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
		if c.Method == "logseq.Editor.append_block_in_page" {
			return `{"error":"page missing"}`, http.StatusInternalServerError
		}
		return `{}`, http.StatusOK
	})
	block, err := client.AppendBlock(t.Context(), "Missing", "TODO Write it")
	if err == nil {
		t.Fatal("AppendBlock succeeded when append failed")
	}
	if block != nil {
		t.Fatalf("block = %+v, want nil on append failure", block)
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.append_block_in_page" {
		t.Fatalf("calls = %v, want only the failing append", *calls)
	}
}

func TestDBAppendStatusSyncFailureReportsPartialAppend(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
		switch c.Method {
		case "logseq.Editor.append_block_in_page":
			return `{"uuid":"b-4","title":"TODO Write it"}`, http.StatusOK
		default:
			return `{"error":"property unavailable"}`, http.StatusInternalServerError
		}
	})
	block, err := client.AppendBlock(t.Context(), "Time Maps", "TODO Write it")
	if err == nil || !strings.Contains(err.Error(), "block was appended, but DB Status sync failed") {
		t.Fatalf("AppendBlock error = %v, want an explicit partial-append error", err)
	}
	if block == nil || block.UUID != "b-4" {
		t.Fatalf("block = %+v, want the appended block returned alongside the error", block)
	}
	writeErr, ok := errors.AsType[*graph.WriteError](err)
	if !ok || writeErr.Outcome != graph.WriteOutcomePartial || writeErr.ID != "b-4" || writeErr.Step != graph.WriteStepStatus {
		t.Fatalf("AppendBlock outcome = %#v, want partial status write for b-4", writeErr)
	}
	if len(*calls) != 2 || (*calls)[0].Method != "logseq.Editor.append_block_in_page" ||
		(*calls)[1].Method != "logseq.Editor.upsert_block_property" {
		t.Fatalf("calls = %v, want append followed by failing Status sync", *calls)
	}
}

func TestDBAppendTaskWithoutUUIDReportsPartialAppend(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(_ stubCall) (string, int) {
		return `{"title":"TODO Write it"}`, http.StatusOK
	})
	if _, err := client.AppendBlock(t.Context(), "Time Maps", "TODO Write it"); err == nil ||
		!strings.Contains(err.Error(), "returned no block UUID") {
		t.Fatalf("AppendBlock error = %v, want a missing-UUID status-sync error", err)
	} else if writeErr, ok := errors.AsType[*graph.WriteError](err); !ok ||
		writeErr.Outcome != graph.WriteOutcomePartial || writeErr.ID != "" || writeErr.Step != graph.WriteStepStatus {
		t.Fatalf("AppendBlock outcome = %#v, want partial status write without an ID", writeErr)
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.append_block_in_page" {
		t.Fatalf("calls = %v, want only the append without a Status upsert", *calls)
	}
}

func TestDBAppendLostResponseIsUnknownOutcome(t *testing.T) {
	sent := false
	hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		sent = true
		return nil, errors.New("connection reset after request")
	})}
	client, err := logseq.NewClientForFlavour("http://127.0.0.1:12315/api", token, hc, logseq.FlavourDB)
	if err != nil {
		t.Fatalf("NewClientForFlavour: %v", err)
	}
	block, err := client.AppendBlock(t.Context(), "Time Maps", "TODO Write it\nduration:: 30m")
	if err == nil {
		t.Fatal("AppendBlock succeeded after a lost response")
	}
	if block != nil {
		t.Fatalf("block = %+v, want nil when no response arrived", block)
	}
	if !sent {
		t.Fatal("AppendBlock did not send the request")
	}
	writeErr, ok := errors.AsType[*graph.WriteError](err)
	if !ok || writeErr.Outcome != graph.WriteOutcomeUnknown || writeErr.ID != "" {
		t.Fatalf("AppendBlock outcome = %#v, want unknown outcome", writeErr)
	}
	if !strings.Contains(err.Error(), "connection reset after request") {
		t.Fatalf("AppendBlock error = %q, want the transport cause", err.Error())
	}
}

func TestDBRepairStatusSyncByID(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourDB, func(c stubCall) (string, int) {
		if c.Method != "logseq.Editor.upsert_block_property" {
			t.Fatalf("unexpected method %q", c.Method)
		}
		return `{}`, http.StatusOK
	})
	repairer, ok := client.(graph.WriteRepairer)
	if !ok {
		t.Fatal("DB client does not support write repair")
	}
	if err := repairer.RepairWrite(t.Context(), "b-4", graph.WriteStepStatus, "TODO Write it\nduration:: 30m"); err != nil {
		t.Fatalf("RepairWrite: %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %v, want one status upsert", *calls)
	}
	args := (*calls)[0].Args
	if len(args) != 4 || args[0] != "b-4" || args[1] != "logseq.property/status" || args[2] != "Todo" {
		t.Fatalf("repair args = %v, want [b-4 logseq.property/status Todo nil]", args)
	}
}

func TestFileUpdateSkipsStatusSync(t *testing.T) {
	client, calls := newStubAppForFlavour(t, logseq.FlavourFile, func(c stubCall) (string, int) {
		return `{}`, 200
	})
	if err := client.UpdateBlock(t.Context(), "u1", "TODO Write it"); err != nil {
		t.Fatalf("UpdateBlock: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].Method != "logseq.Editor.update_block" {
		t.Fatalf("calls = %v, want a single update_block on file graphs", *calls)
	}
}
