package points

import (
	"regexp"
	"sync"
)

// onUse is a pattern made when it's first used, as every inout command, the
// hooks included, would otherwise make it as it starts.
func onUse(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}
