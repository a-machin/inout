package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/AaronMachin/inout/internal/tour"
)

var tourUsage = usage{
	what: "Gives InOut a tour of the change this session made: one to six stops for the user to read beside the code. " +
		"The user asks for one, so don't write one by yourself: it's a turn's worth of tokens. " +
		"InOut looks up each stop's line in its file, puts its number right, and refuses the tour if one isn't there.",
	forms: []string{`inout tour set '{"stops":[{"title":"...","why":"...","check":"...","file":"till.go","line":88,"code":"<that whole line>"}]}'`},
	examples: []string{
		`inout tour set '{"stops":[{"title":"Refunds are rounded once","why":"Each line was rounded, so a long bill was out by pennies.","check":"A bill of three 33p items.","file":"till.go","line":12,"code":"return round(sum)"}]}'`,
	},
}

// tourArgs is what the tour-set op is sent.
type tourArgs struct {
	Stops []tour.Stop `json:"stops"`
	Cwd   string      `json:"cwd"`
}

// Tour is `inout tour`: a session's tour of what it changed. It returns 2 for
// arguments that make no sense, and 1 outside an InOut tab or when a stop is wrong.
func Tour(args []string, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && isHelp(args[0]) {
		return showHelp(stdout, tourUsage)
	}
	if len(args) != 2 || args[0] != "set" {
		return refuse(stderr, "tour", "give set and the stops as JSON, in one pair of quotes", tourUsage)
	}
	var a tourArgs
	if err := json.Unmarshal([]byte(args[1]), &a); err != nil {
		return refuse(stderr, "tour", "the stops aren't JSON: "+err.Error(), tourUsage)
	}
	fail := func(why string) int {
		fmt.Fprintln(stderr, "inout tour: "+why)
		return 1
	}
	tab := env("INOUT_TAB_ID")
	if tab == "" {
		return fail("not running in an InOut tab")
	}
	var err error
	if a.Cwd, err = os.Getwd(); err != nil {
		return fail(err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var answer string
	if err := call(ctx, "tour-set", tab, a, &answer); err != nil {
		return fail(err.Error())
	}
	fmt.Fprintln(stdout, answer)
	return 0
}
