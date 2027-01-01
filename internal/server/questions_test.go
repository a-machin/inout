package server

import (
	"strings"
	"testing"
)

// rowsFrom is screen's rows, with the cursor on the last.
func rowsFrom(screen string) ([]string, int) {
	rows := strings.Split(screen, "\n")
	return rows, len(rows) - 1
}

func TestShowsAsk(t *testing.T) {
	for screen, want := range map[string]bool{
		"Overwrite it?":                                       true,
		"Go on [y/N] ":                                        true,
		"Ok to proceed? (y) ":                                 true,
		"overwrite b? (y/n [n]) ":                             true,
		"Is this OK? (yes) ":                                  true,
		"delete all 3 files in /till [yn]? ":                  true,
		"Stage this hunk [y,n,q,a,d,e,p,?]? ":                 true,
		"Type DELETE to confirm: ":                            true,
		"Press RETURN to continue or any other key to abort:": true,
		"API token: ":                                         true,
		"? Where to put it\n> here":                           true,
		"◆  Go live\n│  ● Yes / ○ No\n└":                      true,
		"Are you sure?\n\n   Yes     No":                      true,
		"  ❯ Yes\n    No\n    Maybe":                          true,
		"a file\n~\n(END)":                                    false,
		">>> code = 1\n>>> ":                                  false,
		"why?\n1\n2\n3\n(gdb)":                                false,
		"$ npm start\nListening\nh for help":                  false,
		"● Test suite failed\nPASS  till.test.ts":             false,
		"❯ npm start\nListening":                              false,
		"Do you want to go on?\n  Only 'yes' will be accepted to approve.\n\n  Enter a value: ": true,
		"◆  Which one\n│  ○ Soup\n│  ● Bread\n└":                                                true,
		"Is it far?\nLast login: today\nsam@till:~$ ":                                           false,
		" ○ Compiling /soup ...\n ✓ Ready":                                                      false,
		" ❯ src/till.test.ts (3 tests | 1 failed)":                                              false,
		" ❯ till.ts:12:5":   false,
		"done (no changes)": false,
	} {
		if rows, at := rowsFrom(screen); showsAsk(rows, at) != want {
			t.Errorf("%q: want %v", screen, want)
		}
	}
}

func TestAsksSecret(t *testing.T) {
	for screen, want := range map[string]bool{
		"Password: ":                               true,
		"Password: ****":                           true,
		"[sudo] password for sam: ":                true,
		"This needs a one-time code.\nEnter OTP: ": true,
		"Verification code: ":                      true,
		"API key: ":                                true,
		"? What is your password? ":                true,
		"Enter your token › ":                      true,
		"◆  Enter a password:\n│  ••\n└":           true,
		"│ Enter your PIN:  │\n└───────────┘": true,
		"ZIP code: ":     false,
		"Country code: ": false,
		"Exit code: 1":   false,
		">>> if token:":  false,
		"sam@till's password:\nLast login: today\nsam@till:~$ ":                   false,
		"Password for user sam:\npsql (18.1)\nType \"help\" for help.\n\nshop=> ": false,
		"Password for 'https://sam@till.example': ":                               true,
		"Enter TILL_TOKEN: ":            true,
		"? Password: [input is hidden]": true,
		" ┌ API token ─────┐\n │                │\n └────────────────┘": true,
		"◆  Enter your API key\n│  ▪▪▪\n└": true,
		"<input type=\"password\">":        false,
		"sam@till ~/w/token> ":             false,
		"Your new API key:\nswordfish":     false,
		"Token saved.\nName: ":             false,
	} {
		if rows, at := rowsFrom(screen); asksSecret(rows, at) != want {
			t.Errorf("%q: want %v", screen, want)
		}
	}
}

func TestEditorAsks(t *testing.T) {
	for screen, want := range map[string]bool{
		"Swap file \"a\" already exists!\n[O]pen Read-Only, (E)dit anyway, (R)ecover, (D)elete it, (Q)uit, (A)bort: ": true,
		"/till/.nvimrc is not trusted.\n[i]gnore, (v)iew, (d)eny, (a)llow: ":                                          true,
		"~\nEnter encryption key: ": true,
		"Are you sure?\n~\n:wq":     false,
		"~\n/password:":             false,
		"password:\n~\n:":           false,
	} {
		if rows, at := rowsFrom(screen); editorAsks(rows, at) != want {
			t.Errorf("%q: want %v", screen, want)
		}
	}
	rows := strings.Split("password:\n[a]pple (b)anana\n~\n-- INSERT --", "\n")
	if editorAsks(rows, 1) || editorAsks(rows, 0) {
		t.Error("what's in the file counts")
	}
}

func TestBeganAnswer(t *testing.T) {
	for row, want := range map[string]bool{
		"Go on? [y/N] y":          true,
		"Go on? yes":              true,
		"Go on? [y/N] ":           false,
		"Go on? (yes/no) [no]: ":  false,
		"Go on? (yes/no) [no]: y": true,
		"Listening":               false,
	} {
		if beganAnswer(row) != want {
			t.Errorf("%q: want %v", row, want)
		}
	}
}
