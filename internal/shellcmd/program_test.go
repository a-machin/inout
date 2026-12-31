package shellcmd

import (
	"errors"
	"strings"
	"testing"
)

// Program names what a command starts and nothing of what it's given, wherever
// in the command a secret is.
func TestProgramNamesNoArgument(t *testing.T) {
	const s = "hunter2madeup"
	was := lookPath
	t.Cleanup(func() { lookPath = was })
	lookPath = func(name string) (string, error) {
		if strings.Contains(" curl make echo docker cat ", " "+name+" ") {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("none")
	}
	for command, want := range map[string]string{
		"curl -H 'key: " + s + "' https://till.example": "curl",
		"/usr/bin/curl -u me:" + s:                      "curl",
		"./scripts/ring.sh " + s:                        "ring.sh",
		"PASS=" + s + " curl x":                         "curl",
		"PASS='a " + s + "' curl x":                     "curl",
		`PASS="a \" ` + s + `" curl x`:                  "curl",
		"PASS=$(cat " + s + ") curl x":                  "curl",
		"export PASS=" + s:                              "",
		"export PASS=" + s + "\ncurl x":                 "curl",
		"cd /work && PASS=" + s + " curl x":             "curl",
		"sudo -u " + s + " make":                        "make",
		"timeout 5 curl " + s:                           "curl",
		"echo " + s + " | docker login":                 "echo",
		"docker login <<< " + s:                         "docker",
		"docker login <<EOF\n" + s + "\nEOF":            "docker",
		"<<EOF cat\n" + s + "\nEOF":                     "cat",
		"# the password is\n# " + s + "\ncurl x":        "curl",
		"for p in " + s + " b; do curl $p; done":        "",
		"[ " + s + " = x ] && curl x":                   "",
		"case x in\n" + s + ") curl x;;\nesac":          "curl",
		"PASS=(a\n" + s + "\nb); curl x":                "curl",
		"f() { " + s + "; }; f":                         "",
		"$(echo " + s + ") x":                           "",
		"'" + s + "' x":                                 "",
		`"a ` + s + `" x`:                               "",
		"user:" + s + "@till.example":                   "",
		s:                                               "",
		"PASS=a\\\n" + s + " curl x":                    "curl",
		"read -s PASS <<< " + s:                         "",
		"((x=" + s + "))":                               "",
		"[[ " + s + " == a ]] || curl x":                "",
		"$'" + s + "' x":                                "",
		"!" + s:                                         "",
		"> " + s + " curl x":                            "curl",
		"TILL.KEY=ab/" + s:                              "",
		"KEY-ID=Zebra/" + s + " make":                   "",
		"arr[1]=x/" + s + " curl x":                     "",
		"https://u:p@till.example/" + s:                 "",
		"PASS=${X:-a b/" + s + " c} curl x":             "",
		"curl ${X:-a b/" + s + " c}":                    "curl",
		"scripts/ring " + s:                             "ring",
		"curl " + strings.Repeat("x", longest):          "",
		"":                                              "", "  \n ": "", "'": "", "\\": "",
	} {
		if got := Program(command); strings.Contains(got, "hunter2") || got != want {
			t.Errorf("%q: %q, want %q", command, got, want)
		}
	}
}
