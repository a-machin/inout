package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

// takeValue are go test's flags whose value can be the next argument.
var takeValue = strings.Fields(`run skip count timeout parallel p cpu shuffle tags vet mod modfile overlay pkgdir
	covermode coverpkg coverprofile cpuprofile memprofile memprofilerate blockprofile blockprofilerate mutexprofile
	mutexprofilefraction trace outputdir o benchtime ldflags gcflags asmflags gccgoflags compiler buildmode
	installsuffix toolexec pgo C`)

// noMatter are those that don't change whether a test passes, or that say which
// tests run.
var noMatter = strings.Fields("run skip timeout v json failfast buildvcs trimpath")

// testFlags is the flags of command, a go test, and of GOFLAGS that can change
// whether a test passes, such as -race and -tags, in one order and one form. It
// is never nil. What is after -args is last, as it was typed.
func testFlags(command []string) []string {
	flags := []string{}
	take := func(args []string) (after []string) {
		for i := 0; i < len(args); i++ {
			if !strings.HasPrefix(args[i], "-") {
				continue // a package
			}
			name, value, has := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
			name = strings.TrimPrefix(name, "test.")
			if name == "args" {
				return append([]string{"-args"}, args[i+1:]...)
			}
			if !has && slices.Contains(takeValue, name) && i+1 < len(args) {
				i++
				value, has = args[i], true
			}
			switch {
			case slices.Contains(noMatter, name), name == "count" && value == "1", value == "false":
				continue
			case has && value != "true":
				name += "=" + value
			}
			flags = append(flags, "-"+name)
		}
		return nil
	}
	take(strings.Fields(os.Getenv("GOFLAGS")))
	after := take(command[slices.Index(command, "test")+1:])
	slices.Sort(flags)
	return append(slices.Compact(flags), after...)
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./=,:@%+-]+$`)

// shown is flags as they'd be typed in a shell.
func shown(flags []string) string {
	var out []string
	for _, f := range flags {
		if !plainWord.MatchString(f) {
			f = "'" + strings.ReplaceAll(f, "'", `'\''`) + "'"
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}
