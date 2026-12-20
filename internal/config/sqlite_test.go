package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/config"
)

func TestSQLiteOnlyMode(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/xdg-data")
	t.Setenv("HOME", "/home/tester")
	body := `
sqlite:
  sources:
    - name: local
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	cfg, err := config.Load(write(t, body))
	if err != nil {
		t.Fatalf("SQLite-only mode must not require logseq or keep: %v", err)
	}
	if len(cfg.SQLite.Sources) != 1 {
		t.Fatalf("SQLite sources = %+v, want 1", cfg.SQLite.Sources)
	}
	if got := cfg.SQLite.Sources[0].Path; got != "/xdg-data/lodo/tasks.db" {
		t.Fatalf("default path = %q, want /xdg-data/lodo/tasks.db", got)
	}
}

func TestSQLiteSourcePathsResolve(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/xdg-data")
	t.Setenv("HOME", "/home/tester")
	conf := write(t, `
sqlite:
  sources:
    - {name: default}
    - {name: tilde, path: "~/tasks.db"}
    - {name: relative, path: data/local.db}
    - {name: absolute, path: /tmp/abs.db, default_time_map: Deep Work}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`)
	cfg, err := config.Load(conf)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []string{
		"/xdg-data/lodo/tasks.db",
		"/home/tester/tasks.db",
		filepath.Join(filepath.Dir(conf), "data", "local.db"),
		"/tmp/abs.db",
	}
	for i, w := range want {
		if got := cfg.SQLite.Sources[i].Path; got != w {
			t.Fatalf("sources[%d].Path = %q, want %q", i, got, w)
		}
	}
}

func TestSQLiteDuplicatePathsRejected(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/xdg-data")
	body := `
sqlite:
  sources:
    - {name: one}
    - {name: two}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	_, err := config.Load(write(t, body))
	if err == nil {
		t.Fatal("duplicate resolved SQLite paths must error")
	}
	if !strings.Contains(err.Error(), "duplicates sqlite source") {
		t.Fatalf("error = %q, want duplicate-path explanation", err.Error())
	}
}

func TestSQLiteSourceValidation(t *testing.T) {
	base := `
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	tests := []struct {
		name   string
		body   string
		wantIn string
	}{
		{
			"missing name",
			`sqlite:
  sources:
    - {path: /tmp/a.db}
` + base,
			"sqlite.sources[0].name",
		},
		{
			"bad default map",
			`sqlite:
  sources:
    - {name: local, path: /tmp/a.db, default_time_map: " *** "}
` + base,
			"default_time_map",
		},
		{
			"clash with graph slug",
			`logseq:
  graphs:
    - {name: work, api_url: http://127.0.0.1:12315/api}
sqlite:
  sources:
    - {name: Work, path: /tmp/a.db}
` + base,
			"duplicate source name",
		},
		{
			"clash with keep slug",
			`keep:
  sources:
    - {name: personal, backend: keep-personal}
sqlite:
  sources:
    - {name: Personal, path: /tmp/a.db}
` + base,
			"duplicate source name",
		},
		{
			"duplicate sqlite slug",
			`sqlite:
  sources:
    - {name: Local, path: /tmp/a.db}
    - {name: local, path: /tmp/b.db}
` + base,
			"duplicate source name",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Load(write(t, tt.body))
			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			if !strings.Contains(err.Error(), tt.wantIn) {
				t.Fatalf("error = %q, want it to contain %q", err.Error(), tt.wantIn)
			}
		})
	}
}

func TestSQLiteSourceOrderAndDefault(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/xdg-data")
	body := `
logseq:
  graphs:
    - {name: work, api_url: http://127.0.0.1:12315/api}
keep:
  sources:
    - {name: personal, backend: keep-personal}
sqlite:
  sources:
    - {name: local, default_time_map: Deep Work}
    - {name: archive, path: archive.db}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	cfg, err := config.Load(write(t, body))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.SourceOrder("work"); got != 0 {
		t.Fatalf("SourceOrder(work) = %d, want 0", got)
	}
	if got := cfg.SourceOrder("personal"); got != 1 {
		t.Fatalf("SourceOrder(personal) = %d, want 1", got)
	}
	if got := cfg.SourceOrder("local"); got != 2 {
		t.Fatalf("SourceOrder(local) = %d, want 2", got)
	}
	if got := cfg.SourceOrder("ARCHIVE"); got != 3 {
		t.Fatalf("SourceOrder(ARCHIVE) = %d, want 3", got)
	}
	if got := cfg.SourceDefault("LOCAL"); got != "deep-work" {
		t.Fatalf("SourceDefault(LOCAL) = %q, want deep-work", got)
	}
	if got := cfg.SourceOrder("missing"); got != -1 {
		t.Fatalf("SourceOrder(missing) = %d, want -1", got)
	}
}

func TestDefaultSQLitePath(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/xdg-data")
	got, err := config.DefaultSQLitePath()
	if err != nil {
		t.Fatalf("DefaultSQLitePath: %v", err)
	}
	if got != "/xdg-data/lodo/tasks.db" {
		t.Fatalf("path = %q, want $XDG_DATA_HOME/lodo/tasks.db", got)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/tester")
	got, err = config.DefaultSQLitePath()
	if err != nil {
		t.Fatalf("DefaultSQLitePath fallback: %v", err)
	}
	if got != "/home/tester/.local/share/lodo/tasks.db" {
		t.Fatalf("path = %q, want ~/.local/share/lodo/tasks.db", got)
	}
}

func TestReadCredentialsOptionalMissingFile(t *testing.T) {
	for _, k := range []string{
		"LODO_LOGSEQ_TOKEN", "LODO_KEEP_TOKEN", "LODO_GOOGLE_CLIENT_ID",
		"LODO_GOOGLE_CLIENT_SECRET", "LODO_GOOGLE_REFRESH_TOKEN",
	} {
		t.Setenv(k, "")
	}
	missing := filepath.Join(t.TempDir(), "absent.json")
	c, err := config.ReadCredentialsOptional(missing)
	if err != nil {
		t.Fatalf("ReadCredentialsOptional missing file: %v", err)
	}
	if c.HasAnyLogseqToken() || c.HasAnyKeepToken() || c.Google != nil {
		t.Fatalf("credentials = %+v, want empty", c)
	}
	t.Setenv("LODO_LOGSEQ_TOKEN", "env-token")
	c, err = config.ReadCredentialsOptional(missing)
	if err != nil {
		t.Fatalf("ReadCredentialsOptional missing file with env: %v", err)
	}
	if c.Logseq.Token != "env-token" {
		t.Fatalf("token = %q, want env", c.Logseq.Token)
	}
}

func TestReadCredentialsOptionalStillChecksFile(t *testing.T) {
	dir := t.TempDir()
	loose := filepath.Join(dir, "loose.json")
	if err := os.WriteFile(loose, []byte(`{"logseq":{"token":"t"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReadCredentialsOptional(loose); err == nil || !strings.Contains(err.Error(), "0600") {
		t.Fatalf("loose permissions error = %v, want 0600 refusal", err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReadCredentialsOptional(bad); err == nil {
		t.Fatal("malformed credentials accepted")
	}
}
