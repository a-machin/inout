package repos

import (
	"slices"
	"strings"
)

// Label is what repo is called: its folder, with as many of the folders it's
// in as tell it from the others ("work/app" beside "/src/play/app"). The window
// and the server both use it, so a repo has one name everywhere.
func Label(repo string, others []string) string {
	parts := strings.Split(strings.Trim(repo, "/"), "/")
	for n := 1; n < len(parts); n++ {
		name := strings.Join(parts[len(parts)-n:], "/")
		if !slices.ContainsFunc(others, func(o string) bool { return o != repo && strings.HasSuffix(o, "/"+name) }) {
			return name
		}
	}
	return strings.Join(parts, "/")
}
