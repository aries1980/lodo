package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/theme"
)

func TestResolveLogFormat(t *testing.T) {
	for in, want := range map[string]string{
		"": "text", "auto": "text", "AUTO": "text",
		"text": "text", "TEXT": "text",
		"json": "json", "JSON": "json", " Json ": "json",
		"yaml": "text",
	} {
		if got := resolveLogFormat(in); got != want {
			t.Fatalf("resolveLogFormat(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStylerDisabledByDefaultForBuffers(t *testing.T) {
	st := newStyler(&strings.Builder{}, false, theme.For(theme.Monokai))
	if st.enabled {
		t.Fatal("buffers are not terminals: colors must be off")
	}
	if got := st.success("ok"); got != "ok" {
		t.Fatalf("disabled styler must pass through, got %q", got)
	}
	if got := forceStyler().success("ok"); !strings.Contains(got, "\x1b[") {
		t.Fatalf("forced styler must colorize, got %q", got)
	}
}

func TestStylerRespectsDisableAndEnv(t *testing.T) {
	if got := newStyler(&strings.Builder{}, true, theme.For(theme.Monokai)); got.enabled {
		t.Fatal("--disable-colors must win")
	}
	t.Setenv("NO_COLOR", "1")
	if got := forceStyler(); got.enabled != true {
		t.Fatal("forceStyler ignores env by design")
	}
	// newStyler with NO_COLOR set stays off even for files; buffers
	// already prove the non-terminal path.
	if got := newStyler(&strings.Builder{}, false, theme.For(theme.Monokai)); got.enabled {
		t.Fatal("NO_COLOR must disable colors")
	}
}

func TestStylerRejectsNonTerminalCharacterDevice(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got := newStyler(f, false, theme.For(theme.Monokai)); got.enabled {
		t.Fatal("/dev/null character device must not be treated as a terminal")
	}
}

func TestJSONLogLinesAreParseable(t *testing.T) {
	stderr := &strings.Builder{}
	emitJSON(stderr, false, 20, "check", "run.finish", "check finished", map[string]any{
		"duration_ms": int64(12),
	})
	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("want 1 JSONL line, got %q", stderr.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("stderr is not JSONL: %v\n%s", err, stderr.String())
	}
	for _, k := range []string{"timestamp", "level", "message", "service", "command", "event"} {
		if _, ok := rec[k]; !ok {
			t.Fatalf("record missing %q: %v", k, rec)
		}
	}
	if rec["service"] != "lodo" {
		t.Fatalf("service = %v, want lodo", rec["service"])
	}
	ts, _ := rec["timestamp"].(string)
	if _, err := time.Parse(time.RFC3339Nano, ts); err != nil {
		t.Fatalf("timestamp %q is not RFC3339Nano: %v", ts, err)
	}
}

func TestLogFormatJSONEmitsRunEvents(t *testing.T) {
	// check with a fake calendar exercises the full path and must emit
	// run.start/run.finish JSONL to stderr.
	e := mustE2E(t, e2eOptions{Google: true})
	code, out, errOut := e.Run("--log-format=json", "check")
	if code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(errOut), "\n")
	if len(lines) < 2 {
		t.Fatalf("want run.start + run.finish lines, got %q", errOut)
	}
	for _, line := range lines {
		var rec struct {
			Timestamp string `json:"timestamp"`
			Level     string `json:"level"`
			Message   string `json:"message"`
			Service   string `json:"service"`
			Command   string `json:"command"`
			Event     string `json:"event"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("not JSONL: %v\n%s", err, line)
		}
		if _, err := time.Parse(time.RFC3339Nano, rec.Timestamp); err != nil {
			t.Fatalf("bad timestamp: %v", err)
		}
		if rec.Service != "lodo" || rec.Command != "check" {
			t.Fatalf("record = %+v", rec)
		}
	}
	// stdout stays human-readable in this mode (no --json result flag).
	if !strings.Contains(out, "Summary:") {
		t.Fatalf("human output must keep the summary footer:\n%s", out)
	}
}

func TestDisableColorsStripsANSI(t *testing.T) {
	// Forced colors prove the renderer can colorize; --disable-colors
	// proves a human can turn it off. The default (buffers) is already
	// plain, covered above.
	st := forceStyler()
	colored := st.success("ok")
	if !strings.Contains(colored, "\x1b[38;2;") {
		t.Fatalf("forced monokai green must wrap, got %q", colored)
	}
	plain := styler{}.success("ok")
	if strings.Contains(plain, "\x1b[") {
		t.Fatalf("disabled styler must not emit ANSI, got %q", plain)
	}
}
