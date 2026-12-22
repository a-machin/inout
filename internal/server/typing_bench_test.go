package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/work"
)

// How fast the busy tabs print. streaming is an estimate of a Claude writing
// a long answer: 30 updates a second, a new line at every fourth. flatOut
// scrolls a line 200 times a second, more than the server passes on
// (screenEvery), so it's the most any program can ask of the window.
const (
	streaming = `$|=1; my $i=0; while(1){ $i++; print "\e[38;5;", 100+$i%50, "mword$i \e[mand more "; print "\r\n" if $i%4==0; select(undef,undef,undef,1/30) }`
	flatOut   = `$|=1; my $i=0; while(1){ $i++; print "\e[38;5;", 100+$i%50, "mline $i\e[m with some \e[1mbold\e[m words in it and a few more\r\n"; select(undef,undef,undef,1/200) }`
)

// BenchmarkTyping is the time from a key reaching the window to the bytes
// that draw it leaving for the terminal, through the real window, server and
// tabs, while other tabs on screen print. ns/op is only the pace it types at:
// read p50-ms and p95-ms. Run it with
//
//	go test ./internal/server -run '^$' -bench Typing -benchtime 200x -count 3
func BenchmarkTyping(b *testing.B) {
	for _, load := range []struct {
		name, script string
	}{{"streaming", streaming}, {"flatout", flatOut}} {
		for _, busy := range []int{0, 1, 2, 4} {
			if busy == 0 && load.script == flatOut {
				continue // the same as with streaming
			}
			b.Run(fmt.Sprintf("%s/busy=%d", load.name, busy), func(b *testing.B) { benchTyping(b, busy, load.script) })
		}
	}
}

func benchTyping(b *testing.B, busy int, script string) {
	if b.N > maxKeys {
		b.Fatalf("%d keys, and there are %d that differ: use -benchtime %dx", b.N, maxKeys, maxKeys)
	}
	w := typingWindow(b, busy, script)
	time.Sleep(500 * time.Millisecond) // the busy tabs are under way
	took := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	drawings, drawn, start := w.model.count.Load(), w.model.spent.Load(), time.Now()
	for i := range b.N {
		// Off the beat of the drawing, at about ten keys a second.
		time.Sleep(time.Duration(83+i*7%31) * time.Millisecond)
		took = append(took, w.key(b, rune(firstKey+i)))
	}
	secs := time.Since(start).Seconds()
	b.StopTimer()
	slices.Sort(took)
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	b.ReportMetric(ms(took[len(took)/2]), "p50-ms")
	b.ReportMetric(ms(took[len(took)*95/100]), "p95-ms")
	b.ReportMetric(float64(w.model.count.Load()-drawings)/secs, "drawings/s")
	b.ReportMetric(float64(w.model.spent.Load()-drawn)/1e7/secs, "%drawing")
}

// Each key is another letter, of an alphabet nothing else on screen uses, so
// it's known when it's drawn. Hangul would be two columns wide; these are
// Canadian syllabics, one column each and with no case.
const firstKey, maxKeys = 0x1401, 600

// typingBench is a window on a real server, on a tab that shows what is
// typed.
type typingBench struct {
	program *tea.Program
	model   *countedModel
	out     *drawnOutput
}

// key presses k and waits for it to be drawn.
func (w *typingBench) key(b *testing.B, k rune) time.Duration {
	b.Helper()
	seen := w.out.await(string(k))
	at := time.Now()
	w.program.Send(tea.KeyPressMsg{Code: k, Text: string(k)})
	select {
	case then := <-seen:
		return then.Sub(at)
	case <-time.After(10 * time.Second):
		b.Fatalf("the key %q was never drawn", k)
		return 0
	}
}

// drawnOutput is the terminal: it notes when what is awaited is written.
type drawnOutput struct {
	mu   sync.Mutex
	want []byte
	seen chan time.Time
}

func (o *drawnOutput) await(s string) <-chan time.Time {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.want, o.seen = []byte(s), make(chan time.Time, 1)
	return o.seen
}

func (o *drawnOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.want != nil && bytes.Contains(p, o.want) {
		o.seen <- time.Now()
		o.want = nil
	}
	return len(p), nil
}

// countedModel is the window, counting its drawings and the time they take.
type countedModel struct {
	*app.Model
	count, spent atomic.Int64
}

func (m *countedModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.Model.Update(msg)
	return m, cmd
}

func (m *countedModel) View() tea.View {
	at := time.Now()
	v := m.Model.View()
	m.spent.Add(int64(time.Since(at)))
	m.count.Add(1)
	return v
}

// benchConn is the window's connection. The busy tabs are added to each show,
// as panes would be, and the tab list is filled up to the size of a long
// day's.
type benchConn struct {
	nc   net.Conn
	enc  *protocol.Encoder
	in   chan protocol.Message
	busy []string
}

func (c *benchConn) Messages() <-chan protocol.Message { return c.in }

func (c *benchConn) Send(m protocol.Message) error {
	if m.Type == protocol.TypeShow {
		m.Shown = slices.Clone(m.Shown)
		for _, id := range c.busy {
			m.Shown = append(m.Shown, protocol.ShownTab{Tab: id, Cols: 64, Rows: 25})
		}
	}
	return c.enc.Send(m)
}

func (c *benchConn) read(dec *protocol.Decoder) {
	defer close(c.in)
	for {
		m, err := dec.Next()
		if err != nil {
			return
		}
		if m.Type == protocol.TypeTabs {
			for i := range 80 {
				m.Tabs = append(m.Tabs, protocol.TabInfo{ID: "more" + strconv.Itoa(i), Name: fmt.Sprintf("Session %d with a name", i),
					Kind: "claude", Order: 100 + i, Emoji: "🦢", State: "done"})
			}
		}
		c.in <- m
	}
}

func typingWindow(b *testing.B, busy int, script string) *typingBench {
	b.Helper()
	must := func(err error) {
		b.Helper()
		if err != nil {
			b.Fatal(err)
		}
	}
	dir, err := os.MkdirTemp("/tmp", "io")
	must(err)
	b.Cleanup(func() { os.RemoveAll(dir) })
	for k, v := range map[string]string{"INOUT_STATE_DIR": dir, "INOUT_CONFIG_DIR": dir, "INOUT_SOCKET": "", "INOUT_TAB_ID": ""} {
		b.Setenv(k, v)
	}
	b.Cleanup(func() { killHolders(dir) })
	must(roles.InstallBuiltins(paths.Roles()))
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	ts.claudeHome = b.TempDir()
	b.Cleanup(ts.CloseAll)
	srv := newServer(ts, "")
	b.Cleanup(srv.close)
	srv.work, err = work.Open(paths.ProjectsFile())
	must(err)
	go srv.readEvents()

	typed, err := ts.New("command", dir, "typed", []string{"cat"})
	must(err)
	conn := &benchConn{in: make(chan protocol.Message, 256)} // as client.Conn has
	for i := range busy {
		tab, err := ts.New("command", dir, "busy"+strconv.Itoa(i), []string{"perl", "-e", script})
		must(err)
		conn.busy = append(conn.busy, tab.Record.ID)
	}

	ln, err := net.Listen("unix", filepath.Join(dir, "bench.sock"))
	must(err)
	defer ln.Close()
	conn.nc, err = net.Dial("unix", ln.Addr().String())
	must(err)
	b.Cleanup(func() { conn.nc.Close() })
	theirs, err := ln.Accept()
	must(err)
	if !srv.addClient(theirs) {
		b.Fatal("the server didn't take the window")
	}
	conn.enc = protocol.NewEncoder(conn.nc)
	dec := protocol.NewDecoder(conn.nc)
	must(conn.enc.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version}))
	if m, err := dec.Next(); err != nil || m.Type != protocol.TypeWelcome {
		b.Fatalf("welcomed with %+v, %v", m, err)
	}
	go conn.read(dec)

	set, err := settings.Load(filepath.Join(dir, "none.json"))
	must(err)
	set.Motion = "off"
	model := &countedModel{Model: app.New(conn, app.Options{Settings: set, Home: dir, NeedsYou: typed.Record.ID})}
	w := &typingBench{model: model, out: &drawnOutput{}}
	ctx, stop := context.WithCancel(context.Background())
	w.program = tea.NewProgram(model, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Writer(w.out)),
		tea.WithWindowSize(220, 60), tea.WithColorProfile(colorprofile.TrueColor), tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignals())
	ended := make(chan struct{})
	go func() { defer close(ended); w.program.Run() }()
	b.Cleanup(func() { stop(); <-ended })

	// Ready once a key comes back.
	ready := w.out.await("ᙿ")
	for {
		w.program.Send(tea.KeyPressMsg{Code: 'ᙿ', Text: "ᙿ"})
		select {
		case <-ready:
			return w
		case <-time.After(500 * time.Millisecond):
		}
		if b.Context().Err() != nil {
			b.Fatal("the window never showed a key")
		}
	}
}
