package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/resolve"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/set"
)

func stripHintLines(content string) string {
	var kept []string
	for line := range strings.SplitSeq(content, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "# lodo-tui:") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func isPropLine(line string) bool {
	return parse.IsPropLine(line)
}

func parsePropLines(content string) map[string]string {
	out := map[string]string{}
	for key, value := range parse.PropsFromContent(content) {
		if text, ok := value.(string); ok {
			out[key] = text
		}
	}
	return out
}

func inferMarker(content string) string {
	return parse.MarkerFromContent(content)
}

func deepCopyBlock(b *graph.Block) *graph.Block {
	if b == nil {
		return nil
	}
	out := &graph.Block{
		UUID:     b.UUID,
		Content:  b.Content,
		Marker:   b.Marker,
		Children: nil,
	}
	if b.Properties != nil {
		out.Properties = maps.Clone(b.Properties)
	}
	if b.PropsText != nil {
		out.PropsText = maps.Clone(b.PropsText)
	}
	if b.Children != nil {
		out.Children = make([]*graph.Block, 0, len(b.Children))
		for _, c := range b.Children {
			out.Children = append(out.Children, deepCopyBlock(c))
		}
	}
	return out
}

func deepCopyTrees(trees map[string][]*graph.Block) map[string][]*graph.Block {
	out := make(map[string][]*graph.Block, len(trees))
	for k, v := range trees {
		cp := make([]*graph.Block, 0, len(v))
		for _, b := range v {
			cp = append(cp, deepCopyBlock(b))
		}
		out[k] = cp
	}
	return out
}

func findBlock(trees map[string][]*graph.Block, uuid string) *graph.Block {
	var found *graph.Block
	for _, tree := range trees {
		_ = graph.Walk(tree, func(b *graph.Block) error {
			if b.UUID == uuid {
				found = b
			}
			return nil
		})
		if found != nil {
			return found
		}
	}
	return nil
}

func issueReferencesBlock(is resolve.Issue, uuid string) bool {
	return containsBlockID(is.Context, uuid) || containsBlockID(is.Detail, uuid)
}

func containsBlockID(text, uuid string) bool {
	if uuid == "" {
		return false
	}
	for offset := 0; offset < len(text); {
		relative := strings.Index(text[offset:], uuid)
		if relative < 0 {
			return false
		}
		start := offset + relative
		end := start + len(uuid)
		before := start == 0
		if !before {
			r, _ := utf8.DecodeLastRuneInString(text[:start])
			before = !isBlockIDRune(r)
		}
		after := end == len(text)
		if !after {
			r, _ := utf8.DecodeRuneInString(text[end:])
			after = !isBlockIDRune(r)
		}
		if before && after {
			return true
		}
		offset = start + len(uuid)
	}
	return false
}

func isBlockIDRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_/#-", r)
}

func backendForSource(data *Data, sourceName string) string {
	if source, ok := findSource(*data, sourceName); ok {
		return strings.TrimSpace(source.Backend)
	}
	if len(data.Sources) == 1 {
		return strings.TrimSpace(data.Sources[0].Backend)
	}
	return ""
}

func backendForBlock(data *Data, uuid string) string {
	return backendForSource(data, data.GraphOf[uuid])
}

func isKeepBackend(backend string) bool {
	return backend == keep.BackendPersonal || backend == keep.BackendWorkspace
}

func isLogseqDBBackend(backend string) bool {
	return backend == logseq.BackendDB
}

func duplicateSchedulingIssues(content, context string) []resolve.Issue {
	keys := parse.DuplicateSchedulingProps(content)
	if len(keys) == 0 {
		return nil
	}
	issues := make([]resolve.Issue, 0, len(keys))
	for _, key := range keys {
		issues = append(issues, resolve.Issue{
			Kind:    resolve.IssueBadProperty,
			Context: context,
			Detail:  fmt.Sprintf("duplicate %s:: property line is ambiguous; keep one %s:: value", key, key),
		})
	}
	return issues
}

func markerRequirementDetail(marker, subject string) string {
	if marker == string(model.MarkerDONE) || marker == string(model.MarkerCANCELLED) {
		return fmt.Sprintf("keep %s marked TODO or DOING; completing a Task is the explicit c action", subject)
	}
	return fmt.Sprintf("keep %s marked TODO or DOING on its first line; markers placed after property lines or a blank line are read as text", subject)
}

func keepCheckboxMarker(content string) (string, string) {
	marker := keep.MarkerForText(content)
	if keep.CheckedFor(content) {
		label := marker
		if label == "" {
			label = "DONE/CANCELLED"
		}
		return "", fmt.Sprintf("Keep uses the native checkbox: a %s marker would check the item (DONE); keep it unchecked as TODO or use c to complete the Task", label)
	}
	if marker == string(model.MarkerDOING) {
		return "", "Keep uses the native checkbox: DOING is not supported; unchecked items are TODO and checked items are DONE"
	}
	return string(model.MarkerTODO), ""
}

func cloneAnyMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	return maps.Clone(in)
}

func setPropsText(target *graph.Block, props map[string]any) {
	if len(props) == 0 {
		target.PropsText = nil
		return
	}
	target.PropsText = props
}

func dbNativeMarker(target *graph.Block) string {
	if marker := strings.ToUpper(strings.TrimSpace(target.Marker)); marker != "" {
		return marker
	}
	for _, props := range []map[string]any{target.Properties, target.PropsText} {
		for key, value := range props {
			if parse.CanonicalPropKey(key) != "status" {
				continue
			}
			text, ok := parse.PropValueText(value)
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(text)) {
			case "todo":
				return string(model.MarkerTODO)
			case "doing":
				return string(model.MarkerDOING)
			case "done":
				return string(model.MarkerDONE)
			case "cancelled", "canceled":
				return string(model.MarkerCANCELLED)
			}
		}
	}
	return canonicalMarker(target)
}

func applyLogseqDBEdit(context string, target *graph.Block, clean string, contentProps map[string]any) []resolve.Issue {
	nativeMarker := dbNativeMarker(target)
	contentMarker := parse.MarkerFromContent(clean)
	marker := nativeMarker
	if contentMarker != "" {
		marker = contentMarker
	}
	if marker != string(model.MarkerTODO) && marker != string(model.MarkerDOING) {
		detail := markerRequirementDetail(marker, "the block")
		if contentMarker == string(model.MarkerDONE) || contentMarker == string(model.MarkerCANCELLED) {
			detail = "keep the block marked TODO or DOING; DONE/CANCELLED would sync the Logseq DB Status as complete — use c to complete the Task"
		}
		return []resolve.Issue{{Kind: resolve.IssueBadProperty, Context: context, Detail: detail}}
	}

	type nativeProp struct {
		value any
	}
	native := map[string]nativeProp{}
	addNative := func(key string, value any) {
		canon := parse.CanonicalPropKey(key)
		if canon == "" {
			return
		}
		native[canon] = nativeProp{value: value}
	}
	for k, v := range target.PropsText {
		addNative(k, v)
	}
	for k, v := range target.Properties {
		addNative(k, v)
	}

	contentKeys := make([]string, 0, len(contentProps))
	for key := range contentProps {
		contentKeys = append(contentKeys, key)
	}
	slices.Sort(contentKeys)
	var issues []resolve.Issue
	for _, key := range contentKeys {
		canon := parse.CanonicalPropKey(key)
		if canon == "" {
			continue
		}
		existing, ok := native[canon]
		if !ok {
			continue
		}
		contentText, contentOK := contentProps[key].(string)
		nativeText, nativeOK := parse.PropValueText(existing.value)
		if contentOK && nativeOK && strings.TrimSpace(contentText) == strings.TrimSpace(nativeText) {
			continue
		}
		display := fmt.Sprint(existing.value)
		if nativeOK {
			display = nativeText
		}
		issues = append(issues, resolve.Issue{
			Kind:    resolve.IssueBadProperty,
			Context: context,
			Detail: fmt.Sprintf(
				"%s:: conflicts with the native Logseq DB property (%s); editing it in content is unsupported — keep the native value or edit it in Logseq",
				key, display),
		})
	}
	if len(issues) > 0 {
		return issues
	}

	props := cloneAnyMap(target.Properties)
	propsText := cloneAnyMap(target.PropsText)
	seen := map[string]bool{}
	for k := range propsText {
		if canon := parse.CanonicalPropKey(k); canon != "" {
			seen[canon] = true
		}
	}
	for k := range props {
		if canon := parse.CanonicalPropKey(k); canon != "" {
			seen[canon] = true
		}
	}
	for _, key := range contentKeys {
		canon := parse.CanonicalPropKey(key)
		if canon == "" || seen[canon] {
			continue
		}
		if props == nil {
			props = map[string]any{}
		}
		props[key] = contentProps[key]
		seen[canon] = true
	}

	target.Content = clean
	target.Marker = marker
	target.Properties = props
	target.PropsText = propsText
	return nil
}

func applyEditedBlock(context string, target *graph.Block, clean string, contentProps map[string]any, backend string) []resolve.Issue {
	switch {
	case isKeepBackend(backend):
		marker, detail := keepCheckboxMarker(clean)
		if detail != "" {
			return []resolve.Issue{{Kind: resolve.IssueBadProperty, Context: context, Detail: detail}}
		}
		target.Content = clean
		target.Marker = marker
		target.Properties = nil
		setPropsText(target, contentProps)
		return nil
	case isLogseqDBBackend(backend):
		return applyLogseqDBEdit(context, target, clean, contentProps)
	default:
		marker := parse.MarkerFromContent(clean)
		if marker != string(model.MarkerTODO) && marker != string(model.MarkerDOING) {
			return []resolve.Issue{{
				Kind:    resolve.IssueBadProperty,
				Context: context,
				Detail:  markerRequirementDetail(marker, "the block"),
			}}
		}
		target.Content = clean
		target.Marker = marker
		target.Properties = nil
		setPropsText(target, contentProps)
		return nil
	}
}

func ValidateEdited(data *Data, uuid, edited string) (model.Task, []resolve.Issue, bool) {
	clean := stripHintLines(edited)
	graph, exists := data.GraphOf[uuid]
	if !exists {
		return invalidEdit(uuid, "the edited block's graph is no longer loaded")
	}
	input, ok := data.Inputs[graph]
	if !ok {
		return invalidEdit(uuid, "the edited block's graph is no longer loaded")
	}
	input.Trees = deepCopyTrees(input.Trees)
	target := findBlock(input.Trees, uuid)
	if target == nil {
		return invalidEdit(uuid, "the edited block is no longer present in its graph")
	}
	context := fmt.Sprintf("block %s", uuid)
	if issues := duplicateSchedulingIssues(clean, context); len(issues) > 0 {
		return model.Task{}, issues, false
	}
	contentProps := parse.PropsFromContent(clean)
	if issues := applyEditedBlock(context, target, clean, contentProps, backendForBlock(data, uuid)); len(issues) > 0 {
		return model.Task{}, issues, false
	}
	res, err := resolve.Resolve(input)
	if err != nil {
		return invalidEdit(uuid, err.Error())
	}
	if relevant := relevantIssues(data, graph, input, res, uuid); len(relevant) > 0 {
		return model.Task{}, relevant, false
	}
	for _, t := range res.Tasks {
		if t.ID == uuid {
			return t, nil, true
		}
	}
	return invalidEdit(uuid, "the edited block must remain a Task with an explicit positive duration")
}

func invalidEdit(uuid, detail string) (model.Task, []resolve.Issue, bool) {
	return model.Task{}, []resolve.Issue{{Kind: resolve.IssueBadProperty, Context: fmt.Sprintf("block %s", uuid), Detail: detail}}, false
}

func timeMapsPageFor(data *Data, input resolve.Input) string {
	if strings.TrimSpace(data.TimeMapsPage) != "" {
		return data.TimeMapsPage
	}
	return input.TimeMapsPage
}

func canonicalTimeMaps(data *Data, sourceName string, resolved []model.TimeMap) []model.TimeMap {
	if len(data.TimeMaps) > 0 {
		return data.TimeMaps
	}
	if len(data.Sources) > 0 && sourceName != data.Sources[0].Name {
		return nil
	}
	return resolved
}

func relevantIssues(data *Data, sourceName string, input resolve.Input, res resolve.Result, uuid string) []resolve.Issue {
	maps := canonicalTimeMaps(data, sourceName, res.TimeMaps)
	issues := run.RevalidateTimeMaps(res.Tasks, maps, timeMapsPageFor(data, input), res.Issues)
	var relevant []resolve.Issue
	for _, is := range issues {
		if !issueReferencesBlock(is, uuid) {
			continue
		}
		if is.Kind == resolve.IssueUnknownProperty {
			continue
		}
		relevant = append(relevant, is)
	}
	return relevant
}

const newBlockUUID = "lodo-new-task"

func cleanNewContent(edited string) string {
	return strings.TrimSpace(stripHintLines(edited))
}

func canonicalPageName(input resolve.Input, page string) (string, bool) {
	for _, p := range input.Pages {
		if p != nil && p.Name == page {
			return p.Name, true
		}
	}
	trimmed := strings.TrimSpace(page)
	if trimmed != page {
		for _, p := range input.Pages {
			if p != nil && p.Name == trimmed {
				return p.Name, true
			}
		}
	}
	for _, p := range input.Pages {
		if p == nil {
			continue
		}
		canonicalTrimmed := strings.TrimSpace(p.Name)
		if canonicalTrimmed != p.Name && strings.EqualFold(canonicalTrimmed, trimmed) {
			return p.Name, true
		}
	}
	return trimmed, false
}

// ValidateNew overlays a new top-level block onto a copy of the selected
// source's graph and re-resolves it before any backend write. The page may be
// an existing task list or a new page on backends that support creating one.
func ValidateNew(data *Data, sourceName, page, edited string) (model.Task, []resolve.Issue, bool) {
	task, issues, _, ok := ValidateNewWithWarnings(data, sourceName, page, edited)
	return task, issues, ok
}

func ValidateNewWithWarnings(data *Data, sourceName, page, edited string) (model.Task, []resolve.Issue, []string, bool) {
	if strings.TrimSpace(page) == "" {
		return invalidNewResult("", "the page name is required")
	}
	input, ok := data.Inputs[sourceName]
	if !ok {
		return invalidNewResult(strings.TrimSpace(page), "the selected task backend is no longer loaded")
	}
	canonical, exists := canonicalPageName(input, page)
	page = canonical
	if isTimeMapsPageName(page, timeMapsPageFor(data, input)) {
		return invalidNewResult(page, "tasks cannot be added to the Time Maps page")
	}
	if !exists {
		for _, p := range input.Pages {
			if p != nil && strings.EqualFold(strings.TrimSpace(p.Name), page) {
				return invalidNewResult(page, fmt.Sprintf("page %q already exists", p.Name))
			}
		}
	}
	pages := append([]*graph.Page(nil), input.Pages...)
	input.Pages = pages
	input.Trees = deepCopyTrees(input.Trees)
	if _, ok := input.Trees[page]; !ok {
		if !exists {
			input.Pages = append(input.Pages, &graph.Page{Name: page})
		}
		input.Trees[page] = nil
	}
	existingIDs := map[string]bool{}
	_ = graph.Walk(input.Trees[page], func(b *graph.Block) error {
		existingIDs[b.UUID] = true
		return nil
	})
	clean := cleanNewContent(edited)
	if issues := duplicateSchedulingIssues(clean, newBlockContext(page)); len(issues) > 0 {
		return model.Task{}, issues, nil, false
	}
	backend := backendForSource(data, sourceName)
	var marker string
	if isKeepBackend(backend) {
		var detail string
		marker, detail = keepCheckboxMarker(clean)
		if detail != "" {
			return invalidNewResult(page, detail)
		}
	} else {
		marker = parse.MarkerFromContent(clean)
		if marker != string(model.MarkerTODO) && marker != string(model.MarkerDOING) {
			return invalidNewResult(page, markerRequirementDetail(marker, "the new block"))
		}
	}
	if strings.TrimSpace(taskTitleFromContent(clean)) == "" {
		return invalidNewResult(page, "the new block needs a non-empty task title")
	}
	block := &graph.Block{
		UUID:    newBlockUUID,
		Content: clean,
		Marker:  marker,
	}
	if props := parse.PropsFromContent(clean); len(props) > 0 {
		block.PropsText = props
	}
	input.Trees[page] = append(input.Trees[page], block)
	res, err := resolve.Resolve(input)
	if err != nil {
		return invalidNewResult(page, err.Error())
	}
	if relevant := relevantIssues(data, sourceName, input, res, newBlockUUID); len(relevant) > 0 {
		return model.Task{}, relevant, nil, false
	}
	var resolved model.Task
	found := false
	for _, t := range res.Tasks {
		if t.ID == newBlockUUID {
			resolved = t
			found = true
			break
		}
	}
	if !found {
		return invalidNewResult(page, "the new block must be a Task with an explicit positive duration")
	}
	var warnings []string
	title := strings.TrimSpace(resolved.Text)
	for _, t := range res.Tasks {
		if existingIDs[t.ID] && strings.EqualFold(strings.TrimSpace(t.Text), title) {
			warnings = append(warnings, fmt.Sprintf("a task with the same text already exists on page %q", page))
			break
		}
	}
	return resolved, nil, warnings, true
}

func invalidNewResult(page, detail string) (model.Task, []resolve.Issue, []string, bool) {
	task, issues, ok := invalidNew(page, detail)
	return task, issues, nil, ok
}
func newBlockContext(page string) string {
	if page != "" {
		return fmt.Sprintf("new block on page %q", page)
	}
	return "new block"
}

func invalidNew(page, detail string) (model.Task, []resolve.Issue, bool) {
	return model.Task{}, []resolve.Issue{{
		Kind:    resolve.IssueBadProperty,
		Context: newBlockContext(page),
		Detail:  detail,
	}}, false
}

func PatchTimeMap(content, slug string, clear bool) string {
	lines := strings.Split(stripHintLines(content), "\n")
	patched := false
	var out []string
	for _, line := range lines {
		if !isPropLine(line) {
			out = append(out, line)
			continue
		}
		trimmed := strings.TrimLeft(line, " \t")
		idx := strings.Index(trimmed, "::")
		if idx <= 0 {
			out = append(out, line)
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		if !strings.EqualFold(key, "time-map") {
			out = append(out, line)
			continue
		}
		if patched {
			continue
		}
		patched = true
		if clear {
			continue
		}
		lead := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		out = append(out, lead+"time-map:: "+slug)
	}
	if !patched && !clear {
		out = append(out, "time-map:: "+slug)
	}
	return strings.Join(out, "\n")
}

func TimeMapSlugs(d *Data) []string {
	seen := set.New[string]()
	var out []string
	for _, m := range d.TimeMaps {
		if m.Slug == "" || !seen.Add(m.Slug) {
			continue
		}
		out = append(out, m.Slug)
	}
	return out
}
