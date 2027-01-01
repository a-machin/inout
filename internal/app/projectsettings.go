package app

import (
	"fmt"
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// projectAbout is what project id is about, as its own settings say, on one
// line. set is whether anybody has said: one set to nothing is meant to be empty.
func (m *Model) projectAbout(id string) (about string, set bool) {
	for i := range m.projectSettings {
		p := &m.projectSettings[i]
		if p.ID != id {
			continue
		}
		for _, v := range p.Settings {
			if about, ok := v.Project.(string); ok && v.Name == "about" {
				return cleanWhole(about), true
			}
		}
		break
	}
	return "", false
}

// projectSettingsArrived keeps every project's settings, and says in the
// strip what is newly wrong in a project's file, naming the project.
func (m *Model) projectSettingsArrived(now []protocol.ProjectSettings) {
	was := map[string][]string{}
	for _, p := range m.projectSettings {
		was[p.ID] = p.Problems
	}
	m.projectSettings = now
	m.later(fileWork{}) // the list of changes has it
	if m.placeShowing() {
		m.placeTook()
	}
	var said []string
	for _, p := range now {
		for _, problem := range p.Problems {
			if !slices.Contains(was[p.ID], problem) {
				said = append(said, cleanLine(p.Name)+"'s "+problem)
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
