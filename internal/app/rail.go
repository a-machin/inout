package app

// barSpan is the rows the entries from..to take with from the first shown:
// two a tab or project in the full bar, one in the rail, the sections'
// headings and break before them (sectionLines), and in the rail a rule
// between two tabs of different repos, none beside a project's row or the
// break.
func (m *Model) barSpan(entries []barEntry, from, to int, rail bool) int {
	per := 2
	if rail {
		per = 1
	}
	rows := 0
	for k := from; k <= to; k++ {
		sec := m.sectionLines(entries, k, from, rail)
		rows += len(sec) + per
		if !rail || k == from || len(sec) > 0 {
			continue
		}
		if a, b := entries[k-1], entries[k]; a.project == "" && b.project == "" && m.tabs[a.tab].Repo != m.tabs[b.tab].Repo {
			rows++
		}
	}
	return rows
}
