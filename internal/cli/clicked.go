package cli

import (
	"context"
	"io"
	"os/exec"

	"github.com/AaronMachin/inout/internal/protocol"
)

// openWith runs macOS's open. Swapped by the tests.
var openWith = func(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	return exec.CommandContext(ctx, "open", args...).Run()
}

// NotificationClicked is `inout notification-clicked <id>`, which a click on a
// desktop notification runs: InOut goes to tab id, and the terminal its window
// is in comes to the front.
func NotificationClicked(args []string, stderr io.Writer) int {
	fail := failer("notification-clicked", stderr)
	if len(args) != 1 {
		return fail("give a tab id")
	}
	var at protocol.Front
	if err := ask("notification-clicked", "", struct {
		ID string `json:"id"`
	}{args[0]}, &at); err != nil {
		return fail(err.Error())
	}
	if at.URL != "" && openWith(at.URL) == nil {
		return 0
	}
	if at.App != "" {
		if err := openWith("-b", at.App); err != nil {
			return fail(err.Error())
		}
	}
	return 0
}
