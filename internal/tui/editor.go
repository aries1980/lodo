package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/termtext"
)

type editorRequest struct {
	id       string
	content  string
	create   bool
	target   string
	timeMaps []string
	backend  string
}

type editorFunc func(editorRequest) (string, tea.Cmd)

type ioOps struct {
	editor       editorFunc
	fetchBlock   func(context.Context, Data, string) (string, bool, error)
	fetchVersion func(context.Context, Data, string) (blockVersion, bool, error)
	saveEdited   func(context.Context, Data, string, string) tea.Cmd
	saveNew      func(context.Context, Data, string, string, bool, string) tea.Cmd
	deleteBlock  func(context.Context, Data, string) error
}

func defaultIOOps() ioOps {
	return ioOps{
		editor: func(req editorRequest) (string, tea.Cmd) {
			return editorCmdFor(req)
		},
		saveEdited:  saveCmd,
		saveNew:     newItemSaveCmd,
		deleteBlock: deleteBlockFromSource,
	}
}

type EditorRequest struct {
	ID       string
	Content  string
	Create   bool
	Target   string
	TimeMaps []string
	Backend  string
}

type EditorFunc func(EditorRequest) (string, error)

func (m Model) WithEditor(fn EditorFunc) Model {
	if fn == nil {
		return m
	}
	m.ops.editor = func(req editorRequest) (string, tea.Cmd) {
		tmp, err := os.CreateTemp("", "lodo-*.md")
		if err != nil {
			return "", func() tea.Msg {
				return editorFinishedMsg{id: req.id, err: err, create: req.create}
			}
		}
		path := tmp.Name()
		edited, editErr := fn(EditorRequest{
			ID:       req.id,
			Content:  req.content,
			Create:   req.create,
			Target:   req.target,
			TimeMaps: req.timeMaps,
			Backend:  req.backend,
		})
		if _, err := tmp.WriteString(edited); err != nil {
			_ = tmp.Close()
			return path, func() tea.Msg {
				return editorFinishedMsg{id: req.id, path: path, err: err, create: req.create}
			}
		}
		_ = tmp.Close()
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, err: editErr, create: req.create}
		}
	}
	return m
}

func fetchBlockContent(ctx context.Context, data Data, id string) (string, bool, error) {
	v, found, err := fetchBlockVersion(ctx, data, id)
	if err != nil {
		return "", false, err
	}
	return v.Content, found, nil
}

func newTaskHintLines(target string, timeMaps []string, backends ...string) string {
	backend := ""
	if len(backends) > 0 {
		backend = backends[0]
	}
	lines := make([]string, 0, 6)
	if target != "" {
		lines = append(lines, "# lodo-tui: new task in "+termtext.Line(target))
	}
	lines = append(lines, "# lodo-tui: new task, save+quit to validate. Lines starting with '# lodo-tui:' are stripped.")
	lines = append(lines, "# lodo-tui: properties: duration:: 30m | time-map:: <slug> | priority:: A|B|C | deadline:: YYYY-MM-DD")
	if isKeepBackend(backend) {
		lines = append(lines, "# lodo-tui:             plan-start:: YYYY-MM-DD | plan-end:: YYYY-MM-DD | scheduled:: <2026-10-20 Tue 09:00>")
	} else {
		lines = append(lines, "# lodo-tui:             order:: sequential|parallel | depends:: ((<block-uuid>)) | plan-start:: YYYY-MM-DD | plan-end:: YYYY-MM-DD | scheduled:: <2026-10-20 Tue 09:00>")
	}
	maps := "(none configured)"
	if len(timeMaps) > 0 {
		escaped := make([]string, len(timeMaps))
		for i, slug := range timeMaps {
			escaped[i] = termtext.Line(slug)
		}
		maps = strings.Join(escaped, ", ")
	}
	lines = append(lines, "# lodo-tui: time maps: "+maps)
	return strings.Join(lines, "\n") + "\n"
}

func editorCmdFor(req editorRequest) (string, tea.Cmd) {
	tmp, err := os.CreateTemp("", "lodo-*.md")
	if err != nil {
		return "", func() tea.Msg {
			return editorFinishedMsg{id: req.id, err: err, create: req.create}
		}
	}
	hint := "# lodo-tui: edit full block, save+quit to validate. Lines starting with '# lodo-tui:' are stripped.\n"
	if req.create {
		hint = newTaskHintLines(req.target, req.timeMaps, req.backend)
	}
	if _, err := tmp.WriteString(req.content + "\n\n" + hint); err != nil {
		_ = tmp.Close()
		return tmp.Name(), func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: tmp.Name(), err: err, create: req.create}
		}
	}
	_ = tmp.Close()
	path := tmp.Name()
	cmd, err := editorCommand(configuredEditor(), path)
	if err != nil {
		return path, func() tea.Msg {
			return editorFinishedMsg{id: req.id, path: path, err: err, create: req.create}
		}
	}
	return path, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorFinishedMsg{id: req.id, path: path, err: err, create: req.create}
	})
}

func configuredEditor() string {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return "vi"
}

func editorCommand(editor, path string) (*exec.Cmd, error) {
	if strings.TrimSpace(editor) == "" {
		editor = "vi"
	}
	args, err := splitEditorCommand(editor)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 || args[0] == "" {
		args = []string{"vi"}
	}
	return exec.Command(args[0], append(args[1:], path)...), nil
}

func splitEditorCommand(command string) ([]string, error) {
	var args []string
	var current strings.Builder
	inArg := false
	quote := rune(0)
	escaped := false
	for _, r := range command {
		if escaped {
			current.WriteRune(r)
			inArg = true
			escaped = false
			continue
		}
		if quote != 0 {
			if quote == '\'' {
				if r == '\'' {
					quote = 0
				} else {
					current.WriteRune(r)
				}
				inArg = true
				continue
			}
			switch r {
			case '\\':
				escaped = true
			case '"':
				quote = 0
			default:
				current.WriteRune(r)
			}
			inArg = true
			continue
		}
		switch {
		case r == '\\':
			escaped = true
			inArg = true
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case unicode.IsSpace(r):
			if inArg {
				args = append(args, current.String())
				current.Reset()
				inArg = false
			}
		default:
			current.WriteRune(r)
			inArg = true
		}
	}
	if escaped {
		return nil, errors.New("unterminated escape in editor command")
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote in editor command")
	}
	if inArg {
		args = append(args, current.String())
	}
	return args, nil
}

func saveCmd(ctx context.Context, data Data, id, content string) tea.Cmd {
	return func() tea.Msg {
		graphName := data.GraphOf[id]
		source, found := findSource(data, graphName)
		if !found || source.Client == nil {
			return saveFinishedMsg{id: id, content: content, err: fmt.Errorf("no task source for graph %q", graphName)}
		}
		updated := stripHintLines(content)
		var err error
		if conditional, ok := source.Client.(graph.ConditionalWriter); ok && data.Blocks[id] != nil {
			err = conditional.UpdateBlockIfUnchanged(ctx, id, updated, data.Blocks[id].Content)
		} else {
			err = source.Client.UpdateBlock(ctx, id, updated)
		}
		if err != nil {
			outcome, outID, step := classifySaveError(err, id)
			if outID == "" {
				outID = id
			}
			return saveFinishedMsg{id: outID, content: content, err: err, outcome: outcome, repairStep: step}
		}
		return saveFinishedMsg{id: id, content: content}
	}
}

func newItemSaveCmd(ctx context.Context, data Data, sourceName, page string, createPage bool, content string) tea.Cmd {
	return func() tea.Msg {
		source, found := findSource(data, sourceName)
		if !found || source.Client == nil {
			return saveFinishedMsg{content: content, err: fmt.Errorf("no task source for graph %q", sourceName)}
		}
		pageCreated := false
		if createPage {
			if _, err := source.Client.CreatePage(ctx, page); err != nil {
				if p, pageErr := source.Client.Page(ctx, "", page); pageErr != nil || p == nil {
					outcome, id, step := classifySaveError(err, "")
					return saveFinishedMsg{id: id, content: content, err: err, outcome: outcome, repairStep: step}
				}
			} else {
				pageCreated = true
			}
		}
		block, err := source.Client.AppendBlock(ctx, page, content)
		if err == nil && block == nil {
			err = errors.New("backend returned no block")
		}
		if err != nil {
			if pageCreated {
				err = fmt.Errorf("page %q was created, but appending the task failed: %w", page, err)
			}
			fallbackID := ""
			if block != nil {
				fallbackID = block.UUID
			}
			outcome, id, step := classifySaveError(err, fallbackID)
			if outcome == saveOutcomeFailed && block != nil && block.UUID != "" {
				outcome = saveOutcomePartial
				id = block.UUID
				step = graph.WriteStepStatus
			}
			return saveFinishedMsg{id: id, content: content, err: err, pageCreated: pageCreated, outcome: outcome, repairStep: step}
		}
		return saveFinishedMsg{id: block.UUID, content: content, pageCreated: pageCreated}
	}
}

func reloadCmd(ctx context.Context, reload func(context.Context) (Data, error)) tea.Cmd {
	return func() tea.Msg {
		d, err := reload(ctx)
		return reloadedMsg{data: d, err: err}
	}
}
