package digest

import (
	"regexp"
	"sync"
)

// onUse is expr as a regular expression, compiled when it's first asked
// for: this package is in every inout process, and few of them make a digest.
func onUse(expr string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(expr) })
}
