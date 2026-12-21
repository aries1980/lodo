package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/theme"
)

func withProgramIO(t *testing.T, opts ...tea.ProgramOption) {
	t.Helper()
	old := newProgram
	newProgram = func(m tea.Model, options ...tea.ProgramOption) *tea.Program {
		all := append([]tea.ProgramOption{}, options...)
		all = append(all, opts...)
		return tea.NewProgram(m, all...)
	}
	t.Cleanup(func() { newProgram = old })
}

func writeTestEditorScript(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "editor.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitForCondition(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func lodoTempFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "lodo-") && strings.HasSuffix(name, ".md") {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out
}

func runProgramAsync(t *testing.T, ctx context.Context, data Data) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		done <- RunProgram(ctx, data, nil, theme.For(theme.Concrete))
	}()
	return done
}

func waitProgram(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("RunProgram did not finish")
		return nil
	}
}

func programTestOptions(input io.Reader) []tea.ProgramOption {
	return []tea.ProgramOption{
		tea.WithInput(input),
		tea.WithOutput(io.Discard),
		tea.WithoutRenderer(),
		tea.WithoutSignalHandler(),
		tea.WithWindowSize(80, 24),
	}
}

func TestRunProgramNormalQuitLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	withProgramIO(t, programTestOptions(bytes.NewBufferString("q"))...)

	err := RunProgram(context.Background(), editOriginTestData(), nil, theme.For(theme.Concrete))
	if err != nil {
		t.Fatalf("RunProgram: %v", err)
	}
	if files := lodoTempFiles(t, dir); len(files) != 0 {
		t.Fatalf("temp files left after normal quit: %v", files)
	}
}

func TestRunProgramEditorSessionTempFileCleanup(t *testing.T) {
	tests := []struct {
		name     string
		exitCode string
	}{
		{name: "unchanged editor exit", exitCode: "0"},
		{name: "editor failure", exitCode: "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			marker := filepath.Join(dir, "editor-started")
			script := writeTestEditorScript(t, dir,
				fmt.Sprintf("touch %q\nexit %s", marker, tt.exitCode))
			t.Setenv("VISUAL", script)
			t.Setenv("EDITOR", "")

			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = reader.Close()
				_ = writer.Close()
			})
			withProgramIO(t, programTestOptions(reader)...)
			done := runProgramAsync(t, context.Background(), editOriginTestData())
			if _, err := writer.WriteString("e"); err != nil {
				t.Fatalf("write edit key: %v", err)
			}
			waitForCondition(t, 5*time.Second, "editor process to start", func() bool {
				_, err := os.Stat(marker)
				return err == nil
			})
			waitForCondition(t, 5*time.Second, "editor temp file cleanup", func() bool {
				return len(lodoTempFiles(t, dir)) == 0
			})
			if _, err := writer.WriteString("q"); err != nil {
				t.Fatalf("write quit key: %v", err)
			}
			if err := waitProgram(t, done); err != nil {
				t.Fatalf("RunProgram: %v", err)
			}
			if files := lodoTempFiles(t, dir); len(files) != 0 {
				t.Fatalf("temp files left after editor session: %v", files)
			}
		})
	}
}

func TestRunProgramCancelledWhileEditorPendingRemovesTempFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	marker := filepath.Join(dir, "editor-started")
	release := filepath.Join(dir, "editor-release")
	script := writeTestEditorScript(t, dir,
		fmt.Sprintf("touch %q\nwhile [ ! -e %q ]; do sleep 0.01; done\nexit 0", marker, release))
	t.Setenv("VISUAL", script)
	t.Setenv("EDITOR", "")

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})
	withProgramIO(t, programTestOptions(reader)...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runProgramAsync(t, ctx, editOriginTestData())
	if _, err := writer.WriteString("e"); err != nil {
		t.Fatalf("write edit key: %v", err)
	}
	waitForCondition(t, 5*time.Second, "editor process and pending temp file", func() bool {
		_, markerErr := os.Stat(marker)
		return markerErr == nil && len(lodoTempFiles(t, dir)) > 0
	})

	cancel()
	if err := os.WriteFile(release, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	runErr := waitProgram(t, done)
	if runErr == nil {
		t.Fatal("RunProgram returned nil after context cancellation")
	}
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("RunProgram err = %v, want context cancellation", runErr)
	}
	if files := lodoTempFiles(t, dir); len(files) != 0 {
		t.Fatalf("temp files left after cancelled RunProgram: %v", files)
	}
}
