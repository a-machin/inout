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
