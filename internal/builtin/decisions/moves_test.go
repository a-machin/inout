package decisions

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// A real serve starting with InOut's 40 tabs: it puts back a decision an older
// build moved, the 40 sessions starting move none, and an answer goes to the
// session that asked.
func TestServeStartsWithFortyTabs(t *testing.T) {
	const n = 40
	home, dir := t.TempDir(), shortDir(t)
	projects := filepath.Join(home, ".claude", "projects", "-work")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(home, "work")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	// The folder a resume in cwd looks in.
	where, err := store.Dir(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	st := store.Open(where)
	line := func(who, content string) string {
		return fmt.Sprintf(`{"type":%q,"timestamp":%q,"message":{"content":[%s]}}`+"\n", who, time.Now().UTC().Format(time.RFC3339Nano), content)
	}
	every := ""
	for i := range n {
		every += fmt.Sprintf("d%d ", i+1)
	}
	var tabs []map[string]any
	paths := make([]string, n)
	for i := range n {
		tab, session := fmt.Sprintf("t%d", i+1), fmt.Sprintf("s%d", i+1)
		tabs = append(tabs, map[string]any{"id": tab, "number": i + 1, "name": "Tab", "kind": "claude", "session": session, "project": "InOut"})
		d := choice("Where it lives", session, func(d *store.Decision) { d.Tab = tab })
		text := line("assistant", `{"type":"tool_use","id":"a","name":"mcp__inout__decisions_add","input":{}}`)
		if err := st.Add(&d); err != nil {
			t.Fatal(err)
		}
		text += line("user", `{"type":"tool_result","tool_use_id":"a","content":"Added `+d.ID+` to the pane."}`)
		text += line("assistant", `{"type":"tool_use","id":"b","name":"mcp__inout__decisions_list","input":{}}`)
		text += line("user", `{"type":"tool_result","tool_use_id":"b","content":"`+every+`"}`)
		paths[i] = filepath.Join(projects, session+".jsonl")
		if err := os.WriteFile(paths[i], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := st.Read("d1")
	d.Session, d.MovedFrom = "s9", "s4"
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	list, _ := json.Marshal(tabs)
	r := startServeIn(t, home, dir, string(list), nil)
	on := func(id string) string {
		d, err := st.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Session
	}
	waitFor(t, "the repair", func() bool { return on("d1") == "s1" })
	want := map[string]string{}
	for _, i := range rand.Perm(n) {
		tab, session := fmt.Sprintf("t%d", i+1), fmt.Sprintf("s%d", i+1)
		want[fmt.Sprintf("d%d", i+1)] = session
		r.notify("claude/sessionStart", map[string]any{"tab": tab, "session": session, "source": "resume", "cwd": cwd, "transcriptPath": paths[i]})
		if i%6 == 5 {
			want[fmt.Sprintf("d%d", i+1)] = session + "b"
			r.notify("claude/sessionStart", map[string]any{"tab": tab, "session": session + "b", "source": "clear", "cwd": cwd})
		}
	}
	cleared := func() bool {
		for id, session := range want {
			if strings.HasSuffix(session, "b") && on(id) != session {
				return false
			}
		}
		return true
	}
	for end := time.Now().Add(time.Minute); !cleared() && time.Now().Before(end); { // a busy machine takes a while
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // for any resume still being read
	for id, session := range want {
		if got := on(id); got != session {
			t.Errorf("%s is on %s, want %s", id, got, session)
		}
	}
	p, _ := onTab1(t, r, nil)
	p.act(pane.Action{Do: "choose", Folder: where, ID: "d1", Option: 1})
	waitFor(t, "the answer", func() bool { d, err := st.Read("d1"); return err == nil && d.State == "ready" })
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	got := waitDelivers(t, r, 1)[0]
	eq(t, "tab", got["tab"], any("t1"))
	eq(t, "session", got["session"], any("s1"))
}

// Sessions that start while the repair hasn't been done wait for it, so an answer
// Claude has is still found and a /clear takes the tab's decisions along.
func TestASessionStartingWaitsForTheRepair(t *testing.T) {
	home, dir := t.TempDir(), shortDir(t)
	projects := filepath.Join(home, ".claude", "projects", "-work")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	where, err := store.Dir(home, cwd)
	if err != nil {
		t.Fatal(err)
	}
	st := store.Open(where)
	d := choice("Where it lives", "s1", readyWith(1))
	d.Tab = "t1"
	at := func() string { return time.Now().UTC().Format(time.RFC3339Nano) }
	text := `{"type":"assistant","timestamp":"` + at() + `","message":{"content":[{"type":"tool_use","id":"a","name":"mcp__inout__decisions_add","input":{}}]}}` + "\n"
	if err := st.Add(&d); err != nil {
		t.Fatal(err)
	}
	text += `{"type":"user","timestamp":"` + at() + `","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"Added d1 to the pane."}]}}` + "\n"
	d.Answer.AnsweredAt = at()
	d.Session, d.MovedFrom, d.ToldAt, d.ToldTo = "s9", "s1", at(), "s9"
	if err := st.Write(&d); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	text += `{"type":"user","timestamp":"` + at() + `","message":{"content":"The person answered d1 in the decisions pane. Read it."}}` + "\n"
	path := filepath.Join(projects, "s1.jsonl")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	slow := make(chan struct{})
	r := startServeIn(t, home, dir, twoTabs, func(method string) string {
		if method == "tabs/list" {
			<-slow
		}
		return ""
	})
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s1", "source": "resume", "cwd": cwd, "transcriptPath": path})
	r.notify("claude/sessionStart", map[string]any{"tab": "t1", "session": "s2", "source": "clear", "cwd": cwd})
	time.Sleep(200 * time.Millisecond)
	if got, _ := st.Read("d1"); got.Session != "s9" {
		t.Errorf("moved to %s before the repair", got.Session)
	}
	close(slow)
	waitFor(t, "the repair, then /clear", func() bool { got, err := st.Read("d1"); return err == nil && got.Session == "s2" })
	if got, _ := st.Read("d1"); got.State != "sent" || got.ToldAt != "" {
		t.Errorf("state %s told %q", got.State, got.ToldAt)
	}
}

// Tabs InOut hasn't brought back when the plugin starts, whose Claudes run on, so
// that no session starts. The first word of each can be any event with it.
func TestServePutsRightTabsThatComeBackLater(t *testing.T) {
	home, dir := t.TempDir(), shortDir(t)
	projects := filepath.Join(home, ".claude", "projects", "-work")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	st := store.Open(filepath.Join(store.Root(home), repo))
	at := func() string { return time.Now().UTC().Format(time.RFC3339Nano) }
	tab := func(i int) map[string]any {
		return map[string]any{"id": fmt.Sprintf("t%d", i), "number": i, "name": "Tab", "kind": "claude", "session": fmt.Sprintf("s%d", i), "project": "InOut"}
	}
	for i := 1; i <= 6; i++ {
		session := fmt.Sprintf("s%d", i)
		d := choice("Where it lives", session, func(d *store.Decision) { d.Tab = fmt.Sprintf("t%d", i) })
		text := `{"type":"assistant","timestamp":"` + at() + `","message":{"content":[{"type":"tool_use","id":"a","name":"mcp__inout__decisions_add","input":{}}]}}` + "\n"
		if err := st.Add(&d); err != nil {
			t.Fatal(err)
		}
		text += `{"type":"user","timestamp":"` + at() + `","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"Added ` + d.ID + ` to the pane."}]}}` + "\n"
		if err := os.WriteFile(filepath.Join(projects, session+".jsonl"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		d.Session, d.MovedFrom = "s1", session
		if i == 1 {
			d.Session = "s2"
		}
		if err := st.Write(&d); err != nil {
			t.Fatal(err)
		}
	}
	on := func(i int) string {
		d, err := st.Read(fmt.Sprintf("d%d", i))
		if err != nil {
			return ""
		}
		return d.Session
	}
	list, _ := json.Marshal([]any{tab(1)})
	r := startServeIn(t, home, dir, string(list), nil)
	waitFor(t, "the tab that is back", func() bool { return on(1) == "s1" })
	for i, tell := range map[int]func(){
		2: func() { r.notify("tab/opened", map[string]any{"tab": tab(2)}) },
		3: func() { r.notify("tab/changed", map[string]any{"tab": tab(3)}) },
		4: func() { r.notify("claude/state", map[string]any{"tab": "t4", "session": "s4", "state": "working"}) },
		5: func() { r.notify("claude/stop", map[string]any{"tab": "t5", "session": "s5"}) },
		6: func() { r.notify("claude/userPromptSubmit", map[string]any{"tab": "t6", "session": "s6"}) },
	} {
		if got := on(i); got != "s1" {
			t.Errorf("d%d is on %s before its tab is back", i, got)
		}
		tell()
		waitFor(t, fmt.Sprintf("t%d's", i), func() bool { return on(i) == fmt.Sprintf("s%d", i) })
	}
}
