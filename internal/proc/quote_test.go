package proc

import "testing"

func TestQuote(t *testing.T) {
	for _, c := range []struct{ arg, want string }{
		{"go", "go"},
		{"test", "test"},
		{"./...", "./..."},
		{"-race", "-race"},
		{"a=b", "a=b"},
		{"/usr/bin/tail", "/usr/bin/tail"},
		{"user@host:8080,x+y%", "user@host:8080,x+y%"},
		{"", "''"},
		{"two words", "'two words'"},
		{"it's", `'it'\''s'`},
		{"$HOME", "'$HOME'"},
		{"*.go", "'*.go'"},
		{"~/x", "'~/x'"},
		{"a;b", "'a;b'"},
		{"line\nbreak", "'line\nbreak'"},
		{`back\slash`, `'back\slash'`},
		{`"quoted"`, `'"quoted"'`},
	} {
		if got := Quote(c.arg); got != c.want {
			t.Errorf("Quote(%q) = %q, want %q", c.arg, got, c.want)
		}
	}
}

func TestJoin(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"go", "test", "-race", "./..."}, "go test -race ./..."},
		{[]string{"git", "commit", "-m", "Fix it's quoting"}, `git commit -m 'Fix it'\''s quoting'`},
		{[]string{"sh", "-c", "echo $1", ""}, "sh -c 'echo $1' ''"},
	} {
		if got := Join(c.args); got != c.want {
			t.Errorf("Join(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}
