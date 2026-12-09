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
// The reason is printed on stderr. A mistake in the arguments is 2.
const (
	watchExitReplaced   = 3
	watchExitNotCurrent = 4

	// The texts the server closes a watcher with (internal/server/watch.go).
	watchReplacedText   = "replaced by a newer watcher"
	watchNotCurrentText = "not current: "
)

// watch is client.Watch, swapped by the tests.
var watch = client.Watch

var deliveriesUsage = usage{
	what: "Watches for deliveries to this tab's Claude session, and acknowledges them. Run by the mod in each InOut tab, not by hand.",
	forms: []string{
		"inout deliveries watch --session <id>",
		"inout deliveries ack --plugin <name> (--went | --back) <id>",
	},
	examples: []string{
		"inout deliveries watch --session 0f3c1a2e",
		"inout deliveries ack --plugin decisions --went d12",
	},
}

var deliveriesWatchFlags = []flagDoc{
	{"--session", "<id>", "The Claude session running in this tab"},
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
	{"--went", "", "The delivery went to Claude as a prompt"},
	{"--back", "", "The delivery was given up, so hand it back"},
}

var deliveriesAckUsage = usage{
	what:     "Says whether a delivery that watch printed went to Claude as a prompt (--went) or was given up (--back). Give one of the two, and the delivery's id.",
	forms:    []string{"inout deliveries ack --plugin <name> (--went | --back) <id>"},
	flags:    deliveriesAckFlags,
	examples: []string{"inout deliveries ack --plugin decisions --went d12"},
}

// Deliveries is `inout deliveries watch --session <id>` and `inout
// deliveries ack --plugin <name> (--went | --back) <id>`: what the mod in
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
	case args[0] == "ack":
		return deliveriesAck(args[1:], stdout, stderr, env)
	}
	return refuse(stderr, "deliveries", "don't know "+args[0], deliveriesUsage)
}

func deliveriesWatch(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("deliveries watch", stderr)
	session := ""
	for i := 0; i < len(args); i++ {
		switch {
		case isHelp(args[i]):
			return showHelp(stdout, deliveriesWatchUsage)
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
	err := watch(ctx, tab, "deliveries-watch", map[string]string{"session": session}, func(m protocol.Message) error {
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

func deliveriesAck(args []string, stdout, stderr io.Writer, env func(string) string) int {
	fail := failer("deliveries ack", stderr)
	var plugin, id string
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
	}{id, plugin, went})
	if err := ask("deliveries-ack", tab, json.RawMessage(body), nil); err != nil {
		return fail(err.Error())
	}
	return 0
}
