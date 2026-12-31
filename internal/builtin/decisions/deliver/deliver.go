package deliver

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Host is InOut, as the plugin calls it: a request and its answer. A call
// InOut didn't answer (it timed out, or InOut went) returns an error that
// wraps ErrNoAnswer; any other error is InOut's refusal.
type Host interface {
	Call(method string, params, result any) error
}

// ErrNoAnswer is wrapped by a Host error when InOut never answered, so the
// call may or may not have happened.
var ErrNoAnswer = errors.New("InOut didn't answer")

// ErrMoved is wrapped by Send's error when a decision has gone to another session
// since the caller read it, as /clear takes it. Nothing was sent.
var ErrMoved = errors.New("has moved to another session")

// What a delivery sends a decision as, also kept on its hold (heldFor.as).
const (
	asAnswer   = "answer"
	asQuestion = "question"
	asOverrule = "overrule"
	// asWithdrawn tells Claude the person marked a decision not needed. It
	// is never held: nothing waits to be read, so it has no HeldFor.
	asWithdrawn = "withdrawn"
)

// item is one decision a delivery carries: the store folder it lives in,
// its id there, and what it goes as.
type item struct {
	dir, id, as string
}

// asked is a question handed to Claude, waiting for the stop that ends the
// turn answering it, and when it was handed over.
type asked struct {
	item
	since time.Time
	// session is the one it was put to, when that was before the plugin
	// started: only that one's stop has its reply. "" for whichever is there.
	session string
}

// delivery is one claude/deliver waiting to be handed to Claude.
type delivery struct {
	tab, session string
	items        []item
}

// tabInfo is the part of a tab record the Sender uses.
type tabInfo struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	State   string `json:"state,omitempty"`
}

// Sender queues pointers with InOut and keeps the decisions they carry up to
// date as InOut hands them over or gives them back. It writes to the stores
// under mu, the lock the tools hold while they run, so a tool and a delivery
// never change the same decision at once.
type Sender struct {
	host Host
	root string // ~/.claude/decisions, one folder per repository
	mu   *sync.Mutex

	// Notice is told what the person should hear about a delivery that
	// failed, and the tab it was for, or "" when that tab has closed.
	Notice func(tab, text string)
	// Given is told of an answer Claude has just been handed, and the tab it is
	// in. It runs on its own, without the lock.
	Given func(tab, dir string, d *store.Decision)
	// TabLabel is how a notice names a tab ("tab 3"), or "" when it isn't
	// known.
	TabLabel func(tab string) string
	// Projects is ~/.claude/projects, where Claude keeps its transcripts, and
	// DataDir the plugin's data folder: the repair reads one and keeps copies in the
	// other. Without both it does nothing.
	Projects, DataDir string

	deliveries map[string]*delivery // by claude/deliver id
	replies    map[string][]asked   // the questions each tab was handed, awaiting its next stop
	sessions   map[string]string    // the Claude session last seen in each tab, or <tab>/<float> for a float's
	over       map[string][]item    // the answers held when Start ran, by tab, for those it had no word of
	early      map[string]string    // the session each delivery handed over before Start knew of it went to; nil once Start does
	astray     map[string]*delivery // what was taken back from a session that didn't ask, by delivery id, in case it gets there even so
	opening    chan struct{}        // room for the few tabs whose decisions are read at once
	left       map[string][]string  // what the repair left where it is, by tab
	overTimer  *time.Timer          // see giveUp
	repaired   chan struct{}        // closed once Start has put back what it can
	isRepaired func()               // closes it, once
	closes     map[string]int       // how many times each tab has closed, so a stop's late read can tell
	lastID     int64
	seenMu     sync.Mutex      // guards seen, which the read loop asks, never waiting for mu
	seen       map[string]bool // the tabs InOut has given with a session (see Awaited)
	stops      sync.WaitGroup  // the stops still reading their reply
}

// New is a Sender for the stores under root. mu is the lock the tools run
// under.
func New(host Host, root string, mu *sync.Mutex) *Sender {
	repaired := make(chan struct{})
	return &Sender{
		repaired:   repaired,
		isRepaired: sync.OnceFunc(func() { close(repaired) }),
		host:       host,
		root:       root,
		mu:         mu,
		deliveries: map[string]*delivery{},
		replies:    map[string][]asked{},
		sessions:   map[string]string{},
		over:       map[string][]item{},
		early:      map[string]string{},
		astray:     map[string]*delivery{},
		opening:    make(chan struct{}, 4),
		left:       map[string][]string{},
		seen:       map[string]bool{},
		closes:     map[string]int{},
	}
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// newID is a claude/deliver id, decisions-<unix nanos>, never the same as
// the last one even when the clock hasn't moved. Called with mu held.
func (s *Sender) newID() string {
	n := time.Now().UnixNano()
	if n <= s.lastID {
		n = s.lastID + 1
	}
	s.lastID = n
	return fmt.Sprintf("decisions-%d", n)
}

// folders is every repository's store folder under root, less the mod's
// scratch folders.
func (s *Sender) folders() []string {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("delivery: %v", err)
		}
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), "tmp-") && !strings.HasPrefix(e.Name(), "replay-") {
			out = append(out, filepath.Join(s.root, e.Name()))
		}
	}
	return out
}

// locate is the folder d is stored in. Ids repeat across repositories, so it
// is the folder whose decision of that id has the same session and was
// created at the same moment.
func (s *Sender) locate(d *store.Decision) (string, error) {
	moved := false
	for _, dir := range s.folders() {
		x, err := store.Open(dir).Read(d.ID)
		if err != nil || x.CreatedAt != d.CreatedAt {
			continue
		}
		if x.Session == d.Session {
			return dir, nil
		}
		moved = true
	}
	if moved {
		return "", fmt.Errorf("%s %w", d.ID, ErrMoved)
	}
	return "", fmt.Errorf("%s isn't in any repository's decisions", d.ID)
}

// change reads one decision afresh, lets f change it, and writes it back
// when f says so.
func change(it item, f func(d *store.Decision) bool) {
	st := store.Open(it.dir)
	d, err := st.Read(it.id)
	if err != nil {
		log.Printf("delivery: %v", err)
		return
	}
	if !f(d) {
		return
	}
	if err := st.Write(d); err != nil {
		log.Printf("delivery: %v", err)
	}
}

// heldBy is whether d is still held by delivery id for that tab and
// session. A hold written before holds named their delivery counts as any
// delivery's.
func heldBy(d *store.Decision, id, tab, session string) bool {
	h := d.HeldFor
	return h != nil && h.Tab == tab && h.Session == session && (h.Delivery == "" || h.Delivery == id)
}

// Send tells the Claude session in tab that the person answered, asked about
// or overruled these decisions. Each is held for the tab until InOut hands
// the pointer over. idle is whether that Claude was last seen idle, so the
// pointer waits for the person's next message in the tab. watching is
// InOut's word that a Claude was watching the tab and took the pointer
// straight away (false from an InOut that doesn't say). When InOut didn't
// answer, the error wraps ErrNoAnswer and the holds stay, as it may have
// queued the pointer. Send takes the lock itself, so it must be called
// without it.
func (s *Sender) Send(tab, session string, answered, asked, overruled []*store.Decision) (idle, watching bool, err error) {
	var items []item
	s.mu.Lock()
	for _, group := range []struct {
		as string
		ds []*store.Decision
	}{{asAnswer, answered}, {asQuestion, asked}, {asOverrule, overruled}} {
		for _, d := range group.ds {
			dir, err := s.locate(d)
			if err != nil {
				s.mu.Unlock()
				return false, false, err
			}
			items = append(items, item{dir: dir, id: d.ID, as: group.as})
		}
	}
	if len(items) == 0 {
		s.mu.Unlock()
		return false, false, nil
	}
	// Still locked, so /clear can't move one between its being found and held.
	watching, err = s.queueLocked(tab, session, "", items)
	if err != nil {
		return false, false, err
	}
	var rec tabInfo
	if err := s.host.Call("tab/get", map[string]any{"tab": tab}, &rec); err != nil {
		log.Printf("delivery: %v", err)
		return false, watching, nil
	}
	return rec.State != "working" && rec.State != "needs_you", watching, nil
}

// Withdrawn tells the Claude session in tab that the person marked d as not
// needed, as a visible line. Unlike Send it holds nothing and sets no HeldFor,
// since there is nothing for Claude to read and nothing to send again. watching
// is as Send's. When InOut didn't answer, the error wraps ErrNoAnswer. It takes
// the lock itself, so it must be called without it.
func (s *Sender) Withdrawn(tab, session string, d *store.Decision) (watching bool, err error) {
	s.mu.Lock()
	dir, err := s.locate(d)
	s.mu.Unlock()
	if err != nil {
		return false, err
	}
	return s.queue(tab, session, "", []item{{dir: dir, id: d.ID, as: asWithdrawn}})
}

// queue holds items for tab and session and asks InOut to deliver their
// pointer, under id, or a new id when it is "". Queuing an id InOut still
// holds replaces that entry. The delivery is recorded before InOut is asked,
// so its claude/delivered can't come first. If InOut refuses, the holds go;
// if it doesn't answer, they stay, for a later claude/delivered or the next
// start.
func (s *Sender) queue(tab, session, id string, items []item) (watching bool, err error) {
	s.mu.Lock()
	return s.queueLocked(tab, session, id, items)
}

// queueLocked is queue, called with mu held. It lets go of it.
func (s *Sender) queueLocked(tab, session, id string, items []item) (watching bool, err error) {
	goesAgain := id != ""
	if id == "" {
		id = s.newID()
	} else if s.deliveries[id] == nil { // handed over, or back, since again took it up
		s.mu.Unlock()
		return false, nil
	}
	var answers, questions, overrules, withdrawn []string
	namesRepo := false
	for _, it := range items {
		titled := true
		if it.as != asWithdrawn {
			change(it, func(d *store.Decision) bool {
				titled = !goesAgain || d.HeldFor != nil && d.HeldFor.Titled
				d.HeldFor = &store.HeldFor{Tab: tab, Session: session, At: now(), As: it.as, Delivery: id, Titled: titled}
				return true
			})
		}
		name, inRepo := nameOf(it, titled)
		namesRepo = namesRepo || inRepo
		switch it.as {
		case asAnswer:
			answers = append(answers, name)
		case asQuestion:
			questions = append(questions, name)
		case asOverrule:
			overrules = append(overrules, name)
		case asWithdrawn:
			withdrawn = append(withdrawn, name)
		}
	}
	s.deliveries[id] = &delivery{tab: tab, session: session, items: items}
	s.mu.Unlock()
	params := map[string]any{"tab": tab, "id": id, "text": pointer(answers, questions, overrules, withdrawn, namesRepo), "visible": true}
	if session != "" {
		params["session"] = session
	}
	var reply struct{ Queued, Watching bool }
	err = s.host.Call("claude/deliver", params, &reply)
	if err == nil || errors.Is(err, ErrNoAnswer) {
		return err == nil && reply.Watching, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.deliveries, id)
	for _, it := range items {
		change(it, func(d *store.Decision) bool {
			if !heldBy(d, id, tab, session) {
				return false
			}
			d.HeldFor = nil
			return true
		})
	}
	return false, err
}

// Note leaves plain text for the Claude session in tab (any session in it
// when session is ""), under an id of its own. It carries no decision, so
// nothing is held and InOut handing it over or giving it back changes
// nothing. It calls InOut, so not from the read loop, and takes the lock
// only for the id, so it must be called without it.
func (s *Sender) Note(tab, session, text string) error {
	if tab == "" {
		return errors.New("a note needs a tab")
	}
	s.mu.Lock()
	id := s.newID()
	s.mu.Unlock()
	params := map[string]any{"tab": tab, "id": id, "text": text}
	if session != "" {
		params["session"] = session
	}
	return s.host.Call("claude/deliver", params, nil)
}

// Delivered is claude/delivered: InOut handed these deliveries to the
// session in tab. Answers and overrules are told, and remember which session
// was told; questions wait for the tab's next stop, which carries the reply.
func (s *Sender) Delivered(tab, session string, ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delivered(tab, session, ids)
}

// delivered is Delivered. Called with mu held.
func (s *Sender) delivered(tab, session string, ids []string) {
	if session != "" && s.sessions[tab] == "" { // it may be the tab's float's
		s.sessions[tab] = session
	}
	for _, id := range ids {
		dl := s.deliveries[id]
		if dl == nil {
			dl = s.heldOver(tab, id)
		}
		if dl == nil {
			dl = s.astray[id]
			delete(s.astray, id)
		}
		if dl == nil {
			if s.early != nil {
				s.early[id] = session
			}
			continue
		}
		delete(s.deliveries, id)
		told := session
		if told == "" {
			told = dl.session
		}
		at, handed := now(), time.Now()
		for _, it := range dl.items {
			change(it, func(d *store.Decision) bool {
				if heldBy(d, id, dl.tab, dl.session) {
					d.HeldFor = nil
				}
				if it.as == asAnswer || it.as == asOverrule {
					d.ToldAt, d.ToldTo = at, told
				}
				if it.as == asAnswer && s.Given != nil && d.Session == told {
					given := *d
					go s.Given(tab, it.dir, &given)
				}
				return true
			})
			if it.as == asQuestion {
				s.replies[tab] = append(s.replies[tab], asked{item: it, since: handed})
			}
		}
	}
}

// Undelivered is claude/undelivered: InOut gave these deliveries back, as the
// tab closed (reason "closed") or its session changed ("session"). The
// decisions still held by them are no longer held: answers and overrules are
// ready to send again, and questions have to be asked again.
func (s *Sender) Undelivered(tab string, ids []string, reason string) {
	s.mu.Lock()
	answers, questions := 0, 0
	var withdrawn []string
	for _, id := range ids {
		dl := s.deliveries[id]
		if dl == nil {
			continue
		}
		delete(s.deliveries, id)
		for _, it := range dl.items {
			if it.as == asWithdrawn {
				// Never held, so found through the delivery's items.
				withdrawn = append(withdrawn, it.id)
				continue
			}
			change(it, func(d *store.Decision) bool {
				if !heldBy(d, id, dl.tab, dl.session) {
					return false
				}
				d.HeldFor = nil
				if it.as == asQuestion {
					questions++
				} else {
					answers++
				}
				return true
			})
		}
	}
	if reason == "closed" {
		s.forget(tab)
	}
	s.mu.Unlock()
	if reason == "session" && answers+questions > 0 {
		// A resume can have put the tab on a new session, and left these on the old
		// one while they were on their way there.
		s.home([]string{tab})
	}
	s.notSent(tab, reason, answers, questions, withdrawn)
}

// notSent tells the person that answers and questions held for tab went
// back, and that Claude wasn't told of the withdrawn decisions, as the tab
// closed (reason "closed"), Claude dropped the prompt (reason "dropped") or
// its session changed.
func (s *Sender) notSent(tab, reason string, answers, questions int, withdrawn []string) {
	if s.Notice == nil || answers+questions+len(withdrawn) == 0 {
		return
	}
	label := ""
	if s.TabLabel != nil {
		label = s.TabLabel(tab)
	}
	why := "the session changed"
	if label != "" {
		why = label + "'s session changed"
	}
	if reason == "dropped" {
		why = "Claude didn't take it"
		if label != "" {
			why = "Claude in " + label + " didn't take it"
		}
	}
	if reason == "astray" {
		why = "it was on its way to a session that didn't ask"
	}
	if reason == "away" {
		why = "its tab hasn't come back"
		tab = ""
	}
	if reason == "closed" {
		why = "the tab closed"
		if label != "" {
			why = label + " closed"
		}
		tab = ""
	}
	if answers > 0 {
		switch {
		case reason == "dropped" && answers == 1:
			s.Notice(tab, "1 answer not sent: "+why+". It's back to ready.")
		case reason == "dropped":
			s.Notice(tab, fmt.Sprintf("%d answers not sent: %s. They're back to ready.", answers, why))
		default:
			s.Notice(tab, fmt.Sprintf("%d not sent: %s. They are back to ready.", answers, why))
		}
	}
	if len(withdrawn) > 0 {
		verb := "was"
		if len(withdrawn) > 1 {
			verb = "were"
		}
		s.Notice(tab, fmt.Sprintf("Claude wasn't told %s %s not needed (%s).", list(withdrawn), verb, why))
	}
	if questions == 1 {
		s.Notice(tab, fmt.Sprintf("1 question not sent: %s. Ask again from the pane.", why))
	} else if questions > 1 {
		s.Notice(tab, fmt.Sprintf("%d questions not sent: %s. Ask again from the pane.", questions, why))
	}
}

// Read is told of each decision decisions_get returns: its store folder,
// its id and the session that read it. A decision whose pointer reached
// Claude is sent once the session it was handed to has read it. The tools
// call Read with the lock held, so Read doesn't take it.
func (s *Sender) Read(dir, id, session string) {
	change(item{dir: dir, id: id}, func(d *store.Decision) bool {
		told := d.ToldTo
		if told == "" {
			told = d.Session
		}
		if d.ToldAt == "" || told == "" || told != session {
			return false
		}
		markSent(d, now())
		return true
	})
}

// markSent settles an answer Claude has: it is never sent again.
func markSent(d *store.Decision, at string) {
	d.State, d.SentAt = "sent", at
	d.ToldAt, d.ToldTo = "", ""
}

// actedOn is when Claude first recorded something done about d's answer, "" when
// it hasn't.
func actedOn(d *store.Decision) string {
	if d.State != "ready" || d.Answer == nil {
		return ""
	}
	given := parseTime(d.Answer.AnsweredAt)
	for _, o := range d.Outcomes {
		if at := parseTime(o.At); !at.IsZero() && !at.Before(given) {
			return o.At
		}
	}
	return ""
}

// Stop is claude/stop. The first stop in a tab after it was handed a
// question ends the turn that answered it: Claude's text written since the
// question was handed over is its reply, kept in each question's thread as
// seen by the main session. Claude Code can stop before it has written the
// reply, so the transcript is read, and waited on, after Stop has returned
// and without the lock. With no reply by then, the questions wait for the
// next stop, unless the tab has closed meanwhile. The questions a stop takes
// are its own, so a later stop in the same tab never writes their reply too.
func (s *Sender) Stop(tab, session, transcriptPath string) {
	s.mu.Lock()
	if session != "" {
		s.sessions[tab] = session
	}
	var waiting, later []asked
	gone := 0
	for _, w := range s.replies[tab] {
		switch {
		case w.session == "" || w.session == session:
			waiting = append(waiting, w)
		case session == "":
			later = append(later, w)
		default:
			gone++
		}
	}
	delete(s.replies, tab)
	if len(later) > 0 {
		s.replies[tab] = later
	}
	closes := s.closes[tab]
	s.mu.Unlock()
	s.notSent(tab, "session", 0, gone, nil)
	if len(waiting) == 0 {
		return
	}
	// Every question waiting was handed over before this turn's reply.
	var since time.Time
	for _, w := range waiting {
		if w.since.After(since) {
			since = w.since
		}
	}
	s.stops.Add(1)
	go func() {
		defer s.stops.Done()
		text, err := ReplyAfter(transcriptPath, since)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil || text == "" {
			if err != nil {
				log.Printf("delivery: the reply in tab %s couldn't be read: %v", tab, err)
			}
			if s.closes[tab] != closes {
				log.Printf("delivery: no reply in tab %s, which closed, so its %d questions were dropped", tab, len(waiting))
				return
			}
			if err == nil {
				log.Printf("delivery: no reply in tab %s yet, waiting for its next stop", tab)
			}
			s.replies[tab] = append(waiting, s.replies[tab]...)
			return
		}
		at := now()
		for _, w := range waiting {
			change(w.item, func(d *store.Decision) bool {
				d.Thread = append(d.Thread, store.ThreadEntry{Who: "claude", Text: text, At: at, SeenByMain: true})
				return true
			})
		}
	}()
}

// SessionStart is claude/sessionStart, for a tab or, as <tab>/<float>, a
// Claude in its float. A decision only ever moves to another session in the
// tab it was added in: other tabs start sessions at the same moment, and their
// conversations can name its id. After /clear those of the session last seen
// there move to the new one. A resume can give a conversation a new session id,
// or open it in another tab, so the decisions its transcript shows it asked go
// with it (see follow and opened). That can take seconds, so not from the read loop.
// changed is whether it moved any there, or put any right.
func (s *Sender) SessionStart(tab, session, source, transcriptPath string) (changed bool) {
	if session == "" {
		return false
	}
	own, float, _ := strings.Cut(tab, "/")
	s.mu.Lock()
	prev := s.sessions[tab]
	s.sessions[tab] = session
	var late []item
	if source == "clear" && prev != "" && prev != session {
		s.cleared(own, prev, session)
		if float == "" {
			late = s.sentAsCleared(tab, prev, session)
		}
	}
	s.mu.Unlock()
	if len(late) > 0 {
		if _, err := s.queue(tab, session, "", late); err != nil {
			log.Printf("delivery: what was sent as %s was cleared: %v", tab, err)
			if !errors.Is(err, ErrNoAnswer) { // else it stays held, for the next start
				s.notSent(tab, "session", len(late), 0, nil)
			}
		}
	}
	resumed := source == "resume"
	if float != "" || !s.Awaited(own, session) && !resumed {
		return false
	}
	if resumed {
		changed = s.follow(own, session, transcriptPath)
	}
	return s.arrived(own, session, transcriptPath) || changed
}

// cleared moves tab's decisions from the session /clear ended to the one it
// started. Called with mu held.
func (s *Sender) cleared(tab, prev, session string) {
	for _, dir := range s.folders() {
		moved, err := store.CarryOver(store.Open(dir), prev, session, func(d *store.Decision) bool {
			// One with no tab is from before they were kept, and its session was here.
			return d.Tab == tab || d.Tab == ""
		})
		if err != nil {
			log.Printf("delivery: carrying %s over to %s: %v", prev, session, err)
		}
		// The new conversation was never told of what the old one was
		// handed, so those answers can be sent to it, unless they were
		// acted on already.
		for _, id := range moved {
			change(item{dir: dir, id: id}, func(d *store.Decision) bool {
				if d.ToldAt == "" || (d.ToldTo != "" && d.ToldTo != prev) {
					return false
				}
				if at := actedOn(d); at != "" {
					markSent(d, at)
					return true
				}
				d.ToldAt, d.ToldTo = "", ""
				return true
			})
		}
	}
}

// justSent is how long before a /clear an answer can have been sent and still be
// taken as meant for the session that starts, as one whose countdown is running is.
const justSent = 10 * time.Second

// sentAsCleared takes over the answers and overrules just sent to prev in tab,
// which /clear has moved to session: InOut has nobody to give them to, and hands
// them back. They go to session under a new id, so word of the old one, which can
// still come, isn't taken as word of the new. Called with mu held.
func (s *Sender) sentAsCleared(tab, prev, session string) (late []item) {
	for id, dl := range s.deliveries {
		if dl.tab != tab || dl.session != prev {
			continue
		}
		var rest []item
		for _, it := range dl.items {
			d, err := store.Open(it.dir).Read(it.id)
			if err == nil && (it.as == asAnswer || it.as == asOverrule) && d.Session == session &&
				heldBy(d, id, tab, prev) && time.Since(parseTime(d.HeldFor.At)) < justSent {
				late = append(late, it)
			} else {
				rest = append(rest, it)
			}
		}
		if dl.items = rest; len(rest) == 0 {
			delete(s.deliveries, id)
		}
	}
	return late
}

// reading holds a place for each transcript being read. A restart of InOut
// resumes every Claude tab at once, and reading them all together would leave
// no room for the refreshes going on beside them.
var reading = make(chan struct{}, 2)

// Seen records the Claude session an event showed in a tab, or in its float as
// for SessionStart.
func (s *Sender) Seen(tab, session string) {
	if session == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[tab] = session
}

// Closed forgets a tab that closed.
func (s *Sender) Closed(tab string) {
	s.mu.Lock()
	s.forget(tab)
	s.closedLeft(tab)
	drop := s.dropOver(tab)
	s.mu.Unlock()
	drop("closed")
}

// forget drops what the Sender knows of a tab that closed. Called with mu
// held.
func (s *Sender) forget(tab string) {
	for place := range s.sessions {
		if place == tab || strings.HasPrefix(place, tab+"/") {
			delete(s.sessions, place)
		}
	}
	s.seenMu.Lock()
	delete(s.seen, tab)
	s.seenMu.Unlock()
	delete(s.replies, tab)
	s.closes[tab]++
}

// Repaired is closed once Start has put back the decisions on the wrong session,
// or couldn't. A session starting before then has to wait, as moving a
// decision first would hide that it was wrong, and whether Claude has its answer.
func (s *Sender) Repaired() <-chan struct{} { return s.repaired }

// Start runs once the plugin starts. Decisions an older build moved to another
// tab's session are put back first (see repair). What was held that Claude
// was given meanwhile is noted as handed over (see alreadyGiven). Then what is
// still held for a tab is queued again or cleared (see again). InOut can still be bringing its tabs back,
// and lists only those that are, so one that isn't listed isn't known to have
// closed: its decisions and holds wait for it (see Here). When the tabs can't be
// listed, the holds are left for the next start.
func (s *Sender) Start() error {
	defer s.isRepaired()
	var tabs []tabInfo
	if err := s.host.Call("tabs/list", nil, &tabs); err != nil {
		return fmt.Errorf("held answers weren't queued again: %w", err)
	}
	s.mu.Lock()
	current := map[string]string{}
	for _, t := range tabs {
		current[t.ID] = t.Session
		// One seen since the tabs were asked for is newer.
		if t.Session != "" && s.sessions[t.ID] == "" {
			s.sessions[t.ID] = t.Session
		}
	}
	s.mu.Unlock()
	s.repair(tabs) // before anything is sent, or a session starting moves any
	had := s.alreadyGiven()
	s.mu.Lock()
	for _, g := range had {
		s.took(g)
	}
	for _, dir := range s.folders() {
		ds, _, err := store.Open(dir).All()
		if err != nil {
			log.Printf("delivery: %v", err)
			continue
		}
		for _, d := range ds {
			if h := d.HeldFor; h != nil && s.deliveries[h.Delivery] == nil {
				s.over[h.Tab] = append(s.over[h.Tab], item{dir: dir, id: d.ID, as: sentAs(d)})
			}
		}
	}
	// Only the plugin restarted, and InOut handed these over before now.
	for tab := range s.over {
		for id, session := range s.early {
			if s.heldOver(tab, id) != nil {
				s.delivered(tab, session, []string{id})
			}
		}
	}
	s.early = nil
	var listed []string
	for tab := range s.over {
		if _, ok := current[tab]; ok {
			listed = append(listed, tab)
		}
	}
	s.waitOver()
	s.mu.Unlock()
	s.isRepaired()
	sort.Strings(listed)
	var errs []error
	for _, tab := range listed {
		errs = append(errs, s.again(tab, current[tab]))
	}
	return errors.Join(errs...)
}

// heldOver is delivery id as it was held for tab when Start ran, nil when it
// wasn't: InOut has handed over what it queued before the plugin restarted.
// Called with mu held.
func (s *Sender) heldOver(tab, id string) *delivery {
	var dl *delivery
	for _, it := range s.over[tab] {
		d, err := store.Open(it.dir).Read(it.id)
		if err != nil || d.HeldFor == nil || d.HeldFor.Tab != tab || d.HeldFor.Delivery != id {
			continue
		}
		if dl == nil {
			dl = &delivery{tab: tab, session: d.HeldFor.Session}
		}
		dl.items = append(dl.items, it)
	}
	return dl
}

// again takes up what was held for tab when Start ran, now that tab is known to
// be on session. What was held for that session is queued again, under the
// delivery id it was held with: after InOut restarted, which forgets its queue,
// that queues it anew, and after only the plugin restarted it replaces the
// entry InOut still holds. The rest is cleared, and the person told, as
// Undelivered tells them: that includes what an older build had moved to session
// from another tab, which then goes back to its own.
func (s *Sender) again(tab, session string) error {
	s.mu.Lock()
	items := slices.Clone(s.over[tab])
	s.mu.Unlock()
	// Before mu is taken for good, as this reads transcripts.
	r := s.newRun()
	astray := map[item]string{} // the tab each belongs to
	for _, it := range items {
		d, err := store.Open(it.dir).Read(it.id)
		if err == nil && s.Projects != "" && d.Tab != "" && d.Tab != tab && r.line(it.dir, session, d) == nil {
			astray[it] = d.Tab
		}
	}
	s.mu.Lock()
	items = s.over[tab] // none, if the tab has closed since
	delete(s.over, tab)
	byID := map[string][]item{}
	var stale, wrong []item
	for _, it := range items {
		d, err := store.Open(it.dir).Read(it.id)
		if err != nil || d.HeldFor == nil || d.HeldFor.Tab != tab || s.deliveries[d.HeldFor.Delivery] != nil {
			continue // it has gone, or been sent, since
		}
		switch h := d.HeldFor; {
		case session == "" || h.Session != session:
			stale = append(stale, it)
		case astray[it] != "":
			wrong = append(wrong, it)
		default:
			byID[h.Delivery] = append(byID[h.Delivery], it)
		}
	}
	var back []string
	for _, it := range wrong {
		d, err := store.Open(it.dir).Read(it.id)
		if err != nil || d.HeldFor == nil || d.HeldFor.Delivery == "" {
			continue
		}
		id := d.HeldFor.Delivery
		if s.astray[id] == nil {
			s.astray[id] = &delivery{tab: tab, session: session}
			if byID[id] == nil { // or queueing the rest of it replaces it
				back = append(back, id)
			}
		}
		s.astray[id].items = append(s.astray[id].items, it)
	}
	answers, questions, owners := s.clear(tab, stale)
	wrongAnswers, wrongQuestions, more := s.clear(tab, wrong)
	owners = append(owners, more...)
	ids := make([]string, 0, len(byID))
	for id, its := range byID {
		ids = append(ids, id)
		// Known from now, so one handed over before it is queued isn't sent twice.
		if id != "" { // held by a build that kept no id, so queue gives it one
			s.deliveries[id] = &delivery{tab: tab, session: session, items: its}
		}
	}
	s.mu.Unlock()
	// When only the plugin restarted, InOut has these queued still, and there is no
	// call to take one back. The same id for a session that isn't there replaces
	// it, and is handed back by the tab's next hook. A Claude's watcher can have
	// the old one even so, so astray keeps it after that.
	for _, id := range back {
		params := map[string]any{"tab": tab, "id": id, "text": "Nothing to do.", "session": "none", "visible": false}
		if err := s.host.Call("claude/deliver", params, nil); err != nil {
			log.Printf("delivery: %s couldn't be taken back from %s: %v", id, tab, err)
		}
	}
	s.notSent(tab, "session", answers, questions, nil)
	s.notSent(tab, "astray", wrongAnswers, wrongQuestions, nil)
	sort.Strings(ids)
	var errs []error
	for _, id := range ids {
		if _, err := s.queue(tab, session, id, byID[id]); err != nil {
			errs = append(errs, err)
		}
	}
	s.home(owners) // last, as it can take seconds
	return errors.Join(errs...)
}

// home puts right the decisions of tabs, which were left while they were held for
// another. A tab that isn't back yet has them put right when it is.
func (s *Sender) home(tabs []string) {
	slices.Sort(tabs)
	for _, tab := range slices.Compact(tabs) {
		s.mu.Lock()
		session := s.sessions[tab]
		s.mu.Unlock()
		if session != "" {
			s.opened(tab, session, "")
		}
	}
}

// clear lets go of what is still held for tab among items, and counts it. owners
// are the other tabs that asked any of it, for home. Called with mu held.
func (s *Sender) clear(tab string, items []item) (answers, questions int, owners []string) {
	for _, it := range items {
		change(it, func(d *store.Decision) bool {
			if d.HeldFor == nil || d.HeldFor.Tab != tab || s.deliveries[d.HeldFor.Delivery] != nil {
				return false
			}
			d.HeldFor = nil
			if d.Tab != "" && d.Tab != tab {
				owners = append(owners, d.Tab)
			}
			if it.as == asQuestion {
				questions++
			} else {
				answers++
			}
			return true
		})
	}
	return answers, questions, owners
}

// dropOver clears what Start left held for tab, and gives what tells the person,
// to call with why once mu is let go. Called with mu held.
func (s *Sender) dropOver(tab string) (tell func(reason string)) {
	answers, questions, owners := s.clear(tab, s.over[tab])
	delete(s.over, tab)
	return func(reason string) {
		s.home(owners)
		s.notSent(tab, reason, answers, questions, nil)
	}
}

// overWait is how long after the last tab came back one that hasn't is taken to
// have gone for its held answers: InOut doesn't say when it has brought back all
// it will, and until then they could be neither read nor sent again. InOut has
// nothing queued for a tab it doesn't have, so letting go can't send one twice.
var overWait = 10 * time.Minute

// waitOver starts that wait, again when a tab has come back. Called with mu held.
func (s *Sender) waitOver() {
	if s.overTimer != nil {
		s.overTimer.Stop()
		s.overTimer = nil
	}
	if len(s.over) > 0 {
		s.overTimer = time.AfterFunc(overWait, s.giveUp)
	}
}

// giveUp is the end of that wait.
func (s *Sender) giveUp() {
	s.mu.Lock()
	var tell []func(string)
	for tab := range s.over {
		tell = append(tell, s.dropOver(tab))
	}
	s.mu.Unlock()
	for _, f := range tell {
		f("away")
	}
}

// Awaited is whether InOut giving tab as on session is its first word of a
// session there, so it is to be told to Here. It says yes once, and never waits,
// so the read loop can ask.
func (s *Sender) Awaited(tab, session string) bool {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if session == "" || s.seen[tab] {
		return false
	}
	s.seen[tab] = true
	return true
}

// Here is a tab that InOut hadn't listed when Start ran, or had no session for,
// and that an event has shown on session: it has come back, or been opened. It is
// whether any decision changed. It can take seconds, so not from the read loop.
func (s *Sender) Here(tab, session string) (changed bool) {
	<-s.repaired
	s.mu.Lock()
	if s.sessions[tab] == "" {
		s.sessions[tab] = session
	}
	session = s.sessions[tab] // a session may have started there since
	held := len(s.over[tab]) > 0
	s.mu.Unlock()
	if held {
		// An event can come for a tab that isn't back yet, which nothing can be
		// queued for: the next one asks again.
		if err := s.host.Call("tab/get", map[string]any{"tab": tab}, nil); err != nil {
			s.seenMu.Lock()
			delete(s.seen, tab)
			s.seenMu.Unlock()
			return s.opened(tab, session, "")
		}
	}
	return s.arrived(tab, session, "")
}

// arrived is tab now being on session: its decisions are put right, then what was
// held for it when Start ran is taken up.
func (s *Sender) arrived(tab, session, transcriptPath string) (changed bool) {
	changed = s.opened(tab, session, transcriptPath)
	s.mu.Lock()
	held := len(s.over[tab]) > 0
	s.mu.Unlock()
	if !held {
		return changed
	}
	if err := s.again(tab, session); err != nil {
		log.Printf("delivery: %v", err)
	}
	s.mu.Lock()
	s.waitOver()
	s.mu.Unlock()
	return true
}

// sentAs is what a held decision was sent as: what its hold says, or, for a
// hold written before holds said, a guess from the decision as it is now (an
// overruled call, an answer waiting to be read, or else a question).
func sentAs(d *store.Decision) string {
	switch {
	case d.HeldFor != nil && d.HeldFor.As != "":
		return d.HeldFor.As
	case d.Overruled:
		return asOverrule
	case d.State == "ready":
		return asAnswer
	}
	return asQuestion
}
