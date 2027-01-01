package decisions

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/charmbracelet/x/ansi"
)

func at(minutesAgo int) string {
	return time.Now().Add(-time.Duration(minutesAgo) * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
}

func TestEveryGroupsByProjectThenTab(t *testing.T) {
	root := "/Users/x/.claude/decisions"
	dec := func(id string, number int, session, project string, over ...func(*store.Decision)) *store.Decision {
		d := &store.Decision{ID: id, Number: number, Session: session, Project: project, Kind: "choice", Section: "needs-you", State: "open", Title: "Decision " + id, Group: "Plan", CreatedAt: at(60)}
		for _, f := range over {
			f(d)
		}
		return d
	}
	w := world{
		root: root,
		tabs: map[string]tabRecord{
			"t1": {ID: "t1", Number: 1, Name: "🧩 Plugin host", Session: "s1", Project: "InOut", ProjectID: "InOut"},
			"t2": {ID: "t2", Number: 2, Name: "🗳 Decisions plugin", Session: "s2", Project: "InOut", ProjectID: "InOut"},
			"t3": {ID: "t3", Number: 3, Name: "🎛 Top bar", Session: "s3", Project: "InOut", ProjectID: "InOut"},
			"t4": {ID: "t4", Number: 4, Name: "🔐 Checkout and cart", Session: "s4"},
		},
		every: []store.Located{
			{Repo: "inout-0123abcd", Decision: dec("d1", 1, "s2", "InOut")},
			{Repo: "inout-0123abcd", Decision: dec("d2", 2, "s2", "InOut")},
			{Repo: "inout-0123abcd", Decision: dec("d3", 3, "s1", "InOut")},
			// Sent, Claude's own and Claude's call sections don't wait for the user.
			{Repo: "inout-0123abcd", Decision: dec("d4", 4, "s2", "InOut", func(d *store.Decision) { d.State = "sent" })},
			{Repo: "inout-0123abcd", Decision: dec("d5", 5, "s3", "InOut", func(d *store.Decision) {
				d.State, d.Section, d.DecidedBy, d.CreatedAt = "ready", "claudes-call", "claude", at(1)
			})},
			// No project stored: the tab's project, else the repository's name.
			{Repo: "invoice-tools-89abcdef", Decision: dec("d1", 1, "s4", "")},
			{Repo: "invoice-tools-89abcdef", Decision: dec("d2", 2, "s9", "", func(d *store.Decision) { d.Group = "Checkout page plan" })},
		},
		looked: time.Now().Add(-time.Hour),
		step: func(_, p string) int {
			if p == "InOut" {
				return 3
			}
			return 2
		},
		title: func(string, string) string { return "" },
	}
	got := everyFor(w)
	type tab struct {
		name   string
		closed bool
		calls  int
		ids    []string
	}
	type project struct {
		name string
		step int
		tabs []tab
	}
	var shape []project
	for _, p := range got {
		pr := project{name: p.Name, step: p.Step}
		for _, t := range p.Tabs {
			var ids []string
			for _, d := range t.Decisions {
				ids = append(ids, d.ID)
			}
			label := t.Name
			if !t.Closed {
				label = strings.TrimSpace(strings.Join([]string{itoa(t.Number), t.Name}, " "))
			}
			pr.tabs = append(pr.tabs, tab{name: label, closed: t.Closed, calls: t.Calls, ids: ids})
		}
		shape = append(shape, pr)
	}
	want := []project{
		{name: "InOut", step: 3, tabs: []tab{
			{name: "1 🧩 Plugin host", ids: []string{"d3"}},
			{name: "2 🗳 Decisions plugin", ids: []string{"d1", "d2"}},
			{name: "3 🎛 Top bar", calls: 1},
		}},
		{name: "invoice-tools", step: 2, tabs: []tab{
			{name: "4 🔐 Checkout and cart", ids: []string{"d1"}},
			{name: "Checkout page plan", closed: true, ids: []string{"d2"}},
		}},
	}
	if !reflect.DeepEqual(shape, want) {
		t.Errorf("every\n got %+v\nwant %+v", shape, want)
	}
	if f := got[1].Tabs[1].Decisions[0].Folder; f != filepath.Join(root, "invoice-tools-89abcdef") {
		t.Errorf("folder %q", f)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// paneRig is serve with a stand-in InOut and a pane on its socket.
type paneRig struct {
	closing sync.Once
	t       *testing.T
	home    string
	dir     string
	pw      *io.PipeWriter
	out     *lockedBuffer
	done    chan error
	stop    chan struct{}
}

// shortDir is a folder whose path is short enough for a socket.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "d")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// startServe runs serve over a stand-in InOut that lists tabs and answers
// everything else with null.
func startServe(t *testing.T, tabs string) *paneRig {
	t.Helper()
	return startServeWith(t, tabs, nil)
}

// startServeWith is startServe with answer giving InOut's result for a
// method, "" for null, or "error:<message>" for InOut refusing it.
func startServeWith(t *testing.T, tabs string, answer func(method string) string) *paneRig {
	t.Helper()
	return startServeIn(t, t.TempDir(), shortDir(t), tabs, answer)
}

// initParams is what InOut gives initialize in startServeIn.
var initParams = `{}`

// startServeIn is startServeWith on folders a serve before it may have used.
func startServeIn(t *testing.T, home, dir, tabs string, answer func(method string) string) *paneRig {
	t.Helper()
	r := &paneRig{t: t, home: home, dir: dir, out: &lockedBuffer{}, done: make(chan error, 1), stop: make(chan struct{})}
	t.Setenv("HOME", r.home)
	var pr *io.PipeReader
	pr, r.pw = io.Pipe()
	go func() { r.done <- run(pr, r.out, r.dir) }()
	io.WriteString(r.pw, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":`+initParams+`}`+"\n")
	go func() {
		answered := map[string]bool{}
		for {
			select {
			case <-r.stop:
				return
			case <-time.After(time.Millisecond):
			}
			for _, m := range requests(t, r.out) {
				id := string(m.ID)
				if answered[id] {
					continue
				}
				answered[id] = true
				result := "null"
				if m.Method == "tabs/list" {
					result = tabs
				}
				if answer != nil {
					if a := answer(m.Method); a != "" {
						result = a
					}
				}
				if msg, ok := strings.CutPrefix(result, "error:"); ok {
					io.WriteString(r.pw, `{"jsonrpc":"2.0","id":`+id+`,"error":{"code":-32003,"message":"`+msg+`"}}`+"\n")
					continue
				}
				io.WriteString(r.pw, `{"jsonrpc":"2.0","id":`+id+`,"result":`+result+"}\n")
			}
		}
	}()
	t.Cleanup(r.close)
	return r
}

func (r *paneRig) close() { r.closing.Do(r.shutDown) }

func (r *paneRig) shutDown() {
	io.WriteString(r.pw, `{"jsonrpc":"2.0","id":99,"method":"shutdown"}`+"\n")
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		r.t.Error("serve didn't stop")
	}
	close(r.stop)
	r.pw.Close()
}

func (r *paneRig) notify(method string, params any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	io.WriteString(r.pw, string(b)+"\n")
}

func (r *paneRig) add(repo string, d store.Decision) {
	r.t.Helper()
	if err := store.Open(filepath.Join(r.home, ".claude", "decisions", repo)).Add(&d); err != nil {
		r.t.Fatal(err)
	}
}

// testPane is a pane connected to serve's socket.
type testPane struct {
	t     *testing.T
	c     net.Conn
	snaps chan pane.Snapshot
}

func (r *paneRig) connect(window string) *testPane { return r.connectAs(pane.Hello{Window: window}) }

func (r *paneRig) connectAs(hello pane.Hello) *testPane {
	r.t.Helper()
	var c net.Conn
	var err error
	for range 500 {
		if c, err = net.Dial("unix", filepath.Join(r.dir, pane.Socket)); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { c.Close() })
	b, _ := json.Marshal(hello)
	c.Write(append(b, '\n'))
	p := &testPane{t: r.t, c: c, snaps: make(chan pane.Snapshot, 64)}
	go func() {
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
		for sc.Scan() {
			var s pane.Snapshot
			if json.Unmarshal(sc.Bytes(), &s) == nil {
				p.snaps <- s
			}
		}
	}()
	return p
}

func (p *testPane) act(a pane.Action) {
	b, _ := json.Marshal(a)
	p.c.Write(append(b, '\n'))
}

// until reads snapshots until one passes ok.
func (p *testPane) until(what string, ok func(pane.Snapshot) bool) pane.Snapshot {
	p.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case s := <-p.snaps:
			if ok(s) {
				return s
			}
		case <-deadline:
			p.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func titles(ds []pane.Decision) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Title)
	}
	return out
}

const twoTabs = `[{"id":"t1","number":1,"name":"api","session":"s1","project":"InOut"},{"id":"t2","number":2,"name":"web","session":"s2","project":"InOut"}]`

func TestPaneFollowsItsWindowsTab(t *testing.T) {
	r := startServe(t, twoTabs)
	r.add("inout-0123abcd", store.Decision{Kind: "choice", Title: "From the api tab", Session: "s1", Project: "InOut"})
	r.add("inout-0123abcd", store.Decision{Kind: "choice", Title: "From the web tab", Session: "s2", Project: "InOut"})
	p := r.connect("w1")
	r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t1", "window": "w1"})
	s := p.until("the api tab", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	if s.Tab.Number != 1 || s.Tab.Name != "api" || s.Session != "s1" || s.Project != "InOut" || s.Step != 2 ||
		!reflect.DeepEqual(titles(s.Decisions), []string{"From the api tab"}) {
		t.Errorf("snapshot %+v", s)
	}
	if len(s.Decisions) == 1 && s.Decisions[0].Folder != filepath.Join(r.home, ".claude", "decisions", "inout-0123abcd") {
		t.Errorf("folder %q", s.Decisions[0].Folder)
	}
	// Another window moving doesn't move this one.
	r.notify("window/focus", map[string]any{"window": "w2", "tab": "t2"})
	r.notify("window/focus", map[string]any{"window": "w1", "tab": "t2"})
	s = p.until("the web tab", func(s pane.Snapshot) bool { return s.Tab.ID != "t1" })
	if s.Tab.ID != "t2" || !reflect.DeepEqual(titles(s.Decisions), []string{"From the web tab"}) {
		t.Errorf("after window/focus %+v", s)
	}
	// A second window's pane follows its own tab.
	q := r.connect("w2")
	q.until("w2 on the web tab", func(s pane.Snapshot) bool { return s.Tab.ID == "t2" })
	// A decision added elsewhere reaches the pane without being asked.
	r.add("inout-0123abcd", store.Decision{Kind: "choice", Title: "Another from web", Session: "s2", Project: "InOut"})
	p.until("the new decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 2 })
	// A pane coming back to a serve that hasn't heard where its window is
	// (serve started again) says the tab it last showed.
	back := r.connectAs(pane.Hello{Window: "w3", Tab: "t1"})
	back.until("the tab it last showed", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	// What InOut says wins over that.
	again := r.connectAs(pane.Hello{Window: "w1", Tab: "t1"})
	again.until("w1's tab from InOut", func(s pane.Snapshot) bool { return s.Tab.ID == "t2" })
}

func TestStepCycles(t *testing.T) {
	r := startServe(t, strings.ReplaceAll(twoTabs, `"project":"InOut"`, `"project":"InOut","projectId":"p1"`))
	r.add("inout-0123abcd", store.Decision{Kind: "choice", Title: "Waiting", Session: "s1", Project: "InOut"})
	p := r.connect("w1")
	r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t1", "window": "w1"})
	p.until("step 2", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" && s.Step == 2 })
	for _, want := range []int{3, 4, 1, 2} {
		p.act(pane.Action{Do: "step", Project: "p1", Tab: "t1"})
		s := p.until("the next step", func(s pane.Snapshot) bool { return s.Step == want })
		if len(s.Every) != 1 || s.Every[0].Name != "InOut" || s.Every[0].Step != want || s.Every[0].Decides != s.Decides || s.Decides != threshold.Decides(threshold.Step(want)) {
			t.Errorf("every %+v", s.Every)
		}
		if got := threshold.NewSteps(r.dir).For("t1", "p1"); int(got) != want {
			t.Errorf("stored step %d, want %d", got, want)
		}
	}
	p.act(pane.Action{Do: "step"})
	p.until("the refusal", func(s pane.Snapshot) bool {
		return s.Notice == "That session is closed and was in no project, so it has no step."
	})
}

func TestPaneActionsOutsideTheDecisionsFolderAreRefusedAndHide(t *testing.T) {
	r := startServe(t, twoTabs)
	p := r.connect("w1")
	p.until("a first snapshot", func(pane.Snapshot) bool { return true })
	for _, do := range []string{"choose", "condition", "text", "agree", "overrule"} {
		p.act(pane.Action{Do: do, Folder: "/f", ID: "d1", Option: 1})
		p.until(do, func(s pane.Snapshot) bool { return s.Notice == "That decision isn't in a decisions folder." })
		p.act(pane.Action{Do: "hide"})
		p.until("the notice gone", func(s pane.Snapshot) bool { return s.Notice == "" })
	}
	p.act(pane.Action{Do: "hide"})
	m := request(t, r.out, "panel/hide")
	if string(m.Params) != `{"panel":"decisions"}` {
		t.Errorf("panel/hide %s", m.Params)
	}
}

func TestTheNotSentNoticeNamesTheTab(t *testing.T) {
	a := newAround(nil, "", nil, nil, nil)
	a.TabChanged(tabRecord{ID: "t3", Number: 3})
	if got := a.TabLabel("t3"); got != "tab 3" {
		t.Errorf("open: %q", got)
	}
	// claude/undelivered can come after tab/closed.
	a.TabClosed("t3")
	if got := a.TabLabel("t3"); got != "tab 3" {
		t.Errorf("closed: %q", got)
	}
	if got := a.TabLabel("t9"); got != "" {
		t.Errorf("unknown: %q", got)
	}
}

// standalone is the panes on their own, over a fixed world.
func standalone(t *testing.T, w world) (*panes, *paneRig) {
	t.Helper()
	dir := shortDir(t)
	if w.step == nil {
		w.step = func(string, string) int { return 2 }
	}
	if w.title == nil {
		w.title = func(string, string) string { return "" }
	}
	h, err := listenPanes(dir, func() world { return w }, newStepKeeper(threshold.NewSteps(dir), &fakeHost{}, func() map[string]tabRecord { return w.tabs }, func() {}), &fakeHost{}, paneDeps{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, &paneRig{t: t, dir: dir}
}

var twoTabWorld = world{tabs: map[string]tabRecord{
	"t1": {ID: "t1", Number: 1, Name: "api", Session: "s1"},
	"t2": {ID: "t2", Number: 2, Name: "web", Session: "s2"},
}}

func TestADeliveryNoticeGoesToTheWindowOnItsTab(t *testing.T) {
	h, r := standalone(t, twoTabWorld)
	h.Focus("w1", "t1")
	h.Focus("w2", "t2")
	one, two := r.connect("w1"), r.connect("w2")
	one.until("w1's first", func(pane.Snapshot) bool { return true })
	two.until("w2's first", func(pane.Snapshot) bool { return true })
	h.NoticeTab("t1", "1 question not sent: tab 1's session changed. Ask again from the pane.")
	one.until("w1's notice", func(s pane.Snapshot) bool { return strings.HasPrefix(s.Notice, "1 question not sent") })
	// No window is on t9, so every pane hears it.
	h.NoticeTab("t9", "2 not sent: tab 9 closed. They are back to ready.")
	s := two.until("w2's notice", func(s pane.Snapshot) bool { return s.Notice != "" })
	if s.Notice != "2 not sent: tab 9 closed. They are back to ready." {
		t.Errorf("w2 was told %q", s.Notice)
	}
	one.until("w1's second notice", func(s pane.Snapshot) bool { return strings.HasPrefix(s.Notice, "2 not sent") })
}

func TestALaterNoticeOutlastsAnEarlierOneWithTheSameText(t *testing.T) {
	was := noticeLasts
	noticeLasts = 300 * time.Millisecond
	defer func() { noticeLasts = was }()
	h, _ := standalone(t, twoTabWorld)
	h.Notice("w1", "send isn't built yet.")
	time.Sleep(200 * time.Millisecond)
	h.Notice("w1", "send isn't built yet.")
	time.Sleep(200 * time.Millisecond) // the first one's time is up, the second's isn't
	h.mu.Lock()
	text := h.notices["w1"].text
	h.mu.Unlock()
	if text != "send isn't built yet." {
		t.Errorf("the second notice went with the first: %q", text)
	}
	waitFor(t, "the second to go", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		_, ok := h.notices["w1"]
		return !ok
	})
}

func TestAnActionClearsTheNoticeAndThePaneHearsOfIt(t *testing.T) {
	h, r := standalone(t, twoTabWorld)
	h.Focus("w1", "t1")
	p := r.connect("w1")
	p.act(pane.Action{Do: "choose"})
	p.until("the notice", func(s pane.Snapshot) bool { return s.Notice != "" })
	p.act(pane.Action{Do: "hide"})
	p.until("the notice gone", func(s pane.Snapshot) bool { return s.Notice == "" })
}

func TestATabOrClosedSessionIsUnderOneProject(t *testing.T) {
	dec := func(id string, number int, session string) *store.Decision {
		return &store.Decision{ID: id, Number: number, Session: session, Kind: "choice", Section: "needs-you", State: "open", Title: id, Group: "Plan", CreatedAt: at(60)}
	}
	w := world{
		tabs: map[string]tabRecord{"t4": {ID: "t4", Number: 4, Name: "no project", Session: "s4"}},
		every: []store.Located{
			{Repo: "inout-0123abcd", Decision: dec("d1", 1, "s4")},
			{Repo: "invoice-tools-89abcdef", Decision: dec("d2", 2, "s4")},
			{Repo: "invoice-tools-89abcdef", Decision: dec("d3", 3, "s9")},
			{Repo: "inout-0123abcd", Decision: dec("d4", 4, "s9")},
		},
		step:  func(string, string) int { return 2 },
		title: func(string, string) string { return "" },
	}
	got := everyFor(w)
	var shape []string
	for _, p := range got {
		for _, tb := range p.Tabs {
			var ids []string
			for _, d := range tb.Decisions {
				ids = append(ids, d.ID)
			}
			shape = append(shape, p.Name+": "+tb.Name+" "+strings.Join(ids, ","))
		}
	}
	want := []string{"inout: no project d1,d2", "invoice-tools: Plan d3,d4"}
	if !reflect.DeepEqual(shape, want) {
		t.Errorf("every %q, want %q", shape, want)
	}
}

func TestAPaneThatNeverReadsDoesNotHoldUpAnother(t *testing.T) {
	big := strings.Repeat("x", 4000)
	w := twoTabWorld
	for i := range 60 {
		w.every = append(w.every, store.Located{Repo: "r", Decision: &store.Decision{
			ID: "d" + itoa(i+1), Number: i + 1, Session: "s1", Kind: "choice", Section: "needs-you", State: "open", Title: big,
		}})
	}
	h, r := standalone(t, w)
	h.Focus("w1", "t1")
	h.Focus("w2", "t1")
	// The stuck pane says hello and then never reads a line.
	stuck, err := net.Dial("unix", filepath.Join(r.dir, pane.Socket))
	if err != nil {
		t.Fatal(err)
	}
	defer stuck.Close()
	stuck.Write([]byte(`{"window":"w1"}` + "\n"))
	time.Sleep(100 * time.Millisecond)
	p := r.connect("w2")
	start := time.Now()
	p.until("a snapshot", func(s pane.Snapshot) bool { return len(s.Decisions) == 60 })
	for _, text := range []string{"one", "two", "three"} {
		h.Notice("", text)
		p.until(text, func(s pane.Snapshot) bool { return s.Notice == text })
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("the working pane waited %v", d)
	}
}

func TestAPaneThatNeverSaysHelloIsLetGo(t *testing.T) {
	was := helloWait
	helloWait = 100 * time.Millisecond
	defer func() { helloWait = was }()
	_, r := standalone(t, twoTabWorld)
	c, err := net.Dial("unix", filepath.Join(r.dir, pane.Socket))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("read %v, want serve to close it", err)
	}
}

func TestTheSocketIsOnlyA(t *testing.T) {
	_, r := standalone(t, twoTabWorld)
	for path, want := range map[string]os.FileMode{filepath.Join(r.dir, pane.Socket): 0o600, r.dir: 0o700} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s is %v, want %v", path, got, want)
		}
	}
}

// A session is listed with its ready answers, open or not, so s can send
// them, even when nothing else of it waits.
func TestEveryListsAClosedSessionsReadyAnswers(t *testing.T) {
	root := "/r"
	ready := func(title, session, state string) store.Located {
		return store.Located{Repo: "invoice-tools-89abcdef", Decision: &store.Decision{ID: title, Title: title, Session: session, State: state, Section: "needs-you", Group: "ADR"}}
	}
	held := ready("d4", "s9", "ready")
	held.Decision.HeldFor = &store.HeldFor{Tab: "t9", Session: "s9"}
	w := world{
		root:  root,
		tabs:  map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "s1"}},
		every: []store.Located{ready("d1", "s9", "ready"), ready("d2", "s9", "ready"), ready("d3", "s1", "ready"), held, ready("d5", "s8", "sent")},
		step:  func(string, string) int { return 0 },
		title: func(string, string) string { return "" },
	}
	got := everyFor(w)
	if len(got) != 1 || len(got[0].Tabs) != 2 {
		t.Fatalf("every %+v", got)
	}
	// An open tab's ready answers count too, so s sends them.
	if open := got[0].Tabs[0]; open.Closed || open.Session != "s1" || open.Ready != 1 {
		t.Errorf("open tab %+v", open)
	}
	tab := got[0].Tabs[1]
	if !tab.Closed || tab.Session != "s9" || tab.Ready != 2 || len(tab.Decisions) != 0 || tab.Name != "ADR" {
		t.Errorf("closed session %+v", tab)
	}
}

func TestEveryViewDoesNotCountToldAnswers(t *testing.T) {
	mk := func(id string, told string) store.Located {
		return store.Located{Repo: "invoice-tools-89abcdef", Decision: &store.Decision{ID: id, Title: id, Session: "s9", State: "ready", Section: "needs-you", Group: "ADR", ToldAt: told}}
	}
	w := world{
		root:  "/r",
		tabs:  map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "s1"}},
		every: []store.Located{mk("d1", ""), mk("d2", "2026-12-04T00:00:00.000Z")},
		step:  func(string, string) int { return 0 },
		title: func(string, string) string { return "" },
	}
	got := everyFor(w)
	if len(got) != 1 || len(got[0].Tabs) != 1 || got[0].Tabs[0].Ready != 1 {
		t.Errorf("every %+v", got)
	}
}

// Clicking the top bar runs decisions.every: serve shows the panel and that
// window's pane is asked, once, for every session.
func TestTopBarCommandShowsEverySessionInItsWindow(t *testing.T) {
	r := startServe(t, twoTabs)
	p1, p2 := r.connect("w1"), r.connect("w2")
	r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t1", "window": "w1"})
	r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t2", "window": "w2"})
	p1.until("tab 1", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	p2.until("tab 2", func(s pane.Snapshot) bool { return s.Tab.ID == "t2" })
	r.notify("command/run", map[string]any{"command": "decisions.every", "tab": "t1", "window": "w1"})
	p1.until("every session", func(s pane.Snapshot) bool { return s.View == "every" })
	waitFor(t, "panel/show", func() bool {
		for _, m := range requests(t, r.out) {
			if m.Method == "panel/show" && strings.Contains(string(m.Params), `"decisions"`) && strings.Contains(string(m.Params), `"focus":true`) {
				return true
			}
		}
		return false
	})
	// Asked once: the next snapshot doesn't ask again.
	r.add(repo, choice("Later", "s1", nil))
	p1.until("next snapshot", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 && s.View == "" })
	select {
	case s := <-p2.snaps:
		if s.View != "" {
			t.Errorf("window 2 was asked too: %+v", s)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

// A Claude's state changing (working, idle) reads the store only when the
// tab's session changed, and then once: the panes reuse around's read.
func TestClaudeStateReadsTheStoreOnlyForANewSessionAndOnce(t *testing.T) {
	var reads atomic.Int32
	old := readEvery
	readEvery = func(home string) ([]store.Located, int, error) { reads.Add(1); return old(home) }
	t.Cleanup(func() { readEvery = old })
	r := startServe(t, twoTabs)
	r.add(repo, choice("Where the config lives", "s1", nil))
	p, _ := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	// What has been read once serve has had a second to do anything it
	// was going to.
	settled := func() int32 {
		time.Sleep(time.Second)
		return reads.Load()
	}
	// Past around's next look at the folders (pollEvery), which reads the
	// decision added after it started.
	time.Sleep(pollEvery + 500*time.Millisecond)
	before := settled()
	for _, state := range []string{"working", "idle", "working"} {
		r.notify("claude/state", map[string]any{"tab": "t1", "session": "s1", "state": state})
	}
	if got := settled(); got != before {
		t.Errorf("the same session read the store %d times", got-before)
	}
	r.notify("claude/state", map[string]any{"tab": "t1", "session": "s1b", "state": "working"})
	p.until("the new session", func(s pane.Snapshot) bool { return s.Session == "s1b" })
	if got := settled(); got != before+1 {
		t.Errorf("a new session read the store %d times, want once", got-before)
	}
}

// The snapshot says how many listed in every session aren't counted: old
// ones from sessions with no tab open.
func TestSnapshotSaysHowManyListedAreOlder(t *testing.T) {
	old := time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	l := func(session, created string) store.Located {
		return store.Located{Repo: "r", Decision: &store.Decision{ID: "d1", State: "open", Section: "needs-you", Session: session, CreatedAt: created}}
	}
	w := world{
		tabs:  map[string]tabRecord{"t1": {ID: "t1", Number: 1, Session: "s1"}},
		every: []store.Located{l("s1", old), l("s2", old), l("s2", time.Now().UTC().Format(time.RFC3339Nano)), l("s3", old)},
		step:  func(string, string) int { return 0 }, title: func(string, string) string { return "" },
	}
	if got := snapshotFor(w, "t1", nil).EveryOlder; got != 2 {
		t.Errorf("older %d, want 2", got)
	}
}

// A decision being checked isn't counted, so it isn't "older" either.
func TestSnapshotDoesNotCallADecisionBeingCheckedOlder(t *testing.T) {
	old := time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	w := world{
		tabs: map[string]tabRecord{"t1": {ID: "t1", Number: 1, Session: "s1"}},
		every: []store.Located{
			{Repo: "r", Decision: &store.Decision{ID: "d1", State: "open", Section: "needs-you", Session: "s2", CreatedAt: old, Checking: true}},
			{Repo: "r", Decision: &store.Decision{ID: "d2", State: "open", Section: "needs-you", Session: "s1", Checking: true}},
		},
		step: func(string, string) int { return 0 }, title: func(string, string) string { return "" },
	}
	if got := snapshotFor(w, "t1", nil).EveryOlder; got != 0 {
		t.Errorf("older %d, want 0", got)
	}
}

func TestSnapshotCarriesWaitingContextAndOutcomes(t *testing.T) {
	d := &store.Decision{ID: "d1", Number: 1, Kind: "choice", Section: "needs-you", State: "open", Title: "T",
		Waiting:  "blocked",
		Context:  &store.Context{Title: "Plugin work", Summary: "Adding records", Now: "Task 2", Step: "build"},
		Outcomes: []store.Outcome{{At: "2026-12-09T10:00:00.000Z", Did: "Added fields", Commits: []string{"abc123"}, Files: []string{"store/store.go"}}},
	}
	got := toPane("/root", store.Located{Repo: "r", Decision: d})
	want := pane.Decision{Waiting: "blocked",
		Context:  &pane.Context{Title: "Plugin work", Summary: "Adding records", Now: "Task 2", Step: "build"},
		Outcomes: []pane.Outcome{{At: "2026-12-09T10:00:00.000Z", Did: "Added fields", Commits: []string{"abc123"}, Files: []string{"store/store.go"}}},
	}
	if got.Waiting != want.Waiting || !reflect.DeepEqual(got.Context, want.Context) || !reflect.DeepEqual(got.Outcomes, want.Outcomes) {
		t.Fatalf("got %+v", got)
	}
}

func TestToPaneCarriesImpactAndClarity(t *testing.T) {
	d := &store.Decision{ID: "d1", Number: 1, Kind: "choice", State: "open", Impact: "hard-to-undo",
		Extra: store.Extra{"clarity": json.RawMessage(`"flagged"`), "clarityReason": json.RawMessage(`"no scenario"`)}}
	got := toPane("/root", store.Located{Repo: "r", Decision: d})
	if got.Impact != "hard-to-undo" || got.Clarity != "flagged" || got.ClarityReason != "no scenario" {
		t.Fatalf("got impact %q clarity %q reason %q", got.Impact, got.Clarity, got.ClarityReason)
	}
}

// overlayWorld is tabs 1 and 2 on sessions A and B, each with a waiting
// decision, A's at 10:00 and B's at 11:00.
func overlayDec(id, session, created string, over ...func(*store.Decision)) store.Located {
	d := &store.Decision{ID: id, Number: len(id), Session: session, Kind: "choice", Section: "needs-you", State: "open", Title: id, CreatedAt: created}
	for _, f := range over {
		f(d)
	}
	return store.Located{Repo: "inout-0123abcd", Decision: d}
}

func overlayTestWorld(tabs map[string]tabRecord, every ...store.Located) world {
	return world{root: "/r", tabs: tabs, every: every,
		step: func(string, string) int { return 0 }, title: func(string, string) string { return "" }}
}

func groupSessions(o *pane.Overlay) []string {
	var out []string
	for _, g := range o.Groups {
		out = append(out, g.Session)
	}
	return out
}

func TestOverlayPutsTheOwnerFirst(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
	}, overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"), overlayDec("d2", "B", "2026-12-09T11:00:00.000Z"))
	if got := groupSessions(overlayFor(w, "t1", nil)); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Errorf("owner t1: %v", got)
	}
	o := overlayFor(w, "t2", nil)
	if got := groupSessions(o); !reflect.DeepEqual(got, []string{"B", "A"}) {
		t.Errorf("owner t2: %v", got)
	}
	if g := o.Groups[0]; g.Tab != (pane.Tab{ID: "t2", Number: 2, Name: "web"}) || g.Name != "web" || g.Closed {
		t.Errorf("owner group %+v", g)
	}
}

func TestOverlayOrdersOthersByNewest(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
		"t3": {ID: "t3", Number: 3, Name: "quiet", Session: "C"},
	}, overlayDec("d1", "A", "2026-12-09T09:00:00.000Z"), overlayDec("d2", "B", "2026-12-09T12:00:00.000Z"))
	if got := groupSessions(overlayFor(w, "t3", nil)); !reflect.DeepEqual(got, []string{"B", "A"}) {
		t.Errorf("groups %v", got)
	}
}

func TestOverlayShellOwnerHasNoGroup(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
		"t3": {ID: "t3", Number: 3, Name: "zsh"},
	}, overlayDec("d1", "A", "2026-12-09T09:00:00.000Z"), overlayDec("d2", "B", "2026-12-09T12:00:00.000Z"))
	o := overlayFor(w, "t3", nil)
	if len(o.Groups) != 2 || o.Groups[0].Session != "B" {
		t.Errorf("groups %v", groupSessions(o))
	}
}

func TestOverlayClosedLast(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
	},
		overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"),
		overlayDec("d2", "B", "2026-12-09T11:00:00.000Z"),
		overlayDec("d3", "C", "2026-12-09T13:00:00.000Z", func(d *store.Decision) { d.Group = "Checkout page plan" }),
		overlayDec("d4", "C", "2026-12-09T12:00:00.000Z", func(d *store.Decision) {
			d.Context = &store.Context{Summary: "older summary"}
		}),
		overlayDec("d5", "C", "2026-12-09T14:00:00.000Z", func(d *store.Decision) {
			d.Context = &store.Context{Summary: "newest summary"}
		}),
	)
	o := overlayFor(w, "t1", nil)
	if got := groupSessions(o); !reflect.DeepEqual(got, []string{"A", "B", "C"}) {
		t.Fatalf("groups %v", got)
	}
	g := o.Groups[2]
	if !g.Closed || g.Tab != (pane.Tab{}) || g.Summary != "newest summary" {
		t.Errorf("closed group %+v", g)
	}
	if ids := []string{g.Decisions[0].ID, g.Decisions[1].ID, g.Decisions[2].ID}; !reflect.DeepEqual(ids, []string{"d5", "d3", "d4"}) {
		t.Errorf("rows %v, want newest first", ids)
	}
	if g.Name == "" {
		t.Errorf("closed group has no name")
	}
}

func TestOverlaySummaryComesFromTheSessionRecord(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "inout-0123abcd")
	if err := store.WriteSession(folder, &store.SessionRecord{Version: 1, Session: "A", Title: "Decisions revamp", Summary: "From the record"}); err != nil {
		t.Fatal(err)
	}
	w := overlayTestWorld(map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"}},
		overlayDec("d1", "A", "2026-12-09T10:00:00.000Z", func(d *store.Decision) { d.Context = &store.Context{Summary: "copy"} }))
	w.root = root
	if o := overlayFor(w, "t1", nil); len(o.Groups) != 1 || o.Groups[0].Summary != "From the record" {
		t.Errorf("groups %+v", o.Groups)
	}
}

func TestOverlayListsCheckedAndAnswered(t *testing.T) {
	ready := func(d *store.Decision) {
		one := 1
		d.State, d.Answer = "ready", &store.Answer{Option: &one, AnsweredAt: "2026-12-09T10:30:00.000Z"}
	}
	w := overlayTestWorld(map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"}},
		overlayDec("d1", "A", "2026-12-09T10:01:00.000Z", func(d *store.Decision) { d.State = "clarity-check" }),
		overlayDec("d2", "A", "2026-12-09T10:02:00.000Z", ready),
		overlayDec("d3", "A", "2026-12-09T10:03:00.000Z", ready, func(d *store.Decision) { d.ToldAt = "2026-12-09T10:40:00.000Z" }),
		overlayDec("d4", "A", "2026-12-09T10:04:00.000Z", ready, func(d *store.Decision) { d.State = "sent" }),
		overlayDec("d5", "A", "2026-12-09T10:05:00.000Z", ready),
		overlayDec("d6", "A", "2026-12-09T10:06:00.000Z", func(d *store.Decision) { d.Section, d.Checking = "claudes-call", true }),
		overlayDec("d7", "A", "2026-12-09T10:07:00.000Z", func(d *store.Decision) {
			// A stray stored key doesn't make it look held.
			d.Extra = store.Extra{"holding": json.RawMessage(`true`)}
		}),
	)
	holds := []deliver.Hold{{ID: "h1", Owner: "t1", Tab: "t1", Session: "A", Keys: []string{filepath.Join("/r", "inout-0123abcd") + "/d5"}, IDs: []string{"d5"}, Until: time.Now().Add(time.Hour)}}
	o := overlayFor(w, "t1", holds)
	if len(o.Groups) != 1 {
		t.Fatalf("groups %+v", o.Groups)
	}
	var ids []string
	for _, d := range o.Groups[0].Decisions {
		ids = append(ids, d.ID)
		if d.Holding {
			t.Errorf("%s says holding", d.ID)
		}
	}
	if want := []string{"d7", "d6", "d2", "d1"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("listed %v, want %v", ids, want)
	}
	if len(o.Holds) != 1 || o.Holds[0].ID != "h1" || o.Holds[0].Tab != (pane.Tab{ID: "t1", Number: 1, Name: "api"}) ||
		!reflect.DeepEqual(o.Holds[0].Decisions, []string{"d5"}) || !reflect.DeepEqual(o.Holds[0].Keys, holds[0].Keys) {
		t.Errorf("holds %+v", o.Holds)
	}
	// The docked pane's snapshot marks the held one, and only it.
	w.held = heldKeys(holds)
	for _, d := range snapshotFor(w, "t1", nil).Decisions {
		if d.Holding != (d.ID == "d5") {
			t.Errorf("docked %s holding %v", d.ID, d.Holding)
		}
	}
}

// standaloneWith is standalone with the panes' deps.
func standaloneWith(t *testing.T, w world, deps paneDeps) (*panes, *paneRig) {
	t.Helper()
	dir := shortDir(t)
	if w.step == nil {
		w.step = func(string, string) int { return 2 }
	}
	if w.title == nil {
		w.title = func(string, string) string { return "" }
	}
	h, err := listenPanes(dir, func() world { return w }, newStepKeeper(threshold.NewSteps(dir), &fakeHost{}, func() map[string]tabRecord { return w.tabs }, func() {}), &fakeHost{}, deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, &paneRig{t: t, dir: dir}
}

var overlayTwoTabWorld = world{
	root: "/r",
	tabs: twoTabWorld.tabs,
	every: []store.Located{
		overlayDec("d1", "s1", "2026-12-09T10:00:00.000Z"),
		overlayDec("d2", "s2", "2026-12-09T11:00:00.000Z"),
	},
}

func TestOverlayNoticeStaysInTheOverlay(t *testing.T) {
	h, r := standalone(t, overlayTwoTabWorld)
	h.Focus("w1", "t1")
	docked := r.connect("w1")
	docked.until("w1's first", func(s pane.Snapshot) bool { return s.Tab.ID == "t1" })
	o := r.connectAs(pane.Hello{Mode: "tab"})
	o.until("the overlay's first", func(s pane.Snapshot) bool { return s.Overlay != nil })
	h.Notice(tabKey, "x")
	o.until("the overlay's notice", func(s pane.Snapshot) bool { return s.Notice == "x" && s.Overlay != nil })
	// Something else changes, so the docked pane is sent another snapshot.
	h.Notice("w1", "y")
	s := docked.until("w1's notice", func(s pane.Snapshot) bool { return s.Notice != "" })
	if s.Notice != "y" || s.Overlay != nil {
		t.Errorf("docked pane got %q, overlay %v", s.Notice, s.Overlay != nil)
	}
}

// cacheHome is a temp HOME with decisions in two repository folders, and
// the root they are under.
func cacheHome(t *testing.T) (home, root string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	root = filepath.Join(home, ".claude", "decisions")
	for _, f := range []struct {
		repo string
		n    int
	}{{"inout-0123abcd", 3}, {"invoice-tools-89abcdef", 2}} {
		st := store.Open(filepath.Join(root, f.repo))
		for i := 1; i <= f.n; i++ {
			d := &store.Decision{ID: fmt.Sprintf("d%d", i), Number: i, Kind: "choice", Section: "needs-you", State: "open", Title: fmt.Sprintf("%s %d", f.repo, i)}
			if err := st.Write(d); err != nil {
				t.Fatal(err)
			}
		}
	}
	return home, root
}

// countingCache is a cache that counts the files it reads.
func countingCache() (*everyCache, *atomic.Int32) {
	c := newEveryCache()
	var reads atomic.Int32
	read := c.read
	c.read = func(dir, id string) (*store.Decision, error) { reads.Add(1); return read(dir, id) }
	return c, &reads
}

func TestEveryCacheMatchesStoreEvery(t *testing.T) {
	home, root := cacheHome(t)
	if err := os.WriteFile(filepath.Join(root, "inout-0123abcd", "d9.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Open(filepath.Join(root, "tmp-x")).Write(&store.Decision{ID: "d1", Number: 1, Title: "scratch"}); err != nil {
		t.Fatal(err)
	}
	want, wantBad, err := store.Every(home)
	if err != nil {
		t.Fatal(err)
	}
	c := newEveryCache()
	for i := range 2 {
		got, bad, err := c.Every(home)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) || bad != wantBad {
			t.Errorf("call %d: got %d decisions, %d unreadable; want %d, %d", i, len(got), bad, len(want), wantBad)
		}
	}
	if len(want) != 5 || wantBad != 1 {
		t.Errorf("fixture: %d decisions, %d unreadable", len(want), wantBad)
	}
}

func TestEveryCacheRereadsOnlyWhatChanged(t *testing.T) {
	home, root := cacheHome(t)
	c, reads := countingCache()
	if _, _, err := c.Every(home); err != nil {
		t.Fatal(err)
	}
	eq(t, "first call reads all", reads.Load(), int32(5))
	reads.Store(0)
	c.Every(home)
	eq(t, "nothing changed", reads.Load(), int32(0))

	st := store.Open(filepath.Join(root, "inout-0123abcd"))
	d, err := st.Read("d2")
	if err != nil {
		t.Fatal(err)
	}
	d.State, d.Answer = "ready", &store.Answer{Option: new(int), AnsweredAt: at(0)}
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	got, _, _ := c.Every(home)
	eq(t, "one rewritten", reads.Load(), int32(1))
	for _, l := range got {
		if l.Repo == "inout-0123abcd" && l.Decision.ID == "d2" && l.Decision.State != "ready" {
			t.Errorf("d2 is %q", l.Decision.State)
		}
	}

	if err := os.Remove(filepath.Join(root, "inout-0123abcd", "d2.json")); err != nil {
		t.Fatal(err)
	}
	got, _, _ = c.Every(home)
	eq(t, "4 left", len(got), 4)
	for _, l := range got {
		if l.Repo == "inout-0123abcd" && l.Decision.ID == "d2" {
			t.Errorf("d2 still there")
		}
	}
}

func TestEveryCacheKeepsLastGoodOnHalfWrite(t *testing.T) {
	home, root := cacheHome(t)
	c := newEveryCache()
	c.Every(home)
	path := filepath.Join(root, "inout-0123abcd", "d1.json")
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, whole[:len(whole)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	title := func(ls []store.Located) string {
		for _, l := range ls {
			if l.Repo == "inout-0123abcd" && l.Decision.ID == "d1" {
				return l.Decision.Title
			}
		}
		return ""
	}
	got, bad, _ := c.Every(home)
	eq(t, "half-written keeps the old copy", title(got), "inout-0123abcd 1")
	eq(t, "not unreadable", bad, 0)

	st := store.Open(filepath.Join(root, "inout-0123abcd"))
	var d store.Decision
	if err := json.Unmarshal(whole, &d); err != nil {
		t.Fatal(err)
	}
	d.Title = "rewritten"
	if err := st.Write(&d); err != nil {
		t.Fatal(err)
	}
	got, bad, _ = c.Every(home)
	eq(t, "whole again", title(got), "rewritten")
	eq(t, "still none unreadable", bad, 0)
}

func TestEveryCacheHandsOutCopies(t *testing.T) {
	home, _ := cacheHome(t)
	c := newEveryCache()
	got, _, _ := c.Every(home)
	got[0].Decision.State = "sent"
	again, _, _ := c.Every(home)
	eq(t, "cache unchanged", again[0].Decision.State, "open")
}

// benchHome is a temp HOME with 1,250 decisions in five folders, and the
// store of the first.
func benchHome(b *testing.B) (string, *store.Store) {
	b.Helper()
	home := b.TempDir()
	root := filepath.Join(home, ".claude", "decisions")
	var first *store.Store
	for f := range 5 {
		st := store.Open(filepath.Join(root, fmt.Sprintf("repo%d-0123abcd", f)))
		if first == nil {
			first = st
		}
		for i := 1; i <= 250; i++ {
			d := &store.Decision{ID: fmt.Sprintf("d%d", i), Number: i, Kind: "choice", Section: "needs-you", State: "open",
				Title: "Where the config file lives", Scenario: strings.Repeat("It runs from packages/api and needs settings. ", 10),
				Options: []store.Option{{ID: 1, Label: "Project root"}, {ID: 2, Label: "Per package"}}, CreatedAt: "2026-12-09T12:00:00.000Z"}
			if err := st.Write(d); err != nil {
				b.Fatal(err)
			}
		}
	}
	return home, first
}

// BenchmarkEveryAfterOneChange is one decision changing, then every
// decision read: by store.Every, and by the cache.
func BenchmarkEveryAfterOneChange(b *testing.B) {
	change := func(b *testing.B, st *store.Store, i int) {
		d, err := st.Read("d1")
		if err != nil {
			b.Fatal(err)
		}
		d.Title = fmt.Sprintf("changed %d", i)
		if err := st.Write(d); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("store.Every", func(b *testing.B) {
		home, st := benchHome(b)
		b.ResetTimer()
		for i := range b.N {
			b.StopTimer()
			change(b, st, i)
			b.StartTimer()
			if _, _, err := store.Every(home); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("everyCache", func(b *testing.B) {
		home, st := benchHome(b)
		c := newEveryCache()
		if _, _, err := c.Every(home); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		for i := range b.N {
			b.StopTimer()
			change(b, st, i)
			b.StartTimer()
			if _, _, err := c.Every(home); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// Enter on any overlay row opens it in the docked pane, even one the
// docked pane's own snapshot doesn't carry: another session's answer, or
// one of Claude's calls from before the pane's look.
func TestOverlayEnterOpensAnyRowInTheDockedPane(t *testing.T) {
	ready := func(d *store.Decision) {
		one := 1
		d.State, d.Answer = "ready", &store.Answer{Option: &one, AnsweredAt: "2026-12-09T10:30:00.000Z"}
	}
	callOf := func(d *store.Decision) {
		d.Section, d.State, d.DecidedBy = "claudes-call", "ready", "claude"
		d.CreatedAt = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	}
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
		"t3": {ID: "t3", Number: 3, Name: "docs", Session: "C"},
	},
		overlayDec("d2", "B", "2026-12-09T10:00:00.000Z", ready, func(d *store.Decision) { d.Title = "Answered in tab 2" }),
		overlayDec("d3", "B", "2026-12-09T10:00:00.000Z", callOf, func(d *store.Decision) { d.Title = "Claude took this one" }),
	)
	titles := map[string]string{"d2": "Answered in tab 2", "d3": "Claude took this one"}
	w.looked = time.Now()
	h, r := standaloneWith(t, w, paneDeps{root: "/r"})
	h.Focus("w3", "t3")
	docked := r.connect("w3")
	docked.until("w3's first", func(s pane.Snapshot) bool { return s.Tab.ID == "t3" })
	o := r.connectAs(pane.Hello{Mode: "tab"})
	o.until("the overlay's first", func(s pane.Snapshot) bool { return s.Overlay != nil })
	folder := filepath.Join("/r", "inout-0123abcd")
	for _, id := range []string{"d2", "d3"} {
		o.act(pane.Action{Do: "open", Folder: folder, ID: id})
		s := docked.until(id+"'s view", func(s pane.Snapshot) bool { return s.View == "decision:"+folder+"/"+id })
		var m tea.Model = pane.New(pane.Config{})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
		m, _ = m.Update(s)
		v := ansi.Strip(m.View().Content)
		if !strings.Contains(v, "Decisions · "+id) || !strings.Contains(v, titles[id]) {
			t.Errorf("%s: the docked pane shows %q", id, v)
		}
	}
}

// Connecting isn't a look: the tab says when the user looks, and it connects again
// whenever serve restarts.
func TestConnectingDoesNotMarkALook(t *testing.T) {
	dir := shortDir(t)
	seen := calls.NewSeen(dir)
	t0 := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	if err := seen.Looked(t0); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "seen.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, r := standaloneWith(t, overlayTwoTabWorld, paneDeps{seen: seen})
	o := r.connectAs(pane.Hello{Mode: "tab"})
	o.until("the overlay's first", func(s pane.Snapshot) bool { return s.Overlay != nil })
	after, err := os.ReadFile(filepath.Join(dir, "seen.json"))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "seen.json", string(after), string(before))
}

// Decisions with no session are one group, "no session", after the closed
// ones, not a closed group called "session ".
func TestOverlayListsNoSessionLast(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"}},
		overlayDec("d1", "", "2026-12-09T15:00:00.000Z"),
		overlayDec("d2", "A", "2026-12-09T10:00:00.000Z"),
		overlayDec("d3", "C", "2026-12-09T11:00:00.000Z"),
		overlayDec("d4", "", "2026-12-09T09:00:00.000Z"),
	)
	o := overlayFor(w, "t1", nil)
	if got := groupSessions(o); !reflect.DeepEqual(got, []string{"A", "C", ""}) {
		t.Fatalf("groups %q", got)
	}
	g := o.Groups[2]
	if g.Name != "no session" || g.Closed || g.Tab != (pane.Tab{}) || len(g.Decisions) != 2 {
		t.Errorf("no-session group %+v", g)
	}
}

// Closed sessions named by their decisions' group are told apart by their
// session's first 8 characters; one with a session record keeps its title.
func TestOverlayClosedGroupsNamedByGroupAreToldApart(t *testing.T) {
	group := func(d *store.Decision) { d.Group = "Hand check" }
	w := overlayTestWorld(map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"}},
		overlayDec("d1", "sess-aaa-1111", "2026-12-09T12:00:00.000Z", group),
		overlayDec("d2", "sess-bbb-2222", "2026-12-09T11:00:00.000Z", group),
		overlayDec("d3", "sess-ccc-3333", "2026-12-09T10:00:00.000Z", group),
	)
	w.title = func(_, session string) string {
		if session == "sess-ccc-3333" {
			return "Checkout page plan"
		}
		return ""
	}
	var names []string
	for _, g := range overlayFor(w, "t1", nil).Groups {
		names = append(names, g.Name)
	}
	if want := []string{"Hand check · sess-aaa", "Hand check · sess-bbb", "Checkout page plan"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names %q, want %q", names, want)
	}
}

// Serve's being-checked rule is the pane's: the overlay's rows, s's "being
// checked" count and the marker all agree.
func TestBeingCheckedIsOneRule(t *testing.T) {
	for _, st := range []string{"open", "live", "clarity-check", "ready", "sent", "parked"} {
		for _, checking := range []bool{false, true} {
			d := &store.Decision{State: st, Checking: checking}
			if got, want := beingChecked(d), pane.BeingChecked(pane.Decision{State: st, Checking: checking}); got != want {
				t.Errorf("%s checking %v: serve %v, pane %v", st, checking, got, want)
			}
		}
	}
}

// An overlay's snapshot carries no per-tab lists: it draws only Overlay.
func TestOverlaySnapshotLeavesOutThePerTabLists(t *testing.T) {
	_, r := standalone(t, overlayTwoTabWorld)
	o := r.connectAs(pane.Hello{Mode: "tab"})
	s := o.until("the overlay's first", func(s pane.Snapshot) bool { return s.Overlay != nil })
	if len(s.Decisions) != 0 || len(s.Every) != 0 {
		t.Errorf("overlay snapshot carries %d decisions and %d projects", len(s.Decisions), len(s.Every))
	}
	if len(s.Overlay.Groups) != 2 {
		t.Errorf("groups %+v", s.Overlay.Groups)
	}
}

// Each group's name and summary are worked out once a round, however many
// overlays are open.
func TestOverlayGroupNamesOncePerRound(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
	}, overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"), overlayDec("d3", "C", "2026-12-09T11:00:00.000Z"))
	titles := 0
	w.title = func(string, string) string { titles++; return "Closed one" }
	memo := newOverlayMemo()
	a, b := overlayForRound(w, "t1", nil, memo), overlayForRound(w, "t2", nil, memo)
	eq(t, "titles asked", titles, 1)
	eq(t, "names", []string{a.Groups[1].Name, b.Groups[1].Name}, []string{"Closed one", "Closed one"})
}

func TestPaneMirrorsRun(t *testing.T) {
	d := &store.Decision{ID: "d1", Number: 1, Kind: "choice", State: "open",
		Options: []store.Option{{ID: 1, Label: "Push", Run: "git push origin side-bar"}, {ID: 2, Label: "Wait"}}}
	got := toPane("/root", store.Located{Repo: "r", Decision: d})
	if got.Options[0].Run != "git push origin side-bar" || got.Options[1].Run != "" {
		t.Fatalf("got %+v", got.Options)
	}
}

func TestOverlayGroupCarriesNow(t *testing.T) {
	for _, c := range []struct {
		name string
		r    store.SessionRecord
		want string
	}{
		{"now", store.SessionRecord{Now: &store.SessionNow{Text: "Hand check"}, Plan: []store.PlanItem{{Text: "B", Status: "active"}}}, "Hand check"},
		{"active step", store.SessionRecord{Plan: []store.PlanItem{{Text: "A", Status: "done"}, {Text: "B", Status: "active"}}}, "B"},
		{"active sub-step", store.SessionRecord{Plan: []store.PlanItem{{Text: "B", Status: "active", Steps: []store.PlanItem{{Text: "B1", Status: "done"}, {Text: "B2", Status: "active"}}}}}, "B2"},
	} {
		root := t.TempDir()
		folder := filepath.Join(root, "inout-0123abcd")
		c.r.Version, c.r.Session = 1, "A"
		if err := store.WriteSession(folder, &c.r); err != nil {
			t.Fatal(err)
		}
		w := overlayTestWorld(map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"}},
			overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"))
		w.root = root
		if o := overlayFor(w, "t1", nil); len(o.Groups) != 1 || o.Groups[0].Now != c.want {
			t.Errorf("%s: groups %+v", c.name, o.Groups)
		}
	}
}

// The board lists every session's decisions with no tab first, kept
// together by project, and says where each is: the tab's InOut project and
// key, else the project stored on the decision, else its repository.
func TestBoardForPlacesEveryProject(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A", Project: "inout", ProjectName: "Decisions revamp", Key: "5K1"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B", Project: "invoice-tools"},
		"t3": {ID: "t3", Number: 3, Name: "esc", Session: "E", Project: "inout", ProjectName: "Decisions revamp", Key: "5J1"},
	},
		overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"),
		overlayDec("d2", "B", "2026-12-09T11:00:00.000Z"),
		overlayDec("d3", "C", "2026-12-09T12:00:00.000Z", func(d *store.Decision) { d.Project = "Checks" }),
		overlayDec("d4", "D", "2026-12-09T12:30:00.000Z"),
		overlayDec("d5", "E", "2026-12-09T13:00:00.000Z"),
	)
	calls := []pane.Call{
		{Decision: pane.Decision{ID: "d6", Session: "A", Folder: "/r/inout-0123abcd"}, TabNumber: 1},
		{Decision: pane.Decision{ID: "d7", Session: "Z", Folder: "/r/inout-0123abcd"}},
	}
	o := boardFor(w, nil, newOverlayMemo(), calls)
	if got := groupSessions(o); !reflect.DeepEqual(got, []string{"E", "A", "B", "D", "C"}) {
		t.Errorf("groups %v", got)
	}
	var places []pane.Place
	for _, g := range o.Groups {
		if g.Place == nil {
			t.Fatalf("group %s has no place", g.Session)
		}
		places = append(places, *g.Place)
	}
	want := []pane.Place{{Project: "Decisions revamp", Key: "5J1"}, {Project: "Decisions revamp", Key: "5K1"}, {Project: "invoice-tools"}, {Project: "inout"}, {Project: "Checks"}}
	if !reflect.DeepEqual(places, want) {
		t.Errorf("places %+v, want %+v", places, want)
	}
	if len(o.Calls) != 2 || o.Calls[0].Place == nil || *o.Calls[0].Place != (pane.Place{Project: "Decisions revamp", Key: "5K1"}) ||
		o.Calls[1].Place == nil || *o.Calls[1].Place != (pane.Place{Project: "inout"}) {
		t.Errorf("calls %+v", o.Calls)
	}
	// The overlay's own snapshot is unchanged: no places.
	for _, g := range overlayFor(w, "t1", nil).Groups {
		if g.Place != nil {
			t.Errorf("overlay group %s has a place", g.Session)
		}
	}
}

func TestToPaneCarriesTheNewFields(t *testing.T) {
	d := &store.Decision{ID: "d1", Number: 1, Kind: "choice", Section: "needs-you", State: "answered", Title: "T",
		Checked: "Read the code", IfNothing: "Nothing breaks", ForWhom: "ops", FollowsUp: "d0",
		Answer: &store.Answer{Text: "no", OverruleReason: "Too slow"},
	}
	got := toPane("/root", store.Located{Repo: "r", Decision: d})
	if got.Checked != "Read the code" || got.IfNothing != "Nothing breaks" || got.ForWhom != "ops" || got.FollowsUp != "d0" {
		t.Fatalf("got %+v", got)
	}
	if got.Answer == nil || got.Answer.OverruleReason != "Too slow" {
		t.Fatalf("answer %+v", got.Answer)
	}
}

func blocked(d *store.Decision) { d.Waiting = "blocked" }

func TestOverlayPutsBlockedSessionsAboveHere(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
		"t3": {ID: "t3", Number: 3, Name: "docs", Session: "C"},
	},
		overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"),
		overlayDec("d2", "B", "2026-12-09T09:00:00.000Z", blocked),
		overlayDec("d3", "C", "2026-12-09T12:00:00.000Z"),
	)
	if got := groupSessions(overlayFor(w, "t1", nil)); !reflect.DeepEqual(got, []string{"B", "A", "C"}) {
		t.Errorf("groups %v", got)
	}
}

func TestOverlayHereFirstAmongBlocked(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
	},
		overlayDec("d1", "A", "2026-12-09T09:00:00.000Z", blocked),
		overlayDec("d2", "B", "2026-12-09T12:00:00.000Z", blocked),
	)
	if got := groupSessions(overlayFor(w, "t1", nil)); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Errorf("groups %v", got)
	}
}

func TestAnsweredBlockedDecisionDoesNotLiftItsSession(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
	},
		overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"),
		overlayDec("d2", "B", "2026-12-09T12:00:00.000Z", blocked, func(d *store.Decision) { d.State = "ready" }),
	)
	if got := groupSessions(overlayFor(w, "t1", nil)); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Errorf("groups %v", got)
	}
}

func TestBlockedFirstWithinASession(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"}},
		overlayDec("d1", "A", "2026-12-09T09:00:00.000Z", blocked),
		overlayDec("d2", "A", "2026-12-09T12:00:00.000Z"),
	)
	g := overlayFor(w, "t1", nil).Groups[0]
	if ids := []string{g.Decisions[0].ID, g.Decisions[1].ID}; !reflect.DeepEqual(ids, []string{"d1", "d2"}) {
		t.Errorf("rows %v", ids)
	}
}

func TestBoardLiftsAProjectWithABlockedSession(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A", Project: "inout"},
		"t3": {ID: "t3", Number: 3, Name: "cp", Session: "C", Project: "cp"},
	},
		overlayDec("d1", "A", "2026-12-09T09:00:00.000Z", blocked),
		overlayDec("d3", "C", "2026-12-09T13:00:00.000Z"),
	)
	o := boardFor(w, nil, newOverlayMemo(), nil)
	var projects []string
	for _, g := range o.Groups {
		projects = append(projects, g.Place.Project)
	}
	if !reflect.DeepEqual(projects, []string{"inout", "cp"}) {
		t.Errorf("projects %v, want the blocked one first", projects)
	}
}

func TestBoardSortsBlockedFirstInsideAProject(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A", Project: "inout"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B", Project: "inout"},
	},
		overlayDec("d1", "A", "2026-12-09T12:00:00.000Z"),
		overlayDec("d2", "B", "2026-12-09T09:00:00.000Z", blocked),
	)
	if got := groupSessions(boardFor(w, nil, newOverlayMemo(), nil)); !reflect.DeepEqual(got, []string{"B", "A"}) {
		t.Errorf("groups %v", got)
	}
}

func TestClosedSessionsStayLastEvenWhenBlocked(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
	},
		overlayDec("d1", "A", "2026-12-09T10:00:00.000Z"),
		overlayDec("d2", "Z", "2026-12-09T12:00:00.000Z", blocked),
	)
	o := overlayFor(w, "t1", nil)
	if got := groupSessions(o); !reflect.DeepEqual(got, []string{"A", "Z"}) || !o.Groups[1].Closed {
		t.Errorf("groups %v", got)
	}
}
