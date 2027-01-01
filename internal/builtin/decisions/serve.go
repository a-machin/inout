package decisions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	claudecalls "github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/check"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/spend"
)

const (
	apiLevel        = 1
	codeNoMethod    = -32601
	codeNoSuchThing = -32002
	// codeShuttingDown answers a tool call that arrives after shutdown.
	codeShuttingDown = -32000
	// codeBadParams answers a tool call whose params couldn't be read.
	codeBadParams = -32602
	// codeBusy answers a tool call that waited too long for its session.
	codeBusy = -32001
)

// callTool answers a tool call, with the wait for a reply settled later. A
// variable so a test can hold a call open.
var callTool = tools.CallWait

// clarityWait is how long a decisions_add call waits for its clarity check
// before replying "being checked". InOut gives a tool call 10 seconds, then
// drops the reply, so it stays well inside that. A variable so a test can
// shorten it.
var clarityWait = 8 * time.Second

// newEnv is what the tools need: each repository's store under the home
// folder, and the steps kept in the plugin's data folder dir.
func newEnv(dir string, home homeFolder) tools.Env {
	var mu sync.Mutex
	stores := map[string]*store.Store{}
	return tools.Env{
		Store: func(cwd string) (*store.Store, error) {
			if cwd == "" {
				// Without it, git would run in serve's own folder and the
				// decision would land where no pane looks.
				return nil, errors.New("the call came with no folder")
			}
			if home.err != nil {
				return nil, home.err
			}
			d, err := store.Dir(home.path, cwd)
			if err != nil {
				return nil, err
			}
			// One Store per folder, so adds in this process take turns.
			mu.Lock()
			defer mu.Unlock()
			if stores[d] == nil {
				stores[d] = store.Open(d)
			}
			return stores[d], nil
		},
		Steps: threshold.NewSteps(dir),
		Every: func() ([]store.Located, error) {
			if home.err != nil {
				return nil, home.err
			}
			every, _, err := readEvery(home.path)
			return every, err
		},
		// Read and Changed are filled in by delivery and the pane.
		Read:    func(string, string, string) {},
		Changed: func(*store.Decision) {},
	}
}

// checkRunner is what runs the check before a decision is taken as
// Claude's call. A variable so a test needn't run a model.
var checkRunner = func() check.Runner { return check.Claude{} }

// readEvery reads every repository's decisions, re-reading only the files
// that changed since it last read them. Around, the panes and the tools share
// it. A variable so a test can count the reads.
var readEvery = newEveryCache().Every

// safeCall runs one tool call while holding mu, and returns the wait for a
// reply settled later, which the caller awaits after mu is released. A panic
// in a tool answers the call as a failure, with no wait, instead of taking
// serve down with it.
func safeCall(mu *sync.Mutex, env tools.Env, req tools.Request) (text string, isError bool, wait *tools.Wait) {
	mu.Lock()
	defer mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s panicked: %v\n%s", req.Tool, r, debug.Stack())
			text, isError, wait = fmt.Sprintf("%s failed: %v", req.Tool, r), true, nil
		}
	}()
	return callTool(env, req)
}

// eventsWait is how long serve waits, as it stops, for the events it has begun.
const eventsWait = time.Second

// subscribe is the events serve asks InOut for. claude/delivered and
// claude/undelivered come without asking.
var subscribe = []string{"claude/sessionStart", "claude/userPromptSubmit", "claude/stop", "claude/state", "tab/opened", "tab/changed", "tab/closed", "window/focus", "space/shown"}

// host is InOut as delivery calls it. An error that isn't InOut's own
// answer (a time-out, InOut gone, the pipe failing) means the call may or
// may not have happened, which delivery has to know.
type host struct{ p *peer }

func (h host) Call(method string, params, result any) error {
	err := h.p.call(method, params, result)
	var refused *rpcError
	if err == nil || errors.As(err, &refused) {
		return err
	}
	return fmt.Errorf("%w: %v", deliver.ErrNoAnswer, err)
}

// event is the params of the notifications delivery is told of.
type event struct {
	Tab            string   `json:"tab"`
	Session        string   `json:"session"`
	IDs            []string `json:"ids"`
	Reason         string   `json:"reason"`
	Source         string   `json:"source"`
	Cwd            string   `json:"cwd"`
	TranscriptPath string   `json:"transcriptPath"`
	ID             string   `json:"id"` // tab/closed's tab
	State          string   `json:"state"`
	Since          int64    `json:"since"`
	Float          string   `json:"float"` // set when it is the tab's float's, not its own
}

// homeFolder is the person's home folder, looked up once when serve starts. A
// refresh that is still running when HOME changes, as it does when a test
// ends, then never reads another home's decisions.
type homeFolder struct {
	path string
	err  error // why there is none
}

func findHome() homeFolder {
	path, err := os.UserHomeDir()
	return homeFolder{path: path, err: err}
}

// decisions is ~/.claude/decisions, or "" when there is no home folder.
func (h homeFolder) decisions() string {
	if h.err != nil {
		return ""
	}
	return store.Root(h.path)
}

// projects is ~/.claude/projects, where Claude keeps each conversation's
// transcript, or "" when there is no home folder.
func (h homeFolder) projects() string {
	if h.err != nil {
		return ""
	}
	return filepath.Join(h.path, ".claude", "projects")
}

// newSender is delivery for serve: the stores under the home folder, written
// under the lock the tools run under. A notice is a toast; it is sent from a
// goroutine, as the notifications that cause one are handled in the read
// loop, which must be free to read the answer.
func newSender(p *peer, mu *sync.Mutex, home homeFolder) *deliver.Sender {
	s := deliver.New(host{p}, home.decisions(), mu)
	s.Projects = home.projects()
	s.Notice = func(tab, text string) {
		params := map[string]any{"text": text}
		if tab != "" {
			params["tab"] = tab
		}
		go func() {
			if err := p.call("toast/show", params, nil); err != nil {
				log.Print(err)
			}
		}()
	}
	return s
}

// settle is how long after a Stop the transcript is read for a question, as
// the reply can be written to it just after. InOut waits as long.
var settle = time.Second

// run is `decisions serve` over in and out. dir is its data folder. It
// returns when the host asks it to shut down or closes its input, once the
// tool calls under way have answered.
func run(in io.Reader, out io.Writer, dir string) error {
	p := newPeer(out)
	home := findHome()
	env := newEnv(dir, home)
	stop := make(chan struct{})
	var once sync.Once
	// Pasted images older than 30 days are deleted, at start and daily.
	go func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			if _, err := images.Sweep(dir, time.Now(), images.Keep); err != nil {
				log.Printf("images sweep: %v", err)
			}
			select {
			case <-t.C:
			case <-stop:
				return
			}
		}
	}()
	// Tool calls run beside the read loop, so a call never holds up the
	// messages after it, but one at a time, so two calls never change the
	// same decision at once.
	var calls sync.WaitGroup
	var callMu sync.Mutex
	sender := newSender(p, &callMu, home)
	sender.DataDir = dir
	env.Read = sender.Read
	seen := claudecalls.NewSeen(dir)
	looked := NewLooked(dir)
	lastLooked := seen.LastLooked
	ar := newAround(host{p}, home.decisions(), func() ([]store.Located, int, error) {
		if home.err != nil {
			return nil, 0, home.err
		}
		return readEvery(home.path)
	}, lastLooked, realClock{})
	defer ar.Close()
	ar.book = newSessionBook(dir)
	defer func() { ar.book.Close(time.Now()) }()
	sender.TabLabel = ar.TabLabel
	// A refresh calls InOut, so it never runs in the read loop or under a
	// tool's lock. Around's refresh asks the panes to look again after it.
	refresh := ar.Request
	holds := deliver.NewHolds(deliver.RealClock(), deliver.HoldFor, refresh)
	ar.SetHolds(holds)
	held := heldFileIn(dir)
	if home.err == nil {
		held.putBackAll(home.decisions()) // before anything can be answered or sent
	}
	// A decision under the step is checked before it is taken, off the
	// read loop and never under the tools' lock while the model runs.
	checker := &check.Checker{Runner: checkRunner(), Lock: &callMu, Steps: env.Steps, Note: sender.Note, Changed: refresh, Spend: spend.New(spend.High)}
	checker.Spend.Log = paths.TokenUseFrom(dir)
	keeper := newStepKeeper(env.Steps, host{p}, ar.Tabs, refresh)
	defer env.Steps.Close()
	chat := &chatFlags{host: host{p}}
	var toldAsked sync.Map // session to the message last told of, see claude/stop
	deps := paneDeps{check: checker.Once, held: held, root: home.decisions(), lock: &callMu, sender: sender, seen: seen, looked: looked, changed: refresh, tabs: ar.Tabs, projects: home.projects(), holds: holds, socket: ar.book.Socket, settings: ar.Settings, settled: chat.Settled}
	pn, perr := listenPanes(dir, func() world { return readWorld(ar, env, home, lastLooked, looked) }, keeper, host{p}, deps)
	if perr != nil {
		log.Printf("no socket for the pane, so it will wait: %v", perr)
	} else {
		defer pn.Close()
		sender.Given = pn.Given
		ar.changed = pn.Request
		toast := sender.Notice
		sender.Notice = func(tab, text string) {
			toast(tab, text)
			pn.NoticeTab(tab, text)
		}
	}
	paneRequest := func() {
		if pn != nil {
			pn.Request()
		}
	}
	env.Changed = func(*store.Decision) { refresh() }
	defer func() {
		// Checks under way are stopped, and their claude killed, before
		// serve goes, within a moment.
		checker.Close()
		stopped := make(chan struct{})
		go func() { checker.Wait(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(2 * time.Second):
		}
	}()
	env.Check = checker.Check
	env.Clarity = checker.Clarity
	// Closed once serve is stopping, so calls waiting on a clarity check
	// reply "being checked" at once and the decision stays clarity-check.
	waitsStop := make(chan struct{})
	var lifeMu sync.Mutex // guards stopping, so no call starts while run waits for the rest
	stopping := false
	var events tabEvents
	// The first word of a tab that wasn't back when the plugin started, which
	// may be no more than an event of its Claude's, running all along.
	here := func(tab, session, float string) {
		if float == "" && sender.Awaited(tab, session) {
			events.add(tab, func() {
				if sender.Here(tab, session) {
					refresh()
				}
			})
		}
	}
	handle := func(m message) {
		isRequest := len(m.ID) > 0
		switch m.Method {
		case "initialize":
			var use tokenUse
			_ = json.Unmarshal(m.Params, &use)
			keepTokenUse(dir, use)
			checker.SetLow(use.low()) // before Resume below
			chat.Init(m.Params)
			var says struct {
				Placed bool `json:"placed"`
			}
			_ = json.Unmarshal(m.Params, &says)
			keeper.steps.SaysWho(says.Placed) // before Start below
			p.reply(m.ID, map[string]any{"api": apiLevel, "subscribe": subscribe, "answers": []string{askedMethod}})
			// Answers held when InOut last stopped are queued again. It calls
			// InOut, so not from the read loop.
			go func() {
				if err := sender.Start(); err != nil {
					log.Print(err)
				}
				// After that, so holds it cleared aren't counted.
				if err := ar.Start(); err != nil {
					log.Print(err)
				}
				keeper.Start()
				// Checks under way when serve last stopped run again.
				checker.Resume(home.decisions())
			}()
		case "tokenUse/changed":
			var use tokenUse
			if json.Unmarshal(m.Params, &use) == nil {
				keepTokenUse(dir, use)
				checker.SetLow(use.low())
			}
		case "decides/set":
			var e struct {
				Project, Tab string
				Step         int
			}
			if json.Unmarshal(m.Params, &e) == nil {
				events.add("decides/set", func() { keeper.Set(e.Project, e.Tab, e.Step) })
			}
		case "tab/opened", "tab/changed":
			var e struct {
				Tab tabRecord `json:"tab"`
			}
			if json.Unmarshal(m.Params, &e) == nil && e.Tab.ID != "" {
				// Not before a resume is done: a tab moved to its new session
				// too soon leaves the old one's decisions with no tab, and
				// sending one would open a second tab for it.
				events.inOrder(e.Tab.ID, func() {
					changed := ar.TabChanged(e.Tab)
					keeper.Seen(e.Tab)
					if pn != nil {
						pn.TabOn(e.Tab.ID)
					}
					if changed {
						refresh()
					}
				})
				here(e.Tab.ID, e.Tab.Session, "")
			}
		case "panel/opened", "window/focus":
			// Which tab a window is on, so its pane shows that tab.
			var e struct{ Tab, Window string }
			if json.Unmarshal(m.Params, &e) == nil && pn != nil {
				pn.Focus(e.Window, e.Tab)
			}
		case "space/shown":
			// A window came to show the decisions tab, over a session's tab.
			var e struct{ Space, Window, Tab, Arg, ArgProject, ArgRepo string }
			if json.Unmarshal(m.Params, &e) == nil && pn != nil {
				pn.Shown(e.Space, e.Window, e.Tab, e.Arg, e.ArgProject, e.ArgRepo)
			}
		case "command/run":
			// decisions.every, from the palette (p in the decisions tab
			// sends serve's every action instead): show the
			// panel in that window on every session. decisions.pane shows the panel
			// without serve being asked.
			var e struct{ Command, Window, Tab string }
			if json.Unmarshal(m.Params, &e) != nil || pn == nil {
				return
			}
			if e.Command == "decisions.session" {
				pn.OpenStrip(e.Window, e.Tab)
			}
			if e.Command == "decisions.blocked" {
				go pn.showBlocked(e.Window, e.Tab)
			}
			if e.Command == everyCommand {
				pn.ShowEvery(e.Window)
				// It calls InOut, so not from the read loop.
				go func() {
					if err := p.call("panel/show", map[string]any{"panel": panelID, "focus": true}, nil); err != nil {
						log.Printf("panel/show: %v", err)
					}
				}()
			}
		case "claude/state":
			var e event
			// Only a new session changes what is counted: working and idle
			// don't, and reading every decision for each is costly. The
			// decisions tab shows them, from what was last read.
			if json.Unmarshal(m.Params, &e) == nil && e.Tab != "" {
				events.inOrder(e.Tab, func() { // as tab/changed
					newSession, moved := ar.State(e.Tab, e.Session, e.State, e.Since)
					if pn != nil && e.Session != "" {
						pn.TabOn(e.Tab)
					}
					if newSession {
						refresh()
					} else if moved {
						paneRequest()
					}
					if e.Float == "" {
						if e.State == "working" {
							keeper.Prompted(e.Tab)
						}
						keeper.soon(e.Tab)
					}
				})
				here(e.Tab, e.Session, e.Float)
			}
		case askedMethod:
			chat.Asked(m.Params, func(taken bool) { p.reply(m.ID, map[string]bool{"taken": taken}) })
		case "shutdown":
			p.reply(m.ID, nil)
			once.Do(func() { close(stop) })
		case "mcp/call":
			lifeMu.Lock()
			if stopping {
				lifeMu.Unlock()
				p.replyError(m.ID, codeShuttingDown, "decisions is shutting down")
				return
			}
			calls.Add(1)
			lifeMu.Unlock()
			var req tools.Request
			badParams := json.Unmarshal(m.Params, &req)
			// A session just resumed has its decisions carried over first.
			resumed := events.pending(req.Tab)
			// Both waits come out of the time InOut gives the call.
			giveUp := time.Now().Add(clarityWait)
			go func() {
				defer calls.Done()
				if badParams != nil {
					p.replyError(m.ID, codeBadParams, "the tool call couldn't be read: "+badParams.Error())
					return
				}
				if resumed != nil {
					select {
					case <-resumed:
					case <-waitsStop:
						p.replyError(m.ID, codeShuttingDown, "decisions is shutting down")
						return
					case <-time.After(time.Until(giveUp)):
						p.replyError(m.ID, codeBusy, "this session's decisions are still being read after its restart, so nothing was done. Try again in a moment")
						return
					}
				}
				ar.book.Heard(req.Session, time.Now())
				text, isError, wait := safeCall(&callMu, env, req)
				// Outside the lock, so other calls and the check itself can
				// take it while this one waits.
				if wait != nil {
					if r, ok := wait.Await(time.Until(giveUp), waitsStop); ok {
						text, isError = r.Text, r.IsError
					}
				}
				p.reply(m.ID, map[string]any{
					"content": []map[string]string{{"type": "text", "text": text}},
					"isError": isError,
				})
			}()
		case "claude/delivered", "claude/undelivered", "claude/stop", "claude/sessionStart", "claude/userPromptSubmit", "tab/closed":
			var e event
			if json.Unmarshal(m.Params, &e) != nil {
				return
			}
			if m.Method == "claude/userPromptSubmit" && e.Float == "" {
				chat.Prompted(e.Session)
			}
			if e.Float == "" && m.Method == "claude/userPromptSubmit" {
				keeper.Prompted(e.Tab)
			} else if e.Float == "" && m.Method == "claude/stop" {
				keeper.Stopped(e.Tab)
			}
			tab := e.Tab
			if m.Method == "tab/closed" {
				tab = e.ID
				events.inOrder(tab, func() { ar.TabClosed(tab); keeper.Closed(tab) })
			}
			// Off the read loop: these read transcripts and take the tools'
			// lock (see tabEvents).
			events.add(tab, func() {
				// A Claude in the tab's float has sessions of its own.
				place, own := e.Tab, e.Session
				if e.Float != "" {
					place, own = e.Tab+"/"+e.Float, ""
				}
				switch m.Method {
				case "claude/delivered":
					sender.Delivered(e.Tab, e.Session, e.IDs)
					keeper.Delivered(e.Tab, e.IDs)
					refresh()
				case "claude/undelivered":
					sender.Undelivered(e.Tab, e.IDs, e.Reason)
					keeper.Undelivered(e.Tab, e.IDs)
					refresh()
				case "claude/stop":
					sender.Stop(e.Tab, own, e.TranscriptPath)
					if e.Float != "" || chat.flags.Load() || !lowTokenUse(dir) {
						break
					}
					// Off the read loop, once the reply is in the transcript.
					time.AfterFunc(settle, func() {
						if !lowTokenUse(dir) {
							return
						}
						key := unflaggedQuestion(hookInput{Session: e.Session, Cwd: e.Cwd, TranscriptPath: e.TranscriptPath})
						// Once for each message, as a Stop can come twice.
						if was, _ := toldAsked.Swap(e.Session, key); key != "" && was != key {
							sender.Notice(e.Tab, "Claude asked you something in chat, not in the decisions pane.")
						}
					})
				case "claude/sessionStart":
					if e.Float == "" && (e.Source == "startup" || e.Source == "clear") {
						keeper.NewSession(e.Tab)
					} else if e.Float == "" && e.Source == "resume" {
						keeper.Stopped(e.Tab)
					}
					<-sender.Repaired()
					if sender.SessionStart(place, e.Session, e.Source, e.TranscriptPath) {
						refresh()
					}
					// After delivery has carried a resumed conversation's
					// decisions over, so a reopened session's answers go to
					// the session they are on now.
					if pn != nil && e.Float == "" {
						pn.SessionStarted(e.Tab, e.Session)
					}
				case "claude/userPromptSubmit":
					sender.Seen(place, e.Session)
				case "tab/closed":
					<-sender.Repaired() // or Start would still wait for the tab
					sender.Closed(e.ID)
					if pn != nil {
						pn.TabClosed(e.ID)
					}
					paneRequest()
				}
			})
			if m.Method == "claude/stop" || m.Method == "claude/userPromptSubmit" {
				here(e.Tab, e.Session, e.Float)
			}
		default:
			if isRequest {
				p.replyError(m.ID, codeNoMethod, "no method "+m.Method)
			}
		}
	}
	readErr := make(chan error, 1)
	go func() { readErr <- p.read(in, handle) }()
	var err error
	select {
	case err = <-readErr:
	case <-stop:
	}
	holds.Close()
	close(waitsStop)
	lifeMu.Lock()
	stopping = true
	lifeMu.Unlock()
	calls.Wait()
	if left := events.finish(eventsWait); len(left) > 0 {
		log.Printf("stopped before these tabs' events were done, so a resumed session's decisions may not have been carried over: %s", strings.Join(left, ", "))
	}
	return err
}

// readWorld is what the panes' snapshots are made from: the tabs around
// knows and every repository's decisions, as around last read them when
// the store hasn't changed since, else read now.
func readWorld(ar *around, env tools.Env, home homeFolder, lastLooked func() time.Time, looked *Looked) world {
	w := world{
		root: home.decisions(), tabs: ar.Tabs(), looked: lastLooked(), lookedAt: looked.All(),
		step:    func(tab, project string) int { return int(env.Steps.For(tab, project)) },
		ownStep: env.Steps.Own,
		title:   tools.SessionTitle,
	}
	if every, unreadable, ok := ar.Last(w.looked); ok {
		w.every, w.unreadable = every, unreadable
		w.off = ar.Off(every)
		return w
	}
	if home.err != nil {
		log.Printf("panes: %v", home.err)
		w.failed = true
		return w
	}
	var err error
	if w.every, w.unreadable, err = readEvery(home.path); err != nil {
		log.Printf("panes: %v", err)
		w.failed = true
	}
	w.off = ar.Off(w.every)
	return w
}
