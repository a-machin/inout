package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// peekModel is the test popover's Bubble Tea model: the turn counts it could
// read, and a line saying how to close it.
type peekModel struct {
	counts map[string]int
}

func newPeek(counts map[string]int) peekModel { return peekModel{counts: counts} }

func (m peekModel) Init() tea.Cmd { return nil }

func (m peekModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc", "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m peekModel) View() tea.View {
	lines := []string{"Tally", ""}
	if len(m.counts) == 0 {
		lines = append(lines, "No turns counted yet")
	} else {
		total := 0
		for _, n := range m.counts {
			total += n
		}
		lines = append(lines, fmt.Sprintf("%d turns on %d tabs", total, len(m.counts)))
	}
	lines = append(lines, "", "esc closes")
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

// readPeekCounts reads the counts serve keeps in the plugin's data folder.
// With nothing readable it gives none.
func readPeekCounts(dir string) map[string]int {
	if dir == "" {
		return nil
	}
	return loadCounts(dir).byID
}

// runPeek is `tally peek`.
func runPeek(getenv func(string) string) error {
	_, err := tea.NewProgram(newPeek(readPeekCounts(getenv("INOUT_PLUGIN_DATA")))).Run()
	return err
}
