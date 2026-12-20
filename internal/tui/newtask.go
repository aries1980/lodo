package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/model"
	"github.com/aries1980/lodo/internal/run"
	"github.com/aries1980/lodo/internal/sqlite"
)

func sourceLabel(s run.Source) string {
	if name := strings.TrimSpace(s.Name); name != "" {
		return name
	}
	if backend := strings.TrimSpace(s.Backend); backend != "" {
		return backend
	}
	return "default"
}

func findSource(data Data, name string) (run.Source, bool) {
	for _, s := range data.Sources {
		if s.Name == name {
			return s, true
		}
	}
	return run.Source{}, false
}

type sourceCapabilities struct {
	createPage  bool
	appendBlock bool
}

func capabilitiesFor(s run.Source) sourceCapabilities {
	switch s.Backend {
	case logseq.BackendFile, logseq.BackendDB, sqlite.Backend:
		return sourceCapabilities{createPage: true, appendBlock: true}
	case keep.BackendPersonal:
		return sourceCapabilities{appendBlock: true}
	default:
		return sourceCapabilities{}
	}
}

func allowsNewPage(s run.Source) bool {
	return capabilitiesFor(s).createPage
}

func writableTaskSources(data Data) []run.Source {
	writable := make([]run.Source, 0, len(data.Sources))
	for _, s := range data.Sources {
		if capabilitiesFor(s).appendBlock {
			writable = append(writable, s)
		}
	}
	return writable
}

func isTimeMapsPageName(name, timeMapsPage string) bool {
	return timeMapsPage != "" && strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(timeMapsPage))
}

func (m *Model) resetNewItem() {
	m.creating = false
	m.newSource = ""
	m.newPage = ""
	m.newPageNew = false
	m.newPrefSource = ""
	m.newPrefPage = ""
	m.duplicateWarning = ""
	m.changingDestination = false
	m.picker.reset()
}

func (m Model) selectedTaskForDestination() (model.Task, bool) {
	if m.state == stateView || m.state == stateList {
		if m.selectedID != "" {
			for _, t := range m.data.Tasks {
				if t.ID == m.selectedID {
					return t, true
				}
			}
		}
	}
	if t, _, ok := m.taskAtCursor(); ok {
		return t, true
	}
	return model.Task{}, false
}

func (m Model) sourceIsWritable(name string) bool {
	for _, s := range writableTaskSources(m.data) {
		if s.Name == name {
			return true
		}
	}
	return false
}

func (m Model) pageForDestination(source, page string) (string, bool) {
	if page == "" {
		return "", false
	}
	input, ok := m.data.Inputs[source]
	if !ok {
		return "", false
	}
	timeMapsPage := m.data.TimeMapsPage
	if timeMapsPage == "" {
		timeMapsPage = input.TimeMapsPage
	}
	canonical, exists := canonicalPageName(input, page)
	if !exists || isTimeMapsPageName(canonical, timeMapsPage) {
		return "", false
	}
	return canonical, true
}

func (m Model) preferredDestination() (source, page string) {
	if t, ok := m.selectedTaskForDestination(); ok && m.sourceIsWritable(t.Graph) {
		if p, ok := m.pageForDestination(t.Graph, m.data.PageOf[t.ID]); ok {
			return t.Graph, p
		}
		return t.Graph, ""
	}
	if m.lastSource != "" && m.sourceIsWritable(m.lastSource) {
		if p, ok := m.pageForDestination(m.lastSource, m.lastPage); ok {
			return m.lastSource, p
		}
		return m.lastSource, ""
	}
	return "", ""
}

func (m Model) destinationSourceLabel(source string) string {
	if s, ok := findSource(m.data, source); ok {
		return sourceLabel(s)
	}
	if strings.TrimSpace(source) != "" {
		return source
	}
	return "default"
}

func (m Model) destinationLabel() string {
	if m.newSource == "" && m.newPage == "" {
		return ""
	}
	source := m.destinationSourceLabel(m.newSource)
	if m.newPage == "" {
		return source
	}
	return source + " / " + m.newPage
}

func (m Model) newTaskBreadcrumb() string {
	if m.newSource == "" && m.newPage == "" {
		return ""
	}
	dest := m.destinationLabel()
	if m.newPage == "" {
		dest += " / …"
	}
	return "New task -> " + dest
}

func taskTitleFromContent(content string) string {
	clean := cleanNewContent(content)
	marker := inferMarker(clean)
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isPropLine(trimmed) || strings.HasPrefix(trimmed, "# lodo-tui:") {
			continue
		}
		if marker != "" && len(trimmed) >= len(marker) && strings.EqualFold(trimmed[:len(marker)], marker) {
			trimmed = strings.TrimSpace(trimmed[len(marker):])
		}
		return trimmed
	}
	return ""
}

func (m *Model) startNewItem() {
	origin := m.newItemOrigin
	if m.state == stateList || m.state == stateView {
		origin = m.state
	}
	prefSource, prefPage := m.preferredDestination()
	m.clearStatus()
	m.resetNewItem()
	m.newItemOrigin = origin
	m.newPrefSource = prefSource
	m.newPrefPage = prefPage
	sources := writableTaskSources(m.data)
	if len(sources) == 0 {
		if len(m.data.Sources) == 0 {
			m.setPersistentStatus("no task source configured")
		} else {
			m.setPersistentStatus("no writable task source configured")
		}
		return
	}
	if len(sources) == 1 {
		m.chooseSource(sources[0].Name)
		return
	}
	labels := make([]string, 0, len(sources))
	values := make([]string, 0, len(sources))
	cursor := 0
	for i, s := range sources {
		labels = append(labels, sourceLabel(s))
		values = append(values, s.Name)
		if prefSource != "" && s.Name == prefSource {
			cursor = i
		}
	}
	m.picker.set("Select task backend", labels, values, cursor, pickerSelectFooter)
	m.state = statePickSource
}

func (m *Model) chooseSource(name string) {
	m.newSource = name
	input, ok := m.data.Inputs[name]
	if !ok {
		m.newSource = ""
		m.state = stateList
		m.setPersistentStatus(fmt.Sprintf("task backend %q is no longer loaded", name))
		return
	}
	timeMapsPage := m.data.TimeMapsPage
	if timeMapsPage == "" {
		timeMapsPage = input.TimeMapsPage
	}
	var labels, values []string
	for _, p := range input.Pages {
		if p == nil || isTimeMapsPageName(p.Name, timeMapsPage) {
			continue
		}
		labels = append(labels, p.Name)
		values = append(values, p.Name)
	}
	source, found := findSource(m.data, name)
	creatable := found && allowsNewPage(source)
	if len(values) == 0 && !creatable {
		m.newSource = ""
		m.state = stateList
		label := name
		if found {
			label = sourceLabel(source)
		}
		m.setPersistentStatus(fmt.Sprintf("no task lists in %s", label))
		return
	}
	cursor := 0
	if name == m.newPrefSource && m.newPrefPage != "" {
		for i, v := range values {
			if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(m.newPrefPage)) {
				cursor = i
				break
			}
		}
	}
	m.picker.set("Select task list", labels, values, cursor, pickerSelectFooter)
	m.picker.creatable = creatable
	m.picker.timeMapsPage = timeMapsPage
	m.state = statePickPage
}

func (m *Model) startNewEditor(page string, newPage bool) tea.Cmd {
	if newPage {
		page = strings.TrimSpace(page)
	} else if input, ok := m.data.Inputs[m.newSource]; ok {
		page, _ = canonicalPageName(input, page)
	}
	m.newPage = page
	m.newPageNew = newPage
	m.creating = true
	m.state = stateList
	m.clearStatus()
	m.lastSource = m.newSource
	m.lastPage = page
	template := m.newTaskTemplate()
	m.editedContent = template
	target := m.destinationLabel()
	return m.launchEditor(editorRequest{content: template, create: true, target: target, timeMaps: TimeMapSlugs(&m.data)}, stateList)
}

func (m Model) newTaskTemplate() string {
	if strings.TrimSpace(m.data.NewTaskTemplate) != "" {
		return m.data.NewTaskTemplate
	}
	return newItemTemplate
}

func (m *Model) startDestinationChange() {
	if !m.creating {
		return
	}
	sources := writableTaskSources(m.data)
	if len(sources) == 0 {
		return
	}
	m.changingDestination = true
	m.duplicateWarning = ""
	m.issues = nil
	m.clearStatus()
	m.newPrefSource = m.newSource
	m.newPrefPage = m.newPage
	if len(sources) == 1 {
		m.chooseSource(sources[0].Name)
		return
	}
	labels := make([]string, 0, len(sources))
	values := make([]string, 0, len(sources))
	cursor := 0
	for i, s := range sources {
		labels = append(labels, sourceLabel(s))
		values = append(values, s.Name)
		if m.newSource != "" && s.Name == m.newSource {
			cursor = i
		}
	}
	m.picker.set("Select task backend", labels, values, cursor, pickerSelectFooter)
	m.state = statePickSource
}

func (m *Model) cancelNewItemFlow() (tea.Model, tea.Cmd) {
	origin := m.newItemOrigin
	m.resetNewItem()
	if origin == stateView && m.selectedID != "" {
		m.state = stateView
		m.refreshTaskView()
		return *m, nil
	}
	m.state = stateList
	m.clearStatus()
	return *m, nil
}
