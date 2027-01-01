package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A story is a session in one of the README's GIFs: it acts out a few lines of
// work, and goes on when it's told to or answered. InOut sees what it would see
// of a real Claude: the same hooks, the same tools and the same keys.
var stories = map[string]func(f *fake, goOn <-chan struct{}, keys <-chan byte){
	"photos":  photos,
	"login":   login,
	"search":  search,
	"planner": planner,
	"frost":   frost,
}

// crlf ends lines as a terminal in raw mode needs.
type crlf struct{ w io.Writer }

func (c crlf) Write(p []byte) (int, error) {
	_, err := io.WriteString(c.w, strings.ReplaceAll(string(p), "\n", "\r\n"))
	return len(p), err
}

// story plays the story named by sc.Tool. It never returns to listen, so it
// takes its own "go".
func (f *fake) story(sc scenario) {
	if _, err := term.MakeRaw(os.Stdin.Fd()); err == nil {
		f.out = crlf{f.out}
	}
	goOn, keys := make(chan struct{}, 1), make(chan byte, 16)
	f.goOn = goOn
	go func() {
		in := bufio.NewReader(os.Stdin)
		for {
			b, err := in.ReadByte()
			if err != nil {
				return
			}
			select {
			case keys <- b:
			default:
			}
		}
	}()
	f.say("> " + sc.Prompt)
	f.say("")
	f.fire(f.s.promptSubmit(sc.Prompt))
	play := stories[sc.Tool]
	if play == nil {
		f.say("(seed-demo: no story called " + sc.Tool + ")")
		return
	}
	go play(f, goOn, keys)
}

// does is a tool call that has finished, with what it gave.
func (f *fake) does(tool string, gave ...string) {
	f.fire(f.s.preTool(tool))
	f.say("● " + toolCall(tool))
	f.fire(f.s.postTool(tool))
	for i, l := range gave {
		if i == 0 {
			l = "⎿ " + l
		} else {
			l = "  " + l
		}
		f.say("  " + l)
	}
	f.say("")
}

// starts is a tool call that goes on running.
func (f *fake) starts(tool string) {
	f.fire(f.s.preTool(tool))
	f.say("● " + toolCall(tool))
}

// photos gets to the end of a long job when it's told to, and then needs a
// permission.
func photos(f *fake, goOn <-chan struct{}, _ <-chan byte) {
	f.say("● I'll make a small copy of every photo, so that the list of recipes")
	f.say("  opens quickly.")
	f.say("")
	f.does("Write scripts/resize.ts", "Wrote 48 lines")
	const resize, all = "Bash npm run resize", 2400
	f.starts(resize)
	count := func(n int) { fmt.Fprintf(f.out, "\r  ⎿ Resized %d of %d photos", n, all) }
	from := all * 3 / 4
	count(from)
	<-goOn
	for n := from; n <= all; n += 12 {
		count(n)
		time.Sleep(100 * time.Millisecond)
	}
	f.fire(f.s.postTool(resize))
	f.say("")
	f.say("")
	f.say("● Every photo has a small copy. They need to go up to the site.")
	f.say("")
	f.starts("Bash npm run upload")
	f.asks("npm run upload")
}

// asks is a permission prompt for command.
func (f *fake) asks(command string) {
	f.fire(f.s.notify("Claude needs your permission to run " + command))
	f.say("")
	f.say("  Run this command?")
	f.say("    " + command)
	f.say("")
	f.say("  ❯ 1. Yes")
	f.say("    2. No, and tell Claude what to do differently")
}

// frost has finished.
func frost(f *fake, _ <-chan struct{}, _ <-chan byte) {
	f.does("Read src/forecast.ts", "97 lines")
	f.does("Edit src/warnings.ts", "Added 21 lines")
	f.does("Bash npm test", "18 passed")
	f.say("● You now get a message at six in the evening when a frost is coming,")
	f.say("  with the plants to cover.")
	f.fire(f.s.stop())
}

// login needs a permission, and goes on once it has it.
func login(f *fake, goOn <-chan struct{}, keys <-chan byte) {
	f.say("● To keep people signed in for a week I need somewhere to keep their")
	f.say("  sessions. I'll add a table for it.")
	f.say("")
	f.does("Write migrations/007_sessions.sql", "Wrote 9 lines")
	const migrate = "Bash npm run migrate"
	f.starts(migrate)
	<-goOn
	f.asks("npm run migrate")
	for k := range keys {
		if k == '1' {
			break
		}
	}
	f.fire(f.s.postTool(migrate))
	f.say("")
	time.Sleep(300 * time.Millisecond)
	f.say("  ⎿ Ran 1 migration")
	f.say("")
	time.Sleep(700 * time.Millisecond)
	f.say("● The table is there. Now the login page can use it.")
	f.say("")
	f.starts("Edit src/login.ts")
	time.Sleep(600 * time.Millisecond)
	f.say("  ⎿ Added 12 lines, removed 3 lines")
}

// search puts a decision to the user, and goes on with the answer.
func search(f *fake, goOn <-chan struct{}, _ <-chan byte) {
	answers := f.watch()
	f.does("Read src/search.ts", "212 lines")
	f.say("● Search finds the right recipes. It doesn't put them in a useful")
	f.say("  order yet.")
	f.say("")
	f.starts("Edit src/search.ts")
	// The decisions plugin wants to know what a session is on before it asks.
	if _, err := f.tool1("decisions_session", map[string]any{"title": "Search by ingredient",
		"summary": "Finds recipes by what's in the fridge."}); err != nil {
		f.say("(seed-demo: " + err.Error() + ")")
	}
	<-goOn
	if _, err := f.tool1("decisions_add", question); err != nil {
		f.say("(seed-demo: " + err.Error() + ")")
		return
	}
	f.say("  ⎿ Added 6 lines")
	f.say("")
	f.say("● How should the recipes be ordered? I've put the question in the")
	f.say("  decisions pane.")
	f.say("")
	f.fire(f.s.stop())
	a, ok := <-answers
	if !ok {
		f.say("(seed-demo: the watch ended)")
		return
	}
	if err := f.take(a); err != nil {
		f.say("(seed-demo: " + err.Error() + ")")
		return
	}
	got, err := f.tool1("decisions_get", map[string]any{"id": "d1"})
	if err != nil {
		f.say("(seed-demo: " + err.Error() + ")")
		return
	}
	// Said only if it's what was answered.
	if !strings.Contains(got, "Fewest things to buy first") {
		f.say("(seed-demo: not the answer expected: " + got + ")")
		return
	}
	f.say("> You answered: Fewest things to buy first")
	f.say("")
	time.Sleep(500 * time.Millisecond)
	f.say("● Good, then the omelette comes before the lasagne.")
	f.say("")
	f.starts("Edit src/search.ts")
	time.Sleep(600 * time.Millisecond)
	f.say("      21 - return recipes.filter(r => r.has(item))")
	f.say("      21 + return byFewestToBuy(recipes, fridge)")
}

var question = map[string]any{
	"kind": "choice", "group": "Search by ingredient", "impact": "changes-outcome", "waiting": "blocked", "blocks": "The order of the results",
	"title": "Which recipes should come first in a search", "short": "Order of results",
	"scenario":  "Someone has eggs and spinach. An omelette needs nothing else, and a lasagne needs six more things.",
	"checked":   "Read src/search.ts: recipes come back in the order they were added.",
	"ifNothing": "The newest recipe comes first, even when it needs the most shopping.",
	"options": []map[string]any{
		{"label": "Fewest things to buy first", "changes": "I sort by what's missing, so the omelette is first.", "pros": []string{"You can cook it now"}},
		{"label": "Highest rated first", "changes": "I sort by stars, so the lasagne is first.", "pros": []string{"The best recipes are at the top"}, "notChosen": "It may need a trip to the shop"},
	},
	"recommendation": map[string]any{"option": 1, "reason": "People search by ingredient to use up what they have."},
}

// planner only works, and never ends.
func planner(f *fake, _ <-chan struct{}, _ <-chan byte) {
	f.does("Read src/planner.ts", "164 lines")
	f.say("● A week's plan can use up what's left from the day before.")
	f.say("")
	f.starts("Edit src/planner.ts")
}

// tool1 calls one inout mcp tool and gives its text.
func (f *fake) tool1(name string, args map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	cmd := exec.Command(f.inout, "mcp")
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "seed-demo", Version: "0"}, nil).Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return "", fmt.Errorf("can't start inout mcp: %w", err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text += tc.Text
		}
	}
	if res.IsError {
		return "", fmt.Errorf("%s: %s", name, text)
	}
	return text, nil
}

// card puts a card on the project's board, and gives its id.
func (f *fake) card(title, column string) (string, error) {
	got, err := f.tool1("board_add", map[string]any{"title": title, "column": column})
	if err != nil {
		return "", err
	}
	var c struct{ ID string }
	if err := json.Unmarshal([]byte(got), &c); err != nil {
		return "", fmt.Errorf("board_add gave %q: %w", got, err)
	}
	return c.ID, nil
}

// delivery is a line of `inout deliveries watch`.
type delivery struct {
	ID     string `json:"id"`
	Plugin string `json:"plugin"`
	Text   string `json:"text"`
}

// watch is what's handed to this session, as InOut's mod in a real Claude
// watches for it.
func (f *fake) watch() <-chan delivery {
	out := make(chan delivery)
	cmd := exec.Command(f.inout, "deliveries", "watch", "--session", f.s.Session, "--claims")
	r, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		f.say("(seed-demo: can't watch for answers: " + err.Error() + ")")
		close(out)
		return out
	}
	go func() {
		defer close(out)
		lines := bufio.NewScanner(r)
		for lines.Scan() {
			var d delivery
			if json.Unmarshal(lines.Bytes(), &d) == nil && d.ID != "" {
				out <- d
			}
		}
		cmd.Wait()
	}()
	return out
}

// take claims d, gives it to the session as a prompt and says it went.
func (f *fake) take(d delivery) error {
	const token = "seed-demo"
	if out, err := exec.Command(f.inout, "deliveries", "claim", "--session", f.s.Session, "--plugin", d.Plugin, "--token", token, d.ID).CombinedOutput(); err != nil {
		return fmt.Errorf("claiming an answer: %w: %s", err, out)
	}
	f.fire(f.s.promptSubmit(d.Text))
	if out, err := exec.Command(f.inout, "deliveries", "ack", "--plugin", d.Plugin, "--token", token, "--went", d.ID).CombinedOutput(); err != nil {
		return fmt.Errorf("saying an answer went: %w: %s", err, out)
	}
	return nil
}
