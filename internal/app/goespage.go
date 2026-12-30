package app

// This file is the goes at a job side by side: two to four sessions that went
// about it differently, each as a card with what it came to, to pick one from.
// The server starts them, and reads git and their replies when this page asks:
// as it opens, as one of them changes state, and on r (its goes.go).

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/goes"
	"github.com/AaronMachin/inout/internal/protocol"
)

// goCardLeast is the narrowest a card is drawn beside others. Under that one
// shows at a time.
const goCardLeast = 34

// goesPage is the page in the float slot.
type goesPage struct {
	set    string
	sel    int // the go that's highlighted
	scroll int // of the highlighted one's text
	end    int // the furthest that goes
	states string
	spots  []goesSpot     // what can be clicked, as last drawn
	drawn  map[int]string // each go's command, as its card last had it
	whole  map[int]bool   // and whether the card had room for all of it
}

// goesSpot is a button, or a card, n being its go.
type goesSpot struct {
	Rect
	do string // "pick", "open", "shell", "close", "select"
	n  int
}

// goesCame is the server's news of the sets, or its answer to the form.
func (m *Model) goesCame(id string, g *protocol.Goes) {
	if g == nil {
		return
	}
	if g.Do == "" {
		m.goSets = g.Sets
		return
	}
	if f := m.goesDraft; f != nil && id != "" && id == f.asked {
		f.answered(m, g)
		return
	}
	if g.Why != "" {
		m.notice = upperFirst(g.Why)
	}
}

func (m *Model) goesUp() *goesPage {
	p, _ := m.shell.float.(*goesPage)
	return p
}

// goSet is the set with id, nil for one that has been forgotten.
func (m *Model) goSet(id string) *protocol.GoSet {
	i := slices.IndexFunc(m.goSets, func(x protocol.GoSet) bool { return x.ID == id })
	if i < 0 {
		return nil
	}
	return &m.goSets[i]
}

// goTab is g's session, if it's open: the one it started in, else one opened
// again in its folder, which is another tab.
func (m *Model) goTab(g protocol.Go) (protocol.TabInfo, bool) {
	if t, ok := m.toastTab(g.Tab); ok {
		return t, true
	}
	for _, t := range m.allTabs {
		if t.Kind == "claude" && t.Cwd == g.Dir {
			return t, true
		}
	}
	return protocol.TabInfo{}, false
}

// compareGoes is the action. It opens on the set the session that's open is one
// of or, with none, the project's newest, then the newest of all.
func (m *Model) compareGoes() tea.Cmd {
	if len(m.goSets) == 0 {
		m.notice = "There are no goes at a job yet"
		return nil
	}
	at, best := "", -1
	for _, x := range m.goSets { // the newest is last
		score := 0
		if x.Project == m.viewed() {
			score = 1
		}
		if slices.ContainsFunc(x.Goes, func(g protocol.Go) bool { t, ok := m.goTab(g); return ok && t.ID == m.focused }) {
			score = 2
		}
		if score >= best {
			at, best = x.ID, score
		}
	}
	return m.openGoes(at)
}

func (m *Model) openGoes(set string) tea.Cmd {
	p := &goesPage{}
	m.goesBack = nil
	cmd := m.OpenFloat(p)
	p.show(m, set)
	return cmd
}

// show has p on set, and asks what its goes have done.
func (p *goesPage) show(m *Model, set string) {
	p.set, p.sel, p.scroll = set, 0, 0
	if x := m.goSet(set); x != nil && x.Picked > 0 {
		p.sel = x.Picked - 1
	}
	p.look(m)
}

func (p *goesPage) look(m *Model) {
	p.states = p.statesNow(m)
	m.send(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Do: protocol.GoesLook, Set: p.set}})
}

// statesNow is what each session does, to know when that has changed.
func (p *goesPage) statesNow(m *Model) string {
	x := m.goSet(p.set)
	if x == nil {
		return ""
	}
	var out []string
	for _, g := range x.Goes {
		t, _ := m.goTab(g)
		out = append(out, t.ID+t.State)
	}
	return strings.Join(out, " ")
}

// goesFollow looks again when a session on the page has started, stopped or
// closed. It's called when the tabs come.
func (m *Model) goesFollow() {
	if p := m.goesUp(); p != nil && p.statesNow(m) != p.states {
		p.look(m)
	}
}

// goesAgain asks again for a page that's up, on a new connection, and lets go
// of a form whose answer went with the old one.
func (m *Model) goesAgain() {
	if f := m.goesDraft; f != nil && f.asked != "" {
		f.asked, f.why = "", "InOut's server started again before it answered. Try again"
		if f.start {
			f.why = "InOut's server started again meanwhile, so some may have started. Look at \"Compare the ways a job was tried\" first"
		}
	}
	if p := m.goesUp(); p != nil {
		p.look(m)
	}
}

// goesLabel is what the palette calls the page, "" with no set to show.
func (m *Model) goesLabel(label string) string {
	if len(m.goSets) == 0 {
		return ""
	}
	if n := len(m.goSets); n > 1 {
		return label + " · " + strconv.Itoa(n) + " jobs"
	}
	return label + " · " + cleanWhole(m.goSets[0].Name)
}

// goOthers is the open sessions of x that weren't picked, nil with none picked.
func (m *Model) goOthers(x *protocol.GoSet) (out []protocol.TabInfo) {
	if x.Picked == 0 {
		return nil
	}
	for i, g := range x.Goes {
		if t, ok := m.goTab(g); ok && i+1 != x.Picked {
			out = append(out, t)
		}
	}
	return out
}

// pick marks go i as the one to keep, or takes the mark off, and offers to
// close the others.
func (p *goesPage) pick(m *Model, i int) {
	x := m.goSet(p.set)
	if x == nil || i >= len(x.Goes) {
		return
	}
	p.sel = i
	n := i + 1
	if x.Picked == n {
		n = 0
	}
	x.Picked = n // the server says so too, to every window
	m.send(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Do: protocol.GoesPick, Set: x.ID, N: n}})
	p.askClose(m)
}

// askClose asks whether to close the goes that weren't picked.
func (p *goesPage) askClose(m *Model) {
	x := m.goSet(p.set)
	if x == nil {
		return
	}
	others := m.goOthers(x)
	if len(others) == 0 {
		return
	}
	var ids, working, asking []string
	for _, t := range others {
		if ids = append(ids, t.ID); t.State == "working" {
			working = append(working, cleanWhole(t.Name))
		} else if asksUser(t) {
			asking = append(asking, cleanWhole(t.Name))
		}
	}
	title, body, them := "Close the other session?", "Its branch and folder are kept", "it"
	if len(ids) > 1 {
		title, body, them = "Close the other "+strconv.Itoa(len(ids))+" sessions?", "Their branches and folders are kept", "them"
	}
	body += ", and \"Tab history\" opens " + them + " again. Nothing is merged."
	switch len(working) {
	case 0:
	case 1:
		body = working[0] + " is still working, and stops. " + body
	default:
		body = strconv.Itoa(len(working)) + " are still working, and stop. " + body
	}
	switch len(asking) {
	case 0:
	case 1:
		body = asking[0] + " has " + unanswered + ". " + body
	default:
		body = strconv.Itoa(len(asking)) + " have questions you haven't answered. " + body
	}
	set := x.ID
	m.ask(title, body, "close "+them, "keep "+them+" open", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeGoes, Goes: &protocol.Goes{Do: protocol.GoesClose, Set: set, Tabs: ids}})
		return nil
	})
}

func (p *goesPage) open(m *Model, i int) tea.Cmd {
	x := m.goSet(p.set)
	if x == nil || i >= len(x.Goes) {
		return nil
	}
	t, ok := m.goTab(x.Goes[i])
	if !ok {
		m.notice = "That session has closed. Its branch is " + cleanWhole(x.Goes[i].Branch)
		return nil
	}
	cmd := m.openSession(t.ID)
	m.goesBack = p
	return cmd
}

// goRun is the command that shows what g made, "" for none that can be shown
// and typed as it is.
func goRun(g protocol.Go) string {
	if !goes.Typable(g.Run) {
		return ""
	}
	return g.Run
}

// shell goes to the shell in go i's folder, or opens one there with the command
// its reply gave typed in it, for the user to enter or not.
func (p *goesPage) shell(m *Model, i int) tea.Cmd {
	x := m.goSet(p.set)
	if x == nil || i >= len(x.Goes) {
		return nil
	}
	g := x.Goes[i]
	if g.Gone {
		m.notice = "Its folder has been taken away"
		return nil
	}
	run := goRun(g)
	if t, ok := m.goShell(g); ok {
		cmd := m.openSession(t.ID)
		m.goesBack = p
		// What's at its prompt may not be what the card says.
		if s := m.goShells[g.Dir]; run != "" && (s.tab != t.ID || s.run != run) {
			m.notice = "This shell was open already, so this wasn't typed in it: " + run
		}
		return cmd
	}
	if run != "" && p.drawn[i] != run {
		m.notice = "Its command has only just come. Read it on the card, then press s again"
		return nil
	}
	if run != "" && !p.whole[i] {
		run, m.notice = "", "Its command wasn't typed, as its card hasn't shown all of it. A taller window has room"
	}
	// Beside its session or, with that closed, another of the set's, so it's in
	// their project.
	t, ok := m.goTab(g)
	for _, other := range x.Goes {
		if ok {
			break
		}
		t, ok = m.goTab(other)
	}
	m.askNewTab(protocol.Message{Kind: "shell", Tab: t.ID, Cwd: g.Dir, Name: x.Name + " " + strconv.Itoa(i+1) + " · shell", Text: run})
	if m.goShells == nil {
		m.goShells = map[string]goShell{}
	}
	m.goShells[g.Dir] = goShell{ask: "new-" + strconv.Itoa(m.newSeq), run: run}
	m.goesBack = p
	return nil
}

// goShell is the shell asked for with message ask from a go's card, and the
// command sent to be typed in it, "" once the server says it wasn't. tab is "" until the server has answered.
type goShell struct{ ask, tab, run string }

// goShellCame notes which tab a go's shell is, as its program may take it to
// another folder.
func (m *Model) goShellCame(ask, tab string) {
	for dir, s := range m.goShells {
		if ask != "" && s.ask == ask {
			s.tab = tab
			m.goShells[dir] = s
		}
	}
}

// forGosCommand reports whether message ask is for a shell that will have a go's
// command, or a saved one, typed in it.
func (m *Model) forGosCommand(ask string) bool {
	if ask != "" && ask == m.savedAsk {
		return true
	}
	for _, s := range m.goShells {
		if ask != "" && s.ask == ask && s.run != "" {
			return true
		}
	}
	return false
}

// goNotTyped notes that the command sent with message ask wasn't typed.
func (m *Model) goNotTyped(ask string) {
	if ask != "" && ask == m.savedAsk {
		m.savedAsk = ""
	}
	for dir, s := range m.goShells {
		if ask != "" && s.ask == ask {
			s.run = ""
			m.goShells[dir] = s
		}
	}
}

// goShell is g's open shell: the one opened from its card, else one in its
// folder. One that a session opened isn't it: what's at its prompt is that
// session's, and the user would take it for the card's command.
func (m *Model) goShell(g protocol.Go) (protocol.TabInfo, bool) {
	if s := m.goShells[g.Dir]; s.tab != "" {
		if i := tabIndex(m.allTabs, s.tab); i >= 0 {
			return m.allTabs[i], true
		}
	}
	if i := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return !t.ByAgent && m.isGoShell(t, g) }); i >= 0 {
		return m.allTabs[i], true
	}
	return protocol.TabInfo{}, false
}

// isGoShell reports whether t is a shell of g's: opened from its card, or in
// its folder or one inside that. A tab's folder is that of what runs in it.
func (m *Model) isGoShell(t protocol.TabInfo, g protocol.Go) bool {
	return t.Kind == "shell" && (t.ID == m.goShells[g.Dir].tab || t.Cwd == g.Dir || strings.HasPrefix(t.Cwd, g.Dir+"/"))
}

// backToGoes is the page the user went to a go from and the go they're at now,
// in its session or a shell in its folder. It's nil anywhere else.
func (m *Model) backToGoes() (p *goesPage, at int) {
	if m.goesBack == nil {
		return nil, 0
	}
	x := m.goSet(m.goesBack.set)
	t, ok := m.toastTab(m.here())
	if x == nil || !ok {
		return nil, 0
	}
	at = slices.IndexFunc(x.Goes, func(g protocol.Go) bool {
		its, open := m.goTab(g)
		return open && its.ID == t.ID || m.isGoShell(t, g)
	})
	if at < 0 {
		return nil, 0
	}
	return m.goesBack, at
}

// goBackHere returns to the card of the go the user is at, when they came from one,
// else to where going to what needs them started.
func (m *Model) goBackHere() tea.Cmd {
	p, at := m.backToGoes()
	if p == nil {
		return m.goBackFromReview()
	}
	m.goesBack = nil
	if at != p.sel {
		p.sel, p.scroll = at, 0
	}
	cmd := m.OpenFloat(p)
	p.look(m)
	return cmd
}

// next goes to the set after this one, the newest first.
func (p *goesPage) next(m *Model) {
	i := slices.IndexFunc(m.goSets, func(x protocol.GoSet) bool { return x.ID == p.set })
	if n := len(m.goSets); n > 1 {
		p.show(m, m.goSets[(max(i, 0)-1+n)%n].ID)
	}
}

func (p *goesPage) move(m *Model, by int) {
	if x := m.goSet(p.set); x != nil {
		if to := max(min(p.sel+by, len(x.Goes)-1), 0); to != p.sel {
			p.sel, p.scroll = to, 0
		}
	}
}

func (p *goesPage) scrollBy(by int) { p.scroll = max(min(p.scroll+by, p.end), 0) }

func (p *goesPage) Name() string                  { return "goes" }
func (p *goesPage) Dims() bool                    { return false }
func (p *goesPage) Rect(m *Model, w, h Rect) Rect { return (&changesFloat{}).Rect(m, w, h) }
func (p *goesPage) Closed(*Model)                 {}
func (p *goesPage) Wheel(_ *Model, delta int)     { p.scrollBy(delta) }

// snapshotTabs is the goes whose screens are on the cards.
func (p *goesPage) snapshotTabs(m *Model) (out []string) {
	x := m.goSet(p.set)
	if x == nil {
		return nil
	}
	for _, g := range x.Goes {
		if t, ok := m.goTab(g); ok && goShowsScreen(g, t) {
			out = append(out, t.ID)
		}
	}
	return out
}

// goShowsScreen reports whether g's card shows the session's screen, rather
// than what it said once it had finished. One that asks something in its reply
// has finished.
func goShowsScreen(g protocol.Go, t protocol.TabInfo) bool {
	return t.State == "working" || t.State == "needs_you" && !t.InChat || g.Reply == "" && len(g.Picture) == 0
}

func (p *goesPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"j": "down", "k": "up", "h": "left", "l": "right"}[key]; ok {
			key = arrow
		}
	}
	switch key {
	case "esc", "q":
		return true, m.CloseFloat()
	case "left":
		p.move(m, -1)
	case "right":
		p.move(m, 1)
	case "up":
		p.scrollBy(-1)
	case "down":
		p.scrollBy(1)
	case "pgup":
		p.scrollBy(-10)
	case "pgdown":
		p.scrollBy(10)
	case "1", "2", "3", "4":
		p.move(m, int(key[0]-'1')-p.sel)
	case "enter":
		return true, p.open(m, p.sel)
	case "s":
		return true, p.shell(m, p.sel)
	case "p":
		p.pick(m, p.sel)
	case "x":
		p.askClose(m)
	case "r":
		p.look(m)
	case "tab":
		p.next(m)
	default:
		return false, nil
	}
	return true, nil
}

func (p *goesPage) Hints(m *Model) []Hint {
	var out []Hint
	if x := m.goSet(p.set); x != nil {
		pick := "pick it"
		if x.Picked == p.sel+1 {
			pick = "unpick it"
		}
		out = append(out, Hint{Key: "p", Label: pick, Press: "p"})
		if p.sel < len(x.Goes) {
			if _, ok := m.goTab(x.Goes[p.sel]); ok {
				out = append(out, Hint{Key: "⏎", Label: "open", Press: "enter"})
			}
			if !x.Goes[p.sel].Gone {
				out = append(out, Hint{Key: "s", Label: "shell", Press: "s"})
			}
		}
		if n := len(m.goOthers(x)); n > 0 {
			out = append(out, Hint{Key: "x", Label: "close the other " + strconv.Itoa(n), Press: "x"})
		}
		out = append(out, Hint{Key: "←→", Label: "move"}, Hint{Key: "↑↓", Label: "scroll"}, Hint{Key: "r", Label: "look again", Press: "r"})
	}
	if len(m.goSets) > 1 {
		out = append(out, Hint{Key: "⇥", Label: "next job", Press: "tab"})
	}
	return append(out, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// spotAt is what's under x, y: a button before the card it's on.
func (p *goesPage) spotAt(x, y int) *goesSpot {
	for i := range p.spots {
		if s := &p.spots[i]; x >= s.X && x < s.X+s.W && y >= s.Y && y < s.Y+s.H {
			return s
		}
	}
	return nil
}

func (p *goesPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(p, e.X, e.Y) {
		return m.CloseFloat()
	}
	s := p.spotAt(e.X, e.Y)
	if s == nil {
		return nil
	}
	switch s.do {
	case "pick":
		p.pick(m, s.n)
	case "open":
		return p.open(m, s.n)
	case "shell":
		return p.shell(m, s.n)
	case "close":
		p.askClose(m)
	case "select":
		p.move(m, s.n-p.sel)
	}
	return nil
}

func (p *goesPage) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(p, x, y)
	}
	if s := p.spotAt(x, y); s != nil {
		return hoverSpot{Rect: s.Rect, frame: s.do == "select" && s.H > 1}
	}
	return hoverSpot{}
}

func (p *goesPage) View(m *Model, w, h int) string {
	p.spots, p.drawn, p.whole = nil, map[int]string{}, map[int]bool{}
	inner, room := max(w-2, 1), max(h-2, 1)
	muted, text := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text)
	frame := func(body []string) string {
		return m.frameBox("Session › Goes at a job", pageCloseAt(w), w, h, m.spin(strings.Join(body, "\n")), true)
	}
	x := m.goSet(p.set)
	if x == nil {
		return frame([]string{" " + muted.Render("These goes have been forgotten, as every session was closed over a week ago.")})
	}
	p.sel = max(min(p.sel, len(x.Goes)-1), 0)
	name := " " + cleanWhole(x.Name)
	job := strings.Join(strings.Fields(cleanWhole(x.Job)), " ")
	body := []string{fitStyled(text.Bold(true).Render(name)+muted.Render(" · "+job), inner, lipgloss.NewStyle())}

	n := len(x.Goes)
	shown, cols := []int{p.sel}, 1
	if inner/n >= goCardLeast {
		shown, cols = nil, n
		for i := range n {
			shown = append(shown, i)
		}
	} else {
		body = append(body, p.names(m, x, inner))
	}
	foot := p.foot(m, x, inner, room-1)
	cardH := max(room-len(body)-len(foot), 5)
	top := 1 + len(body)
	var row []string
	for c, i := range shown {
		// What doesn't divide goes to the first ones.
		cardW := inner / cols
		if c < inner%cols {
			cardW++
		}
		at := 1
		for _, one := range row {
			at += lipgloss.Width(one)
		}
		row = append(row, p.card(m, x, i, at, top, cardW, cardH))
	}
	body = append(body, strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, row...), "\n")...)
	return frame(append(body, foot...))
}

// names is every go on one line, for when only one card shows.
func (p *goesPage) names(m *Model, x *protocol.GoSet, inner int) string {
	line, at := " ", 1
	each := max((inner-1)/len(x.Goes)-3, 3)
	for i, g := range x.Goes {
		words := strconv.Itoa(i+1) + " " + cleanWhole(g.Way)
		if x.Picked == i+1 {
			words = "✓ " + words
		}
		chip := m.chip(ansi.Truncate(words, each, "…"), i == p.sel)
		p.spots = append(p.spots, goesSpot{Rect{X: 1 + at, Y: 2, W: lipgloss.Width(chip), H: 1}, "select", i})
		line += chip + " "
		at += lipgloss.Width(chip) + 1
	}
	return line
}

// foot is the line under the cards: what picking leads to. y is its line in
// the page.
func (p *goesPage) foot(m *Model, x *protocol.GoSet, inner, y int) []string {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	if n := len(m.goOthers(x)); n > 0 {
		b := m.button("Close the other "+strconv.Itoa(n), "x", m.theme.Text, m.theme.Button, false)
		p.spots = append(p.spots, goesSpot{Rect{X: 2, Y: y + 1, W: lipgloss.Width(b), H: 1}, "close", 0})
		return []string{fitStyled(" "+b+muted.Render("  their branches and folders are kept"), inner, lipgloss.NewStyle())}
	}
	says := "Pick the one to keep. Nothing is merged."
	if x.Picked > 0 {
		says = "Picked: " + cleanWhole(x.Goes[x.Picked-1].Branch) + ". Nothing has been merged."
	}
	return []string{" " + muted.Render(ansi.Truncate(says, max(inner-1, 1), "…"))}
}

// goSize is how much g has changed, in words.
func goSize(g protocol.Go) string {
	switch {
	case !g.Looked:
		return "looking at git…"
	case g.Gone:
		return "its folder has been taken away"
	case !g.Known:
		return "git didn't answer"
	case g.Files == 0 && g.New == 0:
		return "nothing changed yet"
	}
	var parts []string
	if g.Files > 0 {
		parts = append(parts, "+"+strconv.Itoa(g.Add)+" -"+strconv.Itoa(g.Del)+" in "+plural(g.Files, "file"))
	}
	if g.New > 0 {
		parts = append(parts, plural(g.New, "file")+" not in git yet")
	}
	if g.Commits > 0 {
		parts = append(parts, plural(g.Commits, "commit"))
	}
	return strings.Join(parts, " · ")
}

// goTests is what's known of t's tests, with no mark for nothing.
func goTests(t protocol.TabInfo) (mark, says string) {
	switch {
	case t.Tests != "":
		return "✗", cleanWhole(t.Tests)
	case t.Stage == "passed":
		return "✓", "tests passed"
	}
	return "", "no test result"
}

// card is go i of x, w by h at x0, y0 of the page.
func (p *goesPage) card(m *Model, x *protocol.GoSet, i, x0, y0, w, h int) string {
	g, selected := x.Goes[i], i == p.sel
	inner, plain := max(w-4, 1), lipgloss.NewStyle()
	muted, text := plain.Foreground(m.theme.Muted), plain.Foreground(m.theme.Text)
	t, open := m.goTab(g)
	var head []string
	add := func(s string) { head = append(head, " "+s) }

	// Every card has as many lines up here, so what they came to lines up.
	most := 1
	for _, one := range x.Goes {
		most = max(most, len(wrapTo(cleanWhole(one.Way), inner, 2)))
	}
	way := wrapTo(cleanWhole(g.Way), inner, 2)
	for j := range most {
		line := ""
		if j < len(way) {
			line = way[j]
		}
		add(text.Bold(true).Render(line))
	}
	if open {
		add(stateLine(m.theme, sessionFacts{Tab: t, Now: m.now()}).fit(inner).render())
	} else {
		add(muted.Render(ansi.Truncate("closed · its branch is kept", inner, "…")))
	}
	add(muted.Render(ansi.Truncate(goSize(g), inner, "…")))
	if mark, says := goTests(t); mark == "" {
		add(muted.Render(ansi.Truncate(says, inner, "…")))
	} else {
		colour := m.theme.Done
		if mark == "✗" {
			colour = m.theme.Red
		}
		add(plain.Foreground(colour).Render(mark) + muted.Render(" "+ansi.Truncate(says, max(inner-2, 1), "…")))
	}
	add(muted.Render(ansi.Truncate(cleanWhole(g.Branch), inner, "…")))
	// All of the command, as it's what the shell will have typed in it.
	runs := func(g protocol.Go) []string {
		if goRun(g) == "" {
			return nil
		}
		return strings.Split(ansi.Hardwrap("to run it: "+goRun(g), inner, true), "\n")
	}
	most = 0
	for _, one := range x.Goes {
		most = max(most, len(runs(one)))
	}
	run := runs(g)
	p.drawn[i], p.whole[i] = goRun(g), len(head)+len(run)+2 <= h // with the frame
	for j := range most {
		line := ""
		if j < len(run) {
			line = run[j]
		}
		add(text.Render(line))
	}
	head = append(head, "")
	fits := len(head)+3 <= h // with the frame and the buttons

	room := max(h-2-len(head)-1, 0) // the buttons are the last line
	var lines []string
	if open && goShowsScreen(g, t) {
		lines = m.snaps.lines[t.ID]
		lines = slices.Clone(lines[max(len(lines)-room, 0):])
		for j := range lines {
			lines[j] = " " + muted.Render(cut(lines[j], inner))
		}
	} else {
		for _, l := range g.Picture {
			lines = append(lines, " "+text.Render(ansi.Truncate(goes.Plain(l), inner, "…")))
		}
		if len(lines) > 0 && g.Reply != "" {
			lines = append(lines, "")
		}
		for _, para := range strings.Split(g.Reply, "\n") {
			for _, l := range strings.Split(ansi.Wrap(goes.Plain(para), inner, ""), "\n") {
				lines = append(lines, " "+muted.Render(l))
			}
		}
		if len(lines) > room && !selected {
			lines = lines[:room]
		}
	}
	if selected {
		p.end = max(len(lines)-room, 0)
		p.scroll = max(min(p.scroll, p.end), 0)
		lines = lines[p.scroll:min(p.scroll+room, len(lines))]
	}
	for len(lines) < room {
		lines = append(lines, "")
	}

	pick, on := "Pick", x.Picked == i+1
	if on {
		pick = "✓ Picked"
	}
	buttons, at := " ", 1
	for _, b := range []struct{ words, do string }{{pick, "pick"}, {"Open", "open"}, {"Shell", "shell"}} {
		if b.do == "open" && !open || b.do == "shell" && g.Gone {
			continue
		}
		drawn := m.chip(b.words, b.do == "pick" && on)
		if fits { // else they're cut off
			p.spots = append(p.spots, goesSpot{Rect{X: x0 + 1 + at, Y: y0 + h - 2, W: lipgloss.Width(drawn), H: 1}, b.do, i})
		}
		buttons += drawn + " "
		at += lipgloss.Width(drawn) + 1
	}
	p.spots = append(p.spots, goesSpot{Rect{X: x0, Y: y0, W: w, H: h}, "select", i})
	body := append(append(head, lines...), buttons)
	return m.frameBox(strconv.Itoa(i+1), "", w, h, strings.Join(body, "\n"), selected)
}
