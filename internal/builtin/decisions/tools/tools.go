// Package tools answers Claude's calls to the decisions tools (decisions_add,
// decisions_update, decisions_answer, decisions_list, decisions_get,
// decisions_calls, decisions_session and decisions_outcome).
// The refusals and answers are worded as the mod words them, so Claude reads the
// same text inside InOut and outside it. What the plugin adds is the impact
// of a decision and the threshold that lets Claude take some itself.
package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// Request is one Claude's call to a tool: mcp/call's params.
type Request struct {
	Tool    string
	Args    json.RawMessage
	Tab     string
	Session string // the Claude session id
	Project string // the repository
	// ProjectID is the InOut project, "" at the top level. It and Tab set the step.
	ProjectID string
	Cwd       string
}

// Env is what the tools need from the plugin around them.
type Env struct {
	// Store opens the store of the repository a folder is in.
	Store func(cwd string) (*store.Store, error)
	// Steps holds each project's step, and each session's own.
	Steps *threshold.Steps
	// NoStep leaves the step out of decisions_list, as it can't be told.
	NoStep bool
	// Read is told of each decision decisions_get returns: the store folder
	// it came from, its id and the session that read it.
	Read func(dir, id, session string)
	// Changed is told of every decision a tool writes.
	Changed func(d *store.Decision)
	// Every returns the decisions of every repository, for decisions_calls.
	Every func() ([]store.Located, error)
	// Check starts the check of a decision decisions_add would take as
	// Claude's call: its store folder and id. It is called with the lock
	// held and must not wait for the check. With none, such a decision
	// waits for the user.
	Check func(dir, id string)
	// Clarity starts the clarity check of a decision decisions_add stored:
	// its store folder and id. It is called with the lock held and must not
	// wait for the check; the Wait it returns is settled once the check is
	// done. With none, there is no clarity check.
	Clarity func(dir, id string) *Wait
}

// Reply is a tool call's answer: the text for Claude, and whether it is a
// refusal or a failure.
type Reply struct {
	Text    string
	IsError bool
}

// Wait is a tool call's reply that is settled later, outside the lock.
// Exactly one of the call's reply and a later note carries it: either Await
// takes the reply Settle gave, or Await gives up first and Settle returns
// false, so whoever settled it sends a note instead.
type Wait struct {
	mu      sync.Mutex
	ch      chan Reply // holds the settled reply until Await takes it
	settled bool
	gaveUp  bool
}

// NewWait is a wait nobody has settled yet.
func NewWait() *Wait { return &Wait{ch: make(chan Reply, 1)} }

// SettledWait is a wait already settled with r, for a check that couldn't
// run and so has its answer straight away.
func SettledWait(r Reply) *Wait {
	w := NewWait()
	w.Settle(r)
	return w
}

// Settle gives the wait its reply. It returns false when the call has
// already replied without it (Await gave up), and the caller then sends the
// reply as a note. A second Settle is ignored and returns false.
func (w *Wait) Settle(r Reply) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.gaveUp || w.settled {
		return false
	}
	w.settled = true
	w.ch <- r
	return true
}

// Await waits for the reply for up to limit, or until stop closes (nil
// never closes). It returns false when it gives up, and from then on Settle
// returns false.
func (w *Wait) Await(limit time.Duration, stop <-chan struct{}) (Reply, bool) {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case r := <-w.ch:
		return r, true
	case <-timer.C:
	case <-stop:
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case r := <-w.ch: // settled while we were giving up
		return r, true
	default:
		w.gaveUp = true
		return Reply{}, false
	}
}

// Call answers a tool call: the text for Claude, and whether it is a refusal
// or a failure.
func Call(env Env, c Request) (text string, isError bool) {
	text, isError, _ = CallWait(env, c)
	return text, isError
}

// CallWait answers a tool call as Call does, and hands back the wait for a
// reply settled later, or nil when the text is the whole answer. The caller
// awaits it after releasing the lock.
func CallWait(env Env, c Request) (text string, isError bool, wait *Wait) {
	var run func(*call) (string, bool)
	switch c.Tool {
	case "decisions_add":
		run = (*call).add
	case "decisions_update":
		run = (*call).update
	case "decisions_answer":
		run = (*call).answer
	case "decisions_list":
		run = (*call).list
	case "decisions_get":
		run = (*call).get
	case "decisions_calls":
		run = (*call).calls
	case "decisions_session":
		run = (*call).session
	case "decisions_outcome":
		run = (*call).outcome
	default:
		return "No tool called " + c.Tool + ".", true, nil
	}
	in := input{}
	if args := bytes.TrimSpace(c.Args); len(args) > 0 && !bytes.Equal(args, []byte("null")) {
		if err := json.Unmarshal(args, &in); err != nil || in == nil {
			return c.Tool + " refused: give the arguments as an object.", true, nil
		}
	}
	st, err := env.Store(c.Cwd)
	if err != nil {
		return "Could not open this repository's decisions: " + err.Error(), true, nil
	}
	cl := &call{env: env, req: c, st: st, in: in}
	text, isError = run(cl)
	return text, isError, cl.wait
}

// call is one tool call under way.
type call struct {
	env  Env
	req  Request
	st   *store.Store
	in   input
	wait *Wait // set by add when the reply is settled later
}

// failed is the answer when the store couldn't be read or written.
func (c *call) failed(err error) (string, bool) {
	return c.req.Tool + " failed: " + err.Error(), true
}

func (c *call) changed(d *store.Decision) {
	if c.env.Changed != nil {
		c.env.Changed(d)
	}
}

// mine is the calling session's decisions, oldest first (the mod's readAll).
func (c *call) mine() ([]*store.Decision, error) {
	ds, _, err := c.st.ForSession(c.req.Session)
	return ds, err
}

// hit is a decision numbered as asked, and where. d is nil when its file can't be
// read, so that it may be the calling session's.
type hit struct {
	d  *store.Decision
	at place
}

// own is the calling session's decisions numbered id in where, and those that may
// be. There is none when none is known to be.
func (c *call) own(id string, where []place) (hits []hit) {
	if c.req.Session == "" || !decisionID().MatchString(id) {
		return nil
	}
	known := false
	for _, p := range where {
		d, err := store.Open(p.dir).Read(id)
		if err == nil && d.Session == c.req.Session {
			hits, known = append(hits, hit{d, p}), true
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			hits = append(hits, hit{at: p})
		}
	}
	if !known {
		return nil
	}
	return hits
}

// everywhere is the places repo names, every repository when it names none.
func (c *call) everywhere() ([]place, string) {
	if repo := c.in["repo"]; repo != nil && repo != "" {
		return c.places(repo)
	}
	return c.places("all")
}

// whichRepo is what to say when id could be any of hits.
func whichRepo(id string, hits []hit) string {
	var in []string
	for _, h := range hits {
		title := "can't be read"
		if h.d != nil {
			title = fmt.Sprintf("%q", h.d.Title)
		}
		in = append(in, filepath.Base(h.at.dir)+" ("+title+")")
	}
	return fmt.Sprintf("%s is in more than one repository: %s. Call again with repo.", id, strings.Join(in, ", "))
}

// find is the calling session's decision that id and repo name, in whichever
// repository it is, and has the call write there. It is nil when there is none;
// instead is why it can't be told which is meant. It never picks between two.
func (c *call) find() (d *store.Decision, instead string) {
	id, _ := c.in["id"].(string)
	where, unknown := c.everywhere()
	if unknown != "" {
		return nil, c.req.Tool + " refused: " + unknown
	}
	hits := c.own(id, where)
	switch len(hits) {
	case 0:
		return nil, ""
	case 1:
		if !hits[0].at.isHere {
			c.st = store.Open(hits[0].at.dir)
		}
		return hits[0].d, ""
	}
	return nil, c.req.Tool + " refused: " + whichRepo(id, hits)
}

// ReadIn ends a refusal that sends session to read id, stored in st, when its
// number alone would get it another: one of its own, in another repository.
func ReadIn(st *store.Store, id, session string) string {
	if !st.Shares(id, session) {
		return ""
	}
	return " Read it with repo: " + filepath.Base(st.Dir()) + "."
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// input is a tool's arguments as JSON gave them. A key that is missing is the
// mod's undefined; a key that is there with null is not.
type input map[string]any

func (in input) has(k string) bool {
	_, ok := in[k]
	return ok
}

// field is a key of v when v is an object, as the mod's `v?.[k]`.
func field(v any, k string) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	x, ok := m[k]
	return x, ok
}

func isBlank(v any) bool {
	s, ok := v.(string)
	return !ok || strings.TrimSpace(s) == ""
}

// trimmed is v's text trimmed, or "" when v isn't text.
func trimmed(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// whole is v as a whole number, as Number.isInteger allows it.
func whole(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// jsString is v as JavaScript's String(v) gives it, for refusals that name
// what Claude sent. present is false for a key that wasn't given.
func jsString(v any, present bool) string {
	if !present {
		return "undefined"
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if e != nil {
				parts[i] = jsString(e, true)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// jsLength is a string's length as JavaScript counts it, in UTF-16 units.
func jsLength(s string) int { return len(utf16.Encode([]rune(s))) }

// settledWord is how a refusal says why a decision in that state can't be
// changed: "is already sent", or "is still being checked for clarity".
func settledWord(state string) string {
	if state == store.StateClarityCheck {
		return "is still being checked for clarity"
	}
	return "is already " + state
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// isOneOf reports whether v is text and one of list.
func isOneOf(v any, list []string) bool {
	s, ok := v.(string)
	return ok && contains(list, s)
}
