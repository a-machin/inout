package server

import (
	"os"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// What a session says as it stops is kept for a new agent, once: what it's
// given to do later doesn't replace it. One never asked leaves nothing.
func TestFinishUpKeepsWhereEachGotTo(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	other, _ := sessionTab(t, ts, dir, "1C1", claude.Done)
	srv.finishUp()
	repo := t.TempDir()
	stop := claude.Event{Name: "Stop", Cwd: repo, Reply: "Too soon"}
	if got := finishHook(t, srv, ts, one, "1B1", stop); got.Block == "" {
		t.Fatal("its first stop wasn't answered")
	}
	stop.Reply = "The import works. Next: the photos. password=hunter2hunter2"
	finishHook(t, srv, ts, one, "1B1", stop)
	r, _ := ts.listedRecord(one)
	var got string
	eventually(t, busy, "the file", func() bool {
		b, _ := os.ReadFile(leftFile(r))
		got = string(b)
		return got != ""
	})
	for _, want := range []string{"1B1", "The import works. Next: the photos.", repo, "s-1B1"} {
		if !strings.Contains(got, want) {
			t.Errorf("it has no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "hunter2") || strings.Contains(got, "Too soon") {
		t.Errorf("it has what it shouldn't:\n%s", got)
	}
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "what's the time?"})
	stop.Reply = "Ten past four."
	finishHook(t, srv, ts, one, "1B1", stop)
	srv.finishLeft.Wait()
	if b, _ := os.ReadFile(leftFile(r)); string(b) != got {
		t.Errorf("a later reply replaced it:\n%s", b)
	}
	finishHook(t, srv, ts, other, "1C1", claude.Event{Name: "Stop", Reply: "Done."})
	srv.finishLeft.Wait()
	o, _ := ts.listedRecord(other)
	if _, err := os.Stat(leftFile(o)); !os.IsNotExist(err) {
		t.Errorf("one that wasn't asked left a file: %v", err)
	}
}

// Work left in the background can end later with something shorter to say, and
// an idle main agent is only answering. Neither replaces what was left.
func TestFinishUpKeepsTheFirstOnly(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, _ := sessionTab(t, ts, dir, "main", claude.Done)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop", Running: 1, Reply: "The import works."})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop", Reply: "Tests passed."})
	finishHook(t, srv, ts, main, "main", claude.Event{Name: "UserPromptSubmit", Prompt: "what's the time?"})
	finishHook(t, srv, ts, main, "main", claude.Event{Name: "Stop", Reply: "Ten past four."})
	srv.finishLeft.Wait()
	r, _ := ts.listedRecord(one)
	if b, _ := os.ReadFile(leftFile(r)); !strings.Contains(string(b), "The import works.") {
		t.Errorf("it has %q", b)
	}
	m, _ := ts.listedRecord(main)
	if _, err := os.Stat(leftFile(m)); !os.IsNotExist(err) {
		t.Errorf("the idle main agent left a file: %v", err)
	}
}

// One that an error stopped after it was told leaves its file when it's
// started again and finishes.
func TestFinishUpKeepsItAfterAnError(t *testing.T) {
	srv, ts, dir := forumServer(t)
	one, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.finishUp()
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "PostToolUse", ToolName: "Edit"})
	finishHook(t, srv, ts, one, "1B1", cutOffs[1])
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "UserPromptSubmit", Prompt: "go on"})
	finishHook(t, srv, ts, one, "1B1", claude.Event{Name: "Stop", Reply: "The import works."})
	srv.finishLeft.Wait()
	r, _ := ts.listedRecord(one)
	if b, _ := os.ReadFile(leftFile(r)); !strings.Contains(string(b), "The import works.") {
		t.Errorf("it has %q", b)
	}
}

func TestLeftTitle(t *testing.T) {
	for want, r := range map[string]store.TabRecord{
		"1B1 Login page": {Key: "1B1", Name: "1B1 Login page"},
		"1B2 Login page": {Key: "1B2", Name: "Login page"},
		"Login page":     {Name: "Login page"},
		"Session":        {},
	} {
		if got := leftTitle(r); got != want {
			t.Errorf("%+v is called %q", r, got)
		}
	}
	r := store.TabRecord{ID: "abcdef123", Name: "Test password=zebra7"}
	if got := leftTitle(r) + leftFile(r); strings.Contains(got, "zebra7") {
		t.Errorf("its name gives the password: %q", got)
	}
}

// Every one of these is made up, and zebra7 is the part that mustn't be left.
func TestCleanSecrets(t *testing.T) {
	long := strings.Repeat("zebra7Q", 6)
	for _, text := range []string{
		"password=zebra7", "**Password:** zebra7", "`DB_PASSWORD`: `zebra7`", "| DB password | zebra7 |", "the password is zebra7",
		"password: correct horse zebra7", "DB_PASS=zebra7", "passphrase: zebra7", "api key: zebra7", "bot token = zebra7", "STRIPE_KEY=zebra7",
		"https://sam:zebra7@example.com/soup", "postgres://sam:zebra7@db/soup", "https://hooks.slack.com/" + "services/T0/B0/zebra7",
		"sk_" + "live_zebra7zebra7", "glpat" + "-zebra7zebra7", "AIza" + long, "hf_" + long, "12345678:" + long,
		"Password:\nzebra7", "**API key:**\n\n```\nzebra7\n```", "The password for staging is zebra7", "password `zebra7`", "user/pass: zebra7", "pass = zebra7",
		"DB pass: zebra7", "sudo pass is zebra7", "DBPASS=zebra7", `{"user":"sam","pass":"zebra7"}`, "`pass`: zebra7", "| DB pass | zebra7 |", "All tests pass: 42. DB pass: zebra7",
		"Password (staging): zebra7", "the password we use is zebra7", "set the password to zebra7", "Password -> zebra7", "Password:\n1. staging zebra7\n2. live zebra7",
		"| Password for staging | Site |\n|---|---|\n| zebra7 | Soup |", "Test pass: zebra7", "API keys: zebra7", "Passwords:\n- staging: zebra7\n- live: zebra7", "The password was changed to zebra7", "password for db.example.com is zebra7", "Password:\n\nzebra7",
		"| Site | Pass |\n|---|---|\n| Soup | zebra7 |",
		"| Site | Password |\n|---|---|\n| Soup | zebra7 |\n| Bread | zebra7 |",
		"-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\n\nzebra7", "-----BEGIN PRIVATE KEY-----\nzebra7\n-----END PRIVATE KEY-----",
	} {
		if got := cleanSecrets("Before.\n" + text); strings.Contains(got, "zebra7") || !strings.HasPrefix(got, "Before.") {
			t.Errorf("%q leaves %q", text, got)
		}
		hidden := strings.NewReplacer("zebra7", "zeb\u200cra7", "ass", "a\u200css").Replace(text)
		if got := unseen.Out(cleanSecrets("Before.\n" + hidden)); strings.Contains(got, "zebra7") {
			t.Errorf("%+q leaves %q", hidden, got)
		}
	}
	if got := cleanSecrets("key " + strings.Repeat("0a1b", 10)); strings.Contains(got, "0a1b") {
		t.Errorf("a hex key is left: %q", got)
	}
	if got := cleanSecrets("Tidied the credentials:\n\nNext: the photos."); !strings.Contains(got, "Next: the photos.") {
		t.Errorf("what comes after goes too: %q", got)
	}
	for _, text := range []string{
		"The password reset page works. Next: the photos.", "Token use: none unasked.", "Branch login-page at 6339924a, see internal/server/finishup.go:42.",
		"All tests pass: 42 of 42. Next: the photos.", "The first pass is done. Next: the photos.", "fail: 0, pass: 42. Next: the photos.",
		"Moved credentials to the vault. Next is the photos.", "Added password to the form; the branch is login. Next: the photos.", "The bypass is gone.", "The review pass is done. Next: the photos.", "Second read pass: two findings. Next: the photos.",
		"| Page | Password page |\n|---|---|\n| Soup | done |", "- Folder: /Users/sam/recipe-app", "https://example.com/soup?page=2",
	} {
		if got := cleanSecrets(text); got != text {
			t.Errorf("%q becomes %q", text, got)
		}
	}
}
