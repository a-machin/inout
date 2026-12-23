package cli

import (
	"context"
	"errors"
	"time"

	"github.com/AaronMachin/inout/internal/client"
)

// question is something only the person may decide, put to them in InOut's
// window: what the ask call is sent.
type question struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Yes   string `json:"yes"`            // what y does: "install it"
	Page  string `json:"page,omitempty"` // the plugin's tab where they may have said yes already
}

// answerWait is the longest a command waits: a little over InOut's own wait.
const answerWait = 11 * time.Minute

var errNobodyToAsk = errors.New("InOut has to be open, as only the person using it can say yes to this, in its window")

// agreed asks q in InOut's window, from tab. With no window it asks in the
// terminal instead, when there is one: inTerminal does, nil for never. No flag
// and no input that isn't a terminal is a yes.
func agreed(tab string, q question, inTerminal func() bool) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	var answer string
	err := call(ctx, "ask", tab, q, &answer)
	switch {
	case errors.Is(err, client.ErrNoServer) || err == nil && answer == "nobody":
		if inTerminal == nil || !stdinIsTerminal() {
			return false, errNobodyToAsk
		}
		return inTerminal(), nil
	case err != nil:
		return false, err
	case answer == "late":
		return false, errors.New("nobody answered in InOut's window")
	}
	return answer == "yes", nil
}
