package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
)

// kitchen is the web page's example: a main agent that's been open all day,
// with what it has already had done. The sessions in its scene are ones it
// starts itself.
var kitchen = demo{
	projects: []demoProject{
		{Name: "Recipe app", For: "Recipes you can cook with what you have.", Shape: "planned", Cwd: "repos/recipe-app", Main: "demo:story:day:22\nthe weekly planner is good, merge it",
			Sessions: []demoSession{{Title: "Weekly planner", Cwd: "repos/recipe-app-planner", Scenario: "demo:done::19\nplan a week of dinners"}}},
		{Name: "Garden notes", For: "What to do in the garden, and when.", Shape: "single", Cwd: "repos/garden-notes", Main: "demo:working:Edit src/warnings.ts:26\nwarn me the evening before a frost"},
	},
	repos:     []string{"recipe-app", "garden-notes"},
	worktrees: []demoTree{{"recipe-app", "search"}, {"recipe-app", "photos"}, {"recipe-app", "login"}, {"recipe-app", "planner"}},
}

// week is the web page's example of several projects at once: one going, one to
// come back to, whose sessions have told each other things, and a new one.
var week = demo{
	projects: []demoProject{
		{Name: "Recipe app", For: "Recipes you can cook with what you have.", Shape: "planned", Cwd: "repos/recipe-app", Main: "demo:story:going:31\nlet people find a recipe by what's in the fridge",
			Sessions: []demoSession{{Title: "Search by fridge", Cwd: "repos/recipe-app-search", Scenario: "demo:working:Edit src/search.ts:22"},
				{Title: "Faster photos", Cwd: "repos/recipe-app-photos", Scenario: "demo:done::18"}}},
		{Name: gardenNotes, For: "What to do in the garden, and when.", Shape: "planned", Cwd: "repos/garden-notes", Main: "demo:story:where:34\nwarn me the evening before a frost",
			Sessions: []demoSession{{Key: "1A1", Title: "Frost warnings", Cwd: "repos/garden-notes-frost", Scenario: "demo:working:Bash npm test:27"},
				{Key: "1B1", Title: "Watering times", Cwd: "repos/garden-notes-watering", Scenario: "demo:working:Edit src/watering.ts:21"}}},
		{Name: "Book club", For: "A page for the book club's dates and votes.", Shape: "single", Cwd: "repos/book-club", Main: "demo:done::12\nlet members vote for the next book"},
	},
	posts: []demoPost{
		{"1A1", "decision", "A frost warning goes out at 6 in the evening, from the forecast for the garden's postcode.", []string{"1B"},
			"You'll be warned about a frost at 6 in the evening, in time to cover things up.", ""},
		{"1B1", "question", "Do you keep the forecast, or ask for it each time?", []string{"1A"}, "", ""},
		{"1A1", "note", "It's kept for an hour. Read it with forecast() in src/weather.ts.", []string{"1B"}, "", "p2"},
		{"1B1", "contract", "nextWatering(bed) gives the day, or nothing when rain is due.", []string{"1A"},
			"Watering reminders skip the days when rain is due.", ""},
	},
	postsIn:   gardenNotes,
	repos:     []string{"recipe-app", "garden-notes", "book-club"},
	worktrees: []demoTree{{"recipe-app", "search"}, {"recipe-app", "photos"}, {"garden-notes", "frost"}, {"garden-notes", "watering"}},
}

const gardenNotes = "Garden notes"

// going is a main agent in the middle of a job.
func going(f *fake, _ <-chan struct{}, keys <-chan byte) {
	c := &chat{f: f, said: []string{"> let people find a recipe by what's in the fridge, and make the photos load faster", "●t inout - start_session(Search by fridge)", "●t inout - start_session(Faster photos)", "● Photos are done: the list opens right away. Search is still going, and I'm reading how it sorts."}}
	c.draw()
	c.board([2]string{"Faster photos", "done"}, [2]string{"Search by fridge", "doing"}, [2]string{"Stay signed in", "todo"})
	f.starts("Read src/search.ts")
	c.asked(keys)
}

// where is a main agent the user comes back to and asks where things are.
func where(f *fake, _ <-chan struct{}, keys <-chan byte) {
	c := &chat{f: f, said: []string{"> warn me the evening before a frost, and when to water", "●t inout - start_session(Frost warnings)", "●t inout - start_session(Watering times)", "● Both are working. You can leave this with me."}}
	c.draw()
	c.board([2]string{"Pick a forecast", "done"}, [2]string{"Frost warnings", "doing"}, [2]string{"Watering times", "doing"}, [2]string{"Photos of each bed", "todo"})
	f.fire(f.s.stop())
	c.asked(keys)
	c.say("● Frost warnings work, and the last tests are running. You'll get one at 6 in the evening.")
	time.Sleep(700 * time.Millisecond)
	c.say("● Watering times is about halfway. It skips the days when rain is due, using the forecast that Frost warnings already fetches.")
	time.Sleep(700 * time.Millisecond)
	c.say("● Nothing is waiting for you.")
	f.fire(f.s.stop())
	c.asked(keys)
}

func init() {
	stories["where"], stories["going"] = where, going
	stories["day"] = day
	stories["day-search"] = worker("Read src/search.ts", "Edit src/search.ts", "Bash npm test")
	stories["day-photos"] = worker("Read src/photos.ts", "Write scripts/resize.ts", "Bash npm run resize")
	stories["day-login"] = worker("Read src/login.ts", "Write migrations/007_sessions.sql", "Edit src/login.ts")
}

// worker does the first tool, then runs the next ones until it's told to
// finish.
func worker(first, next, last string) func(*fake, <-chan struct{}, <-chan byte) {
	return func(f *fake, goOn <-chan struct{}, _ <-chan byte) {
		f.does(first, "212 lines")
		f.starts(next)
		<-goOn
		f.fire(f.s.postTool(next))
		f.does(last, "Done")
		f.say("● Done, and the tests pass.")
		f.fire(f.s.stop())
	}
}

// The colours Claude Code's own parts of the screen are drawn in. They're ones
// of InOut's Dark theme, so that the page can show them in every other theme.
const (
	plain  = "\x1b[0m"
	muted  = "\x1b[38;2;150;155;178m"
	green  = "\x1b[38;2;158;206;106m"
	bold   = "\x1b[1m"
	behind = "\x1b[48;2;47;51;73m"
)

// chat is a conversation with its box for typing under it, drawn whole again
// each time something is said, as Claude Code draws itself.
type chat struct {
	f     *fake
	said  []string // by paragraph, each with its first two characters hanging
	typed string
	w, h  int
}

func (c *chat) draw() {
	w, h, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return
	}
	c.w, c.h = w, h
	var lines []string
	for _, p := range c.said {
		lines = append(lines, c.wrap(p)...)
		if !strings.HasPrefix(p, "●t ") {
			lines = append(lines, "")
		}
	}
	rule := muted + strings.Repeat("─", w) + plain
	box := []string{rule, "❯ " + c.typed + "\x1b[7m \x1b[0m", rule}
	room := h - len(box)
	if len(lines) > room {
		lines = lines[len(lines)-room:]
	}
	var b strings.Builder
	b.WriteString("\x1b[?25l\x1b[H")
	for _, l := range append(lines, box...) {
		b.WriteString(l + "\x1b[K\r\n")
	}
	s := strings.TrimSuffix(b.String(), "\r\n") + "\x1b[J"
	os.Stdout.WriteString(s)
}

// wrap breaks a paragraph into lines. The user's own are on a band, and a tool's
// dot is green.
func (c *chat) wrap(p string) []string {
	mark, text, _ := strings.Cut(p, " ")
	tool, yours := mark == "●t", mark == ">"
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if len([]rune(line))+1+len([]rune(word)) > c.w-3 && line != "" {
			lines, line = append(lines, line), ""
		}
		line = strings.TrimSpace(line + " " + word)
	}
	lines = append(lines, line)
	for i, l := range lines {
		lead := "  "
		if i == 0 {
			lead = map[bool]string{true: "❯ ", false: "● "}[yours]
			if tool {
				lead = green + "● " + plain
			}
		}
		if yours {
			lines[i] = behind + lead + l + strings.Repeat(" ", max(0, c.w-2-len([]rune(l)))) + plain
			continue
		}
		if tool {
			l = bold + l + plain
		}
		lines[i] = lead + l
	}
	return lines
}

// board puts cards on the project's board, each a title and a column, as a main
// agent does for the work it hands out. It gives their ids by title.
func (c *chat) board(cards ...[2]string) map[string]string {
	ids := map[string]string{}
	for _, card := range cards {
		id, err := c.f.card(card[0], card[1])
		if err != nil {
			c.say("● (seed-demo: " + err.Error() + ")")
			return ids
		}
		ids[card[0]] = id
	}
	return ids
}

func (c *chat) say(p string) {
	c.said = append(c.said, p)
	c.draw()
}

// asked is the next thing the user types and sends.
func (c *chat) asked(keys <-chan byte) string {
	for {
		select {
		case k := <-keys:
			switch {
			case k == '\r':
				text := c.typed
				c.typed = ""
				c.said = append(c.said, "> "+text)
				c.f.fire(c.f.s.promptSubmit(text))
				c.draw()
				time.Sleep(900 * time.Millisecond)
				return text
			case k >= ' ' && k < 127:
				c.typed += string(k)
			}
			c.draw()
		case <-time.After(200 * time.Millisecond):
			if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil && (w != c.w || h != c.h) {
				c.draw()
			}
		}
	}
}

// day is the main agent: asked for three things, it starts a session for each,
// says how they're going, asks the one question that's the user's, and has it
// all finished. It pushes only once it's told to.
func day(f *fake, _ <-chan struct{}, keys <-chan byte) {
	c := &chat{f: f, said: []string{"> the weekly planner is good, merge it", "● Merged into main. What's next?"}}
	c.draw()
	f.fire(f.s.stop())
	answers := f.watch()
	if _, err := f.tool1("decisions_session", map[string]any{"title": "Recipe app", "summary": "Finds recipes, and keeps them quick to open."}); err != nil {
		c.say("● (seed-demo: " + err.Error() + ")")
	}
	c.board([2]string{"Weekly planner", "done"}, [2]string{"Share a recipe", "todo"})
	cards := map[string]string{}
	repos := filepath.Dir(f.s.Cwd)
	tabs := map[string]string{}
	start := func(title, story, branch, ask string) {
		f.fire(f.s.preTool("start_session"))
		var tab string
		err := call("start-session", f.s.Tab, map[string]string{"role": "builder", "title": title,
			"prompt": "demo:story:" + story + ":14\n" + ask, "cwd": filepath.Join(repos, "recipe-app-"+branch)}, &tab)
		if err == nil {
			err = callFrom(tab, "update-tab", map[string]any{"name": title}, nil)
		}
		if err != nil {
			c.say("● (seed-demo: " + err.Error() + ")")
			return
		}
		tabs[title] = tab
		maps.Copy(cards, c.board([2]string{title, "doing"}))
		f.fire(f.s.postTool("start_session"))
		c.say("●t inout - start_session(" + title + ")")
	}
	finish := func(title string) {
		writeCommand(tabs[title], "go", "")
		if _, err := f.tool1("board_update", map[string]any{"id": cards[title], "column": "done"}); err != nil {
			c.say("● (seed-demo: " + err.Error() + ")")
		}
	}

	c.asked(keys)
	c.say("● That's two jobs that don't touch each other. I'd give each its own session and its own copy of the repo, and run them side by side. Shall I?")
	f.fire(f.s.stop())

	c.asked(keys)
	start("Search by fridge", "day-search", "search", "let people find a recipe by what's in the fridge")
	start("Faster photos", "day-photos", "photos", "make the photos load faster")
	c.said = append(c.said, "● Both are working. I'll ask when something is yours to decide.")
	c.draw()
	f.fire(f.s.stop())

	c.asked(keys)
	start("Stay signed in", "day-login", "login", "keep people signed in for a week")
	c.say("● That one's going too. It doesn't touch the other two.")
	f.fire(f.s.stop())
	finish("Faster photos")

	c.asked(keys)
	c.say("● Photos are done: the list opens right away. Sign-in is halfway.")
	time.Sleep(600 * time.Millisecond)
	if _, err := f.tool1("decisions_add", question); err != nil {
		c.say("● (seed-demo: " + err.Error() + ")")
		return
	}
	c.say("● Search works, and there's one thing to decide. It's below.")
	f.fire(f.s.stop())
	if err := f.take(<-answers); err != nil {
		c.say("● (seed-demo: " + err.Error() + ")")
		return
	}
	got, err := f.tool1("decisions_get", map[string]any{"id": "d1"})
	if err != nil {
		c.say("● (seed-demo: " + err.Error() + ")")
		return
	}
	first, then := "", ""
	// What was answered is after the options.
	if i := strings.LastIndex(got, `"answer"`); i >= 0 {
		switch said := strings.Join(strings.Fields(got[i:]), ""); {
		case strings.Contains(said, `"option":1`):
			first, then = "Fewest things to buy first", "the omelette comes up first"
		case strings.Contains(said, `"option":2`):
			first, then = "Highest rated first", "the lasagne comes up first"
		}
	}
	if first == "" {
		c.say("● (seed-demo: no answer in " + got + ")")
		return
	}
	c.say("> You answered: " + first)
	c.say("● Told Search by fridge: " + then + ".")
	finish("Search by fridge")
	time.Sleep(1200 * time.Millisecond)
	finish("Stay signed in")
	time.Sleep(1800 * time.Millisecond)
	f.fire(f.s.preTool("Bash npm test"))
	c.say("●t Bash(npm test)")
	time.Sleep(1200 * time.Millisecond)
	f.fire(f.s.postTool("Bash npm test"))
	c.say("● All three are done and merged into main. I tried them together and the tests pass. Shall I push it?")
	f.fire(f.s.stop())

	c.asked(keys)
	f.fire(f.s.preTool("Bash git push"))
	c.say("●t Bash(git push)")
	time.Sleep(900 * time.Millisecond)
	f.fire(f.s.postTool("Bash git push"))
	c.say("● Pushed. What's next?")
	f.fire(f.s.stop())
}

func types(from float64, text string) []step {
	var out []step
	for i, r := range text {
		out = append(out, step{At: at(from + float64(i)*.045), Keys: string(r)})
	}
	return append(out, step{At: at(from + float64(len(text))*.045 + .5), Keys: enter})
}

func joined(parts ...[]step) []step {
	var out []step
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// The web page's scene, with each of the question's two answers. Its captions
// name the moments the page needs to find.
func dayScene(answer string) scene {
	// InOut asks why when it isn't the answer Claude suggested, and enter skips it.
	send := []step{{At: at(31.5), Keys: enter, Caption: "sent"}}
	if answer != "1" {
		send = []step{{At: at(31.5), Keys: enter}, {At: at(33), Keys: enter, Caption: "sent"}}
	}
	return scene{Start: "Recipe app", Length: at(55), Steps: joined(
		types(1, "let people find a recipe by what's in the fridge, and make the photos load faster"),
		[]step{{At: at(8), Caption: "plan"}},
		types(9.5, "go ahead"),
		types(16, "also keep people signed in for a week"),
		types(22, "how's everything going?"),
		[]step{{At: at(28.5), Keys: ctrlShiftD}, {At: at(30), Caption: "asked"}, {At: at(30.5), Keys: answer}},
		send,
		types(49, "push it"),
		[]step{{At: at(54), Caption: "end"}},
	)}
}

// settingsScene opens Settings at the keys.
var settingsScene = scene{Start: "Recipe app", Length: at(7), Steps: []step{
	{At: at(.5), Keys: ctrlB}, {At: at(.8), Keys: ","}, {At: at(3), Keys: "prefix"}, {At: at(5), Caption: "end"},
}}

const (
	left, right, down = "\x1b[D", "\x1b[C", "\x1b[B"
)

// sliderScene moves the two sliders of how much a project's sessions decide to
// every stop. The page shows the box from the first mark on.
var sliderScene = scene{Start: "Recipe app", Length: at(14), Steps: []step{
	{At: at(.2), Keys: ctrlAltP}, {At: at(1), Keys: "how much sessions decide"}, {At: at(2.5), Keys: enter},
	{At: at(4), Caption: "start"},
	{At: at(4.5), Keys: left}, {At: at(5.3), Caption: "1"},
	{At: at(5.5), Keys: right}, {At: at(6.3), Caption: "2"},
	{At: at(6.5), Keys: right}, {At: at(7.3), Caption: "3"},
	{At: at(7.5), Keys: right}, {At: at(8.3), Caption: "4"},
	{At: at(8.5), Keys: left}, {At: at(8.8), Keys: left}, {At: at(9.1), Keys: down},
	{At: at(9.6), Keys: left}, {At: at(10.4), Caption: "notification"},
	{At: at(10.6), Keys: right}, {At: at(11.4), Caption: "card"},
	{At: at(11.6), Keys: right}, {At: at(12.4), Caption: "box"},
}}

// projectsScene goes from one project to another, asks its main agent where it
// got to, and opens its forum.
var projectsScene = scene{In: &week, Start: "Recipe app", Length: at(26), Steps: joined([]step{
	{At: at(.1), Caption: "start"},
	{At: at(1.5), Keys: ctrlB}, {At: at(1.8), Keys: "o"}, {At: at(2.3), Caption: "picker"},
	{At: at(4), Keys: down}, {At: at(5), Keys: enter}, {At: at(5.8), Keys: ctrlShiftS}, {At: at(6.6), Caption: "there"}},
	types(8, "where did we get to?"),
	[]step{{At: at(14), Caption: "told"}, {At: at(18), Keys: ctrlB}, {At: at(18.3), Keys: "f"}, {At: at(19.2), Caption: "forum"}, {At: at(25), Caption: "end"}},
)}

var pageScenes = map[string]scene{"projects": projectsScene, "slider": sliderScene, "settings": settingsScene, "fewest": dayScene("1"), "highest": dayScene("2")}

func pageScene(name string) (scene, error) {
	sc, ok := pageScenes[name]
	if !ok {
		return sc, fmt.Errorf("no scene for the page called %q", name)
	}
	return sc, nil
}
