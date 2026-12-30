package mcp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// connectRun runs what `inout mcp` runs for tab and connects a client to it,
// with a count of the times it's told that the tools have changed.
func connectRun(t *testing.T, tab string) (*sdk.ClientSession, *atomic.Int32) {
	t.Helper()
	first, longest := firstRetry, longestRetry
	firstRetry, longestRetry = 5*time.Millisecond, 20*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	st, ct := sdk.NewInMemoryTransports()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(ctx, tab, os.Getenv, st)
	}()
	told := new(atomic.Int32)
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) { told.Add(1) },
	}).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cs.Close()
		cancel()
		<-done
		time.Sleep(50 * time.Millisecond) // for a try under way
		firstRetry, longestRetry = first, longest
	})
	return cs, told
}

func asked(f *fakeServer) (n int) {
	for _, c := range f.all() {
		if c.Op == "plugin-tools" {
			n++
		}
	}
	return n
}

var tally = []any{
	map[string]any{"name": "tally_get", "description": "How many turns.", "inputSchema": map[string]any{"type": "object"}},
	map[string]any{"name": "tally_put", "description": "Counts one.", "inputSchema": map[string]any{"type": "object"}},
}

// A session that starts while InOut is restarting has its plugins' tools once
// InOut is back, and is told so once.
func TestPluginToolsComeOnceTheServerIsBack(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-tools"] = tally
	f.answers["plugin-tool"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": "4 turns"}}}
	back := os.Getenv("INOUT_SOCKET")
	t.Setenv("INOUT_SOCKET", filepath.Join(t.TempDir(), "none"))
	cs, told := connectRun(t, "tab1")
	if names := toolNames(t, cs); len(names) != len(plugin.BuiltinTools) {
		t.Fatalf("with no server it has %v", names)
	}
	time.Sleep(50 * time.Millisecond)
	if told.Load() != 0 {
		t.Fatal("told of a change with none")
	}
	os.Setenv("INOUT_SOCKET", back)
	for end := time.Now().Add(5 * time.Second); told.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never told")
		}
	}
	names := toolNames(t, cs)
	if !slices.Contains(names, "tally_get") || !slices.Contains(names, "tally_put") {
		t.Fatalf("it has %v", names)
	}
	if got, isErr := callTool(t, cs, "tally_get", nil); got != "4 turns" || isErr {
		t.Fatalf("tally_get gave %q (error %v)", got, isErr)
	}
	late := 0
	for _, c := range f.all() {
		if c.Op == "plugin-instructions" && strings.Contains(string(c.Args), `"late":true`) {
			late++
		}
	}
	if late != 1 {
		t.Errorf("it asked %d times for the instructions to come with a hook", late)
	}
	n := asked(f)
	time.Sleep(100 * time.Millisecond)
	if told.Load() != 1 || asked(f) != n {
		t.Errorf("told %d times, and asked %d times after it had them", told.Load(), asked(f)-n)
	}
}

// With nothing missing, or nothing to add, it's never told.
func TestNoChangeOfToolsIsToldOfWithNoneMissing(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-tools"] = tally
	cs, told := connectRun(t, "tab1")
	if names := toolNames(t, cs); !slices.Contains(names, "tally_get") {
		t.Fatalf("it has %v", names)
	}
	time.Sleep(100 * time.Millisecond)
	if told.Load() != 0 || asked(f) != 1 {
		t.Errorf("told %d times and asked %d", told.Load(), asked(f))
	}

	f = startFake(t)
	f.answers["plugin-tools"] = []any{} // no plugin has any
	back := os.Getenv("INOUT_SOCKET")
	t.Setenv("INOUT_SOCKET", filepath.Join(t.TempDir(), "none"))
	_, told = connectRun(t, "tab1")
	os.Setenv("INOUT_SOCKET", back)
	for end := time.Now().Add(5 * time.Second); asked(f) == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	time.Sleep(100 * time.Millisecond)
	if told.Load() != 0 || asked(f) != 1 {
		t.Errorf("with no tools to add, told %d times and asked %d", told.Load(), asked(f))
	}
}

// A session set up for another InOut than its tab's is refused each time, and
// what it's refused for can't change while it runs, so it asks no more.
func TestPluginToolsArentAskedForAgainOnceRefused(t *testing.T) {
	startFake(t)
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	s := &server{env: os.Getenv, via: usual("/"), tab: "tab1", rulesMissing: true, toolsMissing: true}
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		defer close(done)
		s.addToolsLater(ctx, sdk.NewServer(&sdk.Implementation{Name: "inout"}, nil))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it's still asking")
	}
}
