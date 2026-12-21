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
	"github.com/aries1980/lodo/internal/termtext"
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
	m.pendingSource = ""
	m.destinationBackup = destinationSnapshot{}
	m.picker.reset()
}

func (m Model) selectedTaskForDestination() (model.Task, bool) {
	switch m.state {
	case stateList:
		if t, _, ok := m.taskAtCursor(); ok {
			return t, true
		}
	case stateView:
		if t, ok := m.taskByID(m.selectedID); ok {
			return t, true
		}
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

func (m *Model) showSourcePicker(preferredSource string) {
	sources := writableTaskSources(m.data)
	if len(sources) == 0 {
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
		if preferredSource != "" && s.Name == preferredSource {
			cursor = i
		}
	}
	m.picker.set("Select task backend", labels, values, cursor, pickerSelectFooter)
	m.state = statePickSource
}

func (m *Model) startNewItem() {
	origin := m.newItemOrigin
	if m.state == stateList || m.state == stateView {
		origin = m.state
	}
	prefSource, prefPage := m.preferredDestination()
	m.clearStatus()
	m.pendingRevealID = ""
	m.recovery = nil
	m.reloadRecovery = false
	m.editedContent = ""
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
	m.showSourcePicker(prefSource)
}

func (m *Model) pagePickerOptions(name string) (labels, values []string, creatable bool, timeMapsPage string, ok bool) {
	input, foundInput := m.data.Inputs[name]
	if !foundInput {
		return nil, nil, false, "", false
	}
	timeMapsPage = m.data.TimeMapsPage
	if timeMapsPage == "" {
		timeMapsPage = input.TimeMapsPage
	}
	for _, p := range input.Pages {
		if p == nil || isTimeMapsPageName(p.Name, timeMapsPage) {
			continue
		}
		labels = append(labels, p.Name)
		values = append(values, p.Name)
	}
	source, foundSource := findSource(m.data, name)
	creatable = foundSource && allowsNewPage(source)
	if len(values) == 0 && !creatable {
		return nil, nil, false, timeMapsPage, false
	}
	return labels, values, creatable, timeMapsPage, true
}

func (m *Model) showPagePicker(name string) bool {
	labels, values, creatable, timeMapsPage, ok := m.pagePickerOptions(name)
	if !ok {
		return false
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
	footer := pickerSelectFooter
	if m.changingDestination {
		footer = pickerDestPageFooter
	}
	m.picker.set("Select task list", labels, values, cursor, footer)
	m.picker.creatable = creatable
	m.picker.timeMapsPage = timeMapsPage
	m.state = statePickPage
	return true
}

func (m *Model) chooseSource(name string) {
	if m.changingDestination {
		m.pendingSource = name
		if !m.showPagePicker(name) {
			m.cancelDestinationChange()
		}
		return
	}
	m.newSource = name
	if m.showPagePicker(name) {
		return
	}
	m.newSource = ""
	m.state = stateList
	if _, ok := m.data.Inputs[name]; !ok {
		m.setPersistentStatus(fmt.Sprintf("task backend %q is no longer loaded", name))
		return
	}
	label := name
	if source, found := findSource(m.data, name); found {
		label = sourceLabel(source)
	}
	m.setPersistentStatus(fmt.Sprintf("no task lists in %s", label))
}

func (m *Model) startNewEditor(page string, newPage bool) tea.Cmd {
	if newPage {
		page = termtext.Line(strings.TrimSpace(page))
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
	backend := backendForSource(&m.data, m.newSource)
	return m.launchEditor(editorRequest{content: template, create: true, target: target, timeMaps: TimeMapSlugs(&m.data), backend: backend}, stateList)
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
	m.destinationBackup = destinationSnapshot{
		state:            m.state,
		source:           m.newSource,
		page:             m.newPage,
		pageNew:          m.newPageNew,
		content:          m.editedContent,
		issues:           m.issues,
		duplicateWarning: m.duplicateWarning,
		status:           m.status,
		statusPersistent: m.statusPersistent,
		prefSource:       m.newPrefSource,
		prefPage:         m.newPrefPage,
	}
	m.changingDestination = true
	m.pendingSource = m.newSource
	m.duplicateWarning = ""
	m.issues = nil
	m.clearStatus()
	m.newPrefSource = m.newSource
	m.newPrefPage = m.newPage
	m.showSourcePicker(m.pendingSource)
}

func (m *Model) cancelDestinationChange() {
	backup := m.destinationBackup
	m.changingDestination = false
	m.pendingSource = ""
	m.destinationBackup = destinationSnapshot{}
	m.picker.reset()
	m.state = backup.state
	m.newSource = backup.source
	m.newPage = backup.page
	m.newPageNew = backup.pageNew
	m.editedContent = backup.content
	m.issues = backup.issues
	m.duplicateWarning = backup.duplicateWarning
	m.status = backup.status
	m.statusPersistent = backup.statusPersistent
	m.newPrefSource = backup.prefSource
	m.newPrefPage = backup.prefPage
}

func (m *Model) clearDestinationChange() {
	m.changingDestination = false
	m.pendingSource = ""
	m.destinationBackup = destinationSnapshot{}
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
