package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/config"
)

const logseqTLSTail = `
scheduling:
  granularity: 15m
  window_days: 14
  timezone: Europe/London
calendar:
  provider: google
`

func writeLogseqTLSConfig(t *testing.T, dir, logseqYAML string) string {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	body := "logseq:\n" + logseqYAML + logseqTLSTail
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLogseqTLSLoopbackHTTPAndHTTPSAccepted(t *testing.T) {
	tests := []struct {
		name   string
		logseq string
	}{
		{"single ipv4 loopback", "  api_url: http://127.0.0.1:12315/api\n"},
		{"single localhost", "  api_url: http://localhost:12315/api\n"},
		{"single ipv6 loopback", "  api_url: http://[::1]:12315/api\n"},
		{"single https", "  api_url: https://logseq.example/api\n"},
		{"multi loopback", `  graphs:
    - {name: work, api_url: http://127.0.0.1:12315/api}
    - {name: family, api_url: http://localhost:12316/api}
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := config.Load(writeLogseqTLSConfig(t, t.TempDir(), tt.logseq)); err != nil {
				t.Fatalf("Load rejected valid Logseq endpoint: %v", err)
			}
		})
	}
}

func TestLogseqTLSRemotePlainHTTPRejected(t *testing.T) {
	tests := []struct {
		name   string
		logseq string
		field  string
	}{
		{"single", "  api_url: http://logseq.example/api\n", "logseq.api_url"},
		{"single uppercase scheme", "  api_url: HTTP://logseq.example/api\n", "logseq.api_url"},
		{"multi", `  graphs:
    - {name: work, api_url: http://logseq.example/api}
`, "logseq.graphs[0].api_url"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Load(writeLogseqTLSConfig(t, t.TempDir(), tt.logseq))
			if err == nil {
				t.Fatal("Load accepted remote plain HTTP")
			}
			msg := strings.ToLower(err.Error())
			if !strings.Contains(msg, strings.ToLower(tt.field)) || !strings.Contains(msg, "https") || !strings.Contains(msg, "loopback") {
				t.Fatalf("error = %q, want %s https/loopback refusal", err, tt.field)
			}
		})
	}
}

func TestLogseqTLSInsecureRejectedWithMigration(t *testing.T) {
	tests := []struct {
		name   string
		logseq string
	}{
		{"single", "  api_url: https://logseq.example/api\n  insecure: true\n"},
		{"multi", `  insecure: true
  graphs:
    - {name: work, api_url: https://logseq.example/api}
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Load(writeLogseqTLSConfig(t, t.TempDir(), tt.logseq))
			if err == nil {
				t.Fatal("Load accepted the removed logseq.insecure bypass")
			}
			for _, want := range []string{"logseq.insecure", "logseq.ca_file", "TLS verification"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want %q", err, want)
				}
			}
		})
	}
}

func TestLogseqTLSCAFilePathsResolvePerGraph(t *testing.T) {
	dir := t.TempDir()
	conf := writeLogseqTLSConfig(t, dir, `  ca_file: certs/global.pem
  graphs:
    - {name: work, api_url: https://work.example/api, ca_file: certs/work.pem}
    - {name: family, api_url: https://family.example/api}
`)
	cfg, err := config.Load(conf)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	global := filepath.Join(dir, "certs", "global.pem")
	work := filepath.Join(dir, "certs", "work.pem")
	if cfg.Logseq.CAFile != global {
		t.Fatalf("global ca_file = %q, want %q", cfg.Logseq.CAFile, global)
	}
	if cfg.Logseq.Graphs[0].CAFile != work {
		t.Fatalf("work ca_file = %q, want %q", cfg.Logseq.Graphs[0].CAFile, work)
	}
	if got := cfg.Logseq.CAFileForGraph("work"); got != work {
		t.Fatalf("CAFileForGraph(work) = %q, want %q", got, work)
	}
	if got := cfg.Logseq.CAFileForGraph("WORK"); got != work {
		t.Fatalf("CAFileForGraph(WORK) = %q, want per-graph override", got)
	}
	if got := cfg.Logseq.CAFileForGraph("family"); got != global {
		t.Fatalf("CAFileForGraph(family) = %q, want global fallback %q", got, global)
	}
	if got := cfg.Logseq.CAFileForGraph(""); got != global {
		t.Fatalf("CAFileForGraph(\"\") = %q, want global fallback %q", got, global)
	}
}

func TestLogseqTLSCAFileTildeExpands(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	cfg, err := config.Load(writeLogseqTLSConfig(t, t.TempDir(), "  ca_file: ~/certs/logseq-ca.pem\n  api_url: https://logseq.example/api\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, want := cfg.Logseq.CAFile, "/home/tester/certs/logseq-ca.pem"; got != want {
		t.Fatalf("ca_file = %q, want %q", got, want)
	}
}
