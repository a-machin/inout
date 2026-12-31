package deliver

import (
	"log"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// An answer can reach Claude without the plugin hearing of it, when the plugin
// or InOut stops just then. InOut keeps what it has given in memory, and so does
// its mod in Claude Code, so once either has started again the same answer queued
// again would go in twice. The conversation itself is the record on disk: Claude
// Code writes every prompt there.

// given is something still held that its session's conversation shows Claude has.
type given struct {
	item
	hold store.HeldFor
	at   time.Time // when it was handed over
	read time.Time // when Claude read the answer since, zero when it hasn't
	// reply is Claude's reply to a question, "" while that turn isn't over.
	reply string
}

// alreadyGiven is what is held that Claude has. It reads transcripts, so it's
// called without the lock.
func (s *Sender) alreadyGiven() (out []given) {
	if s.Projects == "" {
		return nil
	}
	r := s.newRun()
	for _, dir := range s.folders() {
		ds, _, err := store.Open(dir).All()
		if err != nil {
			log.Printf("delivery: %v", err)
			continue
		}
		for _, d := range ds {
			// One /clear has moved since is for again to let go of: the conversation
			// it's in now was never given it.
			if d.HeldFor == nil || d.HeldFor.Session == "" || d.HeldFor.Session != d.Session {
				continue
			}
			g := given{item: item{dir: dir, id: d.ID, as: sentAs(d)}, hold: *d.HeldFor}
			k := r.talk(g.hold.Session)
			if g.as == asQuestion {
				g.at = r.first(k.asks[d.ID], lastAsked(d), d.Session, dir, d)
			} else if d.Answer != nil {
				since := parseTime(d.Answer.AnsweredAt)
				g.at, g.read = r.first(k.handed[d.ID], since, d.Session, dir, d), r.first(k.reads[d.ID], since, d.Session, dir, d)
				if g.at.IsZero() {
					g.at = g.read
				}
			}
			if g.at.IsZero() {
				continue
			}
			if g.as == asQuestion {
				text, over, err := turnReply(r.path(g.hold.Session), g.at)
				if err != nil || over && text == "" {
					continue // cut short, so it's asked again
				}
				if over {
					g.reply = text
				}
			}
			out = append(out, g)
		}
	}
	return out
}

// lastAsked is when the person last asked about d.
func lastAsked(d *store.Decision) time.Time {
	for i := len(d.Thread) - 1; i >= 0; i-- {
		if isAsk(d.Thread[i]) {
			return parseTime(d.Thread[i].At)
		}
	}
	return parseTime(d.HeldFor.At)
}

// isAsk is whether a thread entry is the person's question, not a line the
// plugin wrote for them (an answer given in chat, an overrule).
func isAsk(e store.ThreadEntry) bool {
	return e.Who == "person" && e.Revision == nil &&
		!strings.HasPrefix(e.Text, "Answered in chat: ") && !strings.HasPrefix(e.Text, "Overruled Claude's call")
}

// turnReply is what Claude last said in the turn that was given a prompt at from,
// and whether that turn is over: a system line came last in it, or another
// prompt has come since. "" when it's over with nothing said.
func turnReply(path string, from time.Time) (text string, over bool, err error) {
	var texts []string
	lastID, next := "", false
	err = mainEntries(path, func(e entry, bs []block) {
		at := parseTime(e.Timestamp)
		if next || at.Before(from) {
			return
		}
		var found []string
		for _, b := range bs {
			if t := strings.TrimSpace(b.Text); b.Type == "text" && t != "" {
				found = append(found, t)
			}
		}
		switch {
		case e.Type == "system":
			over = len(texts) > 0
		case len(found) == 0:
			// A tool called, or its result: there's more to come.
			over = over && e.Type != "assistant" && e.Type != "user"
		case e.IsMeta:
		case e.Type == "user" && at.After(from):
			next, over = true, true
		case e.Type == "assistant":
			if e.Message.ID == "" || e.Message.ID != lastID {
				texts = nil
			}
			texts, lastID, over = append(texts, found...), e.Message.ID, false
		}
	})
	return strings.Join(texts, "\n\n"), over, err
}

// took notes g as handed over, as delivered would have. Called with mu held.
func (s *Sender) took(g given) {
	change(g.item, func(d *store.Decision) bool {
		h := d.HeldFor
		if h == nil || h.Delivery != g.hold.Delivery || h.At != g.hold.At || s.deliveries[h.Delivery] != nil {
			return false // sent, or handed over, since
		}
		if on := s.sessions[h.Tab]; g.as == asQuestion && g.reply == "" && on != "" && on != h.Session {
			return false // its turn never ends here, so again tells the person
		}
		d.HeldFor = nil
		switch {
		case g.as != asQuestion:
			d.ToldAt, d.ToldTo = stampOf(g.at), h.Session
			if g.as == asAnswer && s.Given != nil && d.Session == h.Session {
				had := *d
				go s.Given(h.Tab, g.dir, &had)
			}
			if !g.read.IsZero() {
				markSent(d, stampOf(g.read))
			}
		case g.reply != "":
			d.Thread = append(d.Thread, store.ThreadEntry{Who: "claude", Text: g.reply, At: now(), SeenByMain: true})
		default:
			s.replies[h.Tab] = append(s.replies[h.Tab], asked{g.item, g.at, h.Session})
		}
		log.Printf("delivery: %s isn't sent again, as %s was given it at %s", g.id, h.Session, stampOf(g.at))
		return true
	})
}
