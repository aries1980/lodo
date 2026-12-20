package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/run"
	tasksqlite "github.com/aries1980/lodo/internal/sqlite"
	"github.com/aries1980/lodo/internal/tui"
	"github.com/aries1980/lodo/internal/wire"
)

func writeSQLiteConfig(t *testing.T, dir, sqliteYAML string) string {
	t.Helper()
	conf := filepath.Join(dir, "lodo", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	body := sqliteYAML + `
scheduling:
  granularity: 15m
  window_days: 7
  timezone: Europe/London
calendar:
  provider: google
  id: primary
`
	if err := os.WriteFile(conf, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("HOME", dir)
	t.Setenv("LODO_NOW", e2eNow.Format(time.RFC3339))
	return conf
}

func singleSQLiteYAML(name, path string) string {
	return fmt.Sprintf("sqlite:\n  sources:\n    - name: %s\n      path: %s\n", name, path)
}

func seedSQLite(t *testing.T, path string, fn func(context.Context, *tasksqlite.Client)) {
	t.Helper()
	client, err := tasksqlite.Open(path)
	if err != nil {
		t.Fatalf("open sqlite seed %s: %v", path, err)
	}
	defer func() { _ = client.Close() }()
	fn(t.Context(), client)
}

func seedDefaultTimeMaps(t *testing.T, client *tasksqlite.Client) {
	t.Helper()
	ctx := context.Background()
	page, err := client.CreatePage(ctx, "Time Maps")
	if err != nil {
		t.Fatal(err)
	}
	name := "Deep Work"
	block, err := client.AppendBlock(ctx, page.Name, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetBlockProperty(ctx, block.UUID, "default", true); err != nil {
		t.Fatal(err)
	}
	if _, err := client.InsertBlock(ctx, block.UUID, "Mon-Fri 09:00-12:00"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckSQLiteOnlyOffline(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "tasks.db")
	conf := writeSQLiteConfig(t, dir, singleSQLiteYAML("local", dbPath))
	seedSQLite(t, dbPath, func(ctx context.Context, c *tasksqlite.Client) {
		seedDefaultTimeMaps(t, c)
		if _, err := c.CreatePage(ctx, "Inbox"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.AppendBlock(ctx, "Inbox", "TODO Write report\nduration:: 30m"); err != nil {
			t.Fatal(err)
		}
	})

	code, out, errOut := runCLI(t, conf, "--json", "check")
	if code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errOut)
	}
	var view wire.Check
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(view.GraphIssues) != 0 {
		t.Fatalf("graph issues = %+v, want none", view.GraphIssues)
	}
	if _, err := os.Stat(filepath.Join(dir, "lodo", "credentials.json")); !os.IsNotExist(err) {
		t.Fatalf("SQLite-only check must not require a credentials file: stat err %v", err)
	}
}

func TestSQLiteTimeMapsBootstrap(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "tasks.db")
	conf := writeSQLiteConfig(t, dir, singleSQLiteYAML("local", dbPath))

	withStdin(t, "n\n")
	code, out, errOut := runCLI(t, conf, "check")
	if code != 0 {
		t.Fatalf("declined check exit = %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "missing-time-maps-page") {
		t.Fatalf("declined check must report missing-time-maps-page:\n%s", out)
	}
	seedSQLite(t, dbPath, func(ctx context.Context, c *tasksqlite.Client) {
		pages, err := c.Pages(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(pages) != 0 {
			t.Fatalf("declined prompt wrote pages: %+v", pages)
		}
	})

	code, out, errOut = runCLI(t, conf, "check", "-y")
	if code != 0 {
		t.Fatalf("bootstrap check exit = %d, stderr %q", code, errOut)
	}
	if !strings.Contains(errOut, `Created Time Maps page "Time Maps"`) {
		t.Fatalf("bootstrap must report creation: %q", errOut)
	}
	if strings.Contains(strings.ToLower(errOut), "logseq") {
		t.Fatalf("bootstrap message must be backend-neutral: %q", errOut)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("bootstrap check printed no report to stdout")
	}
	verifySQLiteDefaultTimeMaps(t, dbPath)

	failingStdin(t)
	code, out, errOut = runCLI(t, conf, "check", "--json")
	if code != 0 {
		t.Fatalf("subsequent check exit = %d, stderr %q", code, errOut)
	}
	var view wire.Check
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(view.GraphIssues) != 0 {
		t.Fatalf("subsequent check graph issues = %+v, want none", view.GraphIssues)
	}
}

func verifySQLiteDefaultTimeMaps(t *testing.T, dbPath string) {
	t.Helper()
	client, err := tasksqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	ctx := context.Background()
	page, err := client.Page(ctx, "", "Time Maps")
	if err != nil || page == nil {
		t.Fatalf("Time Maps page = %+v, err %v", page, err)
	}
	tree, err := client.Tree(ctx, page.UUID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 3 {
		t.Fatalf("top-level maps = %d, want 3", len(tree))
	}
	defaults := 0
	for _, m := range tree {
		if len(m.Children) == 0 {
			t.Fatalf("map %q has no windows", m.Content)
		}
		for _, w := range m.Children {
			if _, err := parse.ParseWindow(w.Content); err != nil {
				t.Fatalf("window %q does not parse: %v", w.Content, err)
			}
		}
		if m.PropsText["default"] == "true" {
			defaults++
		}
	}
	if defaults != 1 {
		t.Fatalf("defaults = %d, want exactly 1", defaults)
	}
}

func loadSQLiteTUI(t *testing.T, conf string) (tui.Data, []run.Source) {
	t.Helper()
	opts := &options{config: conf}
	cfg, creds, err := loadConfig(opts, configOverrides{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	sources, err := buildSources(t.Context(), cfg, creds)
	if err != nil {
		t.Fatalf("buildSources: %v", err)
	}
	data, err := tui.Load(t.Context(), cfg, sources)
	if err != nil {
		closeSourceClients(sources)
		t.Fatalf("tui.Load: %v", err)
	}
	return data, sources
}

func TestSQLiteTUISavePersists(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "tasks.db")
	conf := writeSQLiteConfig(t, dir, singleSQLiteYAML("local", dbPath))
	seedSQLite(t, dbPath, func(ctx context.Context, c *tasksqlite.Client) {
		seedDefaultTimeMaps(t, c)
		if _, err := c.CreatePage(ctx, "Inbox"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.AppendBlock(ctx, "Inbox", "TODO Write report\nduration:: 30m"); err != nil {
			t.Fatal(err)
		}
	})

	data, sources := loadSQLiteTUI(t, conf)
	if len(data.Tasks) != 1 {
		closeSourceClients(sources)
		t.Fatalf("tasks = %+v, want one SQLite task", data.Tasks)
	}
	task := data.Tasks[0]
	if task.Text != "Write report" || task.Graph != "local" {
		closeSourceClients(sources)
		t.Fatalf("task = %+v, want Write report in graph local", task)
	}
	edited := "TODO Write report\nduration:: 45m"
	_, issues, ok := tui.ValidateEdited(&data, task.ID, edited)
	if !ok {
		closeSourceClients(sources)
		t.Fatalf("edit validation failed: %+v", issues)
	}
	saved := false
	for _, source := range sources {
		if source.Name == data.GraphOf[task.ID] {
			if err := source.Client.UpdateBlock(t.Context(), task.ID, edited); err != nil {
				closeSourceClients(sources)
				t.Fatalf("UpdateBlock: %v", err)
			}
			saved = true
			break
		}
	}
	if !saved {
		closeSourceClients(sources)
		t.Fatalf("no source for graph %q", data.GraphOf[task.ID])
	}
	closeSourceClients(sources)

	reloaded, sources := loadSQLiteTUI(t, conf)
	defer closeSourceClients(sources)
	if len(reloaded.Tasks) != 1 {
		t.Fatalf("reloaded tasks = %+v, want one", reloaded.Tasks)
	}
	if got := reloaded.Tasks[0].Duration; got != 45*time.Minute {
		t.Fatalf("reloaded duration = %v, want 45m", got)
	}
	if got := reloaded.Blocks[task.ID].Content; got != edited {
		t.Fatalf("reloaded raw content = %q, want %q", got, edited)
	}
}

func TestSQLiteMixedWithLogseq(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "tasks.db")
	seedSQLite(t, dbPath, func(ctx context.Context, c *tasksqlite.Client) {
		if _, err := c.CreatePage(ctx, "Time Maps"); err != nil {
			t.Fatal(err)
		}
		mapBlock, err := c.AppendBlock(ctx, "Time Maps", "SQLite Only")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SetBlockProperty(ctx, mapBlock.UUID, "default", true); err != nil {
			t.Fatal(err)
		}
		if _, err := c.InsertBlock(ctx, mapBlock.UUID, "Mon 08:00-09:00"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.CreatePage(ctx, "Local Tasks"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.AppendBlock(ctx, "Local Tasks", "TODO SQLite scheduled\nduration:: 30m\ntime-map:: deep-work"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.AppendBlock(ctx, "Local Tasks", "TODO SQLite ghost\nduration:: 30m\ntime-map:: sqlite-only"); err != nil {
			t.Fatal(err)
		}
	})
	extra := fmt.Sprintf("sqlite:\n  sources:\n    - name: local\n      path: %s\n", dbPath)
	e := mustE2E(t, e2eOptions{Google: true, ConfigExtra: extra})

	code, out, errOut := e.Run("--json", "check")
	if code != 0 {
		t.Fatalf("mixed check exit = %d, stderr %q", code, errOut)
	}
	var check wire.Check
	if err := json.Unmarshal([]byte(out), &check); err != nil {
		t.Fatalf("check stdout is not JSON: %v\n%s", err, out)
	}
	unknown := 0
	for _, issue := range check.GraphIssues {
		if issue.Kind != "unknown-time-map" {
			t.Fatalf("unexpected mixed graph issue: %+v", issue)
		}
		if !strings.Contains(issue.Detail, "sqlite-only") || !strings.Contains(issue.Detail, `"Time Maps"`) {
			t.Fatalf("unknown-time-map must validate against the canonical Logseq page: %+v", issue)
		}
		unknown++
	}
	if unknown != 1 {
		t.Fatalf("unknown-time-map issues = %d, want 1 for the sqlite-only map: %+v", unknown, check.GraphIssues)
	}

	code, out, errOut = e.Run("--json", "forecast")
	if code != 0 {
		t.Fatalf("mixed forecast exit = %d, stderr %q", code, errOut)
	}
	var forecast wire.Forecast
	if err := json.Unmarshal([]byte(out), &forecast); err != nil {
		t.Fatalf("forecast stdout is not JSON: %v\n%s", err, out)
	}
	found := false
	for _, block := range forecast.Blocks {
		if block.Task == "SQLite scheduled" && block.Graph == "local" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("SQLite task using the canonical Logseq map was not scheduled:\n%s", out)
	}
}

func TestSQLiteProbeErrorNamesSourceAndPath(t *testing.T) {
	c := &pingClient{pingErr: errors.New("sqlite tasks /tmp/tasks.db: disk I/O error")}
	notified := false
	err := checkLogseqAvailable(t.Context(), []run.Source{{
		Name:    "local",
		APIURL:  "/tmp/tasks.db",
		Backend: tasksqlite.Backend,
		Client:  c,
	}}, func(logseqProbeAttempt) { notified = true })
	if err == nil {
		t.Fatal("sqlite probe failure was accepted")
	}
	msg := err.Error()
	for _, want := range []string{`sqlite source "local"`, "/tmp/tasks.db", "task database unavailable"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error = %q, want %q", msg, want)
		}
	}
	lower := strings.ToLower(msg)
	for _, unwanted := range []string{"logseq", "http api enabled", "after 3 attempt"} {
		if strings.Contains(lower, unwanted) {
			t.Fatalf("sqlite probe error = %q, must not contain %q", msg, unwanted)
		}
	}
	if int(c.calls.Load()) != 1 {
		t.Fatalf("sqlite pings = %d, want 1 immediate failure", c.calls.Load())
	}
	if notified {
		t.Fatal("sqlite probe failure must not notify retries")
	}
}

func TestSQLiteProbeCorruptDatabaseCLI(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(dbPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := writeSQLiteConfig(t, dir, singleSQLiteYAML("local", dbPath))
	code, out, errOut := runCLI(t, conf, "check")
	if code != 1 {
		t.Fatalf("corrupt sqlite check exit = %d, want 1 (stdout %q stderr %q)", code, out, errOut)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("corrupt sqlite check printed to stdout: %q", out)
	}
	for _, want := range []string{"sqlite source local", dbPath} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("error = %q, want %q", errOut, want)
		}
	}
	if strings.Contains(strings.ToLower(errOut), "logseq") {
		t.Fatalf("corrupt sqlite error must not mention Logseq: %q", errOut)
	}
}

func vacuumFixture(t *testing.T) (conf, localPath, workPath string) {
	t.Helper()
	dir := t.TempDir()
	localPath = filepath.Join(dir, "local.db")
	workPath = filepath.Join(dir, "work.db")
	for _, path := range []string{localPath, workPath} {
		seedSQLite(t, path, func(ctx context.Context, c *tasksqlite.Client) {
			if _, err := c.CreatePage(ctx, "Inbox"); err != nil {
				t.Fatal(err)
			}
			for range 20 {
				if _, err := c.AppendBlock(ctx, "Inbox", "TODO Task\nduration:: 30m"); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	conf = writeSQLiteConfig(t, dir, fmt.Sprintf(`sqlite:
  sources:
    - name: local
      path: %s
    - name: work
      path: %s
`, localPath, workPath))
	return conf, localPath, workPath
}

func TestSQLiteVacuumJSONAllAndOneSource(t *testing.T) {
	conf, localPath, workPath := vacuumFixture(t)

	code, out, errOut := runCLI(t, conf, "--json", "sqlite", "vacuum")
	if code != 0 {
		t.Fatalf("vacuum exit = %d, stderr %q", code, errOut)
	}
	var view wire.SQLiteVacuum
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if view.SchemaVersion != wire.SQLiteVacuumVersion {
		t.Fatalf("schema_version = %d, want %d", view.SchemaVersion, wire.SQLiteVacuumVersion)
	}
	if len(view.Results) != 2 {
		t.Fatalf("results = %+v, want 2", view.Results)
	}
	if view.Results[0].Name != "local" || view.Results[0].Path != localPath {
		t.Fatalf("results[0] = %+v, want local at %s", view.Results[0], localPath)
	}
	if view.Results[1].Name != "work" || view.Results[1].Path != workPath {
		t.Fatalf("results[1] = %+v, want work at %s", view.Results[1], workPath)
	}
	for _, r := range view.Results {
		if r.BeforeBytes <= 0 || r.AfterBytes <= 0 {
			t.Fatalf("result %+v has non-positive sizes", r)
		}
		if info, err := os.Stat(r.Path); err != nil || info.Size() != r.AfterBytes {
			t.Fatalf("result %+v after size does not match file (err %v)", r, err)
		}
	}

	code, out, errOut = runCLI(t, conf, "--json", "sqlite", "vacuum", "WORK")
	if code != 0 {
		t.Fatalf("single vacuum exit = %d, stderr %q", code, errOut)
	}
	var one wire.SQLiteVacuum
	if err := json.Unmarshal([]byte(out), &one); err != nil {
		t.Fatalf("single stdout is not JSON: %v\n%s", err, out)
	}
	if len(one.Results) != 1 || one.Results[0].Name != "work" {
		t.Fatalf("single vacuum results = %+v, want work only", one.Results)
	}

	code, out, errOut = runCLI(t, conf, "sqlite", "vacuum", "work")
	if code != 0 {
		t.Fatalf("text vacuum exit = %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"work", workPath, "before", "after"} {
		if !strings.Contains(out, want) {
			t.Fatalf("text vacuum output = %q, want %q", out, want)
		}
	}
	if strings.Contains(out, localPath) {
		t.Fatalf("single-source text vacuum mentioned local: %q", out)
	}

	code, _, errOut = runCLI(t, conf, "sqlite", "vacuum", "nope")
	if code != 1 {
		t.Fatalf("unknown vacuum source exit = %d, want 1", code)
	}
	for _, want := range []string{"unknown SQLite source", "local", "work"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("unknown vacuum error = %q, want %q", errOut, want)
		}
	}
}

func TestSQLiteVacuumMissingFileAndNoSources(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	conf := writeSQLiteConfig(t, dir, singleSQLiteYAML("local", missing))
	code, out, errOut := runCLI(t, conf, "sqlite", "vacuum")
	if code != 1 {
		t.Fatalf("missing vacuum exit = %d, want 1", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("missing vacuum printed stdout: %q", out)
	}
	for _, want := range []string{"sqlite source local", "not found"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("missing vacuum error = %q, want %q", errOut, want)
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("vacuum created a missing database: stat err %v", err)
	}

	noSQLiteDir := t.TempDir()
	noSQLite := filepath.Join(noSQLiteDir, "lodo", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(noSQLite), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noSQLite, []byte(`
logseq:
  api_url: http://127.0.0.1:12315/api
scheduling: {granularity: 15m, window_days: 7, timezone: Europe/London}
calendar: {provider: google}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", noSQLiteDir)
	t.Setenv("XDG_STATE_HOME", noSQLiteDir)
	t.Setenv("HOME", noSQLiteDir)
	code, _, errOut = runCLI(t, noSQLite, "sqlite", "vacuum")
	if code != 1 || !strings.Contains(errOut, "no SQLite task sources configured") {
		t.Fatalf("no-sqlite vacuum = exit %d stderr %q, want no-sources error", code, errOut)
	}
}

func stubSQLiteShell(t *testing.T, bin string, fn func(dbPath string) error) {
	t.Helper()
	oldLook, oldShell := lookPathSQLite3, runSQLiteShell
	lookPathSQLite3 = func(name string) (string, error) {
		if name != "sqlite3" {
			return "", fmt.Errorf("unexpected lookup %q", name)
		}
		return bin, nil
	}
	runSQLiteShell = func(gotBin, dbPath string, _ io.Reader, _, _ io.Writer) error {
		if gotBin != bin {
			return fmt.Errorf("bin = %q, want %q", gotBin, bin)
		}
		if fn != nil {
			return fn(dbPath)
		}
		return nil
	}
	t.Cleanup(func() {
		lookPathSQLite3 = oldLook
		runSQLiteShell = oldShell
	})
}

func TestSQLiteDBSelectionAndSchemaCreation(t *testing.T) {
	dir := t.TempDir()
	localPath := filepath.Join(dir, "local.db")
	workPath := filepath.Join(dir, "work.db")
	conf := writeSQLiteConfig(t, dir, fmt.Sprintf(`sqlite:
  sources:
    - name: local
      path: %s
    - name: work
      path: %s
`, localPath, workPath))

	var calls int
	var gotPaths []string
	stubSQLiteShell(t, "sqlite3-stub", func(dbPath string) error {
		calls++
		gotPaths = append(gotPaths, dbPath)
		db, err := sql.Open("sqlite", dbPath)
		if err != nil {
			return err
		}
		defer func() { _ = db.Close() }()
		var tables int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('task_lists','blocks')`).Scan(&tables); err != nil {
			return err
		}
		if tables != 2 {
			return fmt.Errorf("schema tables = %d, want 2", tables)
		}
		return nil
	})

	code, out, errOut := runCLI(t, conf, "sqlite", "db")
	if code != 1 {
		t.Fatalf("ambiguous db source exit = %d, want 1", code)
	}
	if calls != 0 {
		t.Fatalf("ambiguous db source launched shell %d times", calls)
	}
	for _, want := range []string{"multiple SQLite sources", "local", "work"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("ambiguous db error = %q, want %q", errOut, want)
		}
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("ambiguous db printed stdout: %q", out)
	}

	code, _, errOut = runCLI(t, conf, "sqlite", "db", "nope")
	if code != 1 || !strings.Contains(errOut, "unknown SQLite source") {
		t.Fatalf("unknown db source = exit %d stderr %q", code, errOut)
	}

	code, out, errOut = runCLI(t, conf, "--json", "sqlite", "db", "local")
	if code != 1 {
		t.Fatalf("--json db exit = %d, want 1", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("--json db wrote a JSON payload: %q", out)
	}
	if !strings.Contains(errOut, "--json") || !strings.Contains(errOut, "not supported") {
		t.Fatalf("--json db error = %q, want clear --json rejection", errOut)
	}
	if calls != 0 {
		t.Fatalf("--json db launched shell %d times", calls)
	}

	code, _, errOut = runCLI(t, conf, "sqlite", "db", "WORK")
	if code != 0 {
		t.Fatalf("explicit db source exit = %d, stderr %q", code, errOut)
	}
	if calls != 1 || gotPaths[0] != workPath {
		t.Fatalf("explicit db calls = %d paths = %v, want work path %s", calls, gotPaths, workPath)
	}

	singleDir := t.TempDir()
	singlePath := filepath.Join(singleDir, "only.db")
	singleConf := writeSQLiteConfig(t, singleDir, singleSQLiteYAML("local", singlePath))
	code, _, errOut = runCLI(t, singleConf, "sqlite", "db")
	if code != 0 {
		t.Fatalf("sole-source db exit = %d, stderr %q", code, errOut)
	}
	if calls != 2 || gotPaths[1] != singlePath {
		t.Fatalf("sole-source db calls = %d paths = %v, want %s", calls, gotPaths, singlePath)
	}
	if _, err := os.Stat(singlePath); err != nil {
		t.Fatalf("db command did not create database/schema: %v", err)
	}
}

func TestSQLiteDBErrors(t *testing.T) {
	t.Run("sqlite3 missing", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "tasks.db")
		conf := writeSQLiteConfig(t, dir, singleSQLiteYAML("local", dbPath))
		old := lookPathSQLite3
		lookPathSQLite3 = func(string) (string, error) { return "", errors.New("not found") }
		t.Cleanup(func() { lookPathSQLite3 = old })
		code, _, errOut := runCLI(t, conf, "sqlite", "db")
		if code != 1 {
			t.Fatalf("missing sqlite3 exit = %d, want 1", code)
		}
		for _, want := range []string{"sqlite3 binary not found", "PATH", dbPath} {
			if !strings.Contains(errOut, want) {
				t.Fatalf("missing sqlite3 error = %q, want %q", errOut, want)
			}
		}
		if _, err := os.Stat(dbPath); err != nil {
			t.Fatalf("db command must create the schema before locating sqlite3: %v", err)
		}
	})

	t.Run("no sqlite sources", func(t *testing.T) {
		dir := t.TempDir()
		conf := filepath.Join(dir, "lodo", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(conf, []byte(`
logseq:
  api_url: http://127.0.0.1:12315/api
scheduling: {granularity: 15m, window_days: 7, timezone: Europe/London}
calendar: {provider: google}
`), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_CONFIG_HOME", dir)
		t.Setenv("XDG_STATE_HOME", dir)
		t.Setenv("HOME", dir)
		stubSQLiteShell(t, "sqlite3-stub", nil)
		code, _, errOut := runCLI(t, conf, "sqlite", "db")
		if code != 1 || !strings.Contains(errOut, "no SQLite task sources configured") {
			t.Fatalf("no-sqlite db = exit %d stderr %q", code, errOut)
		}
	})
}

func TestSQLiteSourceRegistrationOrderAndBuild(t *testing.T) {
	var names []string
	for _, b := range registeredBackends() {
		names = append(names, b.name)
	}
	if got := strings.Join(names, ","); got != "logseq,keep,sqlite" {
		t.Fatalf("backend order = %q, want logseq,keep,sqlite", got)
	}
	if _, ok := lookupCommandNeeds("sqlite db"); !ok {
		t.Fatal("sqlite db has no commandNeeds registration")
	}
	if _, ok := lookupCommandNeeds("sqlite vacuum"); !ok {
		t.Fatal("sqlite vacuum has no commandNeeds registration")
	}
}

func TestSQLiteTUILoadPassesNewTaskTemplate(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "tasks.db")
	sqliteYAML := singleSQLiteYAML("local", dbPath) + "tui:\n  new_task_template: |-\n    TODO Custom task\n    duration:: 25m\n"
	conf := writeSQLiteConfig(t, dir, sqliteYAML)
	seedSQLite(t, dbPath, func(ctx context.Context, c *tasksqlite.Client) {
		seedDefaultTimeMaps(t, c)
	})
	data, sources := loadSQLiteTUI(t, conf)
	defer closeSourceClients(sources)
	want := "TODO Custom task\nduration:: 25m"
	if data.NewTaskTemplate != want {
		t.Fatalf("data.NewTaskTemplate = %q, want %q", data.NewTaskTemplate, want)
	}
}
