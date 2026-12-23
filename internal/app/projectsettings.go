package app

import (
	"fmt"
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// projectSettingsArrived keeps every project's settings, and says in the
// strip what is newly wrong in a project's file, naming the project.
func (m *Model) projectSettingsArrived(now []protocol.ProjectSettings) {
	was := map[string][]string{}
	for _, p := range m.projectSettings {
		was[p.ID] = p.Problems
	}
	m.projectSettings = now
	var said []string
	for _, p := range now {
		for _, problem := range p.Problems {
			if !slices.Contains(was[p.ID], problem) {
				said = append(said, p.Name+"'s "+problem)
			}
		}
	}
	switch n := len(said); {
	case n == 1:
		m.notice = said[0]
	case n > 1:
		m.notice = fmt.Sprintf("%s (and %d more)", said[0], n-1)
	}
}
