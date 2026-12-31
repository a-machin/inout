package cli

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
)

// question is something only the person may decide, put to them in InOut's
// window: what the ask call is sent.
type question struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Yes   string `json:"yes"`            // what y does: "install it"
	Page  string `json:"page,omitempty"` // the plugin's tab where they may have said yes already
	// Whole is Body with what it leaves out, which shows at a key.
	Whole string `json:"whole,omitempty"`
	// Own and Changes are agreedUnlessOwn's: a command the user typed isn't
	// asked about, nor one that changes no folder of the InOut asked.
	Own     bool     `json:"own,omitempty"`
	Changes []string `json:"changes,omitempty"`
}

// answerWait is the longest a command waits: a little over InOut's own wait.
const answerWait = protocol.AskCallWait

var (
	errNobodyToAsk = errors.New("InOut has to be open, as only the person using it can say yes to this, in its window")
	errStopped     = errors.New("stopped before it was answered")
)

// inATab is whether this command runs in one of InOut's tabs, tab being its
// INOUT_TAB_ID. A terminal there may be one an agent opened and types in, so
// nothing is agreed to in it. Swapped by the tests.
var inATab = func(tab string) bool { return tab != "" || os.Getenv("INOUT_SOCKET") != "" }

// agreed asks q in InOut's window, from tab, until ctx ends. With no window it
// asks in the terminal instead, when there is one outside InOut: inTerminal
// does, nil for never. No flag and no input that isn't a terminal is a yes.
func agreed(ctx context.Context, tab string, q question, inTerminal func() bool) (bool, error) {
	wait, cancel := context.WithTimeout(ctx, answerWait)
	defer cancel()
	var answer string
	err := call(wait, "ask", tab, q, &answer)
	switch {
	case ctx.Err() != nil:
		return false, errStopped
	case errors.Is(err, client.ErrNoServer) || err == nil && answer == "nobody":
		if inTerminal == nil || inATab(tab) || !stdinIsTerminal() {
			return false, errNobodyToAsk
		}
		said := make(chan bool, 1)
		go func() { said <- inTerminal() }()
		select {
		case yes := <-said:
			return yes, nil
		case <-ctx.Done():
			return false, errStopped
		}
	case errors.Is(err, io.EOF):
		return false, errors.New("InOut stopped before you answered, so nothing was agreed: run it again")
	case err != nil:
		return false, err
	case answer == "late":
		return false, errors.New("nobody answered in InOut's window")
	}
	return answer == "yes", nil
}

// agreedUnlessOwn asks q in InOut's window about a command a session runs, or
// that is in a shell a session opened. own is that the user typed it in a shell
// of their own, so the command carries on as it would without any of this, and
// asks there what it has to. changes is the folders the command changes.
func agreedUnlessOwn(ctx context.Context, tab string, q question, changes ...string) (own, yes bool, err error) {
	wait, stop := context.WithTimeout(ctx, answerWait)
	defer stop()
	q.Own, q.Changes = true, changes
	if os.Getenv("INOUT_SOCKET") == "" {
		tab = "" // a tab has both, so this is run for another InOut, whose tab it isn't
	}
	var answer string
	switch err := call(wait, "ask", tab, q, &answer); {
	case ctx.Err() != nil:
		return false, false, errStopped
	case errors.Is(err, client.ErrNoServer) || err == nil && answer == "nobody":
		if inATab(tab) {
			return false, false, errNobodyToAsk
		}
		return true, false, nil
	case errors.Is(err, io.EOF):
		return false, false, errors.New("InOut stopped before you answered, so nothing was agreed: run it again")
	case err != nil:
		return false, false, err
	case answer == "late":
		return false, false, errors.New("nobody answered in InOut's window")
	}
	return answer == "own", answer == "yes", nil
}
