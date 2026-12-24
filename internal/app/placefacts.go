package app

// This file is what the settings place's editors offer that isn't in the
// settings: the roles there are, and the models sessions have used.

import (
	"encoding/json"
	"log"
	"os"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

type placeFacts struct {
	models []modelRow
	roles  []string
}

// readFacts reads them. A test has its own.
var readFacts = func() (f placeFacts) {
	all, err := roles.List(paths.Roles())
	if err != nil {
		log.Printf("app: reading the roles for the settings: %v", err) // the others are listed
	}
	for _, r := range all {
		if r.Name != roles.Harness {
			f.roles = append(f.roles, r.Name)
		}
	}
	tabs, err := store.LoadTabs(paths.Tabs())
	if err != nil {
		log.Printf("app: reading which models have been used: %v", err)
	}
	var closed []struct {
		Record store.TabRecord `json:"record"`
	}
	if data, err := os.ReadFile(paths.Closed()); err == nil {
		_ = json.Unmarshal(data, &closed) // it's only for more names
	}
	for _, c := range closed {
		tabs = append(tabs, c.Record)
	}
	f.models = modelsOf(tabs)
	return f
}

// modelsOf is the models that tabs' sessions ran, each once, with the size
// InOut went by for the first that has one.
func modelsOf(tabs []store.TabRecord) (out []modelRow) {
	for _, t := range tabs {
		if t.Claude == nil || t.Claude.Model == "" {
			continue
		}
		i := slices.IndexFunc(out, func(r modelRow) bool { return r.id == t.Claude.Model })
		if i < 0 {
			i, out = len(out), append(out, modelRow{id: t.Claude.Model})
		}
		if out[i].now == 0 {
			out[i].now = t.Claude.Context.Window
		}
	}
	return out
}

// placeFactsRead reads them behind the keys, as the place opens.
func (m *Model) placeFactsRead() {
	var f placeFacts
	p := m.settingsPage
	m.later(fileWork{apart: true, do: func() error { f = readFacts(); return nil }, then: func(m *Model, _ error) tea.Cmd {
		p.facts = f
		if m.placeShowing() {
			m.placeTook()
		}
		return nil
	}})
}
