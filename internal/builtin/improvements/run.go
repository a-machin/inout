package improvements

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// callWait is the longest one call waits for InOut.
const callWait = 5 * time.Second

// tabProgram is `inout builtin improvements tab`, run by InOut in the tab.
func tabProgram(_ []string, _ io.Reader, _, stderr io.Writer) int {
	tab := os.Getenv("INOUT_TAB_ID")
	if tab == "" {
		fmt.Fprintln(stderr, "inout builtin improvements tab runs in the Weekly suggestions tab, which InOut opens")
		return 1
	}
	bin, err := inoutBin()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	m := New(filepath.Join(paths.StateDir(), "improvements", "runs"), command{bin}, window{tab}, ColoursFrom(os.Getenv), after)
	m.Weekly = weeklySettings{}
	now := settings.Live(paths.Settings())
	m.Vim = func() bool { return now().Vim }
	m.Clock = func() string { return now().Clock }
	wheelstep.Use(func() int { return now().WheelLines })
	p := tabprog.New(tabprog.WithHints(m, tabprog.SendHints(tab)))
	defer tabprog.FollowTheme(tab, p)()
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// inoutBin is this build's program, which is INOUT_BIN when set.
func inoutBin() (string, error) {
	if bin := os.Getenv("INOUT_BIN"); bin != "" {
		return bin, nil
	}
	return os.Executable()
}

// window is Window through InOut's socket, as the tab with id tab.
type window struct{ tab string }

func (w window) call(op string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return client.Call(ctx, op, w.tab, args, out)
}

func (w window) Goto(tab string) error { return w.call("goto", map[string]string{"id": tab}, nil) }

func (w window) Open(tab string) (bool, error) {
	var tabs []struct {
		ID string `json:"id"`
	}
	if err := w.call("list", nil, &tabs); err != nil {
		return false, err
	}
	for _, t := range tabs {
		if t.ID == tab {
			return true, nil
		}
	}
	return false, nil
}

func (w window) EscUnused() error { return w.call("esc-unused", nil, nil) }
