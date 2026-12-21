package parse

import (
	"slices"
	"testing"
)

func TestMarkerFromContentRequiresFirstLine(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "first line", content: "TODO Write the note\nduration:: 30m", want: "TODO"},
		{name: "lowercase", content: "doing Write the note", want: "DOING"},
		{name: "after property line", content: "duration:: 30m\nTODO Write the note", want: ""},
		{name: "after blank line", content: "\nTODO Write the note\nduration:: 30m", want: ""},
		{name: "property named todo", content: "todo:: value\nTODO Write", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MarkerFromContent(tt.content); got != tt.want {
				t.Fatalf("MarkerFromContent(%q) = %q, want %q", tt.content, got, tt.want)
			}
		})
	}
}

func TestPropsFromContentFirstOccurrenceWins(t *testing.T) {
	content := "TODO Write\nDuration:: 30m\nduration:: 45m\ncustom:: first\ncustom:: second"
	props := PropsFromContent(content)
	if props["Duration"] != "30m" {
		t.Fatalf("Duration = %v, want first value 30m", props["Duration"])
	}
	if props["duration"] != "45m" {
		t.Fatalf("duration = %v, want separate normalized key 45m", props["duration"])
	}
	if props["custom"] != "first" {
		t.Fatalf("custom = %v, want first occurrence", props["custom"])
	}
}

func TestDuplicateSchedulingProps(t *testing.T) {
	content := "TODO Write\nDuration:: 30m\nduration:: 45m\n" +
		"time-map:: deep-work\ntimeMap:: weekends\n" +
		"custom:: one\ncustom:: two"
	got := DuplicateSchedulingProps(content)
	want := []string{"duration", "time-map"}
	if !slices.Equal(got, want) {
		t.Fatalf("DuplicateSchedulingProps = %v, want %v", got, want)
	}
}

func TestCanonicalPropKey(t *testing.T) {
	tests := map[string]string{
		"duration":                               "duration",
		"Duration":                               "duration",
		"timeMap":                                "time-map",
		":plugin.property._test_plugin/duration": "duration",
		":logseq.property/planStart":             "plan-start",
		"  customKey  ":                          "custom-key",
	}
	for in, want := range tests {
		if got := CanonicalPropKey(in); got != want {
			t.Fatalf("CanonicalPropKey(%q) = %q, want %q", in, got, want)
		}
	}
}
