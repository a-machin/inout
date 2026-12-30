package shelltext

import (
	"strings"
	"testing"
)

func TestWhyNotSaysWhatStopsACommandBeingTyped(t *testing.T) {
	for command, want := range map[string]string{
		"npm run publish -- --episode 42 --at 18:00": "",
		"git show HEAD~2 && make demo":               "",
		"rg foo | wc -l":                             "",
		"echo 'a=1;b=2'":                             "",
		"":                                           "it's empty",
		" ls":                                        "there's a space at one end",
		"echo hi!":                                   "of the !",
		"make demo # quick":                          "of the #",
		"^old^new":                                   "of the ^",
		"r":                                          "r and fc",
		"ls; fc -e -":                                "r and fc",
		"echo caf\u00e9":                             "\u00e9 isn't on a plain keyboard",
		"echo a\u202eb":                              "can't be seen",
		"echo a\nb":                                  "can't be seen",
		"echo \x1b[2J":                               "can't be seen",
		strings.Repeat("a", 21):                      "",
	} {
		got := WhyNot(command, 50)
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("WhyNot(%q) = %q, want %q", command, got, want)
		}
	}
	if got := WhyNot(strings.Repeat("a", 51), 50); !strings.Contains(got, "longer than 50") {
		t.Errorf("too long gives %q", got)
	}
}
