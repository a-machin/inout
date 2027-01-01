package projectfolder

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/work"
)

var now = time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

// put writes text at path, making its folders.
func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// recipe is a state folder with one project, Recipe app. secret is put in each
// place somebody could have written one.
func recipe(t *testing.T, secret string) Source {
	t.Helper()
	in := t.TempDir()
	state, decisions := filepath.Join(in, "state"), filepath.Join(in, "decisions")
	dir := filepath.Join(state, "projects", "recipe-app")
	js := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	put(t, filepath.Join(state, "work.json"), `[{"id":"recipe-app","name":"Recipe app","created":1798000000,"ticket":"RA-1","repo":"/work/recipe"},
		{"id":"other","name":"Other"}]`)
	put(t, filepath.Join(dir, "settings.json"), `{"about":"Finds dinner","colour":"#88c0d0","agent":"claude","model":"haiku"}`)
	posts := []work.Post{
		{ID: "p1", At: 1798000100, From: work.From{Tab: "t1", Key: "1A1", Title: "Login page"}, Kind: "question", Text: "Which way?\n" + secret, Affects: []string{"main", "Search"}, Tabs: []string{"t9"}, Later: []string{"t9"}, NeedsUser: true},
		{ID: "p2", At: 1798000200, From: work.From{Key: "A"}, Kind: "decision", Text: "Yes, go <ahead> & do it", ReplyTo: "p1"},
		{ID: "p7", At: 1798000300, From: work.From{Tab: "t2", Key: "main", Title: "Shop", Home: "Shop", HomeID: "shop"}, Kind: "note", Text: "Hi", Summary: "A hello"},
	}
	var lines strings.Builder
	for _, p := range posts {
		lines.WriteString(js(p) + "\n")
	}
	put(t, filepath.Join(dir, "forum.jsonl"), lines.String()+`{"id":"p8","at":179`)
	put(t, filepath.Join(dir, "board.json"), js(map[string]any{"next": 9, "cards": []board.Card{
		{ID: "b2", Title: "Scale servings", Notes: "By half.\n" + secret, Column: "doing", By: board.From{Key: "A"}, On: "1A1", Added: 1798000001, Moved: 1798000002},
		{ID: "b5", Title: "Shopping list", Column: "todo", By: board.From{Tab: "t1", Key: "1A1", Title: "Login page"}, Added: 1798000003, Moved: 1798000003},
	}, "deleted": []any{map[string]any{"id": "b1", "title": "Gone", "column": "todo"}}}))
	put(t, filepath.Join(dir, "delivered.json"), `{}`)
	put(t, filepath.Join(dir, "notes.md"), "# Notes\n\nSalt last.\n"+secret+"\n")
	put(t, filepath.Join(state, "notes", "recipe-app.md"), "Mine alone\n")
	put(t, filepath.Join(dir, "plan.md"), "# Plan\n"+secret+"\n")
	put(t, filepath.Join(dir, "briefs", "1A1.md"), "Build the login page\n")
	put(t, filepath.Join(dir, "page", "one.png"), "\x89PNG")
	put(t, filepath.Join(dir, "page", "two.py"), "print()")
	put(t, filepath.Join(dir, ".claude", "settings.md"), "hidden")
	put(t, filepath.Join(dir, "node_modules", "x", "README.md"), "package")
	put(t, filepath.Join(state, "tabs.json"), `[
		{"id":"t1","name":"1A1 Login page","kind":"claude","cwd":"/work/recipe-login","project":"/work/recipe","claudeSession":"c1","projectId":"recipe-app","key":"1A1","title":"Login page","role":"builder","created":1798000010},
		{"id":"t5","name":"zsh","kind":"shell","cwd":"/work/recipe","projectId":"recipe-app","created":1798000011},
		{"id":"t6","name":"Elsewhere","kind":"claude","claudeSession":"c6","projectId":"other","created":1798000012}]`)
	put(t, filepath.Join(state, "tab-record.jsonl"), `{"at":1798000500000,"event":"closed","reason":"close_tab","record":{"id":"t2","name":"Search","kind":"claude","project":"/work/recipe","claudeSession":"c2","projectId":"recipe-app","created":1798000005,"worktree":{"dir":"/work/recipe-search","branch":"search"},"agentNotes":{"notes":["Uses an index"]},"closingAnswers":{"answers":["Nothing left"]}}}`+"\n")
	put(t, filepath.Join(decisions, "recipe-1234", "session-c1.json"), js(map[string]any{"title": "Login", "summary": "Builds the login page. " + secret,
		"now": map[string]any{"text": "Writing its tests"}, "plan": []any{map[string]any{"text": "Form", "status": "done"}, map[string]any{"text": "Tests", "status": "active", "steps": []any{map[string]any{"text": "One", "status": "todo"}}}},
		"links": []any{map[string]any{"url": "https://example.com/pull/1", "label": "PR", "state": "open"}}}))
	decision := func(id, session, state, section, more string) {
		put(t, filepath.Join(decisions, "recipe-1234", id+".json"), `{"id":"`+id+`","session":"`+session+`","project":"/work/recipe","state":"`+state+`","section":"`+section+`","kind":"choice","title":"Where `+id+` goes",
			"scenario":`+js("Sam signs in. "+secret)+`,"options":[{"id":1,"label":"Left","changes":"Moves it left","pros":["near"],"cons":["small"]},{"id":2,"label":"Right"}],"recommendation":{"option":1,"reason":"It's nearer"},"createdAt":"2026-12-24T10:0`+id[1:]+`:00Z"`+more+`}`)
	}
	decision("d1", "c1", "sent", "needs-you", `,"answer":{"option":2,"text":"Right, as on the phone","condition":"it fits","answeredAt":"2026-12-24T11:00:00Z"},"outcomes":[{"did":"Moved it"}]`)
	decision("d2", "c2", "open", "claudes-call", "")
	decision("d3", "c6", "sent", "needs-you", "")
	decision("d4", "c-forgotten", "sent", "needs-you", "")
	decision("d5", "c1", "clarity-check", "needs-you", "")
	decision("d6", "c-plugin-knows", "sent", "needs-you", "")
	put(t, filepath.Join(state, "plugin-data", "decisions", "sessions.json"), `{"sessions":{"c-plugin-knows":{"project":"recipe-app","seen":"2026-12-24T10:00:00Z"}}}`)
	return Source{State: state, Decisions: decisions, OS: "macOS", Version: "v1", Now: now,
		Branch: func(dir string) string { return "login" }, Remote: func(dir string) string { return "https://sam:pw12345@example.com/recipe.git" }}
}

func out(t *testing.T, g Gathered) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "recipe-project")
	if err := g.Write(t.Context(), to); err != nil {
		t.Fatal(err)
	}
	return to
}

// everything is every file's name and text under dir.
func everything(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		all[rel] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestAProjectIsWrittenOutToRead(t *testing.T) {
	g, err := recipe(t, "").Gather("recipe APP")
	if err != nil {
		t.Fatal(err)
	}
	to := out(t, g)
	all := everything(t, to)
	for name, words := range map[string][]string{
		"README.md":                  {"Recipe app", "2 files in page/", "--my-notes", "1 decision made in this repo"},
		"brief.md":                   {"Finds dinner", "RA-1", "https://example.com/recipe.git", "model: haiku"},
		"forum.md":                   {"p2: decision by you", "Yes, go <ahead> & do it", "p7: note by main Shop (from Shop)", "Replies to p1", "Needed you"},
		"board.md":                   {"To do (1)", "b2 Scale servings", "On it: 1A1", "Added by you"},
		"decisions.md":               {"Where d1 goes", "**You chose:** Right", "Right, as on the phone", "As long as: it fits", "by 1A1 Login page", "Moved it", "**Claude's call:** Left", "Why: It's nearer"},
		"notes.md":                   {"Salt last."},
		"files/plan.md":              {"# Plan"},
		"files/briefs/1A1.md":        {"login page"},
		"sessions/1a1-login-page.md": {"Builds the login page", "Branch: login", "Writing its tests", "[x] Form", "https://example.com/pull/1", "It was open"},
		"sessions/search.md":         {"Branch: search", "Uses an index", "Nothing left", "Closed: "},
	} {
		for _, w := range words {
			if !strings.Contains(all[name], w) {
				t.Errorf("%s hasn't %q:\n%s", name, w, all[name])
			}
		}
	}
	for name, text := range all {
		for _, no := range []string{"/work/recipe", "pw12345", "Mine alone", "Gone", `"t1"`, `"t9"`, "Where d3", "Where d4", "Where d5"} {
			if strings.Contains(text, no) {
				t.Errorf("%s has %q in it", name, no)
			}
		}
		if strings.Contains(name, "node_modules") || strings.Contains(name, ".claude") || strings.HasSuffix(name, ".png") {
			t.Errorf("%s was written out", name)
		}
		if fi, err := os.Stat(filepath.Join(to, name)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", name, fi.Mode(), err)
		}
	}
}

func TestTheUsersOwnNotesGoOnlyWhenAskedFor(t *testing.T) {
	s := recipe(t, "")
	s.MyNotes = true
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	if got := everything(t, out(t, g))["my-notes.md"]; got != "Mine alone\n" {
		t.Errorf("my-notes.md is %q", got)
	}
}

// planted is one of each kind of secret, and the part nobody may see. They're
// put together here so that nothing takes this file for a leak.
var planted = map[string][2]string{
	"a sentence":     {"The password is hunter2222.", "hunter2222"},
	"a variable":     {"DB_PASSWORD=hunter2222", "hunter2222"},
	"an option":      {"deploy --token hunter2222", "hunter2222"},
	"an AWS key":     {"AKIA" + "Q3EGRTZUIOPLKJHG", "Q3EGRTZUIOPLKJHG"},
	"a GitHub token": {"ghp_" + "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8", "a1B2c3D4e5"},
	"a bearer":       {"Authorization: Bearer abcdef1234567890", "abcdef1234567890"},
	"a sign-in":      {"postgres://sam:hunter2222@db.example.com/x", "hunter2222"},
	"a JWT":          {"eyJhbGciOiJIUzI1NiJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "dozjgNryP4J3"},
	"a Slack token":  {"xox" + "b-123456789012-abcdefGHIJKL", "abcdefGHIJKL"},
	"JSON":           {`{"api_key": "hunter2222"}`, "hunter2222"},
	"a passphrase":   {"passphrase: correct horse battery", "horse battery"},
	"an API key":     {"s" + "k-live-abc1234567890def", "abc1234567890def"},
}

func TestNoPlantedSecretGetsOut(t *testing.T) {
	if len(planted) != 12 {
		t.Fatalf("%d kinds", len(planted))
	}
	for kind, s := range planted {
		g, err := recipe(t, s[0]).Gather("recipe-app")
		if err != nil {
			t.Fatal(err)
		}
		all := everything(t, out(t, g))
		all["what's said"] = g.Says("~/recipe-project")
		for name, text := range all {
			if strings.Contains(text, s[1]) {
				t.Errorf("%s is in %s", kind, name)
			}
		}
		said := all["what's said"]
		for _, where := range []string{"post p1, line 2", "card b2's notes, line 2", "notes.md, line 4", "files/plan.md, line 2", "decisions.md, d1", "its summary"} {
			if !strings.Contains(said, where) {
				t.Errorf("%s: %q isn't said:\n%s", kind, where, said)
			}
		}
	}
}

func TestASecretInANameOrASettingIsLeftOut(t *testing.T) {
	s := recipe(t, "")
	dir := s.dir("recipe-app")
	put(t, filepath.Join(dir, "password=hunter2222.md"), "x")
	put(t, filepath.Join(dir, "settings.json"), `{"about":"The password is hunter2222"}`)
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range everything(t, out(t, g)) {
		if strings.Contains(name+text, "hunter2222") {
			t.Errorf("it's in %s", name)
		}
	}
	if len(g.About.Settings) != 0 || !strings.Contains(g.Says("x"), "the setting about") || !strings.Contains(g.Says("x"), "a file's name") {
		t.Errorf("settings %v, said:\n%s", g.About.Settings, g.Says("x"))
	}
}

func TestPlaceRefusesWhereItShouldNotGo(t *testing.T) {
	in := t.TempDir()
	put(t, filepath.Join(in, "full", "x"), "")
	put(t, filepath.Join(in, "file"), "")
	put(t, filepath.Join(in, "repo", ".git"), "gitdir: x")
	put(t, filepath.Join(in, "repo", "docs", "x"), "")
	put(t, filepath.Join(in, "state", "x"), "")
	put(t, filepath.Join(in, "decisions", "x"), "")
	put(t, filepath.Join(in, "home", ".git", "x"), "")
	_, err := os.Stat(filepath.Join(in, "STATE"))
	apart := err != nil // whether capitals make it another folder on this disk
	if err := os.Mkdir(filepath.Join(in, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(in, "repo"), filepath.Join(in, "link")); err != nil {
		t.Fatal(err)
	}
	for to, ok := range map[string]bool{"new": true, "empty": true, "home/new": true, "full": false, "file": false, "repo/docs/new": false, "link/new": false,
		"state/new": false, "state": false, "STATE/new": false, "decisions/new": false, "none/new": false} {
		got, err := Place(filepath.Join(in, to), filepath.Join(in, "home"), filepath.Join(in, "state"), filepath.Join(in, "decisions"))
		if to == "STATE/new" && apart {
			continue // there's no such folder to put it in
		}
		if (err == nil) != ok || ok && filepath.Base(got) != filepath.Base(to) {
			t.Errorf("%s: %q, %v", to, got, err)
		}
	}
}

// A write that fails part way leaves nothing where it was going.
func TestAWriteThatFailsLeavesNothing(t *testing.T) {
	in := t.TempDir()
	g := Gathered{Folder: Folder{Files: []File{{"a.md", "x"}, {"a.md", "y"}}}}
	if err := g.Write(t.Context(), filepath.Join(in, "out")); err == nil {
		t.Error("it was written")
	}
	if all, _ := os.ReadDir(in); len(all) != 0 {
		t.Errorf("left %v", all)
	}
}

func TestWhereThingsWereIsNotInWhyTheyWereLeftOut(t *testing.T) {
	s := recipe(t, "")
	for _, name := range []string{"notes.md", "shut.md"} {
		path := filepath.Join(s.dir("recipe-app"), name)
		put(t, path, "x")
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
	}
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	all := everything(t, out(t, g))
	for name, text := range all {
		if strings.Contains(text, s.State) {
			t.Errorf("%s has a path in it:\n%s", name, text)
		}
	}
	if !strings.Contains(all["README.md"], "files/shut.md: it can't be read") {
		t.Errorf("it isn't said:\n%s", all["README.md"])
	}
}

// data/ has all the pages do, for a program to go by.
func TestTheDataIsTheSame(t *testing.T) {
	g, err := recipe(t, "").Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	all := everything(t, out(t, g))
	var about About
	var cards boardFile
	var decisions []Decision
	var sessions []Session
	for name, to := range map[string]any{"project": &about, "board": &cards, "decisions": &decisions, "sessions": &sessions} {
		if err := json.Unmarshal([]byte(all["data/"+name+".json"]), to); err != nil {
			t.Fatal(name, err)
		}
	}
	var posts []work.Post
	for line := range strings.Lines(all["data/forum.jsonl"]) {
		var p work.Post
		if err := json.Unmarshal([]byte(line), &p); err != nil {
			t.Fatal(err)
		}
		posts = append(posts, p)
	}
	if about.InoutProject != 1 || about.Name != "Recipe app" || !reflect.DeepEqual(posts, g.Posts) || !reflect.DeepEqual(cards.Cards, g.Cards) || !reflect.DeepEqual(decisions, g.Decisions) || !reflect.DeepEqual(sessions, g.Sessions) {
		t.Errorf("data has %+v, %+v, %+v, %+v, %+v", about, posts, cards, decisions, sessions)
	}
	if len(posts) != 3 || len(cards.Cards) != 2 || len(decisions) != 3 || len(sessions) != 2 || g.Unplaced != 1 {
		t.Errorf("%d posts, %d cards, %d decisions, %d sessions, %d unplaced", len(posts), len(cards.Cards), len(decisions), len(sessions), g.Unplaced)
	}
}

func TestWhatCannotGoIsSaid(t *testing.T) {
	s := recipe(t, "")
	dir := s.dir("recipe-app")
	put(t, filepath.Join(dir, "odd.md"), "a\x00b")
	put(t, filepath.Join(dir, "latin.md"), strings.Repeat("\xe9a", 400<<10))
	put(t, filepath.Join(dir, "notes.md"), strings.Repeat("Salt. ", 200<<10))
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	said := g.Says("x")
	for _, w := range []string{"files/odd.md: it isn't text", "files/latin.md: it's over 1 MB", "the project's notes: it's over 1 MB", "Your own notes about"} {
		if !strings.Contains(said, w) {
			t.Errorf("no %q in:\n%s", w, said)
		}
	}
}

// A post can quote only the password of the one it corrects, without the words
// that gave it away there, or when that one can't be read.
func TestACorrectionsQuoteKeepsNoPassword(t *testing.T) {
	s := recipe(t, "")
	secret := "DB_PASSWORD=" + "hunter2222"
	var text strings.Builder
	for _, p := range []work.Post{{ID: "p1", Text: "It's quick. " + secret}, {ID: "p2", Text: "It's slow.", Corrects: "p1", Wrong: secret}, {ID: "p3", Text: "Rotated.", Corrects: "p1", Wrong: "hunter2222"},
		{ID: "p4", Text: "It's fast.", Corrects: "p1", Wrong: "It's quick."}, {ID: "p5", Text: "It's neither.", Corrects: "p1"}, {ID: "p6", Text: "Rotated.", Corrects: "p99", Wrong: "hunter2222"},
		{ID: "p7", Text: "Hidden in a code.", Corrects: "p1", Wrong: "\x1b]0;hunter2222\x07It's quick."}, {ID: "p8", Text: "Only what doesn't show.", Corrects: "p1", Wrong: "\u200b\u200b"}} {
		p.Kind, p.From, p.ReplyTo = "status", work.From{Key: "1A1"}, p.Corrects
		line, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		text.Write(append(line, '\n'))
	}
	put(t, filepath.Join(s.dir("recipe-app"), "forum.jsonl"), text.String())
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	all := everything(t, out(t, g))
	for name, text := range all {
		if strings.Contains(text, "hunter2222") {
			t.Errorf("the password is in %s", name)
		}
	}
	for _, w := range []string{`Corrects "DB_PASSWORD=[redacted]" in p1`, `Corrects "[redacted]" in p1`, `Corrects "It's quick." in p1`, "Takes back p1", `Corrects "[redacted]" in p99`} {
		if !strings.Contains(all["forum.md"], w) {
			t.Errorf("no %q in\n%s", w, all["forum.md"])
		}
	}
}

// What a link goes to may not be the project's, so none is followed.
func TestALinkIsNotFollowed(t *testing.T) {
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	put(t, elsewhere, `{"cards":[{"id":"b1","title":"Somebody's diary","column":"todo"}],"about":"Somebody's diary"}`)
	for name, stops := range map[string]bool{"notes.md": false, "extra.md": false, "forum.jsonl": true, "board.json": true, "settings.json": false} {
		s := recipe(t, "")
		path := filepath.Join(s.dir("recipe-app"), name)
		_ = os.Remove(path)
		if err := os.Symlink(elsewhere, path); err != nil {
			t.Fatal(err)
		}
		g, err := s.Gather("recipe-app")
		if stops {
			if err == nil || !strings.Contains(err.Error(), "a link to somewhere else") {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(name, err)
		}
		all := everything(t, out(t, g))
		for page, text := range all {
			if strings.Contains(text, "diary") {
				t.Errorf("%s: it's in %s", name, page)
			}
		}
		if !strings.Contains(all["README.md"], "it's a link to somewhere else") {
			t.Errorf("%s isn't said:\n%s", name, all["README.md"])
		}
	}
}

func TestAPipeIsNotWaitedFor(t *testing.T) {
	for _, name := range []string{"notes.md", "forum.jsonl", "board.json"} {
		s := recipe(t, "")
		pipe := filepath.Join(s.dir("recipe-app"), name)
		_ = os.Remove(pipe)
		if err := syscall.Mkfifo(pipe, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { _, _ = s.Gather("recipe-app"); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil { // lets it go
				f.Close()
			}
			t.Fatalf("it's still waiting for %s", name)
		}
	}
}

// A session's link to a file here is no use to anybody else, and says where
// things are.
func TestOnlyLinksToTheWebAreKept(t *testing.T) {
	s := recipe(t, "")
	put(t, filepath.Join(s.Decisions, "recipe-1234", "session-c1.json"), `{"summary":"Builds it","links":[{"url":"file:///work/recipe/x.html"},{"url":"https://example.com/a"},{"url":"javascript:x"}]}`)
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	if links := g.Sessions[1].Links; len(links) != 1 || links[0].URL != "https://example.com/a" || !strings.Contains(g.Says("x"), "2 links: not a web address") {
		t.Errorf("%+v, said:\n%s", links, g.Says("x"))
	}
}

func TestWhatIsPrintedHasNoEscapeCodes(t *testing.T) {
	s := recipe(t, "")
	put(t, filepath.Join(s.dir("recipe-app"), "a\x1b[2J", "x.txt"), "")
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	if said := g.Says("~/b\x1b[2J"); strings.Contains(said, "\x1b") || !strings.Contains(said, "<U+001B>") {
		t.Errorf("said %q", said)
	}
}

// Every string there is, in whatever field, so one that's added later is looked
// at too.
func TestNoFieldSkipsTheCheck(t *testing.T) {
	secret := "DB_PASSWORD=" + "hunter2222"
	n := 0
	var fill func(v reflect.Value, deep int)
	fill = func(v reflect.Value, deep int) {
		switch v.Kind() {
		case reflect.String:
			v.SetString(secret)
			n++
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem(), deep)
		case reflect.Struct:
			for i := range v.NumField() {
				fill(v.Field(i), deep)
			}
		case reflect.Slice:
			if v.Type().Elem().Kind() != reflect.Uint8 && deep < 6 { // a step has steps
				v.Set(reflect.MakeSlice(v.Type(), 1, 1))
				fill(v.Index(0), deep+1)
			}
		}
	}
	var f Folder
	fill(reflect.ValueOf(&f).Elem(), 0)
	c := &checker{}
	c.all("data/", reflect.ValueOf(&f).Elem())
	text, err := encoded(f)
	if err != nil || n < 60 || strings.Contains(text, "hunter2222") || len(c.left) < 60 {
		t.Errorf("%d fields, %d said, %v:\n%s", n, len(c.left), err, text)
	}
}

func TestAnOddFieldOfAPostIsChecked(t *testing.T) {
	s := recipe(t, "")
	secret := "password=" + "hunter2222"
	put(t, filepath.Join(s.dir("recipe-app"), "forum.jsonl"), `{"id":"p1","kind":"`+secret+`","replyTo":"`+secret+`","corrects":"`+secret+`","text":"x","from":{"key":"1A1"}}`+"\n")
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range everything(t, out(t, g)) {
		if strings.Contains(text, "hunter2222") {
			t.Errorf("it's in %s", name)
		}
	}
}

func TestAPasswordInTheNameIsNotInTheFoldersName(t *testing.T) {
	s := recipe(t, "")
	key := "s" + "k-live-abc1234567890def"
	put(t, filepath.Join(s.dir(key), "plan.md"), "x")
	for name, want := range map[string]string{key: "inout", "Recipe app": "recipe-app"} { // named for it still, and renamed since
		put(t, filepath.Join(s.State, "work.json"), `[{"id":"`+key+`","name":"`+name+`"}]`)
		g, err := s.Gather(key)
		if err != nil || g.ID != want || strings.Contains(g.Says("x"), "abc123") {
			t.Errorf("%q, %v, said:\n%s", g.ID, err, g.Says("x"))
		}
	}
}

// Every way a conversation or a tab can get from one project to another: it's in
// one of the two folders, never both.
func TestEachConversationIsInOneProject(t *testing.T) {
	const (
		closedHere = `{"at":1798000500000,"event":"closed","record":{"id":"t1","kind":"claude","claudeSession":"c1","projectId":"recipe-app","created":5}}` + "\n"
		movedHere  = `{"at":1798000400000,"event":"changed","record":{"id":"t1","kind":"claude","claudeSession":"c1","projectId":"recipe-app","created":5}}` + "\n"
	)
	for name, c := range map[string]struct {
		tabs, log, book string
		decision        string // its session and tab
		want            string // the project it's in
	}{
		"closed here, carried on there":       {`[{"id":"t7","kind":"claude","claudeSession":"c1","projectId":"other","created":9}]`, closedHere, "", `"session":"c1","tab":"t1"`, "other"},
		"closed in both, there last":          {`[]`, closedHere + `{"at":1798000600000,"event":"closed","record":{"id":"t7","kind":"claude","claudeSession":"c1","projectId":"other","created":9}}` + "\n", "", `"session":"c1","tab":"t1"`, "other"},
		"closed in both, here last":           {`[]`, `{"at":1798000300000,"event":"closed","record":{"id":"t7","kind":"claude","claudeSession":"c1","projectId":"other","created":9}}` + "\n" + closedHere, "", `"session":"c1","tab":"t7"`, "recipe-app"},
		"its tab moved, the plugin says here": {`[{"id":"t1","kind":"claude","claudeSession":"c1","projectId":"other","created":5}]`, movedHere, "recipe-app", `"session":"c1","tab":"t1"`, "other"},
		"its tab moved and has a new one":     {`[{"id":"t1","kind":"claude","claudeSession":"c9","projectId":"other","created":5}]`, movedHere, "", `"session":"c1","tab":"t1"`, "other"},
		"only its tab is known, and it moved": {`[{"id":"t1","kind":"claude","claudeSession":"c9","projectId":"other","created":5}]`, movedHere, "", `"session":"c-new","tab":"t1"`, "other"},
		"its tab was reopened there": {`[{"id":"t7","kind":"claude","claudeSession":"c9","projectId":"other","created":9}]`,
			closedHere + `{"at":1798000600000,"event":"reopened","as":"t7","record":{"id":"t1","kind":"claude","claudeSession":"c1","projectId":"recipe-app","created":5}}` + "\n", "", `"session":"c-new","tab":"t1"`, "other"},
		"only the plugin knows":     {`[{"id":"t1","kind":"claude","claudeSession":"c9","projectId":"recipe-app","created":5}]`, "", "other", `"session":"c1","tab":"t1"`, "other"},
		"it moved to the top level": {`[{"id":"t1","kind":"claude","claudeSession":"c1","created":5}]`, movedHere, "", `"session":"c1","tab":"t1"`, ""},
	} {
		s := recipe(t, "")
		put(t, filepath.Join(s.State, "tabs.json"), c.tabs)
		put(t, filepath.Join(s.State, "tab-record.jsonl"), c.log)
		put(t, filepath.Join(s.State, "plugin-data", "decisions", "sessions.json"), `{"sessions":{"c1":{"project":"`+c.book+`"}}}`)
		if c.book == "" {
			put(t, filepath.Join(s.State, "plugin-data", "decisions", "sessions.json"), `{}`)
		}
		put(t, filepath.Join(s.Decisions, "recipe-1234", "d8.json"), `{"id":"d8",`+c.decision+`,"project":"/work/recipe","title":"Where d8 goes"}`)
		put(t, filepath.Join(s.Decisions, "recipe-1234", "session-c1.json"), `{"summary":"The account of c1"}`)
		put(t, filepath.Join(s.dir("other"), "notes.md"), "x")
		for _, project := range []string{"recipe-app", "other"} {
			g, err := s.Gather(project)
			if err != nil {
				t.Fatal(err)
			}
			all, err := encoded(g.Folder)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(all, "Where d8 goes"); got != (project == c.want) {
				t.Errorf("%s: %s has the decision: %v", name, project, got)
			}
			if strings.Contains(c.decision, `"c1"`) {
				if got := strings.Contains(all, "The account of c1"); got != (project == c.want) {
					t.Errorf("%s: %s has the account: %v", name, project, got)
				}
			}
		}
	}
}

func TestASessionCarriedOnElsewhereSaysSo(t *testing.T) {
	s := recipe(t, "")
	put(t, filepath.Join(s.State, "tabs.json"), `[{"id":"t7","kind":"claude","claudeSession":"c2","projectId":"other","created":9}]`)
	g, err := s.Gather("recipe-app")
	if err != nil || len(g.Sessions) != 1 || !strings.Contains(g.Sessions[0].page(), "carried on in another session") {
		t.Errorf("%v, %+v", err, g.Sessions)
	}
}

func TestNothingIsWrittenInAProjectsFolderByItsLink(t *testing.T) {
	s := recipe(t, "")
	dir, moved := s.dir("recipe-app"), filepath.Join(t.TempDir(), "moved")
	if err := errors.Join(os.Rename(dir, moved), os.Symlink(moved, dir)); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{filepath.Join(moved, "out"), filepath.Join(dir, "out"), filepath.Join(moved, "briefs", "out")} {
		if _, err := Place(to, t.TempDir(), s.Keeps(filepath.Join(s.State, "none"))...); err == nil {
			t.Errorf("%s was allowed", to)
		}
	}
	if _, err := Place(filepath.Join(filepath.Dir(moved), "out"), t.TempDir(), s.Keeps(filepath.Join(s.State, "none"))...); err != nil {
		t.Errorf("beside it: %v", err)
	}
}

func TestAReposFilesAreNotTheProjects(t *testing.T) {
	s := recipe(t, "")
	put(t, filepath.Join(s.dir("recipe-app"), "checkout", ".git"), "gitdir: /x")
	put(t, filepath.Join(s.dir("recipe-app"), "checkout", "README.md"), "x")
	g, err := s.Gather("recipe-app")
	if err != nil || len(g.Files) != 2 || !strings.Contains(g.Says("x"), "checkout/: it's a git repo of its own") {
		t.Errorf("%d files, %v, said:\n%s", len(g.Files), err, g.Says("x"))
	}
}

// The pane keeps an answer that's half written beside its decision, as d1.draft.json.
func TestAHalfWrittenAnswerIsNotALostDecision(t *testing.T) {
	s := recipe(t, "")
	before, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(s.Decisions, "recipe-1234", "d1.draft.json"), `{"answer:/x/d1":"Only if"}`)
	g, err := s.Gather("recipe-app")
	if err != nil {
		t.Fatal(err)
	}
	if says := g.Says("x"); says != before.Says("x") || len(g.Decisions) != len(before.Decisions) || strings.Contains(says, "can't be read") {
		t.Errorf("%d decisions, said:\n%s", len(g.Decisions), says)
	}
}

// The tab's own file is of the last conversation it had.
func TestATabsNoteOfAConversationThatMovedStaysOut(t *testing.T) {
	for of, want := range map[string]bool{"c1": false, "c0": true, "": false} {
		s := recipe(t, "")
		repo := t.TempDir()
		put(t, filepath.Join(repo, ".nvim", "fterm", "notes", "n1.claude.json"), `{"summary":"The tab's note","session":"`+of+`"}`)
		put(t, filepath.Join(s.State, "tabs.json"), `[{"id":"t7","kind":"claude","claudeSession":"c1","projectId":"other","created":9}]`)
		rec := func(at, event, talk string) string {
			return `{"at":` + at + `,"event":"` + event + `","record":{"id":"t1","kind":"claude","claudeSession":"` + talk + `","projectId":"recipe-app","project":"` + repo + `","noteId":"n1","created":5}}` + "\n"
		}
		put(t, filepath.Join(s.State, "tab-record.jsonl"), rec("1798000400000", "opened", "c0")+rec("1798000500000", "closed", "c1"))
		g, err := s.Gather("recipe-app")
		if err != nil {
			t.Fatal(err)
		}
		all, _ := encoded(g.Folder)
		if len(g.Sessions) != 1 || strings.Contains(all, "The tab's note") != want {
			t.Errorf("of %q: %d sessions, has the note: %v", of, len(g.Sessions), !want)
		}
	}
}

// A tab's file is in InOut's own folder, or in the repo when that has the folder.
func TestATabsNoteIsFoundWhereInOutKeepsIt(t *testing.T) {
	for _, inRepo := range []bool{false, true} {
		s := recipe(t, "")
		repo := t.TempDir()
		if inRepo {
			if err := os.MkdirAll(filepath.Join(repo, ".nvim", "fterm", "notes"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		notes := paths.NotesIn(s.State, repo)
		if strings.HasPrefix(notes, s.State) == inRepo {
			t.Fatalf("notes are in %s", notes)
		}
		put(t, filepath.Join(notes, "n1.claude.json"), `{"summary":"The tab's note","session":"c0"}`)
		put(t, filepath.Join(s.State, "tabs.json"), `[]`)
		put(t, filepath.Join(s.State, "tab-record.jsonl"), `{"at":1798000400000,"event":"opened","record":{"id":"t1","kind":"claude","claudeSession":"c0","projectId":"recipe-app","project":"`+repo+`","noteId":"n1","created":5}}`+"\n")
		g, err := s.Gather("recipe-app")
		if err != nil {
			t.Fatal(err)
		}
		if all, _ := encoded(g.Folder); !strings.Contains(all, "The tab's note") {
			t.Errorf("in the repo %v: it isn't in the folder", inRepo)
		}
	}
}

// Whatever can't be read is said, or stops it: never left out in silence.
func TestNothingGoesMissingUnsaid(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(s Source) error
		says string // in what's said, or in the error
	}{
		"a list of tabs being written": {func(s Source) error {
			return os.WriteFile(filepath.Join(s.State, "tabs.json"), []byte(`[{"id":`), 0o600)
		}, "list of tabs can't be read"},
		"no record of closed tabs": {func(s Source) error { return os.Chmod(filepath.Join(s.State, "tab-record.jsonl"), 0) }, "closed tabs can't be read"},
		"half a decision": {func(s Source) error {
			return os.WriteFile(filepath.Join(s.Decisions, "recipe-1234", "d1.json"), []byte(`{"id":"d1","ti`), 0o600)
		}, "1 decision in the decisions folder: can't be read"},
		"a decisions folder that's shut": {func(s Source) error { return os.Chmod(s.Decisions, 0) }, "the decisions folder: it can't be opened"},
		"one repo's that's shut":         {func(s Source) error { return os.Chmod(filepath.Join(s.Decisions, "recipe-1234"), 0) }, "1 folder in the decisions folder: can't be opened"},
		"half an account": {func(s Source) error {
			return os.WriteFile(filepath.Join(s.Decisions, "recipe-1234", "session-c1.json"), []byte(`{"su`), 0o600)
		}, "what it was for: it's damaged"},
		"half the pane's list": {func(s Source) error {
			return os.WriteFile(filepath.Join(s.State, "plugin-data", "decisions", "sessions.json"), []byte(`{"se`), 0o600)
		}, "the decisions pane's list of sessions: it's damaged"},
		"a folder that's shut":    {func(s Source) error { return os.Chmod(filepath.Join(s.dir("recipe-app"), "briefs"), 0) }, "briefs/: it can't be opened"},
		"a link to a folder":      {func(s Source) error { return os.Symlink("/etc", filepath.Join(s.dir("recipe-app"), "etc")) }, "etc: it's a link to somewhere else"},
		"notes that aren't there": {func(s Source) error { return os.Remove(MyNotes(s.State, "recipe-app")) }, "you have none"},
	} {
		s := recipe(t, "")
		s.MyNotes = true
		if err := c.do(s); err != nil {
			t.Fatal(err)
		}
		g, err := s.Gather("recipe-app")
		said := g.Says("x")
		if err != nil {
			said = err.Error()
		}
		if !strings.Contains(said, c.says) {
			t.Errorf("%s: no %q in:\n%s", name, c.says, said)
		}
		_ = os.Chmod(filepath.Join(s.dir("recipe-app"), "briefs"), 0o700) // to be deleted
		_ = os.Chmod(s.Decisions, 0o700)
		_ = os.Chmod(filepath.Join(s.Decisions, "recipe-1234"), 0o700)
	}
}

func TestAReposNameIsNoReasonToLoseDecisions(t *testing.T) {
	s := recipe(t, "")
	if err := os.Rename(filepath.Join(s.Decisions, "recipe-1234"), filepath.Join(s.Decisions, "replay-kit-1234")); err != nil {
		t.Fatal(err)
	}
	if g, err := s.Gather("recipe-app"); err != nil || len(g.Decisions) != 3 {
		t.Errorf("%d decisions, %v", len(g.Decisions), err)
	}
}

func TestAProjectsFolderCanBeALink(t *testing.T) {
	s := recipe(t, "")
	dir, moved := s.dir("recipe-app"), filepath.Join(t.TempDir(), "moved")
	if err := errors.Join(os.Rename(dir, moved), os.Symlink(moved, dir)); err != nil {
		t.Fatal(err)
	}
	if g, err := s.Gather("recipe-app"); err != nil || len(g.Files) != 2 || len(g.Posts) != 3 {
		t.Errorf("%d files, %d posts, %v", len(g.Files), len(g.Posts), err)
	}
}

func TestStoppedPartWayLeavesNothing(t *testing.T) {
	in := t.TempDir()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := (Gathered{}).Write(ctx, filepath.Join(in, "out")); err == nil {
		t.Error("it was written")
	}
	if all, _ := os.ReadDir(in); len(all) != 0 {
		t.Errorf("left %v", all)
	}
}

func TestManyPasswordsAreNotSlow(t *testing.T) {
	c := &checker{}
	at := time.Now()
	for i := range 200000 {
		c.skip("files/keys.md, line "+strconv.Itoa(i), looksSecret)
	}
	// Looking through those before for each takes minutes, and this a moment.
	if took := time.Since(at); len(c.left) != 200000 || took > 10*time.Second {
		t.Errorf("%d in %v", len(c.left), took)
	}
}

// The list of saved commands isn't written out, and is named, not just counted.
func TestSavedCommandsAreSaidToBeLeftOut(t *testing.T) {
	s := recipe(t, "")
	put(t, filepath.Join(s.State, "projects", "recipe-app", "commands.json"), `[{"id":"c1","name":"Tests","text":"make test"}]`)
	g, err := s.Gather("Recipe app")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(g.About.LeftOut); !strings.Contains(string(b), "its saved commands") {
		t.Errorf("left out: %s", b)
	}
}
