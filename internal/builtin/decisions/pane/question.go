package pane

import (
	"fmt"
	"strings"
)

// An open decision as the session strip and the decisions tab both draw it:
// a card with the problem and details, a row of tabs, and the question with
// its options. One renderer, so the two look and read the same.

const (
	// tabNameLeast is as short as a tab's name is cut before the row starts
	// dropping tabs instead.
	tabNameLeast = 16
	optionIndent = 5
)

// isShort is a decision that is a yes or no: it shows its case in the body,
// with no card and no Something else row.
func isShort(d Decision) bool { return d.Kind == "go-ahead" || d.Kind == "assumption" }

// choices is how many numbered rows the options of d have, Something else
// included.
func choices(d Decision) int {
	if typedOnly(d) {
		return 0
	}
	if isOrder(d) {
		return len(d.Items)
	}
	if isShort(d) {
		return len(d.Options)
	}
	return len(d.Options) + 1
}

// tabName is d's name on a tab: the short title Claude gave, else the title.
func tabName(d Decision) string {
	if d.Short != "" {
		return d.Short
	}
	return d.Title
}

// cutAtWord is name without its last word, ending in …, or a single word cut
// to columns.
func cutAtWord(name string, columns int) string {
	words := strings.Fields(strings.TrimSuffix(name, "…"))
	if len(words) > 1 {
		if s := strings.Join(words[:len(words)-1], " ") + "…"; DisplayWidth(s) >= tabNameLeast {
			return s
		}
	}
	return CutToWidth(name, max(tabNameLeast, columns))
}

// fitNames cuts names until over columns are saved, always the longest first,
// and none below tabNameLeast.
func fitNames(names []string, over int) {
	for over > 0 {
		at := 0
		for i, n := range names {
			if DisplayWidth(n) > DisplayWidth(names[at]) {
				at = i
			}
		}
		if len(names) == 0 || DisplayWidth(names[at]) <= tabNameLeast {
			return
		}
		was := DisplayWidth(names[at])
		names[at] = cutAtWord(names[at], was-over)
		over -= was - DisplayWidth(names[at])
	}
}

// tabSpan is where a tab was drawn in its row.
type tabSpan struct{ from, to, at int }

// tabExtra is a tab after the decisions': its name, and its name when the row
// is too narrow for that.
type tabExtra struct{ name, short string }

// tabRow is the row of tabs, the one at sel highlighted, then the extra ones,
// and right at the far end. While they all fit nothing is cut. When they don't
// the extras take their short names, then the longest names are cut, then tabs
// go from the left until sel is in view. The last extra always shows.
func tabRow(tabs []Decision, sel int, extras []tabExtra, width int, right Line) (Line, []tabSpan) {
	type item struct {
		at   int
		segs []Seg
		w    int
	}
	const gap = 3 // " │ "
	names := make([]string, len(tabs))
	for i, d := range tabs {
		if names[i] = tabName(d); d.Holding {
			names[i] = d.sendsIn
		}
	}
	build := func(short bool) (items []item, total int) {
		add := func(segs []Seg) {
			for i := range segs {
				segs[i].Zone = fmt.Sprintf("tab:%d", len(items))
			}
			w := DisplayWidth(Line{Segs: segs}.Text())
			items = append(items, item{len(items), segs, w})
			total += w
		}
		for i, d := range tabs {
			on := i == sel
			if d.Holding {
				add([]Seg{{Text: strings.TrimSpace("↺ " + d.ID + " " + names[i]), Style: Style{Dim: true, Selected: on}}})
				continue
			}
			mark := "◇"
			if d.Waiting == "blocked" {
				mark = "◆"
			}
			name := names[i]
			if d.Checking {
				name += " · checking"
			}
			segs := []Seg{
				{Text: mark, Style: Style{Colour: "claude", Selected: on}},
				{Text: " " + d.ID + " " + name, Style: Style{Bold: on, Selected: on}},
			}
			switch {
			case d.State == "ready":
				segs = append(segs, Seg{Text: " saved", Style: Style{Colour: "success", Selected: on}})
			case d.TakenBack != nil:
				segs = append(segs, Seg{Text: " · draft", Style: Style{Colour: "claude", Selected: on}})
			case d.Waiting == "blocked":
				segs = append(segs, Seg{Text: " waits", Style: Style{Colour: "claude", Bold: true, Selected: on}})
			}
			add(segs)
		}
		for i, x := range extras {
			on, text := sel == len(tabs)+i, x.name
			if short && x.short != "" {
				text = x.short
			}
			add([]Seg{{Text: text, Style: Style{Bold: on, Selected: on}}})
		}
		return items, total + gap*max(0, len(items)-1)
	}
	items, total := build(false)
	if total > width {
		items, total = build(true)
	}
	if total > width {
		fitNames(names, total-width)
		items, total = build(true)
	}

	// Still too wide: the last extra keeps its place at the end, and the rest
	// have what is left.
	var last *item
	room := width
	if n := len(items); total > width && len(extras) > 0 && n > 1 && items[n-1].w+gap < width {
		last = &items[n-1]
		items = items[:n-1]
		room = width - last.w - gap
	}
	used := 0
	for i := 0; i < len(items) && i <= sel; i++ {
		used += items[i].w + gap
	}
	for len(items) > 1 && sel > items[0].at && used-gap > room {
		used -= items[0].w + gap
		items = items[1:]
	}
	// The open tab's fill takes the space beside its dividers.
	divider := func(left, right int) []Seg {
		side := func(at int) Seg { return Seg{Text: " ", Style: Style{Selected: at == sel}} }
		return []Seg{side(left), {Text: "│", Style: Style{Colour: "subtle"}}, side(right)}
	}
	var line Line
	var spans []tabSpan
	x := 0
	for i, it := range items {
		if i > 0 {
			line.Segs = append(line.Segs, divider(items[i-1].at, it.at)...)
			x += gap
		}
		line.Segs = append(line.Segs, it.segs...)
		if x < room {
			spans = append(spans, tabSpan{x, min(x+it.w, room), it.at})
		}
		x += it.w
	}
	if last != nil {
		line = cutLine(line, room)
		x = DisplayWidth(line.Text()) + gap
		line.Segs = append(append(line.Segs, divider(items[len(items)-1].at, last.at)...), last.segs...)
		spans = append(spans, tabSpan{x, x + last.w, last.at})
		x += last.w
	}
	rw := DisplayWidth(right.Text())
	if rw > 0 && x+rw+2 <= width {
		line = padLine(line, width-rw)
		line.Segs = append(line.Segs, right.Segs...)
	}
	return cutLine(line, width), spans
}

// askedOf is what the header of a question says after its title.
// It names keys only while they work (blurred is not).
func askedOf(d Decision, blurred bool) string {
	if !isShort(d) {
		note := "pick one"
		if d.Kind == "question" || len(d.Options) == 0 {
			note = "type your answer"
		}
		if !blurred {
			note += " · enter sends"
		}
		return note
	}
	var parts []string
	if d.Impact != "" {
		parts = append(parts, strings.ReplaceAll(d.Impact, "-", " "))
	}
	switch d.Waiting {
	case "blocked":
		parts = append(parts, "Claude is waiting on this")
	case "carrying-on":
		parts = append(parts, "Claude is carrying on")
	}
	return strings.Join(parts, " · ")
}

// messages is how many entries the decision's discussion has.
func messages(d Decision) int {
	n := 0
	for _, e := range d.Thread {
		if e.Revision == nil && (e.Who == "person" || isReplier(e.Who)) {
			n++
		}
	}
	return n
}

// restLines is what tab shows over the options and takes away: the problem and
// each section in full. onCard leaves out what the details card says, and a
// yes or no has its scenario shown already.
func restLines(d Decision, onCard bool, width int) []Line {
	var out []Line
	if d.Problem != "" && !onCard {
		out = wrapped(d.Problem, 2, width, Style{}, "")
	}
	if onCard || isShort(d) {
		d.Scenario = ""
	}
	rows, _ := shapeRows(d, true, width)
	for _, r := range rows {
		out = append(out, cutLine(Line{Segs: r}, width))
	}
	return out
}

// doneRows is the most rows what Claude did takes above the options.
const doneRows = 2

// doneAlready is what Claude did on a decision that still waits for the user, as when
// no check passed what it took as its own call. One open again since another
// answer changed isn't: what came of it was the answer before.
func doneAlready(d Decision) string {
	if !isWaiting(d) || d.ReopenedBy != nil {
		return ""
	}
	var did []string
	for _, o := range d.Outcomes {
		did = append(did, strings.Join(strings.Fields(o.Did), " "))
	}
	return strings.Join(did, "; ")
}

// questionLines is the question and its options in width columns. v.Picked
// is the highlighted row, 0 for none.
func questionLines(d Decision, v panelView, width int) []Line {
	width = max(1, width)
	dim := Style{Dim: true}
	short := isShort(d)
	var out []Line

	name, title, note := d.Title, Style{Bold: true}, askedOf(d, v.Blurred)
	if v.Call {
		name, note = "✦ "+d.ID+" "+d.Title, callNote(d, v.Blurred)
	}
	if isOwn(d) {
		note = ownNote(d, v)
	}
	if v.Done {
		note = ""
	}
	if !isOwn(d) && !v.Blurred && !v.Call && !v.Done && unpicked(d, v.Picked, v.Own) {
		how := fmt.Sprintf("press %d to pick", v.Picked)
		switch {
		case !short:
			note = how + " · enter then sends"
		case note == "":
			note = how
		default:
			note += " · " + how
		}
	}
	if !v.Call && note != "" && DisplayWidth(name)+DisplayWidth(note)+3 <= width {
		out = append(out, Line{Segs: []Seg{{Text: name, Style: title}, {Text: "   " + note, Style: dim}}})
	} else {
		out = append(out, wrapped(name, 0, width, title, "")...)
		out = append(out, wrapped(note, 2, width, dim, "")...)
	}
	for i := range out {
		out[i].Name = headRow
	}
	out = append(out, askedBy(d, width)...)
	for _, r := range v.decided {
		out = append(out, wrapped(r.text, 0, width, r.style, "")...)
	}
	for _, e := range []string{reopenedLine(d), parkedLine(d)} {
		if e != "" {
			out = append(out, wrapped(e, 0, width, dim, "")...)
		}
	}
	if did := doneAlready(d); did != "" {
		lines := wrapLines("Claude has done this already: "+did, width)
		if len(lines) > doneRows { // the options keep their room
			lines = lines[:doneRows]
			lines[doneRows-1] = CutToWidth(lines[doneRows-1]+"…", width)
		}
		for _, l := range lines {
			out = append(out, plain(l, Style{Colour: "warning"}))
		}
	}
	if d.Clarity == "flagged" && d.ClarityReason != "" {
		out = append(out, wrapped("flagged: "+d.ClarityReason, 0, width, Style{Colour: "warning"}, "")...)
	}
	if canCheck(d) {
		out = append(out, wrapped("Not checked by a model, as InOut's token use was low.", 0, width, dim, "")...)
	}
	if d.ImpactNoModel && isWaiting(d) && !canCheck(d) {
		out = append(out, wrapped("Its impact wasn't checked by a model, as InOut's token use was low.", 0, width, dim, "")...)
	}
	if short && d.Scenario != "" && !v.CaseOnCard {
		out = append(out, wrapped(strings.Join(strings.Fields(d.Scenario), " "), 2, width, Style{}, "")...)
	}
	if v.Expanded {
		out = append(out, restLines(d, v.CaseOnCard, width)...)
	}

	boxDrawn := false
	row := func(n int, label, hint string, tags []Seg) {
		on := v.Picked == n
		lead, look := "  ", Style{Bold: short}
		if on {
			lead, look = "› ", Style{Colour: "suggestion", Bold: true}
		}
		number := fmt.Sprintf("%d ", n)
		used := DisplayWidth(lead + number)
		tagWidth := 0
		for _, t := range tags {
			tagWidth += DisplayWidth(t.Text)
		}
		labels := wrapLines(label, max(8, width-used-tagWidth))
		if len(labels) == 0 {
			labels = []string{""}
		}
		segs := []Seg{{Text: lead + number + labels[0], Style: look}}
		x := used + DisplayWidth(labels[0])
		var under string
		if hint != "" {
			hint = strings.Join(strings.Fields(hint), " ")
			switch room := width - x - 3 - tagWidth; {
			case DisplayWidth(hint) <= room:
				segs = append(segs, Seg{Text: "   " + hint, Style: dim})
			default:
				under = hint // never cut: it goes on the lines underneath
			}
		}
		rows := []Line{cutLine(Line{Key: optKey(n), Name: optKey(n), Segs: append(segs, tags...)}, width)}
		for _, l := range labels[1:] {
			rows = append(rows, Line{Name: optKey(n), Segs: []Seg{{Text: strings.Repeat(" ", used) + l, Style: look}}})
		}
		for _, l := range rows {
			if on {
				l = band(l, width)
			}
			out = append(out, l)
		}
		if under != "" {
			for _, l := range wrapped(under, optionIndent, width, dim, "") {
				l.Name = optKey(n)
				out = append(out, l)
			}
		}
	}
	detail := func(n int, label, text string, st Style) {
		lead := strings.Repeat(" ", optionIndent)
		for i, l := range wrapLines(text, max(1, width-optionIndent-DisplayWidth(label))) {
			line := Line{Name: optKey(n), Segs: []Seg{{Text: lead}}}
			if i == 0 && label != "" {
				line.Segs = append(line.Segs, Seg{Text: label, Style: dim})
			} else {
				line.Segs = append(line.Segs, Seg{Text: strings.Repeat(" ", DisplayWidth(label))})
			}
			line.Segs = append(line.Segs, Seg{Text: l, Style: st})
			out = append(out, line)
		}
	}
	mark := func(n int, sign, colour, text string) {
		lead := strings.Repeat(" ", optionIndent)
		for i, l := range wrapLines(text, max(1, width-optionIndent-2)) {
			s := Seg{Text: "  "}
			if i == 0 {
				s = Seg{Text: sign + " ", Style: Style{Colour: colour}}
			}
			out = append(out, Line{Name: optKey(n), Segs: []Seg{{Text: lead}, s, {Text: l}}})
		}
	}
	box := func(indent int) {
		out = append(out, panelBox(v, indent, width)...)
		boxDrawn = true
	}

	chosen := chosenNumber(d)
	for _, o := range d.Options {
		picked := v.Picked == o.ID
		rec := d.Recommendation != nil && d.Recommendation.Option == o.ID
		var tags []Seg
		took := v.Call && callTook(d) == o.ID
		if took {
			tags = append(tags, Seg{Text: "  " + claudesCall, Style: Style{Colour: "success"}})
		}
		if rec && !took {
			tags = append(tags, Seg{Text: "  " + recommended, Style: Style{Colour: "success"}})
		}
		if isNewFromDiscussion(d, o, timeNow()) {
			tags = append(tags, Seg{Text: "  ↻ new", Style: Style{Colour: "warning"}})
		}
		if chosen == o.ID && !took {
			tags = append(tags, Seg{Text: "  ✓ your answer", Style: Style{Colour: "success"}})
		}
		row(o.ID, o.Label, "", tags)
		if o.Changes != "" {
			detail(o.ID, "", o.Changes, Style{})
		}
		if o.Run != "" {
			detail(o.ID, "runs: ", o.Run, Style{Colour: "warning"})
		}
		pros, cons := o.Pros, o.Cons
		if len(pros) == 0 && o.Why != "" {
			pros = []string{o.Why}
		}
		if len(cons) == 0 && o.WhyNot != "" {
			cons = []string{o.WhyNot}
		}
		for _, p := range pros {
			mark(o.ID, "+", "success", p)
		}
		for _, c := range cons {
			mark(o.ID, "-", "warning", c)
		}
		switch {
		case rec && d.Recommendation.Reason != "":
			detail(o.ID, "Why: ", d.Recommendation.Reason, Style{})
		case !rec && o.NotChosen != "":
			detail(o.ID, "Not picked: ", o.NotChosen, Style{})
		}
		only := storedCondition(d, o.ID)
		if v.typed != nil && picked {
			only = *v.typed
		}
		switch {
		case v.Box == "reason" && picked && only != "":
			out = append(out, wrapped("⤷ only if "+only, optionIndent, width, Style{Colour: "success"}, "")...)
			box(optionIndent)
		case (v.Box == "condition" || v.Box == "reason") && picked:
			box(optionIndent)
		case only != "":
			out = append(out, wrapped("⤷ only if "+only, optionIndent, width, Style{Colour: "success"}, "")...)
		}
	}

	own := ""
	if a := d.Answer; a != nil && a.Option == nil {
		own = a.Text
	}
	switch {
	case isEdit(d):
		boxDrawn = boxDrawn || v.Box == "answer"
		out = append(out, editLines(d, v, width)...)
	case isOrder(d):
		order := v.orderOf(d)
		for i, n := range order {
			at := len(out)
			row(i+1, d.Items[n-1], "", orderTags(order, i+1, v.Picked == i+1 && !v.Done))
			out[at].Item = true
		}
	case d.Kind == "question" || len(d.Options) == 0:
		out = append(out, Line{Key: optKey(somethingElseNumber(d)), Name: optKey(somethingElseNumber(d)), Segs: []Seg{{Text: "  Your answer", Style: Style{Bold: true}}}})
		if own != "" {
			out = append(out, wrapped(own, optionIndent, width, Style{Colour: "success"}, "")...)
		}
		if v.Box == "answer" {
			box(optionIndent)
		}
	case !short && v.Done && own == "": // nobody can type one any more
	case !short:
		n := somethingElseNumber(d)
		var tags []Seg
		if v.Call && callTook(d) == n {
			tags = []Seg{{Text: "  " + claudesCall, Style: Style{Colour: "success"}}}
		} else if chosen == n {
			tags = []Seg{{Text: "  ✓ your answer", Style: Style{Colour: "success"}}}
		}
		row(n, somethingElse, "type your own answer", tags)
		if own != "" {
			out = append(out, wrapped(own, optionIndent, width, Style{Colour: "success"}, "")...)
		}
		if v.Box == "answer" {
			box(optionIndent)
		}
	case own != "":
		out = append(out, wrapped("Your answer: "+own, 2, width, Style{Colour: "success"}, "")...)
	}

	if v.Box == "withdraw" {
		box(2)
	}
	out = append(out, draftLines("Your draft: ", v.answer, width)...)
	out = append(out, draftLines("Your question, not sent: ", v.ask, width)...)

	count := ""
	if n := messages(d); n > 0 {
		count = " · " + plural(n, "message", "messages")
	}
	if !isOwn(d) {
		acts := buttonRow(questionButtons(d, v), []Seg{{Text: count, Style: dim}}, width)
		acts.Name = actsRow
		out = append(out, acts)
	}
	if short && v.Box == "answer" && !boxDrawn {
		box(2)
	}
	out = append(out, talkLines(d, width)...)
	if v.Box != "" && !boxDrawn {
		out = append(out, panelBox(v, 0, width)...)
	}
	if isOwn(d) {
		out = append(out, ownFoot(d, v, count, width))
	}
	for i, l := range out {
		if optOf(l.Name) != 0 && !(isEdit(d) && v.Box == "answer") {
			out[i] = zone(l, l.Name, width)
		}
	}
	return out
}

// actsRow is the name of the row of buttons under the options.
const actsRow = "acts"

// questionButtons is what the user can do with d: send what is picked, answer in
// their own words and talk. While a box is open the keys are typed, and while
// the keys are elsewhere none is named.
func questionButtons(d Decision, v panelView) []button {
	key := func(k string) string {
		if v.Blurred || v.Box != "" {
			return ""
		}
		return k
	}
	var bs []button
	if isOwn(d) {
		return ownButtons(d, v)
	}
	switch {
	case v.Call:
		bs = callButtons(d, v)
	case v.Done || d.State == "sent" || v.Blurred || v.Box != "":
	case d.Kind == "question" || len(d.Options) == 0:
		bs = append(bs, button{"Answer", key("⏎"), "enter"})
	case !isShort(d) && v.Picked == somethingElseNumber(d):
		bs = append(bs, button{"Type your answer", key("⏎"), "enter"})
	case hasOption(d, v.Picked) && !unpicked(d, v.Picked, v.Own):
		bs = append(bs, button{fmt.Sprintf("Send %d", v.Picked), key("⏎"), "enter"})
	}
	if isShort(d) && !d.Overruled && !v.Done {
		bs = append(bs, button{"Your own answer", key("c"), "c"})
	}
	return append(bs, button{"Talk it through with Claude", key("t"), "t"})
}

// draftLines is a closed box's draft, so it shows wherever its decision does.
func draftLines(label, draft string, width int) []Line {
	if isBlank(draft) {
		return nil
	}
	return wrapped(label+strings.Join(strings.Fields(draft), " "), 2, width, Style{Colour: "suggestion"}, "")
}

func parkedLine(d Decision) string {
	if d.State != "parked" || d.ParkedReason == "" {
		return ""
	}
	return "Parked: " + d.ParkedReason
}

// moreLine is the end of a card with more to show, and the key that shows it.
func moreLine(keys bool, width int) Line {
	if !keys {
		return plain(CutToWidth("… more", width), Style{Dim: true})
	}
	l := keyLine([]Hint{{Key: "tab", Label: "to expand", Press: "tab"}}, max(0, width-7))
	l.Segs = append([]Seg{{Text: "… more ", Style: Style{Dim: true}}}, l.Segs...)
	return cutLine(l, width)
}

// cardBox is the card above the tabs: the kind, title, problem and scenario,
// with the impact, who's waiting, the group and the sources boxed at the
// right. It is at most limit rows, and nil when that isn't room for one. Not
// full, a long scenario is cut, with the key that shows it when keys is set.
func cardBox(d Decision, width, limit int, full, keys bool) []Line {
	if isShort(d) || limit < 5 || width < 20 {
		return nil
	}
	edge, dim := Style{Colour: "claude"}, Style{Dim: true}
	inner := width - 4
	left, right := inner, 0
	if inner >= 64 {
		right = min(36, inner/3)
		left = inner - right - 3
	}
	kind := strings.ToUpper(d.Kind)
	main := []Line{cutLine(Line{Segs: []Seg{{Text: " " + kind + " ", Style: Style{Label: true, Colour: "claude", Bold: true}}, {Text: " " + d.Title, Style: Style{Bold: true}}}}, left)}
	if d.Problem != "" {
		main = append(main, wrapped(d.Problem, 0, left, dim, "")...)
	}
	if d.Scenario != "" {
		main = append(main, plain("", Style{}))
		rows := wrapLines(strings.Join(strings.Fields(d.Scenario), " "), left)
		most := 4
		if full {
			most = len(rows)
		}
		for _, r := range rows[:min(len(rows), most)] {
			main = append(main, plain(r, Style{}))
		}
		if len(rows) > most {
			main = append(main, moreLine(keys, left))
		}
	}

	var meta []Line
	add := func(text string, st Style) {
		if text != "" {
			meta = append(meta, plain(text, st))
		}
	}
	add(strings.ReplaceAll(d.Impact, "-", " "), Style{Bold: true})
	switch {
	case d.Waiting == "blocked":
		add("◆ Claude is waiting on this", edge)
	case d.Waiting == "carrying-on" && d.Recommendation != nil:
		add(fmt.Sprintf("◇ Claude carries on with %d", d.Recommendation.Option), edge)
	case d.Waiting == "carrying-on":
		add("◇ Claude is carrying on", edge)
	}
	asked := ""
	if a := ago(d.CreatedAt, timeNow()); a != "" {
		asked = "asked " + a
	}
	add(joinPlace(d.Group, asked), dim)
	if len(d.Sources) > 0 {
		add("Sources", dim)
		for _, s := range d.Sources {
			add(s.Label, Style{Colour: "suggestion"})
		}
	}

	// The most rows the content may take, under the two borders and the
	// line that says what the card is.
	room := limit - 3
	if right == 0 {
		main = append(main, meta...)
	} else if len(meta) > 0 {
		box := []Line{plain("╭"+strings.Repeat("─", right-2)+"╮", Style{Colour: "subtle"})}
		for _, m := range meta {
			row := padLine(cutLine(m, right-4), right-4)
			row.Segs = append(append([]Seg{{Text: "│ ", Style: Style{Colour: "subtle"}}}, row.Segs...), Seg{Text: " │", Style: Style{Colour: "subtle"}})
			box = append(box, row)
		}
		box = append(box, plain("╰"+strings.Repeat("─", right-2)+"╯", Style{Colour: "subtle"}))
		// Cut short it keeps its foot: an open box reads as more to come.
		if len(box) > room {
			if room < 2 {
				box = nil
			} else {
				box = append(box[:room-1], box[len(box)-1])
			}
		}
		for i := range box {
			if i == len(main) {
				main = append(main, Line{})
			}
			main[i] = padLine(main[i], left+3)
			main[i].Segs = append(main[i].Segs, box[i].Segs...)
		}
	}
	// The border, and the line that says what m does.
	main = main[:min(len(main), room)]
	out := []Line{plain("╭"+strings.Repeat("─", width-2)+"╮", edge)}
	framed := func(l Line) {
		l = padLine(cutLine(l, inner), inner)
		l.Segs = append(append([]Seg{{Text: "│ ", Style: edge}}, l.Segs...), Seg{Text: " │", Style: edge})
		out = append(out, l)
	}
	for _, l := range main {
		framed(l)
	}
	foot := Line{Segs: []Seg{{Text: "problem and details", Style: dim}}}
	pad := max(0, (inner-DisplayWidth(foot.Text()))/2)
	foot.Segs = append([]Seg{{Text: strings.Repeat(" ", pad)}}, foot.Segs...)
	framed(foot)
	return append(out, plain("╰"+strings.Repeat("─", width-2)+"╯", edge))
}
