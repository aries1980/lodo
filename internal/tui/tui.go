package tui

import (
	"context"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aries1980/lodo/internal/theme"
)

func RunProgram(ctx context.Context, data Data, reload func(context.Context) (Data, error), th theme.Theme) error {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := NewModel(sessionCtx, data, reload, th)
	m.cancel = cancel
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(sessionCtx))
	final, err := p.Run()
	if model, ok := final.(Model); ok && model.pendingTmp != "" {
		_ = os.Remove(model.pendingTmp)
	}
	return err
}
