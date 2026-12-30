package app

// This file is setting a project's usage budget from the palette: the bottom
// bar asks for the figure, as it does for a tab's new name. The server holds
// the project to it (its budget.go).

import (
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
)

// askBudget asks at what share of the week the project A is in should stop.
func (m *Model) askBudget() {
	p := m.viewed()
	if p == "" {
		m.notice = "A budget is for a project, and this is the top level"
		return
	}
	now := ""
	for _, s := range m.projectSettings {
		if s.ID != p {
			continue
		}
		for _, v := range s.Settings {
			if n, ok := wholeNumber(v.Value); ok && v.Name == "weekBudget" && n > 0 {
				now = strconv.Itoa(n)
			}
		}
	}
	m.mode, m.budgeting, m.carrying = modeRename, p, nil
	m.input, m.refused = NewInput(now, m.set.Vim), refusal{}
}

// fieldWords is what goes before the text asked for in the bottom bar.
func (m *Model) fieldWords() string {
	if m.carrying != nil {
		return "Carry on at "
	}
	if m.budgeting != "" {
		return "Stop at what % of weekly usage? "
	}
	return "Rename "
}

// refusal is why what A typed in the bottom bar can't be taken. It's shown
// beside the field, which stays open, until the text is changed.
type refusal struct{ typed, why string }

// refusedHelp is that beside the field, "" for nothing.
func (m *Model) refusedHelp() string {
	if m.refused.why == "" || m.input.Value() != m.refused.typed {
		return ""
	}
	return " · " + m.refused.why
}

// setBudget sends what A typed for the project, or gives why it can't be.
// Nothing typed leaves it be.
func (m *Model) setBudget(project, typed string) (refused string) {
	typed = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(typed), "%"))
	if typed == "" {
		return ""
	}
	n, err := strconv.Atoi(typed)
	if err != nil || n < 0 || n > 100 {
		return "0 to 100, 0 for none"
	}
	m.send(protocol.Message{Type: protocol.TypeProjectSet, Project: project, Name: "weekBudget", Text: strconv.Itoa(n)})
	name := cleanWhole(m.projectName(project))
	if n == 0 {
		m.notice = name + " has no budget now"
		return ""
	}
	m.notice = name + " stops at " + strconv.Itoa(n) + "% of weekly usage"
	return ""
}

// budgetOf is what the budget of project has done, "" for nothing.
func budgetOf(projects []protocol.ProjectInfo, project string) string {
	for _, p := range projects {
		if p.ID == project && project != "" {
			return cleanWhole(p.Budget)
		}
	}
	return ""
}
