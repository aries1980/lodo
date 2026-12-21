package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/theme"
)

func TestBareLodoShowsHelpWhenNonTTY(t *testing.T) {
	old := ttyCheck
	ttyCheck = func() bool { return false }
	t.Cleanup(func() { ttyCheck = old })
	stdout, stderr := &strings.Builder{}, &strings.Builder{}
	code := Run([]string{}, stdout, stderr)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 for help, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Schedule Logseq tasks") {
		t.Fatalf("help missing short:\n%s", stdout.String())
	}
}

func TestBareLodoJSONShowsHelpNotTUI(t *testing.T) {
	old := ttyCheck
	ttyCheck = func() bool { return true }
	t.Cleanup(func() { ttyCheck = old })
	stdout, stderr := &strings.Builder{}, &strings.Builder{}
	code := Run([]string{"--json"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 for help, stderr %q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Tasks") && strings.Contains(stdout.String(), "Duration") {
		t.Fatalf("TUI table must not render for --json:\n%s", stdout.String())
	}
}

func TestIsTTYRejectsNonTerminalFiles(t *testing.T) {
	if isTTY(nil) {
		t.Fatal("nil file treated as TTY")
	}
	file, err := os.Create(filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if isTTY(file) {
		t.Fatal("regular file treated as TTY")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()
	if isTTY(reader) || isTTY(writer) {
		t.Fatal("pipe treated as TTY")
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()
	if isTTY(devNull) {
		t.Fatal("/dev/null character device treated as TTY")
	}
}

func TestTUIThemeHonorsColorDisablePolicy(t *testing.T) {
	old := ttyCheck
	ttyCheck = func() bool { return true }
	t.Cleanup(func() { ttyCheck = old })
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")

	th := theme.For(theme.Monokai)
	if got := tuiTheme(false, th); got.Concrete || got.Name != th.Name {
		t.Fatalf("TTY theme = %+v, want %q", got, th.Name)
	}
	plain := theme.For(theme.Concrete)
	if got := tuiTheme(false, plain); !got.Concrete || got.Name != theme.Concrete {
		t.Fatalf("concrete TUI theme changed: %+v", got)
	}
	if got := tuiTheme(true, th); !got.Concrete || got.Palette != (theme.Palette{}) || got.Bold != "" || got.Red != "" {
		t.Fatalf("--disable-colors theme = %+v, want plain concrete", got)
	}
	t.Setenv("NO_COLOR", "1")
	if got := tuiTheme(false, th); !got.Concrete || got.Palette != (theme.Palette{}) {
		t.Fatalf("NO_COLOR theme = %+v, want plain concrete", got)
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if got := tuiTheme(false, th); !got.Concrete {
		t.Fatalf("TERM=dumb theme = %+v, want concrete", got)
	}
	t.Setenv("TERM", "xterm-256color")
	ttyCheck = func() bool { return false }
	if got := tuiTheme(false, th); !got.Concrete {
		t.Fatalf("non-TTY theme = %+v, want concrete", got)
	}
}

func TestBareLodoTTYRoutesToTUIBeforeHang(t *testing.T) {
	old := ttyCheck
	ttyCheck = func() bool { return true }
	t.Cleanup(func() { ttyCheck = old })
	stdout, stderr := &strings.Builder{}, &strings.Builder{}
	code := Run([]string{"--config", "/nonexistent/lodo-config.yaml"}, stdout, stderr)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 for missing config via TUI path", code)
	}
	if !strings.Contains(stderr.String(), "config file") {
		t.Fatalf("stderr must name the config: %q", stderr.String())
	}
}
