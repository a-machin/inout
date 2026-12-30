package record

import (
	"regexp"
	"sync"
)

// onUse is expr as a regular expression, compiled once, when it's first asked
// for: this package is in every inout process, hooks included, and few of them
// have anything to redact.
func onUse(expr string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(expr) })
}
