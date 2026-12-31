// Package onuse makes patterns when they're first used. Every inout command
// sets up every package before it starts, and few of them need these.
package onuse

import (
	"regexp"
	"sync"
)

// Pattern is expr, compiled the first time it's asked for.
func Pattern(expr string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(expr) })
}
