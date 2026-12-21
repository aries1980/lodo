package personal

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeKeep is a minimal mobile Keep sync fake: auth, full sync, increments
// and write-back. It mirrors the fields the client reads and writes, and
// assigns server ids/versions like Google does.
type fakeKeep struct {
	mu             sync.Mutex
	nodes          map[string]map[string]json.RawMessage
	order          []string
	labels         []labelNode
	version        int
	failOnce       bool
	failments      int
	authCalls      int
	changesCalls   int
	failChanges    bool
	rejectWrites   bool
	failAfterApply bool
}

func newFakeKeep() *fakeKeep {
	return &fakeKeep{nodes: map[string]map[string]json.RawMessage{}}
}

func (f *fakeKeep) seed(t *testing.T, id, typ, parent, title, text string, checked bool, super string, labels ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	now := timestamp(time.Now())
	m := map[string]any{
		"id":              id,
		"kind":            "notes#node",
		"type":            typ,
		"parentId":        parent,
		"sortValue":       1_000_000_000 - int64(len(f.order))*10000,
		"text":            text,
		"checked":         checked,
		"superListItemId": super,
		"timestamps": map[string]any{
			"created": now, "updated": now, "userEdited": now,
		},
		"nodeSettings": map[string]any{
			"newListItemPlacement": "BOTTOM", "graveyardState": "COLLAPSED", "checkedListItemsPolicy": "GRAVEYARD",
		},
		"annotationsGroup": map[string]any{"kind": "notes#annotationsGroup"},
	}
	if title != "" {
		m["title"] = title
	}
	if typ == "NOTE" || typ == "LIST" {
		m["color"] = "DEFAULT"
		m["collaborators"] = []any{}
	}
	if len(labels) > 0 {
		var refs []any
		for _, l := range labels {
			refs = append(refs, map[string]any{"labelId": l, "deleted": "1970-01-01T00:00:00.000000Z"})
		}
		m["labelIds"] = refs
	}
	f.nodes[id] = toRaw(t, m)
	f.order = append(f.order, id)
}

func (f *fakeKeep) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/auth":
		_ = r.ParseForm()
		f.authCalls++
		w.Header().Set("Content-Type", "application/x-www-form-urlencoded")
		if r.Form.Get("EncryptedPasswd") == "master-token" {
			_, _ = w.Write([]byte("Auth=auth-token\nExpiry=3600\n"))
			return
		}
		if r.Form.Get("Token") == "oauth-cookie" {
			_, _ = w.Write([]byte("Token=master-token\n"))
			return
		}
		_, _ = w.Write([]byte("Error=BadAuthentication\nErrorDetail=test\n"))
	case "/v1/changes":
		f.changesCalls++
		if f.failChanges {
			http.Error(w, `{"error":{"code":500}}`, http.StatusInternalServerError)
			return
		}
		if f.failOnce && f.failments == 0 {
			f.failments++
			http.Error(w, `{"error":{"code":401}}`, http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "OAuth auth-token" {
			http.Error(w, `{"error":{"code":401}}`, http.StatusUnauthorized)
			return
		}
		var in changesRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		isWrite := len(in.Nodes) > 0
		if isWrite && f.rejectWrites {
			http.Error(w, `{"error":{"code":500}}`, http.StatusInternalServerError)
			return
		}
		var out changesResponse
		if in.TargetVersion == "" {
			out.UserInfo = &userInfo{Labels: f.labels}
			out.Nodes = make([]map[string]json.RawMessage, 0, len(f.order))
			for _, id := range f.order {
				out.Nodes = append(out.Nodes, f.nodes[id])
			}
		}
		for _, raw := range in.Nodes {
			id := rawString(raw["id"])
			cur := f.nodes[id]
			if cur == nil {
				cur = map[string]json.RawMessage{}
			}
			for k, v := range raw {
				cur[k] = v
			}
			if _, ok := cur["serverId"]; !ok {
				cur["serverId"] = json.RawMessage(strconv.Quote("srv-" + id))
			}
			f.version++
			cur["baseVersion"] = json.RawMessage(strconv.Quote(strconv.Itoa(f.version)))
			f.nodes[id] = cur
			if !contains(f.order, id) {
				f.order = append(f.order, id)
			}
			out.Nodes = append(out.Nodes, cur)
		}
		if isWrite && f.failAfterApply {
			http.Error(w, `{"error":{"code":500}}`, http.StatusInternalServerError)
			return
		}
		f.version++
		out.ToVersion = strconv.Itoa(f.version)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	default:
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
	}
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func (f *fakeKeep) changesCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changesCalls
}

func (f *fakeKeep) updateNode(id string, fields map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw := f.nodes[id]
	if raw == nil {
		return
	}
	for key, value := range fields {
		data, err := json.Marshal(value)
		if err != nil {
			continue
		}
		raw[key] = data
	}
}

func (f *fakeKeep) setFailChanges(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failChanges = fail
}

func (f *fakeKeep) setRejectWrites(reject bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rejectWrites = reject
}

func (f *fakeKeep) setFailAfterApply(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failAfterApply = fail
}

func toRaw(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func newTestClient(t *testing.T, fk *fakeKeep, label string) *Client {
	t.Helper()
	srv := httptest.NewTestServer(t, fk)
	srv.Start()
	c, err := NewClient(Options{
		Email:          "me@gmail.com",
		MasterToken:    "master-token",
		BaseURL:        srv.URL + "/v1",
		AuthURL:        srv.URL + "/auth",
		TrustedOrigins: []string{srv.URL},
		Label:          label,
		HTTPClient:     srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestDefaultHTTPClientNegotiatesHTTP2 pins the ALPN behaviour the Android
// auth endpoint requires. Without an ALPN offer Google answers with an HTTP/2
// connection preface, which Go reports as a malformed HTTP response.
func TestDefaultHTTPClientNegotiatesHTTP2(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	client := defaultHTTPClient(5 * time.Second)
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport type %T", client.Transport)
	}
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // self-signed test server

	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ProtoMajor != 2 {
		t.Fatalf("negotiated %s, want HTTP/2", resp.Proto)
	}
}

func TestAuthExchange(t *testing.T) {
	fk := newFakeKeep()
	srv := httptest.NewTestServer(t, fk)
	srv.Start()
	a, err := newAuthClient(srv.Client(), srv.URL+"/auth", time.Now, []string{srv.URL})
	if err != nil {
		t.Fatalf("newAuthClient: %v", err)
	}
	master, err := a.ExchangeToken(context.Background(), "me@gmail.com", "oauth-cookie", DeviceID("me@gmail.com"))
	if err != nil || master != "master-token" {
		t.Fatalf("ExchangeToken = %q, %v", master, err)
	}
	token, _, err := a.OAuthToken(context.Background(), "me@gmail.com", master, DeviceID("me@gmail.com"))
	if err != nil || token != "auth-token" {
		t.Fatalf("OAuthToken = %q, %v", token, err)
	}
}

func TestReadLabelFilterAndTextNotes(t *testing.T) {
	fk := newFakeKeep()
	fk.labels = []labelNode{{MainID: "tag.lodo", Name: "lodo"}, {MainID: "tag.other", Name: "other"}}
	fk.seed(t, "notes/tm", "NOTE", "root", "Time Maps", "Deep Work\n  default:: true\n  Mon-Fri 09:00-12:00", false, "")
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "", "tag.lodo")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
	fk.seed(t, "notes/day/2", "LIST_ITEM", "notes/day", "", "DONE Old work", true, "")
	fk.seed(t, "notes/other", "LIST", "root", "Other", "", false, "", "tag.other")
	fk.seed(t, "notes/other/1", "LIST_ITEM", "notes/other", "", "TODO Hidden", false, "")
	fk.nodes["notes/archived"] = toRaw(t, map[string]any{
		"id": "notes/archived", "kind": "notes#node", "type": "LIST", "parentId": "root",
		"title": "Archived", "isArchived": true,
	})
	fk.order = append(fk.order, "notes/archived")
	c := newTestClient(t, fk, "lodo")
	pages, err := c.Pages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, p := range pages {
		names[p.Name] = true
	}
	if !names["Time Maps"] || !names["Today"] {
		t.Fatalf("pages = %+v, want Time Maps and Today", pages)
	}
	if names["Other"] || names["Archived"] {
		t.Fatalf("pages = %+v, want label filter and archive exclusion", pages)
	}
	tree, err := c.Tree(context.Background(), "notes/day", "Today")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || tree[0].Marker != "TODO" || tree[1].Marker != "DONE" {
		t.Fatalf("tree = %+v", tree)
	}
	if tree[0].UUID != "notes/day#notes/day/1" {
		t.Fatalf("uuid = %q", tree[0].UUID)
	}
}

func TestNestedItemsFlattenInOrder(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/list", "LIST", "root", "List", "", false, "")
	fk.seed(t, "notes/list/1", "LIST_ITEM", "notes/list", "", "TODO Parent", false, "")
	fk.seed(t, "notes/list/2", "LIST_ITEM", "notes/list", "", "TODO Child", false, "notes/list/1")
	c := newTestClient(t, fk, "")
	tree, err := c.Tree(context.Background(), "notes/list", "List")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || !strings.Contains(tree[0].Content, "Parent") || !strings.Contains(tree[1].Content, "Child") {
		t.Fatalf("tree = %+v", tree)
	}
}

func TestWriteParity(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Write report\nduration:: 30m", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()

	page, err := c.CreatePage(ctx, "Time Maps")
	if err != nil {
		t.Fatal(err)
	}
	block, err := c.AppendBlock(ctx, page.Name, "Deep Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetBlockProperty(ctx, block.UUID, "default", true); err != nil {
		t.Fatal(err)
	}
	tree, err := c.Tree(ctx, page.UUID, page.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].PropsText["default"] != "true" {
		t.Fatalf("Time Maps tree = %+v", tree)
	}
	if err := c.UpdateBlock(ctx, tree[0].UUID, "Deep Work\npriority:: A"); err != nil {
		t.Fatal(err)
	}
	if child, err := c.InsertBlock(ctx, tree[0].UUID, "Mon-Fri 09:00-12:00"); err != nil {
		t.Fatal(err)
	} else {
		tree, err = c.Tree(ctx, page.UUID, page.Name)
		if err != nil {
			t.Fatal(err)
		}
		if len(tree) != 1 || len(tree[0].Children) != 1 || tree[0].Children[0].UUID != child.UUID {
			t.Fatalf("Time Maps tree after insert = %+v", tree)
		}
	}

	if err := c.UpdateBlock(ctx, "notes/day#notes/day/1", "DONE Write report\nduration:: 30m"); err != nil {
		t.Fatal(err)
	}
	tree, err = c.Tree(ctx, "notes/day", "Today")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].Marker != "DONE" || !strings.Contains(tree[0].Content, "DONE Write report") {
		t.Fatalf("task tree = %+v", tree)
	}

	item, err := c.AppendBlock(ctx, "Today", "TODO New task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.InsertBlock(ctx, "notes/day#notes/day/1", "TODO Child task"); err != nil {
		t.Fatal(err)
	}
	tree, err = c.Tree(ctx, "notes/day", "Today")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 3 || tree[2].UUID != item.UUID {
		t.Fatalf("task tree after append/insert = %+v", tree)
	}
}

func TestDeleteChecklistItemAndChildren(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/day", "LIST", "root", "Today", "", false, "")
	fk.seed(t, "notes/day/1", "LIST_ITEM", "notes/day", "", "TODO Parent", false, "")
	fk.seed(t, "notes/day/2", "LIST_ITEM", "notes/day", "", "TODO Child", false, "notes/day/1")
	fk.seed(t, "notes/day/3", "LIST_ITEM", "notes/day", "", "TODO Keep", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()
	tree, err := c.Tree(ctx, "notes/day", "Today")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 3 {
		t.Fatalf("tree before delete = %+v", tree)
	}
	if err := c.DeleteBlock(ctx, "notes/day#notes/day/1"); err != nil {
		t.Fatalf("DeleteBlock: %v", err)
	}
	tree, err = c.Tree(ctx, "notes/day", "Today")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].UUID != "notes/day#notes/day/3" {
		t.Fatalf("tree after delete = %+v, want only notes/day/3", tree)
	}
	if err := c.DeleteBlock(ctx, "notes/day#notes/day/1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("DeleteBlock missing err = %v, want not found", err)
	}
}

func TestDeleteTextOutlineBlockRemovesSubtree(t *testing.T) {
	fk := newFakeKeep()
	fk.seed(t, "notes/tm", "NOTE", "root", "Time Maps", "Deep Work\n  default:: true\n  Mon-Fri 09:00-12:00\nErrands", false, "")
	c := newTestClient(t, fk, "")
	ctx := context.Background()
	tree, err := c.Tree(ctx, "notes/tm", "Time Maps")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 || len(tree[0].Children) != 1 {
		t.Fatalf("tree before delete = %+v", tree)
	}
	if err := c.DeleteBlock(ctx, tree[0].UUID); err != nil {
		t.Fatalf("DeleteBlock: %v", err)
	}
	tree, err = c.Tree(ctx, "notes/tm", "Time Maps")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].Content != "Errands" {
		t.Fatalf("tree after delete = %+v, want only Errands", tree)
	}
}

func TestTwoAccountsStaySeparate(t *testing.T) {
	a := newFakeKeep()
	a.seed(t, "notes/a", "LIST", "root", "Today", "", false, "")
	a.seed(t, "notes/a/1", "LIST_ITEM", "notes/a", "", "TODO Account A", false, "")
	b := newFakeKeep()
	b.seed(t, "notes/b", "LIST", "root", "Today", "", false, "")
	b.seed(t, "notes/b/1", "LIST_ITEM", "notes/b", "", "TODO Account B", false, "")
	ca := newTestClient(t, a, "")
	cb := newTestClient(t, b, "")
	ta, err := ca.Tree(context.Background(), "notes/a", "Today")
	if err != nil {
		t.Fatal(err)
	}
	tb, err := cb.Tree(context.Background(), "notes/b", "Today")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ta[0].Content, "Account A") || !strings.Contains(tb[0].Content, "Account B") {
		t.Fatalf("accounts leaked: a=%+v b=%+v", ta, tb)
	}
}

func TestUnauthorizedRefreshesToken(t *testing.T) {
	fk := newFakeKeep()
	fk.failOnce = true
	fk.seed(t, "notes/list", "LIST", "root", "List", "", false, "")
	c := newTestClient(t, fk, "")
	if _, err := c.Pages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fk.failments != 1 || fk.authCalls < 2 {
		t.Fatalf("failments=%d authCalls=%d, want one 401 and a second auth", fk.failments, fk.authCalls)
	}
}

func TestCreatePageRequiresServerID(t *testing.T) {
	fk := newFakeKeep()
	c := newTestClient(t, fk, "")
	page, err := c.CreatePage(context.Background(), "Time Maps")
	if err != nil {
		t.Fatal(err)
	}
	if page.UUID == "" {
		t.Fatal("created page has no id")
	}
}
