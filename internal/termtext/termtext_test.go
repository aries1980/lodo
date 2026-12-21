package termtext

import (
	"strings"
	"testing"
	"unicode"
)

func TestLineEscapesControlsAndPreservesText(t *testing.T) {
	input := "**bold** `code` café 🚀\t\r\n\x1b[2J\x7f\x00\u0085\u009b"
	want := `**bold** ` + "`code`" + ` café 🚀\t\r\n\x1b[2J\x7f\x00\u0085\u009b`
	if got := Line(input); got != want {
		t.Fatalf("Line() = %q, want %q", got, want)
	}
	for _, r := range Line(input) {
		if unicode.IsControl(r) {
			t.Fatalf("Line() left raw control %U", r)
		}
	}
	if got := Line(Line(input)); got != Line(input) {
		t.Fatalf("Line() is not idempotent: %q", got)
	}
	if got := Line("plain café 🚀 **markdown**"); got != "plain café 🚀 **markdown**" {
		t.Fatalf("Line() changed clean text: %q", got)
	}
}

func TestMultilineKeepsAuthoredNewlinesAndEscapesOtherControls(t *testing.T) {
	input := "TODO **bold** café 🚀\t\r\n\x1b[2Jline\n\nlast\u009b"
	got := Multiline(input)
	if strings.Count(got, "\n") != 3 {
		t.Fatalf("Multiline() changed authored line count: %q", got)
	}
	want := "TODO **bold** café 🚀\\t\\r\n\\x1b[2Jline\n\nlast\\u009b"
	if got != want {
		t.Fatalf("Multiline() = %q, want %q", got, want)
	}
	for _, r := range got {
		if r != '\n' && unicode.IsControl(r) {
			t.Fatalf("Multiline() left raw control %U: %q", r, got)
		}
	}
}

func TestEscapeInvalidUTF8(t *testing.T) {
	if got := Line("ok\x9bbad\xff"); got != `ok\x9bbad\xff` {
		t.Fatalf("Line() = %q, want invalid bytes escaped", got)
	}
}
