package tabprog

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A program goes on being told after the server restarts, and stops asking
// once it ends. An older server's refusal, or none there, changes nothing.
func TestFollowingTheTheme(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []string
	calls := 0
	watch := func(each func(protocol.Message) error) error {
		calls++
		switch calls {
		case 1:
			return errors.New(`the server doesn't know the call "theme-watch"`)
		case 4:
			cancel()
			return ctx.Err()
		}
		each(protocol.Message{Type: "something newer"})
		for _, text := range []string{"#111111", "#222222"} {
			data, _ := json.Marshal(protocol.Theme{Colours: map[string]string{"text": text, "needs_you": "#333333"}})
			each(protocol.Message{Type: protocol.TypeTheme, Data: data})
		}
		return nil // the server went
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		follow(ctx, watch, func(t Theme) {
			got = append(got, t.Getenv("INOUT_COLOUR_TEXT")+t.Getenv("INOUT_COLOUR_NEEDS_YOU")+t.Getenv("INOUT_COLOUR_NO")+t.Getenv("HOME"))
		}, time.Millisecond)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it goes on after the program has ended")
	}
	if len(got) != 4 || got[0] != "#111111#333333" || got[3] != "#222222#333333" {
		t.Errorf("told %q", got)
	}
}
