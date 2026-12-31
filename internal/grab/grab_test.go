package grab

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// screen is rows as a terminal cols wide shows them.
func screen(cols int, rows ...string) Screen {
	s := Screen{Cols: cols}
	for _, r := range rows {
		s.Rows = append(s.Rows, Row{Text: r, Wrapped: len([]rune(r)) >= cols})
	}
	return s
}

// found is what s has, each as "kind text".
func found(s Screen) []string {
	var out []string
	for _, t := range s.Things() {
		out = append(out, string(t.Kind)+" "+t.Text)
	}
	return out
}

func TestWhatCounts(t *testing.T) {
	for _, c := range []struct {
		row  string
		want []string
	}{
		// Links.
		{"See https://example.com/recipes/12.", []string{"link https://example.com/recipes/12"}},
		{"It's at localhost:5173/map, or http://localhost:8080.", []string{"link localhost:5173/map", "link http://localhost:8080"}},
		{"localhost is this computer", nil},
		{"https://example.com/a/very/long…", nil},

		// Files.
		{"Changed src/login/form.ts:88 and src/login/form.test.ts.", []string{"file src/login/form.ts:88", "file src/login/form.test.ts"}},
		{"form.ts:88:3: no such name", []string{"file form.ts:88:3"}},
		{"Read README.md, then (package.json)", []string{"file README.md", "file package.json"}},
		{"It's in /srv/recipes/photos and ~/recipes.", []string{"file /srv/recipes/photos", "file ~/recipes"}},
		{"Written in Node.js, and/or 1/2 of v1.2.3, e.g. this", nil},
		{"…/login/form.ts:88 and src/login/fo…", nil},
		{"package.json.bak-2", nil},
		{"/help shows the keys", nil},
		{"console.log(err)", nil},
		{"src/app/[id]/page.tsx and src/app/(shop)/page.tsx", nil},
		{"$HOME/bin/resize.sh", nil},
		{"src/*/form.ts and src/<name>/x.go", nil},
		{"the base-Dockerfile", nil},
		{"It's in “/srv/recipes/a.go” and </srv/b.go>", []string{"file /srv/recipes/a.go", "file /srv/b.go"}},
		{"    diff --git a/x/y.go b/x/y.go", []string{"file x/y.go", "file x/y.go"}},
		{"+++ b/src/login/form.ts", []string{"file src/login/form.ts"}},
		{"Edit the Makefile and .env", []string{"file Makefile", "file .env"}},

		// Branches.
		{"On branch main", []string{"branch main"}},
		{"Your branch is up to date with 'origin/main'.", []string{"branch origin/main"}},
		{"Switched to a new branch 'photos'", []string{"branch photos"}},
		{"I put it on the branch login-timeout for now", []string{"branch login-timeout"}},
		{"I made a branch for the photos", nil},
		{"The fix is on fix/login-timeout.", []string{"branch fix/login-timeout"}},
		{"[photos 4f1c09e] Resize photos", []string{"branch photos", "commit 4f1c09e"}},
		{"[photos (root-commit) 4f1c09e] Start", []string{"branch photos", "commit 4f1c09e"}},
		{"client/server, on/off, and branch 2 of 3, a feat/fix", nil},

		// Commits.
		{"commit 4f1c09e2b7a84d1c9e0f3a5b6c7d8e9f01234567", []string{"commit 4f1c09e2b7a84d1c9e0f3a5b6c7d8e9f01234567"}},
		{"commit 1234567 is all digits", []string{"commit 1234567"}},
		{"   ab12cd3..ef45ab6  main", []string{"commit ab12cd3", "commit ef45ab6"}},
		{"index 07494ad..e049ffa 100644", nil},
		{"    index 07494ad..e049ffa 100644", nil},
		{"1234567 rows, defaced, #4f1c09e, 0f3a9c1e-4b2d-4e8a-9c3b-1a2b3c4d5e6f", nil},
	} {
		if got := found(screen(120, c.row)); !slices.Equal(got, c.want) {
			t.Errorf("%q has\n %q, want\n %q", c.row, got, c.want)
		}
	}
}

func TestBranchesOfOpenSessions(t *testing.T) {
	s := screen(80, "Merged login-timeout into main; see recipes-login-timeout and login-timeout-2")
	s.Branches = []string{"login-timeout", "main", "4f1c09e"}
	// "main" is a word too often to count without git around it.
	if got, want := found(s), []string{"branch login-timeout"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCommandsAfterAPrompt(t *testing.T) {
	for _, c := range []struct {
		row, want string
		agent     bool // it counts in an agent's session too
	}{
		{"$ git commit -m 'a    b'", "git commit -m 'a    b'", true},
		{"~/recipes $ ls -l", "ls -l", true},
		{"$ npm test -- src/login/form.test.ts", "npm test -- src/login/form.test.ts", true},
		{"% git status", "git status", true},
		{"sam@laptop recipes % make photos", "make photos", true},
		{"[sam@laptop recipes]$ ls", "ls", true},
		{"(venv) sam@laptop:~/recipes$ python3 resize.py", "python3 resize.py", true},
		{"❯ git log --oneline", "git log --oneline", false},
		{"~/recipes main ❯ git log          14:02", "git log", false},
		{"➜  recipes git:(photos) ✗ npm start", "npm start", false},
		{"➜  recipes npm start", "npm start", false},
	} {
		s := screen(80, c.row)
		if got := found(s); !slices.Contains(got, "command "+c.want) {
			t.Errorf("%q has %q, want the command %q", c.row, got, c.want)
		}
		s.Agent = true
		if got := slices.Contains(found(s), "command "+c.want); got != c.agent {
			t.Errorf("%q in an agent's session: a command is %v, want %v", c.row, got, c.agent)
		}
	}
	for _, row := range []string{"$ ", "It cost $ 5", "50 % of them", "❯"} {
		if got := found(screen(80, row)); got != nil {
			t.Errorf("%q has %q", row, got)
		}
	}
}

func TestCommandsInAnAgentsSession(t *testing.T) {
	agent := func(rows ...string) []string {
		s := screen(80, rows...)
		s.Agent = true
		return found(s)
	}
	for _, c := range []struct {
		what string
		rows []string
		want []string
	}{
		{"a block", []string{"⏺ To try it:", "", "  # start it", "  npm run photos -- --small", "  git commit -m 'resize the photos'", "", "  Then look."},
			[]string{"command npm run photos -- --small", "command git commit -m 'resize the photos'"}},
		{"a tool call", []string{"⏺ Bash(npm test)", "  ⎿ ok"}, []string{"command npm test"}},
		{"one cut short", []string{"⏺ Bash(npm test && npm run a-very-long…)"}, nil},
		{"a sentence", []string{"", "  go to the settings", ""}, nil},
		{"a sentence's end", []string{"  You can check it with", "  git status", ""}, nil},
		{"one over several lines", []string{"", "  docker run \\", "    --rm recipes", ""}, nil},
		{"ones ending in a folder", []string{"", "  git add .", "  go build ./...", ""}, []string{"command git add .", "command go build ./..."}},
		{"one with a variable", []string{"", "  FOO=1 npm test", ""}, []string{"command FOO=1 npm test"}},
		{"one that goes on", []string{"", "  git add -A && git commit -m x &&", "  git push origin main", ""}, nil},
		{"words that are programs", []string{"", "  open questions remain", "", "  make tests pass first", "", "  code review next", ""}, nil},
		{"what the user typed", []string{"❯ make the photos smaller"}, nil},
	} {
		if got := agent(c.rows...); !slices.Equal(got, c.want) {
			t.Errorf("%s has %q, want %q", c.what, got, c.want)
		}
	}
	// In a shell a line that looks like one is output.
	if got := found(screen(80, "", "  npm run photos", "")); got != nil {
		t.Errorf("a shell's output has %q", got)
	}
}

// parts is where each thing is, as "text row:from-to row:from-to".
func parts(s Screen) []string {
	var out []string
	for _, t := range s.Things() {
		at := t.Text
		for _, p := range t.Parts {
			at += fmt.Sprintf(" %d:%d-%d", p.Row, p.From, p.To)
		}
		out = append(out, at)
	}
	return out
}

func TestWhereThingsAre(t *testing.T) {
	agent := screen(40,
		"  It's at https://example.com/recipes/ph",
		"  otos-2026/12 and there's more.")
	agent.Agent = true
	word := screen(40,
		"  It's at https://example.com/recipes/ph",
		"  and there's more.")
	word.Agent = true
	// Claude's own line for a command, broken between words and indented.
	broken := screen(40,
		"  ⎿  $ cd recipes; npm test -- --watch",
		"     src/login/form.test.ts",
		"     --small")
	broken.Agent = true
	ended := screen(40,
		"  It's at https://example.com/recipes/p.",
		"  src/a.go has it.")
	ended.Agent = true
	for _, c := range []struct {
		what string
		s    Screen
		want []string
	}{
		{"two on a row", screen(60, "On fix/login-timeout, commit 4f1c09e."), []string{"fix/login-timeout 0:3-20", "4f1c09e 0:29-36"}},
		{"after wide characters", screen(60, "日本 src/a.go"), []string{"src/a.go 0:5-13"}},
		{"a command of its own lines", broken, []string{"src/login/form.test.ts 1:5-27"}},
		{"a sentence that ends at the edge", ended, []string{"https://example.com/recipes/p 0:10-39", "src/a.go 1:2-10"}},
		{"over two rows", screen(20, "See https://example.", "com/recipes/12 now"), []string{"https://example.com/recipes/12 0:4-20 1:0-14"}},
		{"over three rows", screen(10, "https://ex", "ample.com/", "photos"), []string{"https://example.com/photos 0:0-10 1:0-10 2:0-6"}},
		{"a link the agent wrapped", agent, []string{"https://example.com/recipes/photos-2026/12 0:10-40 1:2-14"}},
		{"a link that ends at the edge", word, []string{"https://example.com/recipes/ph 0:10-40"}},
		{"after a rule across the screen", screen(10, strings.Repeat("─", 10), "$ ls"), []string{"ls 1:2-4"}},
	} {
		if got := parts(c.s); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.what, got, c.want)
		}
	}
}

// What's inside something else has no letter of its own.
func TestThingsDontOverlap(t *testing.T) {
	s := screen(80, "$ curl https://example.com/a/b.json -o out/b.json", "https://example.com/tree/fix/login-timeout/src/a.go")
	want := []string{"command curl https://example.com/a/b.json -o out/b.json", "link https://example.com/tree/fix/login-timeout/src/a.go"}
	if got := found(s); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestACommandClaudeWraps(t *testing.T) {
	s := screen(40,
		"  ⎿  $ cd recipes; npm test -- --watch",
		"     src/login/form.test.ts --reporter",
		"     dot",
		"",
		"⏺ Bash(cd recipes && npm run photos --",
		"      --small)")
	s.Agent = true
	want := []string{
		"cd recipes; npm test -- --watch src/login/form.test.ts --reporter dot 0:7-38 1:5-38 2:5-8",
		"cd recipes && npm run photos -- --small 4:7-38 5:6-13",
	}
	if got := parts(s); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

// Where the rows can't be joined for certain there's no command, and no crash.
func TestACommandThatCantBeJoined(t *testing.T) {
	for _, rows := range [][]string{
		{"  ⎿  $ curl example/" + strings.Repeat("r", 19), "     " + strings.Repeat("r", 30)}, // a word over two rows
		{"  ⎿  $ cd recipes", "     npm test"},                                                // its own two lines
		{"  $ docker run --rm --name photos", "  recipes npm test"},
		{"  $ git add -A &&", "  git push"},
	} {
		s := screen(40, rows...)
		s.Agent = true
		if got := parts(s); len(got) > 0 {
			t.Errorf("%q gives %q; want nothing", rows, got)
		}
	}
	s := screen(40, "  ⎿ \u00a0$ npm test -- src", "     \u00a0")
	s.Agent = true
	if got, want := parts(s), []string{"npm test -- src 0:7-22"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
