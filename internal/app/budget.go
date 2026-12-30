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
	m.input = NewInput(now, m.set.Vim)
}

// fieldWords is what goes before the text asked for in the bottom bar.
func (m *Model) fieldWords() string {
	if m.carrying != nil {
		return "Carry on at "
	}
	if m.budgeting != "" {
		return "Stop at what % of the week? "
	}
	return "Rename "
}

// setBudget sends what A typed for the project. Nothing typed leaves it be.
func (m *Model) setBudget(project, typed string) {
	typed = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(typed), "%"))
	if typed == "" {
		return
	}
	n, err := strconv.Atoi(typed)
	if err != nil || n < 0 || n > 100 {
		m.notice = "A budget is a whole number from 0 to 100, where 0 is none"
		return
	}
	m.send(protocol.Message{Type: protocol.TypeProjectSet, Project: project, Name: "weekBudget", Text: strconv.Itoa(n)})
	name := cleanWhole(m.projectName(project))
	if n == 0 {
		m.notice = name + " has no budget now"
		return
	}
	m.notice = name + " stops at " + strconv.Itoa(n) + "% of the week"
}

// budgetRoom is how many lines the Session block needs to say it in full.
const budgetRoom = 10

// budgetOf is what the budget of project has done, "" for nothing.
func budgetOf(projects []protocol.ProjectInfo, project string) string {
	for _, p := range projects {
		if p.ID == project && project != "" {
			return cleanWhole(p.Budget)
		}
	}
	return ""
}
