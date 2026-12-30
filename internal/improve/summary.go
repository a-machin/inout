package improve

import (
	"regexp"
	"strconv"
	"strings"
)

// Summary is a run's summary.md. `inout improve ready` checks it and the
// Weekly suggestions tab shows it, both from here.
type Summary struct {
	Highlights []string
	HasChanges bool // there is a Changes section, maybe an empty one
	Changes    []Reason
	Unread     []string // the points under Changes that aren't a Reason
}

// Reason is why a change was made, by its file and its number there.
type Reason struct {
	Path string
	Hunk int
	Why  string
}

// reasonLine is a point under Changes: `path` hunk 2: the reason.
var reasonLine = regexp.MustCompile("^`([^`]+)`,? hunk (\\d+): *(\\S.*)$")

// ParseSummary reads a summary.md. A section starts at a line with ## and its
// name, in any case, and any other heading is passed over. A point starts
// with - or * at the start of a line, and lines right under it carry it on.
func ParseSummary(text string) Summary {
	var s Summary
	section := ""
	var points []string
	open := false // the last line was a point or carried one on
	end := func() {
		switch section {
		case "highlights":
			s.Highlights = append(s.Highlights, points...)
		case "changes":
			s.HasChanges = true
			for _, p := range points {
				m := reasonLine.FindStringSubmatch(p)
				if m == nil {
					s.Unread = append(s.Unread, p)
					continue
				}
				n, _ := strconv.Atoi(m[2])
				s.Changes = append(s.Changes, Reason{m[1], n, m[3]})
			}
		}
		points, open = nil, false
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if name, ok := strings.CutPrefix(line, "## "); ok {
			end()
			section = strings.ToLower(strings.TrimSpace(name))
			continue
		}
		point, ok := strings.CutPrefix(line, "- ")
		if !ok {
			point, ok = strings.CutPrefix(line, "* ")
		}
		switch {
		case ok:
			points, open = append(points, strings.TrimSpace(point)), true
		case line == "" || strings.HasPrefix(line, "#"):
			open = false
		case open:
			points[len(points)-1] += " " + strings.TrimSpace(line)
		}
	}
	end()
	return s
}
