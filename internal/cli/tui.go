package cli

import (
	"context"
	"os"

	"github.com/charmbracelet/x/term"

	"github.com/aries1980/lodo/internal/theme"
	"github.com/aries1980/lodo/internal/tui"
)

var ttyCheck = func() bool {
	return isTTY(os.Stdin) && isTTY(os.Stdout)
}

func isTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	return term.IsTerminal(f.Fd())
}

func tuiTheme(disableColors bool, th theme.Theme) theme.Theme {
	if th.Concrete {
		return th
	}
	if disableColors || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" || !ttyCheck() {
		return theme.For(theme.Concrete)
	}
	return th
}

func runTUI(ctx context.Context, opts *options, ov configOverrides) error {
	cmd, err := prepare(ctx, opts, ov, false, "tui")
	if err != nil {
		return fail(err)
	}
	defer cmd.close()

	data, err := tui.Load(ctx, cmd.cfg, cmd.sources)
	if err != nil {
		return fail(err)
	}
	reload := func(ctx context.Context) (tui.Data, error) {
		return tui.Load(ctx, cmd.cfg, cmd.sources)
	}
	if err := tui.RunProgram(ctx, data, reload, tuiTheme(opts.disableColors, cmd.theme)); err != nil {
		return fail(err)
	}
	cmd.finish(nil)
	return nil
}
