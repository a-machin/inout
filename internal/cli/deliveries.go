package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Exit codes of inout deliveries watch, so the mod running it can tell why
// it ended:
//
//	0  the server closed the connection with no word: InOut is going away,
//	   so reconnect
//	3  "replaced by a newer watcher": another watcher took over this tab,
//	   so don't reconnect
//	4  "not current: ...": this session isn't the one running in the tab,
//	   so retry later
//	1  anything else: a bad call, no InOut tab, can't connect
//
// inout deliveries claim exits 3 when there is nothing to give Claude any more.
//
// The reason is printed on stderr. A mistake in the arguments is 2.
const (
	watchExitReplaced   = 3
	watchExitNotCurrent = 4
	claimExitNone       = 3

	// The texts the server closes a watcher with (internal/server/watch.go).
	watchReplacedText   = "replaced by a newer watcher"
	watchNotCurrentText = "not current: "
)

// watch is client.Watch, swapped by the tests.
var watch = client.Watch

var deliveriesUsage = usage{
	what: "Watches for deliveries to this tab's Claude session, and acknowledges them. Run by the mod in each InOut tab, not by hand.",
	forms: []string{
		"inout deliveries watch --session <id> [--claims]",
		"inout deliveries claim --session <id> --plugin <name> --token <token> <id>",
		"inout deliveries ack --plugin <name> [--token <token>] (--went | --back) <id>",
	},
	examples: []string{
		"inout deliveries watch --session 0f3c1a2e",
		"inout deliveries ack --plugin decisions --went d12",
	},
}

var deliveriesWatchFlags = []flagDoc{
	{"--session", "<id>", "The Claude session running in this tab"},
	{"--claims", "", "Each delivery is claimed before it goes to Claude, so InOut can take it back until then"},
}

var deliveriesClaimFlags = []flagDoc{
	{"--session", "<id>", "The Claude session running in this tab"},
	{"--plugin", "<name>", "The plugin the delivery came from"},
	{"--token", "<token>", "A name for this claim, for its ack; claiming again with it answers the same"},
}

var deliveriesClaimUsage = usage{
	what:     "Asks for a delivery that watch printed, just before giving it to Claude. Prints {\"claimed\":true,\"text\"} with the text to give, and \"changed\":true when Claude had another text under that id last. Exits 3 when it isn't to be given any more, as when it was taken back.",
	forms:    []string{"inout deliveries claim --session <id> --plugin <name> --token <token> <id>"},
	flags:    deliveriesClaimFlags,
	examples: []string{"inout deliveries claim --session 0f3c1a2e --plugin decisions --token 7c1 d12"},
}

var deliveriesWatchUsage = usage{
	what: "Prints one JSON line per delivery, {\"id\",\"plugin\",\"text\"}, as each comes, until the server closes the connection. Only those lines go to stdout; the reason it ended goes to stderr.\n\n" +
		"Exit codes:\n" +
		"  exit 0  the server closed with no word (InOut is going away): reconnect\n" +
		"  exit 3  replaced by a newer watcher: don't reconnect\n" +
		"  exit 4  not current (this session isn't the one in the tab): retry later\n" +
		"  exit 1  anything else (bad call, no InOut tab, can't connect)\n" +
		"  exit 2  a mistake in the arguments",
	forms:    []string{"inout deliveries watch " + synopsis(deliveriesWatchFlags)},
	flags:    deliveriesWatchFlags,
	examples: []string{"inout deliveries watch --session 0f3c1a2e"},
}

var deliveriesAckFlags = []flagDoc{
	{"--plugin", "<name>", "The plugin the delivery came from"},
	{"--token", "<token>", "The claim it was given to Claude under"},
	{"--went", "", "The delivery went to Claude as a prompt"},
	{"--back", "", "The delivery was given up, so hand it back"},
}

var deliveriesAckUsage = usage{
	what:     "Says whether a delivery that watch printed went to Claude as a prompt (--went) or was given up (--back). Give one of the two, and the delivery's id.",
	forms:    []string{"inout deliveries ack --plugin <name> [--token <token>] (--went | --back) <id>"},
	flags:    deliveriesAckFlags,
	examples: []string{"inout deliveries ack --plugin decisions --went d12"},
}

// Deliveries is `inout deliveries watch --session <id>` and `inout
// deliveries ack --plugin <name> [--token <token>] (--went | --back) <id>`: what the mod in
// each InOut tab runs to be handed deliveries and to say what became of
// them. watch's exit codes are listed above.
func Deliveries(args []string, stdout, stderr io.Writer, env func(string) string) int {
	switch {
	case len(args) == 0:
		return refuse(stderr, "deliveries", "", deliveriesUsage)
	case isHelp(args[0]):
		return showHelp(stdout, deliveriesUsage)
	case args[0] == "watch":
		return deliveriesWatch(args[1:], stdout, stderr, env)
	case args[0] == "claim":
		return deliveriesClaim(args[1:], stdout, stderr, env)
	case args[0] == "ack":
		return deliveriesAck(args[1:], stdout, stderr, env)
	}
	return refuse(stderr, "deliveries", "don't know "+args[0], deliveriesUsage)
}

func deliveriesWatch(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("deliveries watch", stderr)
	session, claims := "", false
	for i := 0; i < len(args); i++ {
		switch {
		case isHelp(args[i]):
			return showHelp(stdout, deliveriesWatchUsage)
		case args[i] == "--claims":
			claims = true
			continue
		case args[i] != "--session":
			return refuse(stderr, "deliveries watch", "don't know "+args[i], deliveriesWatchUsage)
		case i+1 >= len(args):
			return refuse(stderr, "deliveries watch", "--session needs a value", deliveriesWatchUsage)
		}
		i++
		session = args[i]
	}
	if session == "" {
		return refuse(stderr, "deliveries watch", "give --session", deliveriesWatchUsage)
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := watch(ctx, tab, "deliveries-watch", struct {
		Session string `json:"session"`
		Claims  bool   `json:"claims,omitempty"`
	}{session, claims}, func(m protocol.Message) error {
		if m.Type != "delivery" {
			return nil
		}
		// One line each, written as it comes: the reader takes them live.
		_, err := fmt.Fprintf(stdout, "%s\n", m.Data)
		return err
	})
	var we *client.WatchError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &we):
		fmt.Fprintln(stderr, "inout deliveries watch: "+we.Text)
		switch {
		case we.Text == watchReplacedText:
			return watchExitReplaced
		case strings.HasPrefix(we.Text, watchNotCurrentText):
			return watchExitNotCurrent
		}
		return 1
	case errors.Is(err, context.Canceled):
		return 0
	}
	return fail(err.Error())
}

func deliveriesClaim(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("deliveries claim", stderr)
	bad := func(why string) int { return refuse(stderr, "deliveries claim", why, deliveriesClaimUsage) }
	var a struct {
		Session string `json:"session"`
		Plugin  string `json:"plugin"`
		ID      string `json:"id"`
		Token   string `json:"token"`
	}
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case isHelp(arg):
			return showHelp(stdout, deliveriesClaimUsage)
		case arg == "--session" || arg == "--plugin" || arg == "--token":
			if i+1 >= len(args) {
				return bad(arg + " needs a value")
			}
			i++
			switch arg {
			case "--session":
				a.Session = args[i]
			case "--plugin":
				a.Plugin = args[i]
			default:
				a.Token = args[i]
			}
		case strings.HasPrefix(arg, "-"):
			return bad("don't know " + arg)
		case a.ID != "":
			return bad("one id only, not " + arg)
		default:
			a.ID = arg
		}
	}
	switch {
	case a.Session == "":
		return bad("give --session")
	case a.Plugin == "":
		return bad("give --plugin")
	case a.ID == "":
		return bad("give the delivery's id")
	case a.Token == "":
		return bad("give --token")
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab")
	}
	var out struct {
		Claimed bool   `json:"claimed"`
		Text    string `json:"text"`
		Changed bool   `json:"changed,omitempty"`
	}
	if err := ask("deliveries-claim", tab, a, &out); err != nil {
		return fail(err.Error())
	}
	if !out.Claimed {
		fmt.Fprintln(stderr, "inout deliveries claim: there is nothing to give Claude any more")
		return claimExitNone
	}
	b, _ := json.Marshal(out)
	fmt.Fprintf(stdout, "%s\n", b)
	return 0
}

func deliveriesAck(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("deliveries ack", stderr)
	var plugin, id, token string
	var went, back bool
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case isHelp(a):
			return showHelp(stdout, deliveriesAckUsage)
		case a == "--went":
			went = true
		case a == "--back":
			back = true
		case a == "--plugin":
			if i+1 >= len(args) {
				return refuse(stderr, "deliveries ack", "--plugin needs a value", deliveriesAckUsage)
			}
			i++
			plugin = args[i]
		case a == "--token":
			if i+1 >= len(args) {
				return refuse(stderr, "deliveries ack", "--token needs a value", deliveriesAckUsage)
			}
			i++
			token = args[i]
		case strings.HasPrefix(a, "-"):
			return refuse(stderr, "deliveries ack", "don't know "+a, deliveriesAckUsage)
		case id != "":
			return refuse(stderr, "deliveries ack", "one id only, not "+a, deliveriesAckUsage)
		default:
			id = a
		}
	}
	switch {
	case plugin == "":
		return refuse(stderr, "deliveries ack", "give --plugin", deliveriesAckUsage)
	case went == back:
		return refuse(stderr, "deliveries ack", "give --went or --back, not both or neither", deliveriesAckUsage)
	case id == "":
		return refuse(stderr, "deliveries ack", "give the delivery's id", deliveriesAckUsage)
	}
	tab, ok := callerTab(env)
	if !ok {
		return fail("not running in an InOut tab")
	}
	body, _ := json.Marshal(struct {
		ID     string `json:"id"`
		Plugin string `json:"plugin"`
		Went   bool   `json:"went"`
		Token  string `json:"token,omitempty"`
	}{id, plugin, went, token})
	if err := ask("deliveries-ack", tab, json.RawMessage(body), nil); err != nil {
		return fail(err.Error())
	}
	return 0
}
