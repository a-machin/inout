package tools

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// sessionWrites keeps two calls from reading the same record and each
// writing back its own change.
var sessionWrites sync.Mutex

var (
	planStatuses = []string{"done", "active", "todo"}
	linkStates   = []string{"open", "merged", "closed"}
	prURL        = onuse.Pattern(`https://github\.com/[\w.-]+/[\w.-]+/pull/(\d+)`)
	artifactURL  = onuse.Pattern(`https://claude\.ai/(?:code/)?artifact/[\w-]+`)
)

// kindOf is what kind of page a link is, from its url (the mod's kindOf).
func kindOf(url string) string {
	switch {
	case prURL().MatchString(url):
		return "pr"
	case artifactURL().MatchString(url):
		return "artifact"
	}
	return "link"
}

func sessionRefused(why string) (string, bool) {
	return "decisions_session refused: " + why, true
}

// session is decisions_session: it replaces only the fields of this session's
// record that the call gives (the mod's sessionTool).
func (c *call) session() (string, bool) {
	if c.req.Session == "" {
		return sessionRefused("this call came with no session")
	}
	if why := c.validSession(); why != "" {
		return sessionRefused(why)
	}

	sessionWrites.Lock()
	defer sessionWrites.Unlock()
	dir := c.st.Dir()
	r, err := store.ReadSession(dir, c.req.Session)
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &shape) {
		// A record that isn't valid JSON counts as none, as in the mod.
		r, err = nil, nil
	}
	if err != nil {
		return sessionRefused("this session's record can't be read (" + err.Error() + "), so it was left as it is.")
	}
	if r == nil {
		r = &store.SessionRecord{}
	}
	r.Version, r.Session = 1, c.req.Session
	r.UpdatedAt, r.UpdatedBy = now(), "claude"
	if c.in.has("title") {
		r.Title = trimmed(c.in["title"])
	}
	if c.in.has("summary") {
		r.Summary = trimmed(c.in["summary"])
	}
	if c.in.has("now") {
		n, _ := field(c.in["now"], "text")
		w, _ := field(c.in["now"], "waitsOn")
		r.Now = &store.SessionNow{Text: trimmed(n), WaitsOn: idsOf(w)}
	}
	if c.in.has("plan") {
		r.Plan = []store.PlanItem{}
		for _, item := range c.in["plan"].([]any) {
			r.Plan = append(r.Plan, cleanStep(item, true))
		}
	}
	if c.in.has("links") {
		r.Links = mergeLinks(r.Links, c.in["links"].([]any))
	}
	if err := store.WriteSession(dir, r); err != nil {
		return c.failed(err)
	}

	return "Session record updated.", false
}

// idsOf is v's text entries when v is a list, none when it is empty.
func idsOf(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func cleanStep(v any, canNest bool) store.PlanItem {
	m, _ := v.(map[string]any)
	item := store.PlanItem{Text: trimmed(m["text"]), Status: m["status"].(string), WaitsOn: idsOf(m["waitsOn"])}
	if !isBlank(m["note"]) {
		item.Note = trimmed(m["note"])
	}
	if steps, ok := m["steps"].([]any); ok && canNest {
		for _, s := range steps {
			item.Steps = append(item.Steps, cleanStep(s, false))
		}
	}
	return item
}

// mergeLinks matches the given links by url: one the record has takes the new
// label and state, a new one is added by Claude. Nothing is removed.
func mergeLinks(links []store.SessionLink, given []any) []store.SessionLink {
	next := append([]store.SessionLink{}, links...)
	for _, v := range given {
		m := v.(map[string]any)
		url := trimmed(m["url"])
		label, _ := m["label"].(string)
		label = strings.TrimSpace(label)
		state, _ := m["state"].(string)
		at := -1
		for i, l := range next {
			if l.URL == url {
				at = i
				break
			}
		}
		if at == -1 {
			if label == "" {
				label = url
			}
			next = append(next, store.SessionLink{URL: url, Label: label, Kind: kindOf(url), State: state, AddedBy: "claude"})
			continue
		}
		if label != "" {
			next[at].Label = label
		}
		if state != "" {
			next[at].State = state
		}
	}
	return next
}

// validSession is why a call is malformed, or "" when it is fine (the mod's
// validateSession).
func (c *call) validSession() string {
	in := c.in
	if !in.has("title") && !in.has("summary") && !in.has("now") && !in.has("plan") && !in.has("links") {
		return "nothing to change. Give title, summary, now, plan or links."
	}
	for _, f := range []string{"title", "summary"} {
		if _, ok := in[f].(string); in.has(f) && !ok {
			return f + " must be text."
		}
	}
	if in.has("now") {
		if t, _ := field(in["now"], "text"); isBlank(t) {
			return "now needs text."
		}
	}
	if in.has("plan") {
		plan, ok := in["plan"].([]any)
		if !ok {
			return "plan must be a list."
		}
		for i, item := range plan {
			if why := stepRefusal(item, "plan item "+strconv.Itoa(i+1), true); why != "" {
				return why
			}
		}
	}
	if in.has("links") {
		links, ok := in["links"].([]any)
		if !ok {
			return "links must be a list."
		}
		for _, l := range links {
			if u, _ := field(l, "url"); isBlank(u) {
				return "each link needs a url."
			}
			if s, has := field(l, "state"); has && !isOneOf(s, linkStates) {
				return "a link state must be open, merged or closed."
			}
		}
	}
	return ""
}

func stepRefusal(step any, where string, canNest bool) string {
	if t, _ := field(step, "text"); isBlank(t) {
		return where + " has no text."
	}
	if s, _ := field(step, "status"); !isOneOf(s, planStatuses) {
		return where + " status must be done, active or todo."
	}
	if w, has := field(step, "waitsOn"); has {
		list, ok := w.([]any)
		for _, e := range list {
			if _, isText := e.(string); !isText {
				ok = false
			}
		}
		if !ok {
			return where + ` waitsOn must be decision ids such as "d4".`
		}
	}
	if inner, has := field(step, "steps"); has {
		if !canNest {
			return where + " has steps; steps nest one level only."
		}
		list, ok := inner.([]any)
		if !ok {
			return where + " steps must be a list."
		}
		for i, s := range list {
			if why := stepRefusal(s, where+"."+strconv.Itoa(i+1), false); why != "" {
				return why
			}
		}
	}
	return ""
}
