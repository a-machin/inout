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
	Five   int64   `json:"fiveResets,omitempty"` // when the five hour limit resets
}

// Usage is `inout usage`, which a status line script gives its own input to.
// It hands the server how much of the week's usage is gone, for a project's
// budget, and when the week and the five hours reset, and nothing else of what
// it's given but which tab it runs in. It prints nothing, as that would
// show in the status line, and always returns 0.
func Usage(stdin io.Reader, env func(string) string) int {
	var in struct {
		Limits struct {
			Week *struct {
				Used   *float64 `json:"used_percentage"`
				Resets float64  `json:"resets_at"`
			} `json:"seven_day"`
			Five *struct {
				Resets float64 `json:"resets_at"`
			} `json:"five_hour"`
		} `json:"rate_limits"`
	}
	if json.NewDecoder(io.LimitReader(stdin, maxStatusLine)).Decode(&in) != nil {
		return 0
	}
	// Some plans have neither, and a session has none before its first reply.
	var args usageArgs
	if w := in.Limits.Week; w != nil && w.Used != nil && w.Resets > 0 {
		args.Week, args.Resets = *w.Used, int64(w.Resets)
	}
	if f := in.Limits.Five; f != nil && f.Resets > 0 {
		args.Five = int64(f.Resets)
	}
	if args == (usageArgs{}) {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageWait)
	defer cancel()
	call(ctx, "usage", env("INOUT_TAB_ID"), args, nil)
	return 0
}
