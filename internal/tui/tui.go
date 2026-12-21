package tui

import (
	"context"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/aries1980/lodo/internal/theme"
)

var newProgram = tea.NewProgram

func RunProgram(ctx context.Context, data Data, reload func(context.Context) (Data, error), th theme.Theme) error {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := NewModel(sessionCtx, data, reload, th)
	m.cancel = cancel
	p := newProgram(m, tea.WithContext(ctx))
	final, err := p.Run()
	if model, ok := final.(Model); ok && model.pendingTmp != "" {
		_ = os.Remove(model.pendingTmp)
	}
	return err
}
