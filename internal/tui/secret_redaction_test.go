package tui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/run"
)

func TestTUIErrorsRedactBackendSecretsBodiesAndEndpoints(t *testing.T) {
	const bodySecret = "fake-tui-private-response-body"
	const endpointSecret = "fake-tui-endpoint-secret"
	const tokenSecret = "fake-tui-logseq-token"
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"`+bodySecret+`"}`)
	}))
	srv.Start()

	endpoint := srv.URL + "/api?key=" + endpointSecret
	client, err := logseq.NewClient(endpoint, tokenSecret, srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	sources := []run.Source{{Name: "work", Client: client, APIURL: endpoint}}
	_, err = Load(t.Context(), loadTestConfig("Time Maps"), sources)
	if err == nil {
		t.Fatal("Load succeeded against an erroring backend")
	}
	for _, bad := range []string{bodySecret, endpointSecret, tokenSecret, srv.URL} {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("Load error %q leaked %q", err, bad)
		}
	}

	data := testData()
	data.Sources = sources
	m := modelForTest(context.Background(), data, func(context.Context) (Data, error) {
		return Data{}, err
	})
	next, cmd := m.Update(runeKey('r'))
	loading := next.(Model)
	if cmd == nil {
		t.Fatal("reload returned no command")
	}
	msg, ok := cmd().(reloadedMsg)
	if !ok || msg.err == nil {
		t.Fatalf("reload result = %#v, want an error", cmd())
	}
	next, _ = loading.Update(msg)
	view := next.(Model).View().Content
	for _, bad := range []string{bodySecret, endpointSecret, tokenSecret, srv.URL} {
		if strings.Contains(view, bad) {
			t.Fatalf("TUI error view leaked %q:\n%s", bad, view)
		}
	}
}
