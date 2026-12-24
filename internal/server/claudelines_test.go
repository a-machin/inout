package server

// These tests hold every command line InOut runs Claude with to the ones
// recorded in testdata/claude-lines.txt, from the build before Claude's
// commands came from its definition. A line that differs is a fault, even one
// that would mean the same to Claude. The file is written by hand from now on:
// nothing here makes it again.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// lineRecorder gathers lines as "<case>\t<the command as JSON>".
type lineRecorder struct {
	t    *testing.T
	seen map[string]string
	list []string
}

// add notes the command rec's program is started with. The session's id is
// written <session>.
func (l *lineRecorder) add(name string, rec store.TabRecord) {
	l.t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	must(l.t, enc.Encode(launchArgv(rec)))
	line := strings.TrimSpace(b.String())
	if rec.ClaudeSession != "" {
		line = strings.ReplaceAll(line, rec.ClaudeSession, "<session>")
	}
	if _, twice := l.seen[name]; twice {
		l.t.Fatalf("%q is recorded twice", name)
	}
	l.seen[name] = line
	l.list = append(l.list, name)
}

// check compares the lines with those recorded under group.
func (l *lineRecorder) check(group string) {
	l.t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "claude-lines.txt"))
	must(l.t, err)
	want := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if name, argv, ok := strings.Cut(line, "\t"); ok && strings.HasPrefix(name, group+": ") {
			want[strings.TrimPrefix(name, group+": ")] = argv
		}
	}
	for _, name := range l.list {
		if got := l.seen[name]; got != want[name] {
			l.t.Errorf("%s: %s\n got %s\nwant %s", group, name, got, want[name])
		}
		delete(want, name)
	}
	for name := range want {
		l.t.Errorf("%s: %s is recorded, but nothing ran it", group, name)
	}
}

// lineRoles writes the roles the recorded lines use. Two have the names of
// roles InOut ships, so that editing those doesn't change the lines.
func lineRoles(t *testing.T) {
	t.Helper()
	old := roles.InstalledPlugins
	roles.InstalledPlugins = func() []string { return []string{"keep@x", "drop@x", "drop@y"} }
	t.Cleanup(func() { roles.InstalledPlugins = old })
	writeRole(t, "plain", "", "Dig <deep> & \"wide\".\n\nThen stop.")
	writeRole(t, "own-model", "model: haiku\n", "Dig.")
	writeRole(t, "for-claude", "agent: claude\nmodel: haiku\n", "Dig.")
	writeRole(t, "for-codex", "agent: codex\nmodel: some-model\n", "Dig.")
	writeRole(t, "own-plugins", "model: haiku\ninout:\n  plugins: [keep]\n", "Dig.")
	writeRole(t, roles.Harness, "inout:\n  label: Harness\n", "Say what's going on.")
	writeRole(t, "planner", "model: opus\ninout:\n  label: Planner\n", "Plan.")
	writeRole(t, improverRole, "", "Look.")
}

// everyWay records each way rec, a Claude just made, is started and started
// again.
func (l *lineRecorder) everyWay(ts *Tabs, name string, rec store.TabRecord) {
	l.t.Helper()
	l.add(name+", start", rec)
	transcripts(l.t, ts, rec.ClaudeSession)
	rec.Claude = &claude.Session{ID: rec.ClaudeSession}
	again, fresh := ts.restored(rec)
	if fresh {
		l.t.Fatalf("%s started afresh", name)
	}
	l.add(name+", restart", again)
	l.add(name+", reload", withRole(restartRecord(rec)))
	asleep := rec
	asleep.Asleep = true
	l.add(name+", wake", withRole(awakeRecord(asleep)))
	rec.ClaudeSession, rec.Claude = "gone", nil
	again, fresh = ts.restored(rec)
	if !fresh || again.ClaudeSession == "gone" {
		l.t.Fatalf("%s didn't start afresh", name)
	}
	l.add(name+", conversation gone", again)
}

func TestClaudesLinesAreTheRecordedOnes(t *testing.T) {
	const prompt = "--do it, \"now\"\nand <then> stop"
	for _, own := range []struct{ group, file string }{
		{"InOut's Claude", ""},
		{"own Claude that only shows other models", `{"extends": "claude", "name": "Mine", "models": []}`},
		{"own Claude with its own command", `{"extends": "claude", "command": ["my-claude", "--fast"], "model": ["--use", "{model}"]}`},
	} {
		t.Run(own.group, func(t *testing.T) {
			srv, ts, _, dir := callServer(t)
			lineRoles(t)
			if own.file != "" {
				writeAgent(t, "claude", own.file)
			}
			l := &lineRecorder{t: t, seen: map[string]string{}}
			for _, model := range []struct{ name, session, global string }{
				{name: "no model"},
				{name: "model chosen", session: "opus"},
				{name: "default model", global: "sonnet"},
			} {
				set := settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: true, Model: model.global}
				ts.setSettings(set)
				for _, roleName := range []string{"", "plain", "own-model", "for-claude", "for-codex", "own-plugins"} {
					role := roles.Role{}
					if roleName != "" {
						var err error
						role, err = roles.Load(paths.Roles(), roleName)
						must(t, err)
					}
					// As start_session chooses it, and as a main agent has it.
					asked := agent.Pick{Model: model.session}
					if roleName == "for-codex" || model.session != "" {
						asked.Agent = "claude"
					}
					chosen, err := srv.pickAgent(asked, role, "")
					must(t, err)
					for _, named := range []string{"", "Deep hole"} {
						name := fmt.Sprintf("role %s, %s", or(roleName, "none"), model.name)
						if named != "" {
							name += ", named"
						}
						rec, _, err := ts.openingRecord(Opening{Kind: "claude", Name: named, Role: role, Choice: &chosen}, dir)
						must(t, err)
						l.everyWay(ts, name, rec)
						rec, _, err = ts.openingRecord(Opening{Kind: "claude", Name: named, Role: role, Choice: &chosen, Prompt: prompt}, dir)
						must(t, err)
						l.add(name+", start with a prompt", rec)
						if model.session != "" {
							continue
						}
						rec, _, err = ts.openingRecord(Opening{Kind: "claude", Name: named, Role: role}, dir)
						must(t, err)
						l.everyWay(ts, name+", always on Claude", rec)
					}
				}
			}
			l.check(own.group)
		})
	}
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// Tabs opened the ways InOut opens them, by what they were launched with.
func TestClaudesLinesFromEveryPlace(t *testing.T) {
	for _, own := range []struct{ group, file string }{
		{"places", ""},
		{"places, own Claude", `{"extends": "claude", "command": ["my-claude"]}`},
	} {
		t.Run(own.group, func(t *testing.T) {
			srv, ts, ids, dir := callServer(t, "caller")
			standIn(t, dir, "claude", false)
			standIn(t, dir, "my-claude", false)
			lineRoles(t)
			if own.file != "" {
				writeAgent(t, "claude", own.file)
			}
			l := &lineRecorder{t: t, seen: map[string]string{}}
			// ran records tab id, and checks its program got just that.
			ran := func(name, id string, starts int) store.TabRecord {
				t.Helper()
				r := ts.Get(id).Record
				l.add(name, r)
				got := startsOf(t, dir, id, starts)[starts-1][1:]
				if want := launchArgv(r)[1:]; strings.Join(got, "\x00") != strings.Join(want, "\x00") {
					t.Errorf("%s: the program got %q\nwant %q", name, got, want)
				}
				return r
			}

			harness := srv.ensureHarness()
			ran("the harness", harness, 1)
			must(t, srv.freshHarness(harness))
			ran("the harness, fresh", harness, 2)
			rec := ts.Get(harness).Record
			rec.ClaudeSession = "gone"
			again, _ := ts.restored(rec)
			l.add("the harness, conversation gone", again)

			var made projectCreated
			opAnswer(t, srv, "project-create", harness, map[string]any{"name": "Planned", "shape": "planned", "prompt": "Plan it."}, &made)
			main := ran("a planned project's main agent", made.Tab, 1)
			transcripts(t, ts, main.ClaudeSession)
			must(t, ts.Renew(made.Tab, restartRecord))
			ran("a planned project's main agent, reload", made.Tab, 2)
			opAnswer(t, srv, "project-create", harness, map[string]any{"name": "Single", "shape": "single", "role": "plain", "prompt": "Do it.", "cwd": dir}, &made)
			ran("a one-session project", made.Tab, 1)

			look, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "Look", Cwd: dir, Prompt: "Look."})
			must(t, err)
			ran("the weekly look", look.Tab, 1)

			id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "own-model", "model": "opus", "prompt": "Dig."})
			first := ran("start_session with a role and a model", id, 1)
			transcripts(t, ts, first.ClaudeSession)
			must(t, ts.Renew(id, restartRecord))
			ran("start_session with a role and a model, reload", id, 2)

			// What a plugin resumes has the role and model of the tab it ran in.
			for name, args := range map[string][]string{"": nil, ", with options": {"--append-system-prompt=Be <brief>.", "--add-dir", "/x"}, ", with a model": {"--model", "sonnet"}} {
				tab, err := ts.OpenFor("p", "", Opening{Kind: "claude", Cwd: dir, ClaudeArgs: args, Prompt: "Go."})
				must(t, err)
				r := ran("a plugin's tab"+name, tab.Record.ID, 1)
				transcripts(t, ts, r.ClaudeSession)
				again, _ := ts.restored(r)
				l.add("a plugin's tab"+name+", restart", again)
				l.add("a plugin's tab"+name+", reload", withRole(restartRecord(r)))
				tab, err = ts.OpenFor("p", "", Opening{Kind: "claude", Cwd: dir, Resume: first.ClaudeSession, ClaudeArgs: args})
				must(t, err)
				ran("a plugin resuming a session"+name, tab.Record.ID, 1)
				tab, err = ts.OpenFor("p", "", Opening{Kind: "claude", Cwd: dir, Resume: first.ClaudeSession, ClaudeArgs: args, Prompt: "Go.", Name: "Named"})
				must(t, err)
				ran("a plugin resuming a session with a prompt"+name, tab.Record.ID, 1)
			}

			// It moves to another conversation, and the first is opened from search.
			tab, err := ts.Open("", Opening{Kind: "claude", Cwd: dir, Name: "Certs", Role: lineRole(t, "plain")})
			must(t, err)
			was := tab.Record.ClaudeSession
			ts.record.Saw(forRecord([]store.TabRecord{tab.Record}))
			ts.update(tab.Record.ID, func(r *store.TabRecord) bool { r.ClaudeSession = "later"; return true })
			ts.record.Saw(forRecord([]store.TabRecord{ts.Get(tab.Record.ID).Record}))
			transcripts(t, ts, was)
			found, err := ts.ReopenConversation(was, "")
			must(t, err)
			ran("opened from search", found.Tab.Record.ID, 1)
			ts.Close(found.Tab.Record.ID)
			eventually(t, 10*time.Second, "it to close", func() bool { return ts.Get(found.Tab.Record.ID) == nil })
			reopened, err := ts.Reopen(found.Tab.Record.ID, 0, "")
			must(t, err)
			ran("closed and reopened", reopened.Tab.Record.ID, 1)
			l.check(own.group)
		})
	}
}

func lineRole(t *testing.T, name string) roles.Role {
	t.Helper()
	r, err := roles.Load(paths.Roles(), name)
	must(t, err)
	return r
}

// A state file an older build saved, before a tab's agent was kept, brings
// back the same commands. So does a shell whose Claude was left to resume.
func TestClaudesLinesFromAnOlderStateFile(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	lineRoles(t)
	transcripts(t, ts, "s1")
	file := filepath.Join(dir, "old-tabs.json")
	must(t, os.WriteFile(file, []byte(`[
		{"id": "plain", "name": "claude", "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1", "--", "ONCE"], "claudeSession": "s1"},
		{"id": "resumed", "name": "claude", "kind": "claude", "cwd": "/", "argv": ["claude", "--resume", "s1"], "claudeSession": "s1"},
		{"id": "named", "name": "Deep hole", "renamed": true, "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1"},
		{"id": "model", "name": "claude", "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1", "--model", "opus"], "claudeSession": "s1", "claudeArgs": ["--model", "opus"]},
		{"id": "role", "name": "claude", "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1", "role": "plain"},
		{"id": "role with a model, and one chosen", "name": "Deep hole", "renamed": true, "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1", "role": "own-model", "claudeArgs": ["--model", "opus"]},
		{"id": "role with plugins", "name": "claude", "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1", "role": "own-plugins"},
		{"id": "role that has gone", "name": "claude", "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1", "role": "nowhere"},
		{"id": "plugin's", "name": "Asks", "renamed": true, "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1", "role": "plain", "claudeArgs": ["--append-system-prompt=Be <brief>.", "--add-dir", "/x", "--model", "sonnet"]},
		{"id": "typed as a command", "name": "mine", "kind": "command", "cwd": "/", "argv": ["claude", "--resume", "s1", "--verbose"]},
		{"id": "left in a shell", "name": "sh", "kind": "shell", "cwd": "/", "argv": ["/bin/sh"], "resume": "s1", "agent": {"agent": {"id": "codex", "file": {"command": ["codex"]}}}},
		{"id": "saved by a newer build", "name": "Deep hole", "renamed": true, "kind": "claude", "cwd": "/", "argv": ["claude", "--session-id", "s1"], "claudeSession": "s1", "role": "own-model", "claudeArgs": ["--model", "opus"], "agent": {"agent": {"id": "claude", "file": {"command": 7}}, "model": "opus"}}
	]`), 0o600))
	recs, err := store.LoadTabs(file)
	must(t, err)
	l := &lineRecorder{t: t, seen: map[string]string{}}
	for _, rec := range recs {
		again, fresh := ts.restored(rec)
		if fresh {
			t.Errorf("%s started afresh", rec.ID)
		}
		l.add(rec.ID+", restart", again)
		l.add(rec.ID+", reload", withRole(restartRecord(rec)))
		if rec.Kind != "claude" {
			continue
		}
		rec.Claude, rec.Asleep = &claude.Session{ID: "s1"}, true
		l.add(rec.ID+", wake", withRole(awakeRecord(rec)))
		rec.ClaudeSession, rec.Claude, rec.Asleep = "gone", nil, false
		again, _ = ts.restored(rec)
		l.add(rec.ID+", conversation gone", again)
	}
	l.check("older builds")
}
