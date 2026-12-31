package server

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// saysAt is a line of a transcript: what the agent said at a time.
func saysAt(at time.Time, text string) string {
	return lineAt(at, "assistant", map[string]any{"type": "text", "text": text})
}

// callsAt is one with a call to tool.
func callsAt(at time.Time, tool string, input map[string]any) string {
	return lineAt(at, "assistant", map[string]any{"type": "tool_use", "id": "t1", "name": tool, "input": input})
}

func lineAt(at time.Time, who string, part map[string]any) string {
	b, _ := json.Marshal(map[string]any{"type": who, "sessionId": "s-1B1", "uuid": fmt.Sprint(at.UnixNano(), part["type"]), "timestamp": at.UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"role": who, "content": []any{part}}})
	return string(b) + "\n"
}

// satIn is a line that says the session was then in dir.
func satIn(at time.Time, dir string) string {
	return strings.Replace(saysAt(at, "Here."), "{", `{"cwd":"`+dir+`",`, 1)
}

// limitAt is what Claude Code writes when a usage limit stops it.
func limitAt(at time.Time) string {
	line := strings.Replace(saysAt(at, "You've hit your weekly limit"), "{", `{"isApiErrorMessage":true,`, 1)
	return strings.Replace(line, `"role":`, `"model":"<synthetic>","role":`, 1)
}

// satOn is satIn with the branch checked out there.
func satOn(at time.Time, dir, branch string) string {
	return strings.Replace(satIn(at, dir), "{", `{"gitBranch":"`+branch+`",`, 1)
}

// wroteAt is a message to the agent. One with an origin isn't from a person.
func wroteAt(at time.Time, text, origin string) string {
	line := lineAt(at, "user", map[string]any{"type": "text", "text": text})
	line = strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(line) // as Claude Code writes them
	if origin != "" {
		line = strings.Replace(line, "{", `{"origin":{"kind":"`+origin+`"},`, 1)
	}
	return line
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func gitAt(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Sam", "-c", "user.email=sam@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// finisher is sleeper with the session in a worktree of its own, on a branch
// with nothing on it, and with nothing left to do.
func finisher(t *testing.T) (srv *Server, ts *Tabs, id, transcript, main, tree string) {
	t.Helper()
	srv, ts, id, transcript = sleeper(t)
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	transcripts(t, ts, "s-1B1")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, tree = filepath.Join(base, "shop"), filepath.Join(base, "shop-basket")
	if err := os.Mkdir(main, 0o700); err != nil {
		t.Fatal(err)
	}
	gitAt(t, main, "init", "-q", "-b", "main")
	for _, f := range []string{"a.txt", "b.txt"} {
		appendTo(t, filepath.Join(main, f), "one\n")
	}
	gitAt(t, main, "add", ".")
	gitAt(t, main, "commit", "-qm", "Start")
	gitAt(t, main, "worktree", "add", "-q", tree, "-b", "basket")
	appendTo(t, transcript, satIn(time.Now().Add(-3*time.Hour), tree)+saysAt(time.Now().Add(-2*time.Hour), "All done and merged."))
	return srv, ts, id, transcript, main, tree
}

func leftIn(srv *Server, id string) leftover {
	return srv.leftovers(context.Background(), []string{id}, true)[id]
}

func TestASessionWithNothingLeftIsFinished(t *testing.T) {
	srv, _, id, _, _, _ := finisher(t)
	l := leftIn(srv, id)
	if !l.finished() {
		t.Fatalf("left %q, unsure %q", l.Holds, l.Unsure)
	}
	if l.Memory == 0 {
		t.Error("it takes no memory")
	}
}

func TestAnAsleepSessionCanBeFinished(t *testing.T) {
	srv, _, id, _, _, _ := finisher(t)
	if got := srv.sleepIdle(later2h()); len(got) != 1 {
		t.Fatalf("put to sleep %v", got)
	}
	if l := leftIn(srv, id); !l.finished() {
		t.Fatalf("left %q, unsure %q", l.Holds, l.Unsure)
	}
}

// Each thing that keeps a session from being finished, by itself.
func TestWhatIsLeft(t *testing.T) {
	type setup struct {
		srv                            *Server
		ts                             *Tabs
		id, transcript, main, worktree string
	}
	record := func(change func(*store.TabRecord)) func(*testing.T, setup) {
		return func(_ *testing.T, s setup) {
			s.ts.update(s.id, func(r *store.TabRecord) bool {
				c := *r.Claude
				r.Claude = &c
				change(r)
				return true
			})
		}
	}
	write := func(path, text string) func(*testing.T, setup) {
		return func(t *testing.T, _ setup) {
			full := filepath.Join(decisionsDir(), "shop-1", path)
			if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// inMain has the session sitting in the checkout everyone shares.
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	inMain := func(t *testing.T, s setup) { appendTo(t, s.transcript, satIn(ago(2*time.Hour), s.main)) }
	for _, tc := range []struct {
		name          string
		do            func(*testing.T, setup)
		holds, unsure string // part of the one reason, "" for none
	}{
		{"working", record(func(r *store.TabRecord) { r.Claude.State = claude.Working }), "working", ""},
		{"waiting on a background command", record(func(r *store.TabRecord) { r.Claude.State, r.Claude.Background = claude.Working, 2 }), "left running", ""},
		{"asking", record(func(r *store.TabRecord) { r.Claude.State = claude.NeedsYou }), "waiting on the user", ""},
		{"flagged", record(func(r *store.TabRecord) { r.Claude.Look = "Which colour?" }), "waiting on the user", ""},
		{"flagged and seen", record(func(r *store.TabRecord) { r.Claude.LookFlagged = true }), "waiting on the user", ""},
		{"stopped by an error", record(func(r *store.TabRecord) { r.Claude.State = claude.Error }), "stopped part way", ""},
		{"stopped by the user", record(func(r *store.TabRecord) { r.Claude.State = claude.Paused }), "stopped part way", ""},
		{"half typed", func(t *testing.T, s setup) {
			paint(t, s.srv, s.id, rule+"\n❯ and then\n"+rule+"\n  ⏵⏵ plan mode on\n")
		}, "half typed", ""},
		{"a shell in its footer", func(t *testing.T, s setup) {
			paint(t, s.srv, s.id, rule+"\n❯ \n"+rule+"\n  ⏵⏵ auto mode on · 1 shell\n")
		}, "", "empty prompt"},
		{"a program it started", func(t *testing.T, s setup) {
			was := listProcesses
			t.Cleanup(func() { listProcesses = was })
			pid := s.ts.Get(s.id).Term.ProgramPID()
			listProcesses = func() ([]process, error) {
				return []process{{pid, 1, time.Hour, "claude"}, {999999, pid, time.Minute, "node"}}, nil
			}
		}, "a program it started", ""},
		{"its processes unknown", func(t *testing.T, s setup) {
			was := listProcesses
			t.Cleanup(func() { listProcesses = was })
			listProcesses = func() ([]process, error) { return nil, os.ErrPermission }
		}, "", "can't see what it's running"},
		{"a question", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Built it.\n\nShall I merge it? I'd say yes."))
		}, "asks something", ""},
		{"a question it answered", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Why did it fail? The port was taken.\n\nFixed now."))
		}, "", ""},
		{"resumed and cut short", func(t *testing.T, s setup) {
			record(func(r *store.TabRecord) { r.Claude.State = "" })(t, s)
			appendTo(t, s.transcript, callsAt(ago(time.Hour), "Bash", map[string]any{"command": "make"}))
		}, "stopped part way", ""},
		{"resumed and not used", record(func(r *store.TabRecord) { r.Claude.State = "" }), "", ""},
		{"a watch from before it was reopened", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, callsAt(ago(time.Hour), "Monitor", map[string]any{})+saysAt(ago(time.Hour), "Watching."))
		}, "", ""},
		{"a cron job", func(t *testing.T, s setup) {
			at := time.Now().Add(time.Second) // since its Claude started
			appendTo(t, s.transcript, callsAt(at, "CronCreate", map[string]any{})+saysAt(at, "Set."))
		}, "timer or watch", ""},
		{"no conversation", func(t *testing.T, s setup) {
			if err := os.Remove(s.transcript); err != nil {
				t.Fatal(err)
			}
		}, "couldn't be opened again", ""},
		{"its folder gone", record(func(r *store.TabRecord) { r.Cwd = "/gone/for/good" }), "", "folder has gone"},
		{"cleared", record(func(r *store.TabRecord) { r.Argv = []string{"claude", "--resume", "before"} }), "", "another conversation"},
		{"an open decision", write("d1.json", `{"session":"s-1B1","state":"open","title":"Which port?"}`), "1 decision still open for the user, \"Which port?\"", ""},
		{"a decision moved from another tab", write("d1.json", `{"session":"s-1B1","state":"open","title":"Which port?","tab":"other","movedFrom":"s-9"}`), "", "\"Which port?\", moved here from another session"},
		{"an answered decision", write("d1.json", `{"session":"s-1B1","state":"sent"}`), "", ""},
		{"an answer not sent yet", write("d1.json", `{"session":"s-1B1","state":"ready","section":"needs-you"}`), "1 decision still open", ""},
		{"a decision it took itself", write("d1.json", `{"session":"s-1B1","state":"open","section":"claudes-call"}`), "", ""},
		{"a program running in its float", func(t *testing.T, s setup) {
			tab, err := s.ts.New("command", t.TempDir(), "float", []string{"sleep", "60"})
			if err != nil {
				t.Fatal(err)
			}
			s.ts.update(tab.Record.ID, func(r *store.TabRecord) bool { r.FloatOf = s.id; return true })
		}, "running in its float", ""},
		{"somebody else's decision", write("d1.json", `{"session":"other","state":"open"}`), "", ""},
		{"a plan part done", write("session-s-1B1.json", `{"plan":[{"text":"a","status":"done"},{"text":"b","status":"todo"}]}`), "1 of 2 steps", ""},
		{"stopped by a usage limit, its state forgotten", func(t *testing.T, s setup) {
			record(func(r *store.TabRecord) { r.Claude.State = "" })(t, s)
			appendTo(t, s.transcript, wroteAt(ago(time.Hour), "Build it.", "")+limitAt(ago(time.Hour)))
		}, "stopped part way", ""},
		{"stopped by a usage limit after it said something", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "I'll look at the basket.")+limitAt(ago(time.Hour)))
		}, "stopped part way", ""},
		{"carried on after a usage limit", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, limitAt(ago(time.Hour))+wroteAt(ago(time.Hour), "Carry on.", "")+saysAt(ago(time.Hour), "All merged."))
		}, "", ""},
		{"a post for it", func(t *testing.T, s setup) { postFor(t, s.srv, "1B1") }, "1 forum post", ""},
		{"a post for all", func(t *testing.T, s setup) { postFor(t, s.srv, "all") }, "", ""},
		{"a post for it and all", func(t *testing.T, s setup) { postFor(t, s.srv, "1B1", "all") }, "1 forum post", ""},
		{"cleared and back in its first conversation", record(func(r *store.TabRecord) { r.SwitchedPID = r.Claude.PID }), "", "another conversation"},
		{"a conversation reopening can't find", record(func(r *store.TabRecord) { r.ClaudeSession = "s-gone" }), "couldn't be opened again", ""},
		{"a new file where git hides those", func(t *testing.T, s setup) {
			gitAt(t, s.main, "config", "status.showUntrackedFiles", "no")
			appendTo(t, filepath.Join(s.worktree, "c.txt"), "two\n")
		}, "1 file not committed in shop-basket", ""},
		{"a session under it", func(t *testing.T, s setup) {
			under, _ := sessionTab(t, s.ts, t.TempDir(), "1B2", claude.Done)
			s.ts.update(under, func(r *store.TabRecord) bool { r.Parent = s.id; return true })
		}, "under it", ""},
		{"a change in its worktree", func(t *testing.T, s setup) { appendTo(t, filepath.Join(s.worktree, "a.txt"), "two\n") }, "1 file not committed in shop-basket", ""},
		{"a new file in its worktree", func(t *testing.T, s setup) { appendTo(t, filepath.Join(s.worktree, "c.txt"), "two\n") }, "1 file not committed in shop-basket", ""},
		{"a commit that isn't merged", func(t *testing.T, s setup) {
			appendTo(t, filepath.Join(s.worktree, "a.txt"), "two\n")
			gitAt(t, s.worktree, "commit", "-qam", "Two")
		}, "1 commit on basket not in the main branch", ""},
		{"a commit that is merged", func(t *testing.T, s setup) {
			appendTo(t, filepath.Join(s.worktree, "a.txt"), "two\n")
			gitAt(t, s.worktree, "commit", "-qam", "Two")
			gitAt(t, s.main, "merge", "-q", "basket")
		}, "", ""},
		{"work in a worktree it isn't sitting in", func(t *testing.T, s setup) {
			inMain(t, s)
			file := filepath.Join(s.worktree, "a.txt")
			appendTo(t, file, "two\n")
			appendTo(t, s.transcript, callsAt(ago(2*time.Hour), "Edit", map[string]any{"file_path": file, "old_string": "x", "new_string": "y"})+saysAt(ago(2*time.Hour), "Done."))
		}, "1 file not committed in shop-basket", ""},
		{"its own change in the shared checkout", func(t *testing.T, s setup) {
			inMain(t, s)
			file := filepath.Join(s.main, "a.txt")
			appendTo(t, file, "two\n")
			appendTo(t, s.transcript, callsAt(ago(2*time.Hour), "Edit", map[string]any{"file_path": file, "old_string": "x", "new_string": "y"})+saysAt(ago(2*time.Hour), "Done."))
		}, "1 file not committed in shop", ""},
		{"a change in the shared checkout from after it", func(t *testing.T, s setup) {
			inMain(t, s)
			appendTo(t, filepath.Join(s.main, "a.txt"), "two\n")
		}, "", ""},
		{"a change in the shared checkout while it worked", func(t *testing.T, s setup) {
			inMain(t, s)
			file := filepath.Join(s.main, "a.txt")
			appendTo(t, file, "two\n")
			if err := os.Chtimes(file, ago(150*time.Minute), ago(150*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}, "", "may be its own"},
		{"a commit on a branch it left", func(t *testing.T, s setup) {
			gitAt(t, s.main, "switch", "-qc", "fix")
			appendTo(t, filepath.Join(s.main, "a.txt"), "two\n")
			gitAt(t, s.main, "commit", "-qam", "Two")
			gitAt(t, s.main, "switch", "-q", "main")
			appendTo(t, s.transcript, satOn(ago(time.Minute), s.main, "fix")+satOn(time.Now(), s.main, "main"))
		}, "", "1 commit on fix, made while it was going"},
		{"a commit on the shared checkout's branch", func(t *testing.T, s setup) {
			gitAt(t, s.main, "switch", "-qc", "fix")
			appendTo(t, filepath.Join(s.main, "a.txt"), "two\n")
			gitAt(t, s.main, "commit", "-qam", "Two")
			appendTo(t, s.transcript, satOn(time.Now(), s.main, "fix"))
		}, "", "1 commit on fix, made while it was going"},
		{"a worktree removed before its branch was merged", func(t *testing.T, s setup) {
			appendTo(t, filepath.Join(s.worktree, "a.txt"), "two\n")
			gitAt(t, s.worktree, "commit", "-qam", "Two")
			gitAt(t, s.main, "worktree", "remove", s.worktree)
			appendTo(t, s.transcript, satOn(ago(time.Minute), s.worktree, "basket")+satOn(time.Now(), s.main, "main"))
		}, "", "1 commit on basket, made while it was going"},
		{"a worktree removed and its branch deleted", func(t *testing.T, s setup) {
			gitAt(t, s.main, "worktree", "remove", s.worktree)
			gitAt(t, s.main, "branch", "-qd", "basket")
			appendTo(t, s.transcript, satOn(ago(time.Minute), s.worktree, "basket")+satOn(time.Now(), s.main, "main"))
		}, "", ""},
		{"work by command in a worktree it never sat in", func(t *testing.T, s setup) {
			other := s.main + "-till"
			gitAt(t, s.main, "worktree", "add", "-q", other, "-b", "till")
			appendTo(t, filepath.Join(other, "a.txt"), "two\n")
			gitAt(t, other, "commit", "-qam", "Two")
			appendTo(t, s.transcript, callsAt(time.Now(), "Bash", map[string]any{"command": "cd " + other + " && git commit -qam Two"})+saysAt(time.Now(), "Done."))
		}, "", "1 commit on till, made while it was going"},
		{"a branch squashed into main", func(t *testing.T, s setup) {
			for _, text := range []string{"two\n", "three\n"} {
				appendTo(t, filepath.Join(s.worktree, "a.txt"), text)
				gitAt(t, s.worktree, "commit", "-qam", text)
			}
			gitAt(t, s.main, "merge", "-q", "--squash", "basket")
			gitAt(t, s.main, "commit", "-qm", "Basket")
		}, "", ""},
		{"a stash", func(t *testing.T, s setup) {
			appendTo(t, filepath.Join(s.worktree, "a.txt"), "two\n")
			gitAt(t, s.worktree, "stash")
			appendTo(t, s.transcript, callsAt(time.Now(), "Bash", map[string]any{"command": "git stash"})+saysAt(time.Now(), "Done."))
		}, "", "a git stash in shop"},
		{"a question over its options", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Which do you want?\n\n1. Red\n2. Blue"))
		}, "", "may ask something"},
		{"a go-ahead waited for", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Say the word and I'll push it."))
		}, "", "may ask something"},
		{"a question a program wrote after", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Shall I merge it?")+wroteAt(ago(time.Hour), "A task ended.", "task-notification")+saysAt(ago(time.Hour), "Noted."))
		}, "", "nobody typed an answer"},
		{"a question it worked on after", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Built. Want me to merge this?")+callsAt(ago(time.Hour), "Bash", map[string]any{"command": "ls"})+saysAt(ago(time.Hour), "Listed the folder."))
		}, "", "nobody typed an answer"},
		{"a go-ahead waited for when a program wrote", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Say the word and I'll merge it.")+wroteAt(ago(time.Hour), "A task ended.", "task-notification")+saysAt(ago(time.Hour), "Noted."))
		}, "", "nobody typed an answer"},
		{"cleared before InOut started again", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, wroteAt(ago(2*time.Hour), "<command-name>/clear</command-name>", "")+saysAt(ago(time.Hour), "Fixed."))
		}, "", "another conversation"},
		{"a branch a command made elsewhere and left", func(t *testing.T, s setup) {
			for _, c := range []string{"switch -qc fix", "commit --allow-empty -qm Two", "switch -q main"} {
				gitAt(t, s.main, strings.Fields(c)...)
				appendTo(t, s.transcript, callsAt(time.Now(), "Bash", map[string]any{"command": "cd ../shop && git " + c}))
			}
			appendTo(t, filepath.Join(s.main, "b.txt"), "two\n")
			gitAt(t, s.main, "switch", "-q", "fix")
			gitAt(t, s.main, "commit", "-qam", "Three")
			gitAt(t, s.main, "switch", "-q", "main")
			appendTo(t, s.transcript, saysAt(time.Now(), "Done."))
		}, "", "2 commits on fix, made while it was going"},
		{"a settled decision being talked over", write("d1.json", `{"session":"s-1B1","state":"live","section":"already-decided"}`), "1 decision still open", ""},
		{"a question the user answered", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, saysAt(ago(time.Hour), "Shall I merge it?")+wroteAt(ago(time.Hour), "yes", "")+saysAt(ago(time.Hour), "Merged."))
		}, "", ""},
		{"a cron job", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, callsAt(ago(5*time.Hour), "CronCreate", nil)+saysAt(ago(2*time.Hour), "Set."))
		}, "a timer or watch", ""},
		{"a cron job it deleted", func(t *testing.T, s setup) {
			appendTo(t, s.transcript, callsAt(ago(5*time.Hour), "CronCreate", nil)+callsAt(ago(4*time.Hour), "CronDelete", nil)+saysAt(ago(2*time.Hour), "Gone."))
		}, "", ""},
		{"a decision being talked over", write("d1.json", `{"session":"s-1B1","state":"live","section":"needs-you"}`), "1 decision still open", ""},
		{"a decision put off", write("d1.json", `{"session":"s-1B1","state":"parked","section":"needs-you"}`), "", "put off"},
		{"a decision that can't be read", write("d1.json", `{"session":`), "", "file can't be read"},
		{"a plan that can't be read", write("session-s-1B1.json", `{`), "", "plan can't be read"},
		{"no main branch", func(t *testing.T, s setup) { gitAt(t, s.main, "branch", "-m", "main", "trunk") }, "", "no main branch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, id, transcript, main, tree := finisher(t)
			tc.do(t, setup{srv, ts, id, transcript, main, tree})
			l := leftIn(srv, id)
			for _, side := range []struct {
				got  []string
				want string
			}{{l.Holds, tc.holds}, {l.Unsure, tc.unsure}} {
				if side.want == "" && len(side.got) > 0 || side.want != "" && (len(side.got) != 1 || !strings.Contains(side.got[0], side.want)) {
					t.Errorf("holds %q, unsure %q, want %q and %q", l.Holds, l.Unsure, tc.holds, tc.unsure)
					break
				}
			}
		})
	}
}

// postFor puts a post for keys in ab-642's forum.
func postFor(t *testing.T, srv *Server, keys ...string) {
	t.Helper()
	pf, err := srv.forumFor(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pf.forum.Post(work.Post{From: work.From{Key: "main"}, Kind: "note", Text: "Have a look", Affects: keys}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestFollow(t *testing.T) {
	for command, want := range map[string][2]string{
		"cd /shop && git commit -m x":              {"/shop", ""},
		"git -C ../till switch -c fix":             {"/work/till", "fix"},
		"cd /shop; cd till && git checkout -b 'a'": {"/shop /shop/till", "a"},
		"git worktree add -b two ../two main":      {"/work/two", "two"},
		"git worktree add ../two -b two":           {"/work/two", "two"},
		`git -C "/My Shop" commit -qm x`:           {"/My Shop", ""},
		"git -C $R commit -m x":                    {"", ""},
	} {
		d := deeds{cwd: "/work/here", went: map[string]bool{}, made: map[string]bool{}}
		d.follow(command)
		if got := [2]string{strings.Join(slices.Sorted(maps.Keys(d.went)), " "), strings.Join(slices.Sorted(maps.Keys(d.made)), " ")}; got != want {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}

func TestTimersLeft(t *testing.T) {
	now := time.Now()
	began := now.Add(-5 * time.Hour)
	at := func(ago time.Duration, name string) timer { return timer{now.Add(-ago), name} }
	for _, c := range []struct {
		name   string
		timers []timer
		want   bool
	}{
		{"none", nil, false},
		{"a wakeup still due", []timer{at(time.Minute, "ScheduleWakeup")}, true},
		{"one long past", []timer{at(2*time.Hour, "ScheduleWakeup")}, false},
		{"a watch from hours ago", []timer{at(4*time.Hour, "mcp__pages__watch")}, true},
		{"one it ended", []timer{at(4*time.Hour, "mcp__pages__watch"), at(time.Hour, "mcp__pages__unwatch")}, false},
		{"one from an earlier Claude", []timer{at(9*time.Hour, "mcp__pages__watch")}, false},
		{"a cron job from an earlier Claude", []timer{at(9*time.Hour, "CronCreate")}, true},
		{"one that has run out", []timer{at(9*24*time.Hour, "CronCreate")}, false},
	} {
		if got := timersLeft(c.timers, began); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// A session given something while InOut was looking isn't finished.
func TestUsedWhileLooking(t *testing.T) {
	srv, ts, id, _, _, _ := finisher(t)
	was := listProcesses
	t.Cleanup(func() { listProcesses = was })
	listProcesses = func() ([]process, error) {
		ts.update(id, func(r *store.TabRecord) bool {
			c := *r.Claude
			c.State, r.Claude = claude.Working, &c
			return true
		})
		return was()
	}
	if l := leftIn(srv, id); !slices.Contains(l.Holds, "it's working") {
		t.Fatalf("left %q, unsure %q", l.Holds, l.Unsure)
	}
}

// Git isn't run in a home folder that's a repo, but a file it keeps there is
// said.
func TestTracksAny(t *testing.T) {
	_, _, _, _, main, _ := finisher(t)
	if !tracksAny(main, []string{filepath.Join(main, "a.txt")}) || tracksAny(main, []string{filepath.Join(main, "new.txt")}) || tracksAny(main, nil) {
		t.Error("it doesn't tell the files git keeps")
	}
}

func TestMainAgentsAndHarnessesAreNeverLookedAt(t *testing.T) {
	srv, ts, id, _, _, _ := finisher(t)
	for _, change := range []func(*store.TabRecord){
		func(r *store.TabRecord) { r.Key = "main" },
		func(r *store.TabRecord) { r.Role = "harness" },
		func(r *store.TabRecord) { r.FloatOf = "another" },
	} {
		before := ts.Get(id).Record
		ts.update(id, func(r *store.TabRecord) bool { change(r); return true })
		if got := srv.leftovers(context.Background(), []string{id}, true); len(got) != 0 {
			t.Errorf("looked at %+v", got)
		}
		ts.update(id, func(r *store.TabRecord) bool { *r = before; return true })
	}
}

// What takes ps, git and the conversation isn't looked at again within a
// minute, unless the session has done something or it's about to be closed.
func TestLookingFurtherIsRare(t *testing.T) {
	srv, _, id, transcript, _, _ := finisher(t)
	was, asked := listProcesses, 0
	t.Cleanup(func() { listProcesses = was })
	listProcesses = func() ([]process, error) { asked++; return was() }
	look := func(fresh bool) { srv.leftovers(context.Background(), []string{id}, fresh) }
	look(false)
	look(false)
	if asked != 1 {
		t.Fatalf("looked %d times in a row", asked)
	}
	look(true)
	if asked != 2 {
		t.Fatalf("looked %d times, the last afresh", asked)
	}
	appendTo(t, transcript, saysAt(time.Now(), "More."))
	look(false)
	if asked != 3 {
		t.Fatalf("looked %d times, the last after it was used", asked)
	}
}

// What there wasn't time for is still looked at, for whoever asks next.
func TestOutOfTimeSaysSo(t *testing.T) {
	srv, _, id, _, _, _ := finisher(t)
	was, asked, held := listProcesses, 0, make(chan bool)
	t.Cleanup(func() { listProcesses = was })
	ctx, cancel := context.WithCancel(context.Background())
	listProcesses = func() ([]process, error) {
		asked++
		cancel()
		<-held
		return was()
	}
	if l := srv.leftovers(ctx, []string{id}, false)[id]; !slices.Equal(l.Unsure, []string{noTime}) {
		t.Fatalf("left %q, unsure %q", l.Holds, l.Unsure)
	}
	close(held)
	if l := srv.leftovers(context.Background(), []string{id}, false)[id]; !l.finished() || asked != 1 {
		t.Fatalf("then left %q, unsure %q, looked %d times", l.Holds, l.Unsure, asked)
	}
}

func TestProjectStatusSaysWhatIsFinished(t *testing.T) {
	srv, ts, id, transcript, _, tree := finisher(t)
	p, err := srv.work.Create("Shop", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	main, _ := sessionTab(t, ts, t.TempDir(), "main", claude.Done)
	for _, tab := range []string{id, main} {
		ts.update(tab, func(r *store.TabRecord) bool { r.ProjectID = p.ID; return true })
	}
	misses := ""
	status := func() (session, agent statusTab) {
		t.Helper()
		var got projectStatus
		opAnswer(t, srv, "project-status", main, nil, &got)
		misses = got.Misses
		for _, tab := range got.Tabs {
			if tab.ID == id {
				session = tab
			} else {
				agent = tab
			}
		}
		return session, agent
	}
	got, agent := status()
	if !got.Finished || got.Left != nil || got.Unsure != nil || got.MemoryMB == 0 || misses == "" {
		t.Errorf("the finished one: %+v", got)
	}
	if agent.Finished || agent.Left != nil || agent.MemoryMB != 0 {
		t.Errorf("the main agent: %+v", agent)
	}
	appendTo(t, filepath.Join(tree, "a.txt"), "two\n")
	appendTo(t, transcript, saysAt(time.Now(), "More."))
	if got, _ = status(); got.Finished || len(got.Left) != 1 || misses != "" {
		t.Errorf("with a file changed: %+v", got)
	}
}
