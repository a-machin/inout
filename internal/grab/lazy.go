package grab

import (
	"regexp"
	"sync"
)

// pattern is a regular expression compiled when it's first asked for: every
// inout command starts this package, and only the window has a use for them.
type pattern func() *regexp.Regexp

func onUse(expr string) pattern {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(expr) })
}
