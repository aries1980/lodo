package parse

import (
	"strconv"
	"strings"
)

// MarkerFromContent reads a TODO/DOING/DONE/CANCELLED prefix from the first
// content line, for backends that store the marker in raw markdown.
func MarkerFromContent(content string) string {
	first, _, _ := strings.Cut(content, "\n")
	first = strings.TrimSpace(first)
	for _, m := range []string{"TODO", "DOING", "DONE", "CANCELLED"} {
		if len(first) > len(m) && strings.EqualFold(first[:len(m)], m) {
			rest := first[len(m):]
			if rest == "" || rest[0] == ' ' || rest[0] == '\t' {
				return m
			}
		}
		if strings.EqualFold(first, m) {
			return m
		}
	}
	return ""
}

// NormalizePropKey strips a leading colon and any namespace prefix,
// returning the base property name (duration, status, default).
func NormalizePropKey(k string) string {
	k = strings.TrimSpace(k)
	k = strings.TrimLeft(k, ":")
	if i := strings.LastIndex(k, "/"); i >= 0 {
		k = k[i+1:]
	}
	return strings.TrimSpace(k)
}

// CutPropLine splits one property line, mirroring the resolver's rule: a
// short key, "::", then whitespace or end of line. Logbook lines (leading
// colon) and refs with quotes/parens stay content.
func CutPropLine(line string) (string, string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	idx := strings.Index(trimmed, "::")
	if idx <= 0 || idx > 64 {
		return "", "", false
	}
	key := strings.TrimSpace(trimmed[:idx])
	after := trimmed[idx+2:]
	if key == "" || strings.ContainsAny(key, ":\"'()") {
		return "", "", false
	}
	if after != "" && after[0] != ' ' && after[0] != '\t' {
		return "", "", false
	}
	return key, strings.TrimSpace(after), true
}

// IsPropLine reports whether one raw content line is a property line.
func IsPropLine(line string) bool {
	_, _, ok := CutPropLine(line)
	return ok
}

// PropsFromContent parses inline property lines (key:: value) out of raw
// block content. Keys are normalized and the first occurrence wins.
func PropsFromContent(content string) map[string]any {
	var out map[string]any
	for line := range strings.SplitSeq(content, "\n") {
		key, value, ok := CutPropLine(line)
		if !ok {
			continue
		}
		key = NormalizePropKey(key)
		if key == "" {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		if _, dup := out[key]; !dup {
			out[key] = value
		}
	}
	return out
}

// PropValueText renders a scalar property value as the graph's text form:
// strings verbatim, booleans as words, numbers without trailing zeros.
func PropValueText(v any) (string, bool) {
	switch t := v.(type) {
	case nil:
		return "", false
	case string:
		return t, true
	case bool:
		return strconv.FormatBool(t), true
	case int:
		return strconv.FormatInt(int64(t), 10), true
	case int8:
		return strconv.FormatInt(int64(t), 10), true
	case int16:
		return strconv.FormatInt(int64(t), 10), true
	case int32:
		return strconv.FormatInt(int64(t), 10), true
	case int64:
		return strconv.FormatInt(t, 10), true
	case uint:
		return strconv.FormatUint(uint64(t), 10), true
	case uint8:
		return strconv.FormatUint(uint64(t), 10), true
	case uint16:
		return strconv.FormatUint(uint64(t), 10), true
	case uint32:
		return strconv.FormatUint(uint64(t), 10), true
	case uint64:
		return strconv.FormatUint(t, 10), true
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32), true
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10), true
		}
		return strconv.FormatFloat(t, 'f', -1, 64), true
	default:
		return "", false
	}
}

// SetPropLine returns content with one key:: value line added or replaced.
// Unsupported values and empty keys leave content unchanged.
func SetPropLine(content, key string, value any) string {
	v, ok := PropValueText(value)
	if !ok || strings.TrimSpace(key) == "" {
		return content
	}
	return SetPropLineText(content, key, v)
}

// SetPropLineText is SetPropLine with an already-rendered text value.
func SetPropLineText(content, key, value string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return content
	}
	want := key + ":: " + value
	if content == "" {
		return want
	}
	lines := strings.Split(content, "\n")
	trailing := len(lines) > 1 && lines[len(lines)-1] == ""
	if trailing {
		lines = lines[:len(lines)-1]
	}
	out := make([]string, 0, len(lines)+1)
	replaced := false
	for _, line := range lines {
		if k, _, ok := CutPropLine(line); ok {
			if NormalizePropKey(k) == NormalizePropKey(key) && !replaced {
				out = append(out, want)
				replaced = true
				continue
			}
		}
		out = append(out, line)
	}
	if !replaced {
		out = append(out, want)
	}
	if trailing {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}
