package server

// These tests take one session on an agent from its start to its end, through
// everything that is tested a piece at a time elsewhere. No real agent is run.

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/work"
)

// actor puts a program called name first on PATH that behaves as an agent
// does: it takes a message once Enter is pressed after it, and works on it.
// What it does goes in <dir>/<tab id>.heard, a line each.
//
// With says set it's Codex as far as InOut can tell: it turns on pasting, as it
// does with paste alone, prints the signal, gives its conversation's id with inout report at its first
// message, and can be started with "resume <id>". "ask me" in a message has it
// ask a question, and "take your time" has it work until <tab id>.go is there.
func actor(t *testing.T, dir, name string, paste, says bool) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o700))
	script := `#!/bin/sh
f="$STAND_IN_DIR/$INOUT_TAB_ID" conv= first= told=
heard() { printf '%s\n' "$1" >> "$f.heard"; }
say() { [ -z "$SAYS" ] || printf '\033]7501;%s\033\\' "$1"; }
stty -echo
while [ $# -gt 0 ]; do
	case "$1" in
	resume) conv=$2; shift ;;
	--) first=$2; break ;;
	esac
	shift
done
heard "start ${conv:-new}"
[ -n "$conv" ] || conv="conv-$$"
from=$(printf '\033[200~') to=$(printf '\033[201~')
# A message can have line breaks inside the paste, and ends with Enter after it.
hear() {
	IFS= read -r msg || exit 0
	case "$msg" in *"$from"*)
		while :; do
			case "$msg" in *"$to"*) break ;; esac
			IFS= read -r more || exit 0
			msg="$msg / $more"
		done ;;
	esac
	msg=$(printf %s "$msg" | sed "s/$(printf '\033')\[20[01]~//g")
}
turn() {
	say state=working
	if [ -n "$SAYS" ] && [ -z "$told" ]; then
		"$ACTORS_INOUT" report --session "$conv" >/dev/null 2>&1 </dev/null
		told=1
	fi
	heard "message: $1"
	case "$1" in
	*"ask me"*) say state=blocked:kind=permission; hear; heard "answer: $msg"; say state=working ;;
	*"take your time"*) while [ ! -e "$f.go" ]; do sleep 0.05; done; rm "$f.go" ;;
	esac
	say state=done
}
[ -z "$PASTE" ] || printf '\033[?2004h'
say state=idle
echo READY
[ -z "$first" ] || turn "$first"
while :; do hear; turn "$msg"; done
`
	flag := "SAYS= PASTE=\n"
	if says {
		flag = "SAYS=1 PASTE=1\n"
	} else if paste {
		flag = "SAYS= PASTE=1\n"
	}
	script = strings.Replace(script, "\n", "\n"+flag, 1)
	must(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700))
	if !strings.HasPrefix(os.Getenv("PATH"), bin+":") {
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	}
	t.Setenv("STAND_IN_DIR", dir)
	t.Setenv("ACTORS_INOUT", inoutBin())
}

// heardBy waits for what the actor in tab id did last to be want, or to start
// with it when want ends in "...", and gives all it has done.
func heardBy(t *testing.T, dir, id, want string) []string {
	t.Helper()
	var all []string
	eventually(t, 15*time.Second, "it to hear "+want, func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, id+".heard"))
		all = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		start, open := strings.CutSuffix(want, "...")
		last := all[len(all)-1]
		return last == want || open && strings.HasPrefix(last, start)
	})
	return all
}

// takesCalls has srv answer inout report, as a running server does.
func takesCalls(t *testing.T, srv *Server) (stop func()) {
	t.Helper()
	ln, err := listen(paths.Socket())
	must(t, err)
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	return func() { ln.Close() }
}

// journey is a project with a main agent, and what a test does in it.
type journey struct {
	*testing.T
	srv      *Server
	ts       *Tabs
	win      *testClient
	dir      string
	main, id string
	project  string
}

func newJourney(t *testing.T) (*journey, func()) {
	srv, ts, ids, dir, _ := harnessServer(t, "main", "other")
	j := &journey{T: t, srv: srv, ts: ts, dir: dir, main: ids["main"]}
	j.project, _ = closingProject(t, srv, ts, ids["main"], ids["other"])
	stop := takesCalls(t, srv)
	j.win = pipeClient(t, srv)
	j.win.hello()
	j.win.show(j.main, 80, 24, j.main)
	j.win.took()
	return j, stop
}

func (j *journey) call(op string, args map[string]any) (said, fail string) {
	j.Helper()
	return opCall(j.T, j.srv, op, j.main, args)
}

// sends has the main agent send text with Enter, and gives its answer.
func (j *journey) sends(text string) string {
	j.Helper()
	said, fail := j.call("send-tab", map[string]any{"id": j.id, "text": text, "enter": true})
	return said + fail
}

func (j *journey) posts(text string) {
	j.Helper()
	_, err := j.srv.postToForum(j.project, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: text, Affects: []string{"1B2"}})
	must(j.T, err)
}

// state waits for list_tabs and the window to show the session in state.
func (j *journey) state(want string) {
	j.Helper()
	shows := func() (list, window string) {
		for _, info := range j.srv.tabsMessage(j.ts.List()).Tabs {
			if info.ID == j.id {
				window = info.State
			}
		}
		return listedState(j.T, j.srv, j.main, j.id).State, window
	}
	eventually(j.T, 15*time.Second, "the state "+want, func() bool { l, w := shows(); return l == want && w == want })
}

// finished waits for the session to have worked since Enter was last pressed in
// it, and to be done with that.
func (j *journey) finished() {
	j.Helper()
	eventually(j.T, 15*time.Second, "it to have worked on what it was sent", func() bool {
		tab := j.ts.Get(j.id)
		return tab.Entered.IsZero() || tab.Started.After(tab.Entered)
	})
	j.state("done")
}

// lastEnter is when Enter was last pressed in the session.
func (j *journey) lastEnter() time.Time { return j.ts.Get(j.id).Entered }

// again is a new server taking over, with every program lost when lost.
func (j *journey) again(lost bool, stop func()) func() {
	j.Helper()
	pid := holderPID(j.T, j.id)
	j.ts.DetachAll()
	stop() // its own cleanup closes the rest of the old server
	if lost {
		must(j.T, syscall.Kill(pid, syscall.SIGKILL))
		eventually(j.T, 5*time.Second, "its program to go", func() bool { return !isRunning(pid) })
	}
	j.srv, j.ts = startAgain(j.T)
	go j.srv.readEvents()
	stop = takesCalls(j.T, j.srv)
	eventually(j.T, 15*time.Second, "the tab to be back", func() bool { tab := j.ts.Get(j.id); return tab != nil && tab.Term != nil })
	j.win = pipeClient(j.T, j.srv)
	j.win.hello()
	return stop
}

func TestCodexFromStartToEnd(t *testing.T) {
	for _, how := range []string{"from the window", "by start_session"} {
		t.Run(how, func(t *testing.T) {
			j, stop := newJourney(t)
			actor(t, j.dir, "codex", true, true)
			writeRole(t, "digger", "", "Dig.")

			if how == "by start_session" {
				j.id, _ = startID(t, j.srv, "start-session", j.main, map[string]any{"role": "digger", "agent": "codex", "prompt": "first", "key": "1B2", "title": "Dig"})
			} else {
				j.id = windowNewTab(t, j.win, j.ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: "codex"})
				inProject(j.ts, j.id, j.project, "", "1B2", "Dig")
				ready(t, j.ts, j.id)
				j.state("")
				j.win.typeText(j.id, "first\r")
			}
			if r := j.ts.Get(j.id).Record; r.ProjectID != j.project || r.Kind != agentKind {
				t.Fatalf("it started as %+v", r)
			}
			heardBy(t, j.dir, j.id, "message: first")
			j.finished()
			conv := j.ts.Get(j.id).Record.AgentSession
			if !strings.HasPrefix(conv, "conv-") {
				t.Fatalf("its conversation is %q", conv)
			}

			// Finished, so a message is sent. The next comes as it works.
			if said := j.sends("take your time"); said != "ok" {
				t.Errorf("to a finished one: %q", said)
			}
			heardBy(t, j.dir, j.id, "message: take your time")
			j.state("working")
			sent := j.lastEnter()
			j.posts("One thing")
			if _, fail := j.call("project-close", nil); !strings.Contains(fail, "is working") {
				t.Errorf("closing the project as it works: %q", fail)
			}
			// It isn't reading as it works, so what was typed is looked at too.
			time.Sleep(200 * time.Millisecond)
			if all := heardBy(t, j.dir, j.id, "message: take your time"); len(all) != 3 || !j.lastEnter().Equal(sent) {
				t.Errorf("a post was sent as it worked: %q", all)
			}
			must(t, os.WriteFile(filepath.Join(j.dir, j.id+".go"), nil, 0o600))
			if all := heardBy(t, j.dir, j.id, "message: New forum post..."); len(all) != 4 {
				t.Errorf("after the post it had heard %q", all)
			}
			j.finished()

			// It asks. Only the user answers.
			if said := j.sends("ask me"); said != "ok" {
				t.Errorf("once it has read the post: %q", said)
			}
			j.state("needs_you")
			if said := j.sends("yes"); !strings.Contains(said, "waiting on an answer") {
				t.Errorf("to a question: %q", said)
			}
			heardBy(t, j.dir, j.id, "message: ask me")
			j.win.typeText(j.id, "y\r")
			heardBy(t, j.dir, j.id, "answer: y")
			j.finished()

			// As it works, a message is left for the user to send.
			if said := j.sends("take your time"); said != "ok" {
				t.Errorf("once it has its answer: %q", said)
			}
			j.state("working")
			if said := j.sends("left"); !strings.Contains(said, "is working") {
				t.Errorf("to a working one: %q", said)
			}
			must(t, os.WriteFile(filepath.Join(j.dir, j.id+".go"), nil, 0o600))
			j.state("done")
			j.win.typeText(j.id, "\r")
			heardBy(t, j.dir, j.id, "message: left")
			j.finished()

			// A new server finds it running, and shows what it last said.
			starts := func() int { return strings.Count(strings.Join(heardBy(t, j.dir, j.id, "..."), "\n"), "start ") }
			stop = j.again(false, stop)
			j.state("done")
			if n := starts(); n != 1 {
				t.Errorf("a new server started it again: %d starts", n)
			}

			// A reload onto the build it's on leaves the program running.
			if how, err := j.ts.Reload(j.id); err != nil || how != Swapped {
				t.Errorf("a reload: %q, %v", how, err)
			}
			j.state("done")
			if n := starts(); n != 1 {
				t.Errorf("a reload started it again: %d starts", n)
			}

			carriesOn := func(after string) {
				t.Helper()
				heardBy(t, j.dir, j.id, "start "+conv)
				if r := j.ts.Get(j.id).Record; r.Kind != agentKind || r.AgentSession != conv {
					t.Errorf("after %s it's %+v", after, r)
				}
				j.state("")
				saidIs(t, j.ts, j.id, true, "")
				ready(t, j.ts, j.id)
				if said := j.sends("after " + after); said != "ok" {
					t.Errorf("after %s: %q", after, said)
				}
				heardBy(t, j.dir, j.id, "message: after "+after)
				j.finished()
			}
			stop = j.again(true, stop)
			carriesOn("every program was lost")
			must(t, j.ts.Renew(j.id, restartRecord))
			carriesOn("a reload that restarts it")
			j.ts.Close(j.id)
			eventually(t, 10*time.Second, "the tab to close", func() bool { return j.ts.Get(j.id) == nil })
			var back struct {
				ID string `json:"id"`
			}
			opAnswer(t, j.srv, "reopen-tab", j.main, map[string]any{"id": j.id}, &back)
			j.id = back.ID
			carriesOn("it was reopened")

			// Everything it was ever told, once each, over all of its tabs. A
			// post given again would come now that it's finished.
			time.Sleep(500 * time.Millisecond)
			files, _ := filepath.Glob(filepath.Join(j.dir, "*.heard"))
			var all string
			for _, f := range files {
				b, _ := os.ReadFile(f)
				all += string(b)
			}
			for _, once := range []string{"message: first\n", "start new\n", "message: left\n", "One thing", "message: ask me\n",
				"message: after every program was lost\n", "message: after a reload that restarts it\n", "message: after it was reopened\n"} {
				if n := strings.Count(all, once); n != 1 {
					t.Errorf("%q %d times in\n%s", once, n, all)
				}
			}
			if _, fail := j.call("project-close", nil); fail != "" {
				t.Errorf("closing the project once it's finished: %q", fail)
			}
		})
	}
}

// An agent described by a name and a command says nothing. It's never shown,
// or taken, as idle or finished, and nothing is sent to it.
func TestTheSmallestAgentFromStartToEnd(t *testing.T) {
	for _, tt := range []struct {
		name        string
		paste, tool bool // tool is started by start_session
		end         string
	}{
		{"from the window, pasting on, every program lost", true, false, "lost"},
		{"by start_session, pasting on, closed and reopened", true, true, "reopened"},
		{"from the window, pasting off, a reload that restarts it", false, false, "reloaded"},
	} {
		t.Run(tt.name, func(t *testing.T) { smallestAgent(t, tt.paste, tt.tool, tt.end) })
	}
}

func smallestAgent(t *testing.T, paste, tool bool, end string) {
	j, stop := newJourney(t)
	actor(t, j.dir, "goose", paste, false)
	writeAgent(t, "goose", `{"name": "Goose", "command": ["goose"]}`)
	writeRole(t, "digger", "", "Dig.")
	if tool {
		var said string
		j.id, said = startID(t, j.srv, "start-session", j.main, map[string]any{"role": "digger", "agent": "goose", "prompt": "first", "key": "1B2", "title": "Dig"})
		if !strings.Contains(said, "Goose can't be started with a message") {
			t.Errorf("starting it said %q", said)
		}
	} else {
		j.id = windowNewTab(t, j.win, j.ts, protocol.Message{Type: protocol.TypeNew, ID: "new-1", Kind: agentKind, Agent: "goose"})
		inProject(j.ts, j.id, j.project, "", "1B2", "Dig")
	}
	ready(t, j.ts, j.id)
	news := newsOf(j.ts)

	unknown := func(when string) {
		t.Helper()
		r := j.ts.Get(j.id).Record
		if r.Said != nil || doing(r) != nil && doing(r).State != "" {
			t.Errorf("%s it's said to be %+v", when, r.Said)
		}
		j.state("")
		// A key just pressed holds a post back by itself too.
		eventually(t, busy, "the last key to be long ago", func() bool { return time.Since(j.ts.Get(j.id).Keyed) > drawWait })
		before := len(heardBy(t, j.dir, j.id, "..."))
		same := func(what string) {
			t.Helper()
			time.Sleep(300 * time.Millisecond)
			if all := heardBy(t, j.dir, j.id, "..."); len(all) != before {
				t.Errorf("%s, after %s, it was sent %q", when, what, all[before:])
			}
		}
		// The post first: text left there would hold it back by itself.
		j.posts("Something " + when)
		same("a post")
		if said := j.sends("hi"); said == "ok" || !strings.Contains(said, "Goose") {
			t.Errorf("%s a message was answered %q", when, said)
		}
		same("a message")
		if _, fail := j.call("project-close", nil); !strings.Contains(fail, "may be working") {
			t.Errorf("%s closing the project: %q", when, fail)
		}
		// With pasting on the text is left for the user, who clears it.
		pressed := time.Now()
		j.win.send(protocol.Message{Type: protocol.TypeKey, Tab: j.id, Key: &protocol.Key{Code: 'u', Mod: int(uv.ModCtrl)}})
		eventually(t, 5*time.Second, "the key", func() bool { return !j.ts.Get(j.id).Keyed.Before(pressed) })
		j.srv.drafting(j.id, false)
		if got := news.got(); len(got) != 0 {
			t.Errorf("%s there was news of it: %v", when, got)
		}
	}
	unknown("before it's used")
	// The user uses it as they like.
	j.win.typeText(j.id, "mine\r")
	heardBy(t, j.dir, j.id, "message: mine")
	unknown("after a message")
	stop = j.again(false, stop)
	news = newsOf(j.ts)
	unknown("with a new server")

	// Nothing says which conversation it had, so none is guessed at.
	starts := func(id string) int {
		b, _ := os.ReadFile(filepath.Join(j.dir, id+".heard"))
		return strings.Count(string(b), "start ")
	}
	was, want := j.id, 1
	switch end {
	case "lost":
		j.again(true, stop)
	case "reloaded":
		must(t, j.ts.Renew(j.id, restartRecord))
	case "reopened":
		j.ts.Close(j.id)
		eventually(t, 10*time.Second, "the tab to close", func() bool { return j.ts.Get(was) == nil })
		var back struct {
			ID string `json:"id"`
		}
		opAnswer(t, j.srv, "reopen-tab", j.main, map[string]any{"id": was}, &back)
		j.id, want = back.ID, 0
	}
	eventually(t, 10*time.Second, "a shell", func() bool { return j.ts.Get(j.id).Record.Kind == "shell" })
	if r := j.ts.Get(j.id).Record; r.RanBefore != "goose" {
		t.Errorf("the shell says %q ran", r.RanBefore)
	}
	if n := starts(j.id); n != want {
		t.Errorf("it was started %d times", n)
	}
}
