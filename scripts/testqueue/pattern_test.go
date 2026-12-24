package testqueue

import (
	"os/exec"
	"strings"
	"testing"
)

// run is the script with args of the test's own.
func (s *script) run(args ...string) (out string, code int) {
	cmd := exec.Command("../test", args...)
	cmd.Env = s.env
	b, _ := cmd.CombinedOutput()
	return string(b), cmd.ProcessState.ExitCode()
}

// Go splits a pattern at each | before it reads the flags at its start, so
// they count for the first part only and the run passes with most left out.
func TestScriptRefusesFlagsThatCountForOnePart(t *testing.T) {
	s := newScript(t)
	for _, c := range []struct {
		args []string
		say  string // what it says to write
	}{
		{[]string{"-run", "(?i)a|b|c"}, "-run '(?i)(a|b|c)'"},
		{[]string{"-run=(?i)a|b"}, "-run '(?i)(a|b)'"},
		{[]string{"--run", "(?i)a|b"}, "--run '(?i)(a|b)'"},
		{[]string{"-test.run", "(?i)a|b"}, "-test.run '(?i)(a|b)'"},
		{[]string{"-test.run=(?i)a|b"}, "-test.run '(?i)(a|b)'"},
		{[]string{"-skip", "(?i)a|b"}, "-skip '(?i)(a|b)'"},
		{[]string{"-skip=(?i)a|b"}, "-skip '(?i)(a|b)'"},
		{[]string{"-run", "A", "-count=1", "-skip", "(?is)a|b"}, "-skip '(?is)(a|b)'"},
		{[]string{"-run", "(?i)(a|b)|c"}, "-run '(?i)((a|b)|c)'"},
		{[]string{"-run", `(?i)[|]a\|b|c`}, `-run '(?i)([|]a\|b|c)'`},
		{[]string{"-run", "(?i)a|(?i)b|c"}, "-run '(?i)(a|(?i)b|c)'"},
		// Go doesn't split at a / in brackets, so those would match nothing.
		{[]string{"-run", "(?i)TestA/x|TestB/y"}, "-run '(?i)TestA/(?i)x|(?i)TestB/(?i)y'"},
	} {
		out, code := s.run(append([]string{"./internal/some"}, c.args...)...)
		if code != 2 || !strings.Contains(out, "Write "+c.say+"\n") {
			t.Errorf("%q: exit %d, want 2 and %s, said:\n%s", c.args, code, c.say, out)
		}
		if strings.Contains(out, "go test") {
			t.Errorf("%q ran", c.args)
		}
	}
}

func TestScriptRunsOtherPatterns(t *testing.T) {
	s := newScript(t)
	for _, args := range [][]string{
		{"-run", "TestA"}, {"-run", "TestA|TestB"}, {"-run=a|b"},
		{"-run", "(?i)a"}, {"-run", "(?i)(a|b|c)"}, {"-run=(?i)(a|b)"}, {"-test.run", "(?i)(a|b)"},
		{"-run", "(?i)a|(?i)b"}, {"-run", "(?i:a|b)|c"}, {"-run", "(a|b)|c"},
		{"-run", `(?i)a\|b`}, {"-run", "(?i)a[|]b"},
		{"-run", "TestA/x"}, {"-run", "TestA/x|TestB/y"}, {"-run", "(?i)TestA/x"}, {"-run", "(?i)(a|b)/(x|y)"},
		{"-run", `TestA/"quoted name"`}, {"-run", "TestA/it's here|TestB"}, {"-run", ""},
		{"-skip", "(?i)(a|b)"}, {"-run", "TestA", "-args", "-run", "(?i)a|b"},
		{"-ldflags", "(?i)a|b"},
	} {
		out, code := s.run(append([]string{"./internal/some"}, args...)...)
		if code != 7 || !strings.Contains(out, "go test") {
			t.Errorf("%q: exit %d, want go's 7, said:\n%s", args, code, out)
		}
	}
}
