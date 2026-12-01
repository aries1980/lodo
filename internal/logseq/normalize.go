package logseq

import (
	"strconv"
	"strings"
)

// pageDTO is the tolerant wire shape for pages: file graphs answer with
// name/originalName, DB graphs with title. Unknown fields decode and are
// ignored.
type pageDTO struct {
	Name         string         `json:"name"`
	OriginalName string         `json:"originalName"`
	Title        string         `json:"title"`
	UUID         string         `json:"uuid"`
	Properties   map[string]any `json:"properties"`
}

// blockDTO is the tolerant wire shape for blocks: file graphs answer with
// content/marker, DB graphs with title plus a Status property. Property
// keys may be plain (duration) or namespaced
// (:plugin.property._test_plugin/duration, :logseq.property/status).
type blockDTO struct {
	UUID      string         `json:"uuid"`
	Content   *string        `json:"content"`
	Title     *string        `json:"title"`
	Marker    *string        `json:"marker"`
	Props     map[string]any `json:"properties"`
	PropsText map[string]any `json:"propertiesTextValues"`
	Children  []*blockDTO    `json:"children"`
}

func pageResponseFlavour(d *pageDTO) string {
	hasFileShape := strings.TrimSpace(d.Name) != "" || strings.TrimSpace(d.OriginalName) != ""
	hasDBShape := strings.TrimSpace(d.Title) != ""
	if hasFileShape == hasDBShape {
		return FlavourAuto
	}
	if hasDBShape {
		return FlavourDB
	}
	return FlavourFile
}

func blockResponseFlavour(d *blockDTO) string {
	hasFileShape := d.Content != nil || d.Marker != nil
	hasDBShape := d.Title != nil || hasStatusProperty(d.Props) || hasStatusProperty(d.PropsText)
	if hasFileShape == hasDBShape {
		return FlavourAuto
	}
	if hasDBShape {
		return FlavourDB
	}
	return FlavourFile
}

func hasStatusProperty(props map[string]any) bool {
	for key := range props {
		if strings.EqualFold(normalizePropKey(key), "status") {
			return true
		}
	}
	return false
}

// normalizePage maps a DTO to the canonical Page: the first non-empty of
// name/originalName/title wins, preserving the file adapter's behaviour
// (name first) while accepting DB rows that only carry a title.
func normalizePage(d *pageDTO) *Page {
	if d == nil {
		return nil
	}
	name := firstNonEmpty(strings.TrimSpace(d.Name), strings.TrimSpace(d.OriginalName), strings.TrimSpace(d.Title))
	if name == "" && len(d.Properties) == 0 && strings.TrimSpace(d.UUID) == "" {
		return nil
	}
	var props map[string]any
	if len(d.Properties) > 0 {
		props = normalizeProps(d.Properties)
	}
	return &Page{Name: name, UUID: strings.TrimSpace(d.UUID), Properties: props}
}

// maxNormalizeDepth bounds recursion on Logseq payloads. JSON cannot be
// cyclic, but a deeply nested payload (or a hand-built DTO in tests) would
// otherwise recurse until the stack gives out. Past the cap the value is
// kept as-is so the resolver reports it instead of crashing.
const maxNormalizeDepth = 64

// normalizeBlock maps a DTO to the canonical Block, synthesizing Marker
// from the Status property or the content prefix when the flavour omits
// the marker field, and backfilling Properties from inline property lines
// so a full-block save round-trips on either flavour. Properties and
// PropsText stay separate (the resolver merges them); content lines only
// fill keys neither map already carries.
func normalizeBlock(d *blockDTO) *Block {
	return normalizeBlockAt(d, 0)
}

func normalizeBlockAt(d *blockDTO, depth int) *Block {
	if d == nil {
		return nil
	}
	content := ""
	if d.Content != nil && *d.Content != "" {
		content = *d.Content
	} else if d.Title != nil {
		content = *d.Title
	}
	marker := ""
	if d.Marker != nil {
		marker = strings.TrimSpace(*d.Marker)
	}
	props := normalizeProps(d.Props)
	propsText := normalizeProps(d.PropsText)
	if len(props) == 0 {
		props = nil
	}
	if len(propsText) == 0 {
		propsText = nil
	}
	seen := make(map[string]struct{}, len(props)+len(propsText))
	for k := range props {
		seen[lcKey(k)] = struct{}{}
	}
	for k := range propsText {
		seen[lcKey(k)] = struct{}{}
	}
	for k, v := range propsFromContent(content) {
		if _, ok := seen[lcKey(k)]; !ok {
			if props == nil {
				props = map[string]any{}
			}
			props[k] = v
			seen[lcKey(k)] = struct{}{}
		}
	}
	if marker == "" {
		var status any
		for k, v := range props {
			if lcKey(k) == "status" {
				status = v
				break
			}
		}
		marker = markerFromStatus(status)
	}
	if marker == "" {
		marker = markerFromContentPrefix(content)
	}
	// Status carried the marker; it is not a Lodo property and must not
	// surface as unknown-property. Priority/deadline/scheduled stay: they
	// are known keys the resolver reads.
	for k := range props {
		if lcKey(k) == "status" {
			delete(props, k)
		}
	}
	var children []*Block
	if depth < maxNormalizeDepth {
		for _, c := range d.Children {
			if b := normalizeBlockAt(c, depth+1); b != nil {
				children = append(children, b)
			}
		}
	}
	out := &Block{
		UUID:       strings.TrimSpace(d.UUID),
		Content:    content,
		Marker:     marker,
		Properties: props,
		PropsText:  propsText,
		Children:   children,
	}
	return canonBlock(out)
}

// canonBlock unifies absent values: empty property maps and empty child
// lists become nil so {} and [] rows decode to the same shape a null row
// does.
func canonBlock(b *Block) *Block {
	if b == nil {
		return nil
	}
	if len(b.Properties) == 0 {
		b.Properties = nil
	}
	if len(b.PropsText) == 0 {
		b.PropsText = nil
	}
	if len(b.Children) == 0 {
		b.Children = nil
	}
	return b
}

// normalizeProps strips API namespaces from keys (:plugin.property.*/,
// / :logseq.property/*) so file and DB graphs resolve identically.
func normalizeProps(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		base := normalizePropKey(k)
		if base == "" {
			continue
		}
		out[base] = normalizePropValue(v)
	}
	return out
}

// normalizePropKey strips a leading colon and any namespace prefix,
// returning the base property name (duration, status, default).
func normalizePropKey(k string) string {
	k = strings.TrimSpace(k)
	k = strings.TrimLeft(k, ":")
	if i := strings.LastIndex(k, "/"); i >= 0 {
		k = k[i+1:]
	}
	return strings.TrimSpace(k)
}

// lcKey is the case-insensitive map key for merge checks.
func lcKey(k string) string {
	return strings.ToLower(strings.TrimSpace(k))
}

// normalizePropValue unwraps node references to their display text:
// {title: "X"} or {name: "x"} wins, {value: scalar} unwraps, arrays map
// elementwise. Anything else passes through for the resolver to report.
// Depth-capped: past maxNormalizeDepth the value passes through untouched
// rather than recursing into attacker- or corruption-shaped nesting.
func normalizePropValue(v any) any {
	return normalizePropValueAt(v, 0)
}

func normalizePropValueAt(v any, depth int) any {
	if depth >= maxNormalizeDepth {
		return v
	}
	switch t := v.(type) {
	case map[string]any:
		if s, ok := t["title"].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
		if s, ok := t["name"].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
		if inner, ok := t["value"]; ok {
			return normalizePropValueAt(inner, depth+1)
		}
		out := make(map[string]any, len(t))
		for k, v := range t {
			out[normalizePropKey(k)] = normalizePropValueAt(v, depth+1)
		}
		return out
	case []any:
		out := make([]any, 0, len(t))
		for _, item := range t {
			out = append(out, normalizePropValueAt(item, depth+1))
		}
		return out
	default:
		return v
	}
}

// markerFromStatus maps a DB Status property to a file-graph marker.
// Unknown statuses mean "not a task" (empty), never a guess.
func markerFromStatus(v any) string {
	s := propTextValue(v)
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "todo":
		return "TODO"
	case "doing":
		return "DOING"
	case "done":
		return "DONE"
	case "cancelled", "canceled":
		return "CANCELLED"
	default:
		return ""
	}
}

// statusFromMarker maps a file-graph marker to the DB Status value.
func statusFromMarker(marker string) string {
	switch strings.ToUpper(strings.TrimSpace(marker)) {
	case "TODO":
		return "Todo"
	case "DOING":
		return "Doing"
	case "DONE":
		return "Done"
	case "CANCELLED":
		return "Cancelled"
	default:
		return ""
	}
}

// markerFromContentPrefix reads a TODO/DOING/DONE/CANCELLED prefix from
// the first content line, for flavours that omit the marker field.
func markerFromContentPrefix(content string) string {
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

// propTextValue renders scalars and single-key node wrappers as text.
func propTextValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case map[string]any:
		return propTextValue(normalizePropValue(v))
	default:
		return ""
	}
}

// propsFromContent parses inline property lines (key:: value) out of raw
// block content, so DB titles that store properties inline still resolve.
// Explicit property maps win; this only backfills missing keys.
func propsFromContent(content string) map[string]any {
	var out map[string]any
	for line := range strings.SplitSeq(content, "\n") {
		key, value, ok := cutPropLine(line)
		if !ok {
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

// cutPropLine splits one property line, mirroring the resolver's rule:
// a short key, "::", then whitespace or end of line. Logbook lines
// (leading colon) and refs with quotes/parens stay content.
func cutPropLine(line string) (string, string, bool) {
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
	return normalizePropKey(key), strings.TrimSpace(after), true
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
