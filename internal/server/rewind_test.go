package server

import (
	"bytes"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
)

// The program shows a red line and writes over it. Clearing the whole screen
// would put the line in the history, as it does with any program.
const wipes = `printf '\033[31mhun''ter2\033[m\n'; sleep 0.3; printf '\033[H\033[Kdone'; exec sleep 60`

func isRewind(id string) func(protocol.Message) bool {
	return func(m protocol.Message) bool {
		return m.ID == id && (m.Type == protocol.TypeRewind || m.Type == protocol.TypeError)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A window with the tab on screen can go back to what was wiped. Nobody else
// can, and none of it is in a file or the log, while it's kept or after the
// tabs have gone.
func TestRewindIsForAWindowAndNeverOnDisk(t *testing.T) {
	logged := &lockedBuffer{}
	was := log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(was) })

	srv, ts, ids, dir := callServer(t, "other")
	t.Cleanup(perflog.Use(perflog.New(perflog.Options{Dir: filepath.Join(dir, "perf"), Who: perflog.Server})))
	tab, err := ts.New("command", dir, "wipes", []string{"sh", "-c", wipes})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	w := pipeClient(t, srv)
	w.hello()
	w.show(id, 80, 24, id)
	eventually(t, busy, "the red line to be wiped", func() bool {
		lines, _, _ := ts.Get(id).Term.Screen()
		return strings.HasPrefix(lines[0], "done")
	})

	ask := func(c *testClient, name, tab string, by int) protocol.Message {
		c.send(protocol.Message{Type: protocol.TypeRewind, ID: name, Tab: tab, Rewind: &protocol.Rewind{By: by}})
		return c.next("the answer to "+name, isRewind(name))
	}
	now := ask(w, "now", id, 0)
	if now.Rewind == nil || !strings.HasPrefix(now.Rewind.Rows[0], "done") || now.Rewind.Step != now.Rewind.Newest {
		t.Fatalf("now: %+v", now.Rewind)
	}
	back := ask(w, "back", id, -1)
	if back.Rewind == nil || !strings.Contains(strings.Join(back.Rewind.Rows, "\n"), "\x1b[31mhunter2") {
		t.Fatalf("one back: %+v", back.Rewind)
	}

	if got := ask(w, "hidden", ids["other"], 0); got.Type != protocol.TypeError {
		t.Errorf("a tab not on its screen gave %+v", got.Rewind)
	}
	read, fail := opCall(t, srv, "read-tab", ids["other"], map[string]any{"id": id, "lines": 500})
	if !strings.Contains(read, "done") || strings.Contains(read, "hunter2") {
		t.Errorf("an agent reading the tab got %q, %q", read, fail)
	}

	onDisk := func(when string) {
		t.Helper()
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if b, _ := os.ReadFile(path); bytes.Contains(b, []byte("hunter2")) {
				t.Errorf("%s: %s has it", when, path)
			}
			return nil
		})
		if strings.Contains(logged.String(), "hunter2") {
			t.Errorf("%s: the log has it", when)
		}
	}
	onDisk("while it runs")
	ts.CloseAll()
	onDisk("after it")
}
