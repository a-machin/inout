package claude

import "testing"

// A description is kept unless it repeats something of the command's that could
// be a password.
func TestDescribes(t *testing.T) {
	const command = "mysql -u till -p'hunter2-Zebra' shop && ls internal/server"
	for said, kept := range map[string]bool{
		"Count the shop's sales":             true,
		"List internal/server":               true,
		"Open the till, then list the shop":  true,
		"Log in with password hunter2-Zebra": false,
		"Run mysql -u till -phunter2-Zebra":  false,
		"hunter2-Zebra.":                     false,
		"Try HUNTER2-ZEBRA":                  false,
		"Try hunter2\u200b-Zebra":            false,
		"mysql -u till":                      false,
		"Log in with the password shop":      false,
		"Log in, password: \"shop\"":         false,
		"":                                   false,
	} {
		if got := Describes(said, command); (got != "") != kept {
			t.Errorf("%q gives %q", said, got)
		}
	}
	for said, command := range map[string]string{"List all tools": "ls", "Run make for the till": "make"} {
		if Describes(said, command) == "" {
			t.Errorf("%q of %q is dropped", said, command)
		}
	}
}

func TestAskShown(t *testing.T) {
	for ask, want := range map[string]string{
		"approve Bash: cat /x hunter2":     "approve Bash: cat",
		"approve Bash: hunter2":            "approve Bash",
		"approve Update: /work/hunter2.go": "approve Update",
		"approve Edit Notebook":            "approve Edit Notebook",
		"approve KEY hunter2: x":           "",
		"approve KEY\u00a0hunter2: x":      "",
		"trust this folder":                "trust this folder",
		"Run `cat hunter2`?":               "Run",
		"Run cat hunter2?":                 "",
		"":                                 "",
	} {
		if got := AskShown(ask); got != want {
			t.Errorf("%q is shown as %q, want %q", ask, got, want)
		}
	}
}
