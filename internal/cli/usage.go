package cli

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

// usageWait is how long inout usage waits for the server: a status line is
// drawn often, and is cut short when it takes long.
const usageWait = 500 * time.Millisecond

// maxStatusLine is the most of the status line's input read, in bytes.
const maxStatusLine = 1 << 20

// usageArgs is the usage op's arguments (the server's usage.go).
type usageArgs struct {
	Week   float64 `json:"week"`
	Resets int64   `json:"resets"`
}

// Usage is `inout usage`, which a status line script gives its own input to.
// It hands the server how much of the week's usage is gone, for a project's
// budget, and nothing else of what it's given. It prints nothing, as that would
// show in the status line, and always returns 0.
func Usage(stdin io.Reader) int {
	var in struct {
		Limits struct {
			Week *struct {
				Used   *float64 `json:"used_percentage"`
				Resets float64  `json:"resets_at"`
			} `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if json.NewDecoder(io.LimitReader(stdin, maxStatusLine)).Decode(&in) != nil {
		return 0
	}
	// Some plans have none, and a session has none before its first reply.
	w := in.Limits.Week
	if w == nil || w.Used == nil || w.Resets <= 0 {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageWait)
	defer cancel()
	call(ctx, "usage", "", usageArgs{Week: *w.Used, Resets: int64(w.Resets)}, nil)
	return 0
}
