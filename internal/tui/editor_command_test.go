package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSplitEditorCommand(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    []string
		wantErr bool
	}{
		{name: "simple flags", command: "code --wait", want: []string{"code", "--wait"}},
		{name: "single quotes", command: "code --title 'my note'", want: []string{"code", "--title", "my note"}},
		{name: "double quotes", command: `code --title "my note"`, want: []string{"code", "--title", "my note"}},
		{name: "escaped space", command: `code --title my\ note`, want: []string{"code", "--title", "my note"}},
		{name: "escaped characters", command: `code --arg "a\"b\\c"`, want: []string{"code", "--arg", `a"b\c`}},
		{name: "empty quoted argument", command: `code ""`, want: []string{"code", ""}},
		{name: "shell metacharacters literal", command: `code --arg '$(rm -rf /)' ; | &`, want: []string{"code", "--arg", "$(rm -rf /)", ";", "|", "&"}},
		{name: "whitespace only", command: " \t\n ", want: nil},
		{name: "empty", command: "", want: nil},
		{name: "unterminated single quote", command: "code 'x", wantErr: true},
		{name: "unterminated double quote", command: `code "x`, wantErr: true},
		{name: "trailing escape", command: `code x\`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := splitEditorCommand(tt.command)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("splitEditorCommand(%q) = %#v, want error", tt.command, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("splitEditorCommand(%q) error = %v", tt.command, err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("splitEditorCommand(%q) = %#v, want %#v", tt.command, got, tt.want)
			}
		})
	}
}

func TestEditorCommandFallbacksAndEmptyEditor(t *testing.T) {
	path := "/tmp/draft.md"
	for _, editor := range []string{"", "   ", "\t\n", "''"} {
		cmd, err := editorCommand(editor, path)
		if err != nil {
			t.Fatalf("editorCommand(%q) error = %v", editor, err)
		}
		if !slices.Equal(cmd.Args, []string{"vi", path}) {
			t.Fatalf("editorCommand(%q) args = %#v, want vi", editor, cmd.Args)
		}
	}
	cmd, err := editorCommand("code --wait '/my path'", path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"code", "--wait", "/my path", path}) {
		t.Fatalf("editorCommand args = %#v", cmd.Args)
	}
	if _, err := editorCommand("code 'broken", path); err == nil {
		t.Fatal("editorCommand accepted unterminated quote")
	}
}

func TestConfiguredEditor(t *testing.T) {
	tests := []struct {
		name, visual, editor, want string
	}{
		{name: "visual wins", visual: "code --wait", editor: "vim", want: "code --wait"},
		{name: "blank visual falls back to editor", visual: " \t", editor: "nvim -u NONE", want: "nvim -u NONE"},
		{name: "editor when visual unset", visual: "", editor: "hx", want: "hx"},
		{name: "fallback vi", visual: "  ", editor: " \t", want: "vi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("VISUAL", tt.visual)
			t.Setenv("EDITOR", tt.editor)
			if got := configuredEditor(); got != tt.want {
				t.Fatalf("configuredEditor() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEditorHelperProcess(t *testing.T) {
	out := os.Getenv("LODO_EDITOR_HELPER_OUTPUT")
	if out == "" {
		return
	}
	data, err := json.Marshal(os.Args)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, data, 0o600); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func TestEditorCommandExecutesDirectlyWithFlagsAndMetacharacters(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	outPath := filepath.Join(dir, "argv.json")
	pwnPath := filepath.Join(dir, "pwned")
	target := filepath.Join(dir, "draft with spaces.md")
	meta := "$(touch " + pwnPath + ")"
	editor := fmt.Sprintf(`%q -test.run=^TestEditorHelperProcess$ -- --wait 'semi;colon' %q %q escaped\ space`,
		exe, meta, "$(echo hi)")
	cmd, err := editorCommand(editor, target)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "LODO_EDITOR_HELPER_OUTPUT="+outPath)
	if err := cmd.Run(); err != nil {
		t.Fatalf("run editor helper: %v (args %v)", err, cmd.Args)
	}
	if _, err := os.Stat(pwnPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shell metacharacter executed: stat err = %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var argv []string
	if err := json.Unmarshal(raw, &argv); err != nil {
		t.Fatal(err)
	}
	if len(argv) == 0 || argv[len(argv)-1] != target {
		t.Fatalf("editor argv = %#v, want temp path last %q", argv, target)
	}
	joined := strings.Join(argv, "\n")
	for _, want := range []string{"--wait", "semi;colon", "$(echo hi)", meta, "escaped space"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("editor argv missing literal %q: %#v", want, argv)
		}
	}
}

func TestEditorCmdForParseErrorReturnsFailedCommand(t *testing.T) {
	t.Setenv("VISUAL", "code 'unterminated")
	t.Setenv("EDITOR", "")
	path, cmd := editorCmdFor(editorRequest{id: "task-1"})
	if path == "" || cmd == nil {
		t.Fatalf("editorCmdFor = (%q, %v), want path and failed command", path, cmd != nil)
	}
	defer func() { _ = os.Remove(path) }()
	msg, ok := cmd().(editorFinishedMsg)
	if !ok || msg.err == nil || msg.path != path {
		t.Fatalf("editor command result = %#v, want parse failure for %q", cmd(), path)
	}
}
