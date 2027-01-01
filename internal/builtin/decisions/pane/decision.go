package pane

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// One decision: the header, what it waits on and holds up, the keys, the scenario, every option with
// its case, Something else, and the conversation with the ask box. A
// question has no options: its one row is "Your answer" over a box. The
// keys kept are the digits (and a held 1), enter, a, c, t, b, s, h and m.

const (
	somethingElse     = "Something else"
	somethingElseLine = "Type your own answer. It's saved without asking Claude and goes with your next send."
	editNote          = "enter saves your text without asking Claude, and s sends it. a saves the draft as written."
	boxLine           = "enter saves it, Claude isn't asked · empty enter cancels"
	questionHeading   = "Your answer"
	questionEmpty     = "enter to type"
	questionNote      = "Saved without asking Claude, goes with your next send."
	askEmpty          = "Ask why an option exists, what it would cost, or for another option. Claude replies here and can change the decision."
	askPlaceholder    = "Ask Claude about this decision…"
	askElsewhere      = "Ask about this from the tab its session is in."
)

// Variables so a test needn't wait.
var (
	// digitGap is how soon a second digit has to follow a 1 to make 10 to
	// 19.
	digitGap = time.Second
	// heldWait is how long a 1 pressed on option 1 waits for a second
	// digit before it answers option 1.
	heldWait = time.Second
)

// typed is the last digit pressed and when, "joined" once it made a
// two-digit number.
type typed struct {
	digit string
	at    time.Time
}

// highlightFor is the option a digit highlights, 0 when there is no such
// option. A 1 followed by a digit within the gap reads as 1x when that
// option exists; anything else is the digit alone, 0 meaning 10.
func highlightFor(digit string, now time.Time, previous *typed, count int) (int, *typed) {
	alone, _ := strconv.Atoi(digit)
	if digit == "0" {
		alone = 10
	}
	joined := 0
	if previous != nil && previous.digit == "1" && now.Sub(previous.at) <= digitGap {
		joined, _ = strconv.Atoi("1" + digit)
	}
	if joined >= 10 && joined <= count {
		return joined, &typed{digit: "joined", at: now}
	}
	if alone < 1 || alone > count {
		alone = 0
	}
	return alone, &typed{digit: digit, at: now}
}

// digitOf is the key that presses an option's row: 1 to 9, 0 for 10, none
// past 10.
func digitOf(option int) string {
	switch {
	case option >= 1 && option <= 9:
		return strconv.Itoa(option)
	case option == 10:
		return "0"
	}
	return ""
}

// somethingElseNumber is the number of the Something else row drawn after
// the last option.
func somethingElseNumber(d Decision) int {
	most := 0
	for _, o := range d.Options {
		most = max(most, o.ID)
	}
	if isOrder(d) {
		most = len(d.Items) // which has no such row
	}
	return most + 1
}

// drawnOption is an option as the screen draws it: the stored ones, then
// Something else, which is never stored.
type drawnOption struct {
	Option
	isElse bool
}

func drawnOptions(d Decision) []drawnOption {
	var out []drawnOption
	if isOrder(d) {
		for i, x := range d.Items {
			out = append(out, drawnOption{Option: Option{ID: i + 1, Label: x}})
		}
		return out
	}
	for _, o := range d.Options {
		out = append(out, drawnOption{Option: o})
	}
	return append(out, drawnOption{Option: Option{ID: somethingElseNumber(d), Label: somethingElse, Changes: somethingElseLine}, isElse: true})
}

func hasOption(d Decision, n int) bool {
	for _, o := range d.Options {
		if o.ID == n {
			return true
		}
	}
	return false
}

// chosenNumber is the drawn row that holds the answer: the chosen option,
// or Something else for a typed answer, 0 with no answer.
func chosenNumber(d Decision) int {
	switch {
	case d.Answer == nil:
		return 0
	case d.Answer.Option != nil:
		return *d.Answer.Option
	case d.Answer.Text != "":
		return somethingElseNumber(d)
	}
	return 0
}

// ownNumber is chosenNumber, or the row the user had picked before taking it back.
func ownNumber(d Decision) int {
	if n := chosenNumber(d); n != 0 || d.TakenBack == nil {
		return n
	}
	d.Answer = d.TakenBack
	return chosenNumber(d)
}

// openingOption is where the ring starts: the answer, or the one taken back, else the
// recommendation, else 1.
func openingOption(d Decision) int {
	if isOwn(d) {
		return 1
	}
	if n := ownNumber(d); n != 0 {
		return n
	}
	if r := d.Recommendation; r != nil && hasOption(d, r.Option) {
		return r.Option
	}
	return 1
}

func optKey(n int) string { return "opt:" + strconv.Itoa(n) }

func optOf(ring string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(ring, "opt:"))
	if err != nil || !strings.HasPrefix(ring, "opt:") {
		return 0
	}
	return n
}

// isQuestionRow is a question's one row, "Your answer" over a box.
func isQuestionRow(d Decision, o drawnOption) bool { return typedOnly(d) && o.isElse }

func optionLabel(d Decision, n int) string {
	for _, o := range d.Options {
		if o.ID == n {
			return o.Label
		}
	}
	return ""
}

// reopenedLine is the line under a reopened decision, only while it waits.
func reopenedLine(d Decision) string {
	if d.ReopenedBy == nil || !isWaiting(d) {
		return ""
	}
	had := ""
	if was := d.ReopenedBy.Was; was != nil {
		switch {
		case was.Option != nil && optionLabel(d, *was.Option) != "":
			had = fmt.Sprintf(" You had answered %d %s.", *was.Option, optionLabel(d, *was.Option))
		case was.Text != "":
			had = " You had answered " + was.inBrief() + "."
		default:
			had = " You had answered it."
		}
	}
	return "Reopened because " + d.ReopenedBy.ID + " changed." + had
}

func isHidden(d Decision) bool { return d.State == "superseded" || d.State == "withdrawn" }

func stateMark(d Decision) string {
	if d.State == "ready" || d.State == "sent" {
		return "✓"
	}
	return "◆"
}

// relation is one line under the header: what a decision waits on, and
// what it holds up.
type relation struct{ Key, Lead, Text, Mark string }

func relationLines(d Decision, all []Decision) []relation {
	var shown []Decision
	for _, x := range all {
		if !isHidden(x) {
			shown = append(shown, x)
		}
	}
	var out []relation
	for _, id := range d.DependsOn {
		for _, x := range shown {
			if x.ID == id {
				out = append(out, relation{Key: "waits:" + id, Lead: "waits on", Text: x.ID + " " + x.Title, Mark: stateMark(x)})
			}
		}
	}
	for _, x := range shown {
		if has(x.DependsOn, d.ID) {
			out = append(out, relation{Key: "holds:" + x.ID, Lead: "holds up", Text: x.ID + " " + x.Title, Mark: stateMark(x)})
		}
	}
	if d.Blocks != "" {
		out = append(out, relation{Key: "holds:blocks", Lead: "holds up", Text: d.Blocks})
	}
	return out
}

// dotsUpTo is the largest group whose answers are counted with dots.
const dotsUpTo = 5

// crumbFor is the dim line under the title: d41 · Code review · asked 4m
// ago, then how many in the group are answered when it has two or more.
func crumbFor(d Decision, all []Decision, now time.Time) string {
	pool := all
	found := false
	for _, x := range all {
		found = found || x.ID == d.ID
	}
	if !found {
		pool = append(append([]Decision(nil), all...), d)
	}
	answered, total := 0, 0
	for _, x := range pool {
		if x.Group != d.Group || isHidden(x) {
			continue
		}
		total++
		if x.State == "ready" || x.State == "sent" {
			answered++
		}
	}
	group := d.Group
	if strings.TrimSpace(group) == "" {
		group = "Other"
	}
	parts := []string{d.ID, group}
	if a := ago(d.CreatedAt, now); a != "" {
		parts = append(parts, "asked "+a)
	}
	if total >= 2 {
		dots := ""
		if total <= dotsUpTo {
			dots = strings.Repeat("●", answered) + strings.Repeat("○", total-answered) + " "
		}
		parts = append(parts, fmt.Sprintf("%s%d of %d answered", dots, answered, total))
	}
	return strings.Join(parts, " · ")
}

// detailPart is one paragraph under an option.
type detailPart struct {
	Text   string
	Colour string
	Dim    bool
}

// detailParts is everything under an option: what it changes, a + line per
// pro, a − line per con, why it wasn't picked on an option that isn't
// recommended now, and on the recommended one, why.
func detailParts(d Decision, option int) []detailPart {
	var o *drawnOption
	for _, x := range drawnOptions(d) {
		if x.ID == option {
			o = &x
		}
	}
	if o == nil {
		return nil
	}
	var out []detailPart
	if o.Changes != "" {
		out = append(out, detailPart{Text: o.Changes})
	}
	pros := append([]string(nil), o.Pros...)
	if o.Why != "" {
		pros = append([]string{o.Why}, pros...)
	}
	cons := append([]string(nil), o.Cons...)
	if o.WhyNot != "" {
		cons = append([]string{o.WhyNot}, cons...)
	}
	for _, p := range pros {
		out = append(out, detailPart{Text: "+ " + p, Colour: "success", Dim: true})
	}
	for _, c := range cons {
		out = append(out, detailPart{Text: "− " + c, Colour: "warning", Dim: true})
	}
	recommended := d.Recommendation != nil && d.Recommendation.Option == option
	if o.NotChosen != "" && !recommended {
		out = append(out, detailPart{Text: "Not picked: " + o.NotChosen})
	}
	if recommended && !o.isElse {
		out = append(out, detailPart{Text: "Why: " + d.Recommendation.Reason, Colour: "success"})
	}
	return out
}

// answerNote is the line under a chosen option: the condition, or the
// typed answer.
func answerNote(d Decision) string {
	a := d.Answer
	switch {
	case a == nil:
		return ""
	case a.Condition != "" && a.Option != nil:
		return "⤷ only if " + a.Condition
	case a.Text != "" && a.Option == nil:
		return "⤷ " + a.inBrief()
	}
	return ""
}

// receiptLines is under a sent decision's answer: when it went and, once
// the turn that carried it ended, the first line of Claude's reply.
func receiptLines(d Decision, now time.Time) []string {
	if d.State != "sent" {
		return nil
	}
	sent := "↗ sent"
	if d.SentAt != "" {
		sent += " " + when(d.SentAt, now)
	}
	out := []string{sent}
	for i := len(d.Thread) - 1; i >= 0; i-- {
		if d.Thread[i].Who == "receipt" {
			out = append(out, "claude: "+d.Thread[i].Text)
			break
		}
	}
	return out
}

// isNewFromDiscussion is an option Claude added from a discussion, while
// the change is under two minutes old.
func isNewFromDiscussion(d Decision, o Option, now time.Time) bool {
	if !o.FromDiscussion {
		return false
	}
	for i := len(d.Thread) - 1; i >= 0; i-- {
		if d.Thread[i].Revision != nil {
			t, ok := parseTime(d.Thread[i].At)
			return ok && now.Sub(t) < 2*time.Minute
		}
	}
	return false
}

// conversation is the block under the options.
type conversation struct {
	Heading  string
	Messages int
	// Reply is the newest reply; Asked is the user's newest question when nothing
	// has answered it yet, drawn after the reply so it never looks lost.
	Reply, Asked *ThreadEntry
	Earlier      string
	Empty        string
}

func isReplier(who string) bool { return who == "claude" || who == "fork" || who == "quick" }

func conversationFor(d Decision) conversation {
	var messages []ThreadEntry
	for _, e := range d.Thread {
		if e.Revision == nil && e.Who != "receipt" {
			messages = append(messages, e)
		}
	}
	c := conversation{Heading: "Talk it through with Claude", Messages: len(messages)}
	if len(messages) == 0 {
		c.Empty = askEmpty
		return c
	}
	c.Heading += " · " + plural(len(messages), "message", "messages")
	shown := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if isReplier(messages[i].Who) {
			shown = i
			break
		}
	}
	if shown >= 0 {
		c.Reply = &messages[shown]
	}
	if last := len(messages) - 1; messages[last].Who == "person" && last != shown {
		c.Asked = &messages[last]
	}
	rest := len(messages)
	if c.Reply != nil {
		rest--
	}
	if c.Asked != nil {
		rest--
	}
	if rest > 0 {
		word := plural(rest, "message", "messages")
		if c.Reply != nil || c.Asked != nil {
			word = plural(rest, "earlier message", "earlier messages")
		}
		c.Earlier = word
	}
	return c
}

// speakerOf is who a chat line names.
func speakerOf(e ThreadEntry) string {
	switch {
	case e.Who == "quick" && e.Via == "triage":
		return "quick answer"
	case e.Who == "person":
		return "you"
	case e.Who == "quick":
		return "quick model"
	case e.Who == "receipt":
		return "claude"
	}
	return e.Who
}

// chatPrefix is what a chat line starts with: claude · 2m, then two spaces.
func chatPrefix(e ThreadEntry, now time.Time) string {
	short := ago(e.At, now)
	if short == "just now" {
		short = "now"
	}
	return speakerOf(e) + " · " + strings.TrimSuffix(short, " ago") + "  "
}

// screen is which screen the pane shows.
type screen int

const (
	screenList screen = iota // this tab's list, or every session
	screenDecision
	screenCalls
	screenHeld    // a decision whose answer is on its way, in the strip
	screenSession // every decision of this session, in the strip
)

// answerBox is the open answer box: Something else or a question's answer
// (text), or a condition on an option.
type answerBox struct {
	kind   string // "text", "condition", "reason", "withdraw" or "overrule"
	option int
	// pending and answer are, in the reason box, the answer it holds
	// until the user says why it goes against Claude's pick, or skips.
	pending *Action
	answer  Answer
}

// decisionView is the decision screen's state.
type decisionView struct {
	dec          Decision // as last seen in a snapshot
	highlight    int
	ring         string // opt:N, or the ask box's key
	own          int    // the option the user picked themselves: see unpicked
	box          *answerBox
	detailHidden bool // m on a tall pane
	contextOpen  bool // m on a compact pane
	expanded     bool // tab: every section of a new-shape decision in full
	typed        *typed
	top          int // how far it is scrolled in the strip
	seen         stripView
	rising       bool             // k has just moved to the option above
	toShow       map[toShowAt]int // rowsToShow for dec as it is
	call         bool             // it's one of Claude's calls, opened from their list
	held         int              // the number of a 1 waiting for a second digit, 0 for none
	drag         bool             // the user is holding the item highlighted, last seen at row dragY
	dragY        int
	// went is what became of dec when it stopped waiting with the page open, "" for
	// one that hasn't, and half what the user had typed for it and not sent (went.go).
	went string
	half []words
}

// heldOne is a held 1's wait ending.
type heldOne struct{ seq int }

// decisionCtx is what the decision screen is drawn with.
type decisionCtx struct {
	strip       bool
	width, rows int
	focused     bool
	ready       int
	all         []Decision
	canAsk      bool
	now         time.Time
	drafts      map[string]string
	// field is the box under a key, for drawing the box with focus.
	field func(key string) field
	// inBar is set where InOut's bottom bar lists the keys.
	inBar bool
	// own is the keys of an edit or an order (ownHints).
	own func(d Decision, mustPick bool) []Hint
}

type hint struct{ key, label string }

// drawnHints is the keys the screen draws itself: none where the bar has them.
func (c decisionCtx) drawnHints(d Decision, v decisionView) []hint {
	if c.inBar {
		return nil
	}
	return decisionHints(d, v, c)
}

// decisionHints is the decision screen's keys.
func decisionHints(d Decision, v decisionView, c decisionCtx) []hint {
	if isAskKey(v.ring) {
		return []hint{{"enter", "send to Claude"}, {"↑", "back to the options"}, {"esc", "leaves the box"}}
	}
	if v.box != nil && v.box.kind == "reason" {
		return []hint{{"enter", "sends"}, {"esc", "back to the decision"}, {"backspace", "on empty goes back"}}
	}
	if v.box != nil && isEdit(d) {
		return []hint{{"enter", "save"}, {"shift+enter", "new line"}, {"esc", "leaves the box"}}
	}
	if v.box != nil {
		return []hint{{"esc", "leaves the box"}, {"enter", "on empty closes"}}
	}
	sent := d.State == "sent" || isHidden(d)
	compact := isCompact(c.rows)
	isElse := v.highlight == somethingElseNumber(d)
	isOption := hasOption(d, v.highlight)
	var out []hint
	if !sent && isOwn(d) {
		for _, h := range c.own(d, v.onWent() || mustPick(d, v.highlight, v.own, orderOf(d, c.drafts[orderKey(d)]))) {
			key := h.Key
			if h.Press == "enter" {
				key, h.Label = "enter", "save" // s sends from here
			}
			out = append(out, hint{key, h.Label})
		}
	} else if !sent && (isOption || isElse) && (v.went == "" || optOf(v.ring) != 0) {
		label := "choose " + strconv.Itoa(v.highlight)
		if isElse {
			label = "type an answer"
		}
		if unpicked(d, v.highlight, v.own) {
			out = append(out, hint{"press " + strconv.Itoa(v.highlight), "to pick"})
		} else {
			out = append(out, hint{"enter", label})
		}
	}
	if !sent && d.Recommendation != nil && hasOption(d, d.Recommendation.Option) {
		out = append(out, hint{"a", "recommended"})
	}
	if !sent && isOption {
		out = append(out, hint{"c", "condition"})
	}
	more := cutShort(d, c.width) && (!v.expanded || c.strip || !c.canAsk)
	if c.canAsk {
		key := "t"
		if !c.strip && !more {
			key = "tab" // t still goes there too
		}
		out = append(out, hint{key, "talk"})
	}
	if more {
		h := moreHint(v.expanded)
		out = append(out, hint{h.Key, h.Label})
	}
	if !compact {
		label := "hide detail"
		if v.detailHidden {
			label = "show detail"
		}
		out = append(out, hint{"m", label})
	} else if hasMore(d) || v.contextOpen {
		label := "more"
		if v.contextOpen {
			label = "less"
		}
		out = append(out, hint{"m", label})
	}
	out = append(out, hint{"b", "back"})
	if !sent {
		label := "park"
		if d.State == "parked" {
			label = "unpark"
		}
		out = append(out, hint{"p", label})
	}
	if c.ready > 0 && !sent {
		out = append(out, hint{"s", "send " + strconv.Itoa(c.ready)})
	}
	if !sent {
		out = append(out, hint{"h", "hide"})
	}
	return out
}

// hasMore is whether a compact screen has lines m shows.
func hasMore(d Decision) bool {
	return reopenedLine(d) != "" || (d.State == "parked" && d.ParkedReason != "") || len(d.Sources) > 0
}

// hintLines is the keys wrapped to width: three lines on a tall pane, two
// on a compact one, the labels dropped when they don't fit.
func hintLines(hints []hint, width int, compact bool) []string {
	most := 3
	if compact {
		most = 2
	}
	// Each key stays whole with its label on one line.
	join := func(labelled bool) []string {
		var lines []string
		line := ""
		for _, h := range hints {
			part := h.key
			if labelled {
				part += " " + h.label
			}
			part = CutToWidth(part, width)
			switch {
			case line == "":
				line = part
			case DisplayWidth(line)+3+DisplayWidth(part) <= width:
				line += " · " + part
			default:
				lines = append(lines, line)
				line = part
			}
		}
		if line != "" {
			lines = append(lines, line)
		}
		return lines
	}
	if lines := join(true); len(lines) <= most {
		return lines
	}
	lines := join(false)
	if len(lines) > most {
		lines = lines[:most]
	}
	return lines
}

// boxLines draws text in a rounded box indented by indent, width columns
// across. key goes on the first line inside, so the window keeps it in view.
func boxLines(lead Seg, indent, width int, border string, key string, inside [][]Seg) []Line {
	inner := max(4, width-indent-4)
	pad := Seg{Text: strings.Repeat(" ", max(0, indent))}
	edge := Style{Colour: border}
	out := []Line{{Segs: []Seg{lead, pad, {Text: "╭" + strings.Repeat("─", inner+2) + "╮", Style: edge}}}}
	for i, segs := range inside {
		used := 0
		for _, s := range segs {
			used += DisplayWidth(s.Text)
		}
		l := Line{Segs: append(append([]Seg{lead, pad, {Text: "│ ", Style: edge}}, segs...), Seg{Text: strings.Repeat(" ", max(0, inner-used)) + " │", Style: edge})}
		if i == 0 {
			l.Key = key
		}
		out = append(out, l)
	}
	return append(out, Line{Segs: []Seg{lead, pad, {Text: "╰" + strings.Repeat("─", inner+2) + "╯", Style: edge}}})
}

// answerBoxLabel is the answer box's label: what the user is typing.
func answerBoxLabel(d Decision, box answerBox) string {
	switch {
	case box.kind == "reason" || box.kind == "withdraw":
		return ""
	case box.kind == "condition":
		return "Only if "
	case typedOnly(d):
		return ""
	}
	return "Your answer "
}

// answerRoom and askRoom are the columns inside the answer and ask boxes
// on a pane width columns across.
func answerRoom(width int) int { return max(4, max(20, width)-1-detailIndent-4) }
func askRoom(width int) int    { return max(4, max(20, width)-4) }

// optionLead is the columns before an option's label's detail: the bar,
// then five spaces.
const detailIndent = 5

func decisionHeader(d Decision, v decisionView, c decisionCtx, width int, compact bool, b Seg) []Line {
	var out listOut
	label := " " + strings.ToUpper(d.Kind) + " "
	if d.IsTask {
		label = " TO DO "
	}
	add := func(l Line) { out.Lines = append(out.Lines, l) }
	dim := Style{Dim: true}

	room := max(8, width-2-DisplayWidth(label)-1)
	titles := wrapLines(d.Title, room)
	if compact {
		titles = []string{CutToWidth(d.Title, room)}
	}
	for i, t := range titles {
		if i == 0 {
			add(Line{Name: "title", Segs: []Seg{b, {Text: " "}, {Text: label, Style: Style{Colour: kindColour(d.Kind), Bold: true, Label: true}}, {Text: " "}, {Text: t, Style: Style{Bold: true}}}})
			continue
		}
		add(Line{Segs: []Seg{b, {Text: strings.Repeat(" ", DisplayWidth(label)+2)}, {Text: t, Style: Style{Bold: true}}}})
	}
	if !compact && d.Problem != "" {
		p := d.Problem
		if d.ProblemBy == "model" {
			p = "◇ " + p
		}
		for _, l := range wrapLines(p, room) {
			add(Line{Segs: []Seg{b, {Text: strings.Repeat(" ", DisplayWidth(label)+2)}, {Text: l, Style: Style{Bold: true}}}})
		}
	}
	crumb := crumbFor(d, c.all, c.now)
	if compact {
		add(Line{Name: "crumb", Segs: []Seg{b, {Text: " " + CutToWidth(crumb, width-2), Style: dim}}})
	} else {
		for _, l := range wrapLines(crumb, width-2) {
			add(Line{Name: "crumb", Segs: []Seg{b, {Text: " " + l, Style: dim}}})
		}
		for _, r := range relationLines(d, c.all) {
			segs := []Seg{b, {Text: " " + r.Lead + " ", Style: dim}, {Text: CutToWidth(r.Text, width-4-DisplayWidth(r.Lead)-2)}}
			if r.Mark != "" {
				st := Style{}
				if r.Mark == "✓" {
					st.Colour = "success"
				}
				segs = append(segs, Seg{Text: " " + r.Mark, Style: st})
			}
			add(Line{Name: r.Key, Segs: segs})
		}
	}
	for _, l := range hintLines(c.drawnHints(d, v), width, compact) {
		add(Line{Name: "keys", Segs: []Seg{{Text: l, Style: dim}}})
	}
	if !compact {
		add(rule(width))
	}

	// What it's about.
	scenario := Style{}
	if compact {
		scenario = dim
	}
	if hasShape(d) {
		rows, _ := shapeRows(d, v.expanded, width-2)
		for _, r := range rows {
			add(Line{Segs: append([]Seg{b, {Text: " "}}, r...)})
		}
		if len(d.Options) > 0 {
			add(Line{Segs: []Seg{b, {Text: " OPTIONS", Style: dim}}})
		}
	} else {
		for _, l := range wrapLines(d.Scenario, width) {
			add(plain(l, scenario))
		}
	}
	if !compact || v.contextOpen {
		var extras []string
		if r := reopenedLine(d); r != "" {
			extras = append(extras, r)
		}
		if d.State == "parked" && d.ParkedReason != "" {
			extras = append(extras, "Parked: "+d.ParkedReason)
		}
		for _, e := range extras {
			for _, l := range wrapLines(e, width) {
				add(plain(l, dim))
			}
		}
	}
	isFull := !compact && !v.detailHidden
	if len(d.Sources) > 0 && (isFull || (compact && v.contextOpen)) {
		for _, s := range d.Sources {
			add(Line{Segs: []Seg{{Text: "  " + s.Label}, {Text: CutToWidth("  "+s.Path, max(1, width-2-DisplayWidth(s.Label))), Style: dim}}})
		}
	}
	if !compact {
		add(rule(width))
	}
	return out.Lines
}

// decisionLines draws one decision.
func decisionLines(d Decision, v decisionView, c decisionCtx) listOut {
	var out listOut
	width := max(20, c.width)
	compact := c.strip || isCompact(c.rows)
	sent := d.State == "sent" || isHidden(d) // it takes no answer
	colour := barColour(d)
	b := Seg{Text: "▌", Style: colour}
	add := func(l Line) { out.Lines = append(out.Lines, l) }
	dim := Style{Dim: true}
	isFull := !compact && !v.detailHidden
	if c.strip {
		// The rest of the context is on the card over the terminal.
		add(plain(CutToWidth(d.Title, width), Style{Bold: true}))
	} else {
		out.Lines = decisionHeader(d, v, c, width, compact, b)
		lines, stops := wentLines(v, c, width)
		out.Lines, out.Stops = append(out.Lines, lines...), stops
	}
	// The options.
	chosen := chosenNumber(d)
	indent := strings.Repeat(" ", detailIndent)
	var blocks [][]Line
	drawn, order := drawnOptions(d), []int(nil)
	if isOrder(d) {
		order = orderOf(d, c.drafts[orderKey(d)])
		for i, n := range order {
			drawn[i].Label = d.Items[n-1]
		}
	}
	for _, o := range drawn {
		var block []Line
		put := func(l Line) { block = append(block, l) }
		key := optKey(o.ID)
		if !sent {
			out.Stops = append(out.Stops, key)
		}
		isHighlighted := v.highlight == o.ID
		isChosen := chosen == o.ID
		lb := b
		if isChosen {
			lb = Seg{Text: "▌", Style: Style{Colour: "success"}}
		}
		sel := Style{Selected: isHighlighted}
		mark := Seg{Text: ringMark(key, v.ring, c.focused) + " ", Style: sel}
		boxOpen := v.box != nil && v.box.option == o.ID && !sent
		answerBoxLines := func() {
			if !boxOpen {
				return
			}
			inner := answerRoom(c.width)
			key := decisionBoxKey(d, *v.box)
			var inside [][]Seg
			if v.box.kind == "reason" {
				inside = reasonInside(c.field(key), inner, "")
			} else {
				inside = c.field(key).lines(answerBoxLabel(d, *v.box), inner, false)
				if !isEdit(d) {
					for _, l := range wrapLines(boxLine, inner) {
						inside = append(inside, []Seg{{Text: l, Style: dim}})
					}
				}
			}
			box := boxLines(lb, detailIndent-1, width-1, "claude", key, inside)
			if isEdit(d) && v.box.kind == "text" { // the window follows the cursor
				box[1].Key = ""
				box[1+min(c.field(key).cursorRow("", inner), len(inside)-1)].Key = key
			}
			for _, l := range box {
				put(l)
			}
		}
		receipt := func() {
			if !isChosen {
				return
			}
			for _, r := range receiptLines(d, c.now) {
				put(Line{Segs: []Seg{lb, {Text: indent + CutToWidth(r, width-1-detailIndent), Style: dim}}})
			}
		}
		if isQuestionRow(d, o) {
			heading, note := questionHeading, questionNote
			if isEdit(d) {
				heading, note = "Claude's draft, for you to correct", editNote
			}
			segs := []Seg{lb, mark, {Text: heading, Style: Style{Bold: true, Selected: isHighlighted}}}
			if isEdit(d) && isChosen && !settled(d) && c.field(answerKey(d)).draft() != "" {
				segs = append(segs, Seg{Text: "  " + unsaved, Style: Style{Colour: "warning", Selected: isHighlighted}})
			} else if isChosen {
				segs = append(segs, Seg{Text: "  ✓ your answer", Style: Style{Dim: true, Selected: isHighlighted}})
			}
			put(Line{Key: key, Name: "line:" + strconv.Itoa(o.ID), Segs: segs})
			if !boxOpen {
				inner := max(4, width-1-detailIndent-4)
				var inside [][]Seg
				switch {
				case isEdit(d):
					inside = closedText(d, c.field(answerKey(d))).lines("", inner, false)
				case d.Answer != nil && d.Answer.Text != "":
					for _, l := range wrapLines(d.Answer.Text, inner) {
						inside = append(inside, []Seg{{Text: l, Style: dim}})
					}
				case sent:
					inside = [][]Seg{{}}
				default:
					inside = [][]Seg{{{Text: questionEmpty, Style: dim}}}
				}
				border := "subtle"
				if isHighlighted {
					border = "claude"
				}
				for _, l := range boxLines(lb, detailIndent-1, width-1, border, "", inside) {
					put(l)
				}
			}
			answerBoxLines()
			if !sent {
				for _, l := range wrapLines(note, width-1-detailIndent) {
					put(Line{Segs: []Seg{lb, {Text: indent + l, Style: dim}}})
				}
			}
			receipt()
			blocks = append(blocks, block)
			continue
		}
		number := strconv.Itoa(o.ID) + ": "
		if dg := digitOf(o.ID); dg != "" && !sent {
			number = dg + " "
		}
		var tags []Seg
		if d.Recommendation != nil && d.Recommendation.Option == o.ID && !o.isElse {
			tags = append(tags, Seg{Text: "  " + recommended, Style: Style{Colour: "success", Selected: isHighlighted}})
		}
		if isNewFromDiscussion(d, o.Option, c.now) {
			tags = append(tags, Seg{Text: "  ↻ new", Style: Style{Colour: "warning", Selected: isHighlighted}})
		}
		if isChosen {
			tags = append(tags, Seg{Text: "  ✓ your answer", Style: Style{Dim: true, Selected: isHighlighted}})
		}
		if order != nil {
			tags = append(tags, orderTags(order, o.ID, false)...)
		}
		tagWidth := 0
		for _, t := range tags {
			tagWidth += DisplayWidth(t.Text)
		}
		labelLines := wrapLines(o.Label, max(8, width-3-DisplayWidth(number)-tagWidth))
		if len(labelLines) == 0 {
			labelLines = []string{""}
		}
		look := Style{Selected: isHighlighted, Dim: chosen != 0 && !isChosen}
		segs := append([]Seg{lb, mark, {Text: number, Style: Style{Colour: "suggestion", Selected: isHighlighted}}, {Text: labelLines[0], Style: look}}, tags...)
		put(Line{Key: key, Name: "line:" + strconv.Itoa(o.ID), Segs: segs, Item: order != nil})
		for _, l := range labelLines[1:] {
			put(Line{Segs: []Seg{lb, {Text: strings.Repeat(" ", 2+DisplayWidth(number))}, {Text: l, Style: look}}})
		}
		if note := answerNote(d); isChosen && note != "" {
			put(Line{Segs: []Seg{lb, {Text: indent + CutToWidth(note, width-1-detailIndent), Style: Style{Colour: "success"}}}})
		}
		receipt()
		if (isHighlighted || !c.strip) && !boxOpen {
			if draft := c.drafts[conditionField(o.ID)+":"+pendingKey(d.Folder, d.ID)]; !isBlank(draft) {
				put(plain(CutToWidth("      Only if "+strings.Join(strings.Fields(draft), " "), width), Style{Colour: "suggestion"}))
			}
		}
		if !c.strip && hasShape(d) && !isFull && !isHighlighted && o.Changes != "" {
			for _, l := range wrapLines(o.Changes, width-1-detailIndent) {
				put(Line{Name: "detail:" + strconv.Itoa(o.ID), Segs: []Seg{lb, {Text: indent + l, Style: dim}}})
			}
		}
		if isFull || isHighlighted {
			for _, p := range detailParts(d, o.ID) {
				st := Style{Colour: p.Colour, Dim: p.Dim || p.Colour == ""}
				for _, l := range wrapLines(p.Text, width-1-detailIndent) {
					put(Line{Name: "detail:" + strconv.Itoa(o.ID), Segs: []Seg{lb, {Text: indent + l, Style: st}}})
				}
			}
		}
		answerBoxLines()
		blocks = append(blocks, block)
	}
	if note := orderNote(d, order); order != nil && !c.strip && note != "" {
		blocks = append(blocks, []Line{plain(CutToWidth("  "+note, width), Style{Colour: "success"})})
	}

	// The conversation and the ask box.
	var talk []Line
	if c.canAsk && !c.strip {
		out.Stops = append(out.Stops, askKey(d))
	}
	if !compact {
		conv := conversationFor(d)
		talk = append(talk, rule(width))
		heading := []Seg{{Text: "Talk it through with Claude", Style: Style{Bold: true}}}
		if rest := strings.TrimPrefix(conv.Heading, "Talk it through with Claude"); rest != "" {
			heading = append(heading, Seg{Text: rest, Style: dim})
		}
		talk = append(talk, Line{Name: "talk:heading", Segs: heading})
		if conv.Earlier != "" {
			talk = append(talk, plain(conv.Earlier, dim))
		}
		for _, e := range []*ThreadEntry{conv.Reply, conv.Asked} {
			if e == nil {
				continue
			}
			prefix := chatPrefix(*e, c.now)
			speaker := speakerOf(*e)
			who := Style{Colour: "claude"}
			if e.Who == "person" {
				who = Style{Colour: "suggestion"}
			} else if e.Who == "quick" && e.Via == "triage" {
				who = Style{Colour: "claude", Dim: true}
			}
			for i, l := range wrapLines(e.Text, max(8, width-DisplayWidth(prefix))) {
				if i == 0 {
					talk = append(talk, Line{Name: "talk:" + e.Who, Segs: []Seg{{Text: speaker, Style: who}, {Text: strings.TrimPrefix(prefix, speaker), Style: dim}, {Text: l}}})
					continue
				}
				talk = append(talk, Line{Segs: []Seg{{Text: strings.Repeat(" ", DisplayWidth(prefix))}, {Text: l}}})
			}
		}
		if conv.Empty != "" {
			for _, l := range wrapLines(conv.Empty, width) {
				talk = append(talk, plain(l, dim))
			}
		}
	}
	if c.canAsk && (!c.strip || isAskKey(v.ring)) {
		draft := c.drafts[askKey(d)]
		inner := askRoom(c.width)
		var inside [][]Seg
		switch {
		case draft != "" && isAskKey(v.ring):
			inside = c.field(askKey(d)).lines("", inner, false)
		case draft != "":
			for _, l := range wrapLines(draft, inner) {
				inside = append(inside, []Seg{{Text: l, Style: dim}})
			}
		case isAskKey(v.ring):
			inside = [][]Seg{{{Text: "█"}, {Text: " " + CutToWidth(askPlaceholder, inner-2), Style: dim}}}
		default:
			inside = [][]Seg{{{Text: CutToWidth(askPlaceholder, inner), Style: dim}}}
		}
		border := "subtle"
		if isAskKey(v.ring) {
			border = "claude"
		}
		talk = append(talk, boxLines(Seg{}, 0, width, border, askKey(d), inside)...)
	} else if !compact && !isHidden(d) {
		talk = append(talk, plain(askElsewhere, dim))
	}

	// A blank line between options, while the whole screen fits.
	total := len(out.Lines) + len(talk)
	for _, bl := range blocks {
		total += len(bl)
	}
	gaps := isFull && total+len(blocks)-1 <= c.rows
	for i, bl := range blocks {
		if gaps && i > 0 {
			add(Line{})
		}
		for _, l := range bl {
			add(l)
		}
	}
	if !isEdit(d) && len(v.half) == 0 && (v.box == nil || v.box.kind != "text") {
		for _, l := range draftLines("Your draft: ", c.drafts[answerKey(d)], width) {
			add(l)
		}
	}
	if c.strip && !isAskKey(v.ring) {
		for _, l := range draftLines("Your question, not sent: ", c.drafts[askKey(d)], width) {
			add(l)
		}
	}
	for _, l := range talk {
		add(l)
	}
	if len(out.Stops) > 0 {
		out.First = out.Stops[0]
	}
	return out
}

// openDecision shows one decision, the ring on the option enter would
// answer.
func (m Model) openDecision(d Decision) Model {
	n := openingOption(d)
	m.screen = screenDecision
	m.dv = decisionView{dec: d, highlight: n, ring: optKey(n), own: ownNumber(d), expanded: m.cfg.Strip, toShow: map[toShowAt]int{}}
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	// Its draft may be from another view, or another session's decision.
	m = m.loadDecisionDrafts(d)
	if isHidden(d) && !m.cfg.Strip { // no box shows what was typed for it
		m.dv.went, m.dv.half = whyGone(d, []Decision{d}), m.halfWritten()
	}
	return m
}

// canAsk is whether the ask box is offered: for a decision of the session in
// this tab, or in the strip of another in its project, as the question goes there.
func (m Model) canAsk(d Decision) bool {
	_, session := m.askedIn(d)
	return session != "" && d.Session == session && m.snap.Tab.ID != "" && !isHidden(d)
}

// decisionAll is the decisions a decision is drawn among, for its crumb and
// what it waits on: this tab's for this tab's, else its tab's in every
// session.
func (m Model) decisionAll(d Decision) []Decision {
	for _, x := range m.snap.Decisions {
		if x.ID == d.ID && x.Folder == d.Folder {
			return m.snap.Decisions
		}
	}
	for _, p := range m.snap.Every {
		for _, t := range p.Tabs {
			for _, x := range t.Decisions {
				if x.ID == d.ID && x.Folder == d.Folder {
					return t.Decisions
				}
			}
		}
	}
	return []Decision{d}
}

// findDecision is the decision in the snapshot, wherever it shows.
func (m Model) findDecision(folder, id string) (Decision, bool) {
	for _, x := range m.snap.Decisions {
		if x.ID == id && x.Folder == folder {
			return x, true
		}
	}
	for _, p := range m.snap.Every {
		for _, t := range p.Tabs {
			for _, x := range t.Decisions {
				if x.ID == id && x.Folder == folder {
					return x, true
				}
			}
		}
	}
	for _, c := range m.snap.Calls {
		if c.ID == id && c.Folder == folder {
			return c.Decision, true
		}
	}
	return Decision{}, false
}

// findNow is findDecision for one that may have just left the lists.
func (m Model) findNow(folder, id string) (Decision, bool) {
	if d, ok := m.findDecision(folder, id); ok {
		return d, true
	}
	for _, d := range m.snap.Went {
		if d.ID == id && d.Folder == folder {
			return d, true
		}
	}
	return Decision{}, false
}

// closedOf is the closed session in every session a decision is of, when
// it isn't this tab's session.
func (m Model) closedOf(d Decision) (EveryTab, bool) {
	if d.Session == "" || d.Session == m.snap.Session {
		return EveryTab{}, false
	}
	for _, p := range m.snap.Every {
		for _, t := range p.Tabs {
			if t.Closed && t.Session == d.Session {
				return t, true
			}
		}
	}
	return EveryTab{}, false
}

func (m Model) decisionCtx() decisionCtx {
	d := m.dv.dec
	ready := len(readyOf(m.snap.Decisions))
	if t, ok := m.closedOf(d); ok {
		ready = t.Ready
	}
	return decisionCtx{
		strip: m.cfg.Strip, width: m.width, rows: m.bodyRows(), focused: !m.blurred, ready: ready,
		all: m.decisionAll(d), canAsk: m.canAsk(d), now: timeNow(), drafts: m.drafts,
		field: m.openField, inBar: !m.cfg.Strip && m.cfg.Socket != "", own: m.cfg.ownHints,
	}
}

func (m Model) decisionOut() listOut {
	if m.cfg.Strip {
		return m.stripOut()
	}
	return decisionLines(m.dv.dec, m.dv, m.decisionCtx())
}

// leave goes back to the list or every session, whichever it came from.
func (m Model) leave() Model {
	m.screen = screenList
	m.dv = decisionView{}
	return m.settle()
}

// highlightOption puts the highlight and the ring on an option.
func (m Model) highlightOption(n int) Model {
	m.dv.highlight = n
	m.dv.ring = optKey(n)
	return m
}

// pickOption is highlightOption as the user's own pick, by a number, a move or a
// click.
func (m Model) pickOption(n int) Model {
	m.dv.own = n
	return m.highlightOption(n)
}

// cancelHeld drops a 1 waiting for a second digit, so its wait ending
// answers nothing.
func (m Model) cancelHeld() Model {
	if m.dv.held != 0 {
		m.dv.held = 0
		m.dv.typed = nil
	}
	return m
}

func (m Model) decisionKey(k string) (tea.Model, tea.Cmd) {
	d := m.dv.dec
	if !m.cfg.Strip && !m.dv.call && isHidden(d) && !slices.Contains([]string{"b", "h", "m", "tab", "s", "up", "down", m.cfg.vi("j"), m.cfg.vi("k")}, k) {
		m.status = whyGone(d, []Decision{d}) // there's nothing to answer
		return m, nil
	}
	if isOwn(d) || k == "t" || k == "c" || k == "enter" || len(k) == 1 && k >= "0" && k <= "9" {
		m = m.loadDecisionDrafts(d)
	}
	if isOwn(d) {
		if next, cmd, ok := m.ownKey(k); ok {
			return next, cmd
		}
	}
	sent := d.State == "sent" || isHidden(d)
	if m.cfg.Strip {
		if k == "enter" && optOf(m.dv.ring) != 0 {
			return m.choose(optOf(m.dv.ring))
		}
		if len(k) == 1 && k >= "0" && k <= "9" && !sent && d.Kind != "question" {
			n, typed := highlightFor(k, timeNow(), m.dv.typed, choices(d))
			m.dv.typed = typed
			if !isShort(d) && n == somethingElseNumber(d) {
				return m.choose(n) // its box, as enter opens
			}
			if n != 0 {
				m = m.pickOption(n)
			}
			return m, nil
		}
		m.dv.typed = nil
	}
	if len(k) != 1 || k < "0" || k > "9" {
		m = m.cancelHeld()
	}
	switch k {
	case "b":
		return m.leave(), nil
	case "h":
		return m, m.act(Action{Do: "hide"})
	case "p":
		// Parked, it goes back to the list, as the mod does; unparked,
		// it stays.
		if sent {
			return m, nil
		}
		cmd := parkAct(m, d)
		if d.State == "parked" {
			return m, cmd
		}
		m.own = ownNow(d.Folder, d.ID)
		return m.leave(), cmd
	case "s":
		// A closed session's decision sends that session's answers, which
		// opens a tab to resume it.
		if _, ok := m.closedOf(d); ok {
			return m.settle(), m.act(Action{Do: "send", Session: d.Session})
		}
		return m.sendReady()
	case "a":
		if r := d.Recommendation; !sent && r != nil && hasOption(d, r.Option) {
			m = m.pickOption(r.Option)
		}
	case "c":
		switch {
		case sent:
		case m.cfg.Strip && (isShort(d) || !hasOption(d, m.dv.highlight)):
			// A yes or no takes the user's own words; so does Something else.
			n := somethingElseNumber(d)
			m = m.highlightOption(n)
			m.dv.box = &answerBox{kind: "text", option: n}
		case hasOption(d, m.dv.highlight) && !unpicked(d, m.dv.highlight, m.dv.own):
			box := answerBox{kind: "condition", option: m.dv.highlight}
			key := decisionBoxKey(d, box)
			if _, started := m.drafts[key]; !started {
				if saved := storedCondition(d, box.option); saved != "" {
					m = m.keepField(key, newField(saved))
				}
			}
			m.dv.box = &box
		}
	case "t":
		if m.canAsk(d) {
			m.dv.ring = askKey(d)
		} else {
			m.status = askElsewhere
		}
	case "v":
		if m.cfg.Strip && canCheck(d) {
			return m, m.act(Action{Do: "check", Folder: d.Folder, ID: d.ID})
		}
	case "x":
		if m.cfg.Strip && canWithdraw(d) {
			box := answerBox{kind: "withdraw"}
			m = m.dropField(decisionBoxKey(d, box)) // left by a click elsewhere
			m.dv.box = &box
		} else if m.cfg.Strip {
			m.status = d.ID + " is answered already, so it can't be marked not needed."
		}
	case "tab":
		if !m.cfg.Strip && m.canAsk(d) && (m.dv.expanded || !cutShort(d, m.width)) {
			m.dv.ring = askKey(d) // nothing more to show first
			break
		}
		m.dv.expanded = !m.dv.expanded
	case "m":
		if isCompact(m.bodyRows()) {
			m.dv.contextOpen = !m.dv.contextOpen
		} else {
			m.dv.detailHidden = !m.dv.detailHidden
		}
	case m.cfg.vi("j"), "down", m.cfg.vi("k"), "up":
		m = m.moveOption(k)
	case "enter":
		if n := optOf(m.dv.ring); n != 0 && !unpicked(d, n, m.dv.own) {
			return m.pressOption(n)
		}
	default:
		if len(k) == 1 && k >= "0" && k <= "9" && !sent && d.Kind != "question" {
			n, _ := strconv.Atoi(k)
			if k == "0" {
				n = 10
			}
			if !isShort(d) && n == somethingElseNumber(d) {
				return m.choose(n)
			}
			if n <= len(drawnOptions(d)) {
				return m.pressOption(n)
			}
		}
	}
	return m, nil
}

// cutShort is whether the docked pane, width wide, shows less of what d says
// than there is, for tab to show.
func cutShort(d Decision, width int) bool {
	_, cut := shapeRows(d, false, max(20, width)-2)
	return hasShape(d) && cut
}

// moveOption is j and k: to the option after or before.
func (m Model) moveOption(k string) Model {
	by := 1
	if k == "k" || k == "up" {
		by = -1
	}
	stops := m.decisionOut().Stops
	if len(stops) == 0 {
		return m
	}
	at := slices.Index(stops, m.dv.ring)
	to := min(max(at+by, 0), len(stops)-1)
	if m.cfg.Strip {
		if scrolled, ok := m.scrollOn(by, to == at); ok {
			return scrolled
		}
		m.dv.rising = by < 0
	}
	next := stops[to]
	if isAskKey(next) {
		return m // the next key would be typed there: tab, t and a click go to it
	}
	if n := optOf(next); n != 0 {
		return m.pickOption(n)
	}
	m.dv.ring = next
	return m
}

// pressOption is a digit or enter on an option. With the ring already on
// it, the option is chosen; otherwise the digit is read with highlightFor,
// so 1 then 2 is 12, and the option is highlighted. With ten or more drawn,
// a 1 on option 1 waits a moment for a second digit before it answers.
func (m Model) pressOption(option int) (tea.Model, tea.Cmd) {
	d := m.dv.dec
	count := len(drawnOptions(d))
	now := timeNow()
	if m.dv.ring == optKey(option) && !unpicked(d, option, m.dv.own) {
		if option != 1 || count < 10 {
			return m.choose(option)
		}
		if m.dv.held != 0 && m.dv.typed != nil && now.Sub(m.dv.typed.at) <= digitGap && count >= 11 {
			m.dv.held = 0
			m.dv.typed = &typed{digit: "joined", at: now}
			return m.pickOption(11), nil
		}
		m.heldSeq++
		m.dv.held = m.heldSeq
		m.dv.typed = &typed{digit: "1", at: now}
		seq := m.heldSeq
		return m, later(heldWait, func(time.Time) tea.Msg { return heldOne{seq: seq} })
	}
	n := option
	if dg := digitOf(option); dg != "" {
		n, m.dv.typed = highlightFor(dg, now, m.dv.typed, count)
	} else {
		m.dv.typed = nil
	}
	m.dv.held = 0
	if n != 0 {
		m = m.pickOption(n)
	}
	return m, nil
}

// heldDone is a held 1's wait ending: with nothing pressed since, it
// answers option 1.
func (m Model) heldDone(h heldOne) (tea.Model, tea.Cmd) {
	if m.screen != screenDecision || h.seq == 0 || m.dv.held != h.seq {
		return m, nil
	}
	m.dv.held = 0
	m.dv.typed = nil
	return m.choose(1)
}

// choose answers with an option, or opens the answer box for Something
// else, and goes back to the list. Serve says if it reopened anything.
func (m Model) choose(option int) (tea.Model, tea.Cmd) {
	d := m.dv.dec
	if d.State == "sent" || isHidden(d) || m.dv.call { // a call is overruled, never answered
		return m, nil
	}
	if option == somethingElseNumber(d) {
		m.dv.box = &answerBox{kind: "text", option: option}
		m = m.highlightOption(option)
		return m, nil
	}
	if !hasOption(d, option) || unpicked(d, option, m.dv.own) {
		return m, nil
	}
	// A condition started in either view needs a chance to be finished.
	saved := storedCondition(d, option)
	if draft := m.drafts[conditionField(option)+":"+pendingKey(d.Folder, d.ID)]; m.cfg.Strip && !isBlank(draft) && draft != saved {
		m.dv.box = &answerBox{kind: "condition", option: option}
		return m, nil
	}
	if saved != "" {
		// Sent again, a saved answer keeps what it was given with.
		return m.save(d, option, Answer{Option: &option, Condition: saved}, Action{Do: "condition", Folder: d.Folder, ID: d.ID, Option: option, Text: saved})
	}
	return m.save(d, option, Answer{Option: &option}, Action{Do: "choose", Folder: d.Folder, ID: d.ID, Option: option})
}

// save saves an answer and goes back to the list, or, when it goes against
// Claude's pick, opens the reason box under option holding it.
func (m Model) save(d Decision, option int, a Answer, act Action) (tea.Model, tea.Cmd) {
	if asksWhy(d, option) {
		m.dv.box = &answerBox{kind: "reason", option: option, pending: &act, answer: a}
		return m.highlightOption(option), nil
	}
	m = m.clearSentDraft(d, act)
	m = m.picked(d, a)
	return m.leave(), m.act(m.stripAct(act))
}

// closeReason is esc, or backspace with nothing typed, in an open reason
// box: back on the decision or the
// calls with nothing answered. ok is false when no reason box is open.
func (m Model) closeReason() (Model, bool) {
	switch {
	case m.screen == screenDecision && m.dv.box != nil && m.dv.box.kind == "reason":
		option := m.dv.box.option
		m.dv.box = nil
		return m.highlightOption(option), true
	case m.screen == screenDecision && m.dv.box != nil && m.dv.box.kind == "withdraw":
		m = m.dropField(decisionBoxKey(m.dv.dec, *m.dv.box))
		m.dv.box = nil
		return m, true
	case m.screen == screenCalls && m.overruleWhy != nil:
		m = m.dropField(reasonKey(Decision{Folder: m.overruleWhy.Folder, ID: m.overruleWhy.ID}))
		m.overruleWhy = nil
		return m, true
	}
	return m, false
}

// reasonField is the reason box on the decision screen: enter saves the
// answer it holds, with the reason or without.
func (m Model) reasonField(f field, done fieldDone) (tea.Model, tea.Cmd) {
	d, box := m.dv.dec, *m.dv.box
	if done != fieldSubmit {
		return m, nil
	}
	if m.dv.call {
		return m.sendOverrule(f)
	}
	m = m.dropField(decisionBoxKey(d, box)).clearSentDraft(d, *box.pending)
	m.dv.box = nil
	act := *box.pending
	act.Reason = reasonText(f)
	m = m.picked(d, box.answer)
	return m.leave(), m.act(m.stripAct(act))
}

// withdrawField is the box x opens in the strip: enter marks the decision not
// needed, with the reason or without.
func (m Model) withdrawField(f field, done fieldDone) (tea.Model, tea.Cmd) {
	if done != fieldSubmit {
		return m, nil
	}
	d := m.dv.dec
	m = m.dropField(decisionBoxKey(d, *m.dv.box))
	m.dv.box, m.own = nil, ownNow(d.Folder, d.ID)
	return m, m.act(Action{Do: "withdraw", Folder: d.Folder, ID: d.ID, Reason: reasonText(f)})
}

// reasonInside is the reason box's rows inside its border: the question,
// the line the user types on, and its keys, hint, when the hint row doesn't
// already show them.
func reasonInside(f field, inner int, hint string) [][]Seg {
	dim := Style{Dim: true}
	var inside [][]Seg
	for _, l := range wrapLines(reasonPrompt, inner) {
		inside = append(inside, []Seg{{Text: l, Style: dim}})
	}
	inside = append(inside, f.lines("", inner, false)...)
	if hint == "" {
		return inside
	}
	for _, l := range wrapLines(hint, inner) {
		inside = append(inside, []Seg{{Text: l, Style: dim}})
	}
	return inside
}

// activeField is the key of the box the keys go to, if one has them.
func (m Model) activeField() (string, bool) {
	switch m.screen {
	case screenDecision:
		if m.dv.box != nil {
			return decisionBoxKey(m.dv.dec, *m.dv.box), true
		}
		if isAskKey(m.dv.ring) {
			return m.dv.ring, true
		}
	case screenCalls:
		if a := m.overruleWhy; a != nil {
			return reasonKey(Decision{Folder: a.Folder, ID: a.ID}), true
		}
		if m.overruling != nil {
			return overruleKey(*m.overruling), true
		}
	}
	return "", false
}

func (m Model) setDraft(key, text string, pics []string) Model {
	if m.drafts[key] == text {
		return m
	}
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	if text == "" {
		delete(m.drafts, key)
	} else {
		m.drafts[key] = text
	}
	if m.unsaved == nil {
		m.unsaved = map[string]bool{}
	}
	m.unsaved[key] = !writeDraft(key, text, pics)
	return m
}

// fieldKey is a key typed into a box.
func (m Model) fieldKey(key string, k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+c" {
		return m, tea.Quit
	}
	m.status = ""
	if k.String() == "tab" && isAskKey(key) && !m.cfg.Strip {
		m.dv.expanded = false
		next, _ := m.askField(m.openField(key), fieldCancel)
		return next, nil // back to the options, as it came
	}
	if isReasonKey(key) && m.openField(key).backsOut(k) {
		m, _ = m.closeReason()
		return m, nil
	}
	f, done := m.sizedField(key).press(k)
	m = m.keepField(key, f)
	if done == fieldPaste {
		if isReasonKey(key) {
			return m, nil // a one-line reason has no images
		}
		return m, readClipboard(key, m.data, timeNow())
	}
	switch {
	case m.screen == screenCalls && m.overruleWhy != nil:
		return m.overruleReasonField(f, done)
	case m.screen == screenCalls:
		return m.overruleField(f, done)
	case m.dv.box != nil && m.dv.box.kind == "reason":
		return m.reasonField(f, done)
	case m.dv.box != nil && m.dv.box.kind == "withdraw":
		return m.withdrawField(f, done)
	case m.dv.box != nil:
		return m.answerField(f, done)
	}
	return m.askField(f, done)
}

// answerField is the answer box: enter saves the answer, an empty enter
// closes the box and saves nothing. (esc never reaches here: it gives the keys back to the tab.)
func (m Model) answerField(f field, done fieldDone) (tea.Model, tea.Cmd) {
	d, box := m.dv.dec, *m.dv.box
	switch done {
	case fieldCancel:
		m.dv.box = nil
		m = m.highlightOption(m.rowOf(box.option))
	case fieldSubmit:
		if f.emptied() {
			m.status = nothingToSend
			return m, nil
		}
		m.dv.box = nil
		if isBlank(f.text()) {
			m = m.dropField(decisionBoxKey(d, box))
			return m.highlightOption(m.rowOf(box.option)), nil
		}
		text := f.sendText()
		if isEdit(d) && box.kind == "text" {
			return m.saveOwn(Action{Text: text})
		}
		if box.kind == "overrule" {
			return m.overruleOpen(box.option, Action{Do: "overrule", Folder: d.Folder, ID: d.ID, Text: text})
		}
		a := Answer{Text: text}
		if box.kind == "condition" {
			option := box.option
			a = Answer{Option: &option, Condition: text}
		}
		// The text stays as the box's draft until it is saved, so esc in
		// the reason box loses nothing.
		return m.save(d, box.option, a, Action{Do: box.kind, Folder: d.Folder, ID: d.ID, Option: box.option, Text: text})
	}
	return m, nil
}

// rowOf is where the highlight goes back to from a box on option n: a yes or
// no in the strip has no Something else row to stay on.
func (m Model) rowOf(n int) int {
	if m.cfg.Strip && isShort(m.dv.dec) && !hasOption(m.dv.dec, n) {
		return openingOption(m.dv.dec)
	}
	return n
}

// askField is the ask box: enter sends the question to the session in this
// tab, a blank one sends nothing and closes the box, and ↑ goes back to the options.
func (m Model) askField(f field, done fieldDone) (tea.Model, tea.Cmd) {
	d := m.dv.dec
	back := func(m Model) Model {
		n := m.dv.highlight
		if n == 0 && !m.cfg.Strip {
			n = openingOption(d)
		}
		return m.highlightOption(n)
	}
	switch done {
	case fieldCancel, fieldUp:
		return back(m), nil
	case fieldSubmit:
		m = m.dropField(askKey(d))
		if isBlank(f.text()) {
			return back(m), nil
		}
		tab, session := m.askedIn(d)
		return back(m), m.act(Action{Do: "ask", Folder: d.Folder, ID: d.ID, Text: f.sendText(), Tab: tab, Session: session})
	}
	return m, nil
}

// parkAct is p on a decision: serve parks it as not needing the user, or unparks
// a parked one.
func parkAct(m Model, d Decision) tea.Cmd {
	return m.act(Action{Do: "park", Folder: d.Folder, ID: d.ID})
}
