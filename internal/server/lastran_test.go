package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

func TestRanCommandLeavesSecretsOut(t *testing.T) {
	for want, args := range map[string][]string{
		"npm run dev":                   {"npm run dev", "", ""},
		"npm run dev …":                 {"npm", "run", "dev", "--host"},
		"make":                          {"/usr/bin/make"},
		"docker compose up …":           {"docker", "compose", "up", "web"},
		"mysql …":                       {"mysql", "-u", "root", "-phunter2"},
		"psql …":                        {"psql", "postgres://sam:pw@db/x"},
		"curl …":                        {"curl", "-H", "Authorization: Bearer abc", "https://x"},
		"env …":                         {"env", "TOKEN=abc", "make"},
		"vault login …":                 {"vault", "login", "hunter"},
		"redis-cli auth …":              {"redis-cli", "auth", "hunter"},
		"sshpass …":                     {"sshpass", "hunter"},
		"htpasswd …":                    {"htpasswd", "users", "sam", "hunter"},
		"python3 manage.py runserver …": {"python3", "/srv/app/manage.py", "runserver", "8000"},
		"bash deploy.sh":                {"bash", "./deploy.sh"},
		"tail …":                        {"tail", "-f", "log"},
		"claude …":                      {"claude", "--resume", "abc"},
		"echo …":                        {"echo", "hunter"},
		"printf …":                      {"/usr/bin/printf", "hunter"},
		"bw unlock …":                   {"bw", "unlock", "correct-horse-battery"},
		"vault unseal …":                {"vault", "unseal", "hunter"},
		"time echo …":                   {"time", "echo", "hunter"},
	} {
		if got := ranCommand(args); got != want {
			t.Errorf("%q is kept as %q, want %q", args, got, want)
		}
	}
	for _, args := range [][]string{nil, {""}, {"-zsh"}, {"/bin/sh", "-l"}, {"zsh"}, {"  "}, {"/x/My App"}} {
		if got := ranCommand(args); got != "" {
			t.Errorf("%q is kept as %q, want nothing", args, got)
		}
	}
}

// A shell that was lost comes back saying what last ran in it, which isn't
// run again, until something else runs. No argument that may be a secret is in
// any file InOut keeps.
func TestARestoredShellSaysWhatLastRan(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "")
	ran := func(ts *Tabs) (last, before string) {
		r := ts.Get(id).Record
		return r.LastRan, r.RanBefore
	}
	typeLine := func(ts *Tabs, line string) {
		ts.Get(id).Term.Paste(line)
		ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter})
		ts.setDraft(id, false) // as the server does for a key
	}
	typeLine(ts, "tail -f /dev/null hunter2")
	eventually(t, 10*time.Second, "the command to be noted", func() bool { last, _ := ran(ts); return last == "tail …" })
	savedSoon(t, "what ran", func(r []store.TabRecord) bool { return len(r) == 1 && r[0].LastRan == "tail …" })
	b, err := os.ReadFile(paths.Tabs())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hunter2") {
		t.Fatalf("tabs.json has the whole command: %s", b)
	}

	recs := saved(t)
	ts.CloseAll()
	eventually(t, 5*time.Second, "the holder to go", func() bool { return !answers(paths.HolderSocket(id)) })
	os.Remove(paths.HolderExit(id)) // lost, as by a Mac restart

	ts = newTabs(t)
	Start(ts, recs)
	if last, before := ran(ts); last != "" || before != "tail …" {
		t.Fatalf("back with last %q, before %q", last, before)
	}
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	shown := func() protocol.TabInfo { return srv.tabsMessage(ts.forWindows()).Tabs[0] }
	if got := shown().RanBefore; got != "tail …" {
		t.Fatalf("windows are told %q", got)
	}
	time.Sleep(infoEvery + 500*time.Millisecond)
	if tab := ts.Get(id); tab.Busy {
		t.Fatalf("it runs %q again", tab.Command)
	}
	if _, before := ran(ts); before != "tail …" {
		t.Fatalf("an idle shell forgot it: %q", before)
	}
	// Lost again before anything ran, it still says.
	if back, _ := ts.restored(ts.Get(id).Record); back.RanBefore != "tail …" {
		t.Fatalf("lost twice: %q", back.RanBefore)
	}

	typeLine(ts, "sleep 60")
	eventually(t, 10*time.Second, "the next command", func() bool { last, before := ran(ts); return last == "sleep …" && before == "" })
	closeAndWait(t, ts, id)
	if c := ts.closedInfo(); len(c) != 1 || c[0].LastRan != "sleep …" {
		t.Fatalf("the tab history has %+v", c)
	}
}

// A tab opened to run a command comes back as a shell that says what it was.
func TestARestoredCommandTabSaysWhatItRan(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	Start(ts, []store.TabRecord{{ID: "k1", Kind: "command", Cwd: dir, Argv: []string{filepath.Join("/bin", "sleep"), "60"}}})
	if r := ts.Get("k1").Record; r.Kind != "shell" || r.RanBefore != "sleep …" {
		t.Fatalf("back as %+v", r)
	}
}

// What a shell runs by itself as it starts, from its own files, leaves what
// ran before. The first thing the user types there takes its place.
func TestAShellsOwnStartIsntWhatRan(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "shell", dir, "")
	ts.update(id, func(r *store.TabRecord) bool { r.RanBefore = "npm run dev"; return true })
	tm := ts.Get(id).Term
	eventually(t, 10*time.Second, "the prompt", func() bool { return strings.TrimSpace(lastLines(tm, 24)) != "" })
	tm.Paste("sleep 60")
	tm.SendKey(uv.Key{Code: uv.KeyEnter})
	eventually(t, 10*time.Second, "sleep to run", func() bool { pid, _, _ := tm.Info(); return pid != 0 && pid != tm.ProgramPID() })
	ts.refreshInfo(id, tm)
	if r := ts.Get(id).Record; r.RanBefore != "npm run dev" || r.LastRan != "" {
		t.Errorf("before a key: %q, %q", r.LastRan, r.RanBefore)
	}
	ts.setDraft(id, false)
	ts.refreshInfo(id, tm)
	if r := ts.Get(id).Record; r.LastRan != "sleep …" || r.RanBefore != "" {
		t.Errorf("after one: %q, %q", r.LastRan, r.RanBefore)
	}
}
