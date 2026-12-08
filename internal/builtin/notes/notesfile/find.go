package notesfile

import (
	"context"
	"fmt"
	"time"

	inout "github.com/AaronMachin/inout/internal/client"
)

// findWait is how long Find waits for InOut to give it the notes file.
const findWait = 5 * time.Second

// findAgain is how long Find waits before asking again.
const findAgain = 100 * time.Millisecond

// Find is the notes file of InOut tab tab, as `inout notes-path` gives it
// (a space tab's notes are its tab's), asked through INOUT_SOCKET.
func Find(tab string) (string, error) {
	if tab == "" {
		return "", fmt.Errorf("this isn't an InOut tab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), findWait)
	defer cancel()
	// A space tab's program can start before InOut has finished adding its
	// tab, when InOut answers "no such tab": so then it asks again until
	// findWait is up. Anything else is said straight away.
	for {
		var path string
		err := inout.Call(ctx, "notes-path", tab, nil, &path)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("InOut didn't answer")
		}
		if err.Error() != "no such tab" {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", err
		case <-time.After(findAgain):
		}
	}
}
