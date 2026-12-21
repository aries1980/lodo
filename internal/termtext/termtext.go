// Package termtext keeps untrusted backend text safe for human terminal
// output while leaving authored Markdown, Unicode, and stored values intact.
package termtext

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Line escapes every control character in s, including line breaks and tabs,
// so the result always occupies one terminal line.
func Line(s string) string {
	return escape(s, false)
}

// Multiline escapes every control character except '\n' in s, preserving
// authored line breaks while keeping carriage returns, tabs, escape
// sequences, and other controls visible.
func Multiline(s string) string {
	return escape(s, true)
}

func escape(s string, preserveNewlines bool) string {
	clean := true
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			clean = false
			break
		}
		if (r != '\n' || !preserveNewlines) && escapeRune(r) != "" {
			clean = false
			break
		}
		i += size
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, `\x%02x`, s[i])
			i++
			continue
		}
		if r == '\n' && preserveNewlines {
			b.WriteByte('\n')
			i += size
			continue
		}
		if escaped := escapeRune(r); escaped != "" {
			b.WriteString(escaped)
			i += size
			continue
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

func escapeRune(r rune) string {
	switch r {
	case '\n':
		return `\n`
	case '\r':
		return `\r`
	case '\t':
		return `\t`
	}
	if r < 0x20 || r == 0x7f {
		return fmt.Sprintf(`\x%02x`, r)
	}
	if r >= 0x80 && r <= 0x9f {
		return fmt.Sprintf(`\u%04x`, r)
	}
	return ""
}
