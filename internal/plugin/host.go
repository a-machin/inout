package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// RequestWait is the limit on a request to a plugin when the caller's
// context has none.
var RequestWait = 2 * time.Second

// MCPToolWait is the limit on a Claude tool call, counted from when CallTool
// began, so starting the plugin is included.
var MCPToolWait = 10 * time.Second

// startGrace is how long a plugin that is no longer wanted has to finish
// starting, and so be asked to shut down, before it's killed. With the two
// ShutdownWaits after it, it has to fit in the time the window gives a server
// that is stopping (goneWait in internal/client).
const startGrace = 2 * time.Second

// requestQueued, when set (by tests), is called by Request after it has put
// a request in a starting plugin's queue and before it waits for it.
var requestQueued func(ctx context.Context)

// A plugin's state, as State gives it.
const (
	StateIdle     = "idle"
	StateStarting = "starting"
	StateRunning  = "running"
	StateStopped  = "stopped"
	StateRefused  = "refused"
)

// Caller is the plugin calling a Method.
type Caller struct {
	Plugin  string
	Granted []string
}

// Method serves one method a plugin calls. Returning an *Error chooses the
// code of the answer. It runs on the plugin's own worker, so it may take its
// time without holding up anything but that plugin.
type Method func(c Caller, params json.RawMessage) (any, error)

// Options is what a Host needs from the server.
type Options struct {
	Version  string
	Settings settings.Settings
	Reserved Reserved
	// Methods serves what plugins call, by method name. The host checks
	// permissions first and serves log itself.
	Methods map[string]Method
	Theme   map[string]string
	// Env is the environment plugins start from (nil: the server's own).
	Env []string
	// Logf writes to server.log.
	Logf func(string, ...any)
	// Changed is called, never under the host's lock, when the catalogue
	// or a plugin's state changes.
	Changed func()
	// Say puts one line in every window's strip.
	Say func(text string)
	// Gone is called, never under the host's lock, each time a plugin's
	// process goes or is dropped: it crashed (whether or not it starts
	// again), or a reload changed or removed it. What the plugin pushed
	// (decorations, popups) belongs to that process and goes with it.
	Gone func(id string)
}

// Host runs the plugins: it starts each when something needs it, checks
// every call and event against its grant, and restarts it after a crash.
// Nothing it does for the server waits on a plugin: messages go into the
// plugin's queue, or its pending list while it starts.
type Host struct {
	o Options

	mu      sync.Mutex
	cat     Catalogue
	plugins map[string]*hosted
	said    map[string]bool // ByInOut drops already put in the strip
	closed  bool
	wg      sync.WaitGroup // starts, stops and exit watchers

	logMu sync.Mutex // one host line at a time in a plugin's log

	// open is every mcp/call sent and not yet answered or failed, by plugin
	// id and request id. It has its own lock as it is filled while the
	// host's is held.
	openMu sync.Mutex
	open   map[string]map[int64]*MCPCall

	// programs is every plugin process running, by process id. One is here
	// from before it has answered initialize until it has gone.
	programsMu sync.Mutex
	programs   map[int]Program
}

// Program is the plugin a process belongs to.
type Program struct {
	ID, Name string
	granted  []string
}

// May is whether the plugin has been granted perm.
func (p Program) May(perm string) bool { return permitted(p.granted, perm) }

// Programs is the plugin of each plugin process running, by process id.
func (h *Host) Programs() map[int]Program {
	h.programsMu.Lock()
	defer h.programsMu.Unlock()
	return maps.Clone(h.programs)
}

// MCPCall is a Claude's call to a plugin's tool: mcp/call's params. Tab is
// the tab as plugins know it (a float's is the tab it floats over); From is
// the tab the call really came from, which typing into a tab is checked
// against.
type MCPCall struct {
	Tool    string          `json:"tool"`
	Args    json.RawMessage `json:"args"`
	Tab     string          `json:"tab"`
	Session string          `json:"session"`
	Repo    string          `json:"project"`
	// ProjectID is the InOut project's id ("" at the top level); project
	// stays the git root's name.
	ProjectID string `json:"projectId"`
	Cwd       string `json:"cwd"`
	From      string `json:"-"`
}

// hosted is one accepted plugin and its process.
type hosted struct {
	p       Plugin
	state   string
	why     string // the last crash's reason, or why it stopped
	stopped string // the stopped line, once it has stopped
	gen     int    // counts starts and stops: anything holding an older gen is stale
	proc    *Process
	subs    map[string]bool
	// lastSubs is what its last start subscribed to, kept across a crash
	// so a restart queues only events it will take.
	lastSubs map[string]bool
	answers  []string // the requests its last start said it answers
	pending  []outgoing
	dropped  int // pending messages dropped since it began starting
	crashes  crashes
	timer    *time.Timer
	prev     <-chan struct{} // the process this one replaces, still stopping
	// started is closed once the latest start has finished and any
	// process it made that isn't hs.proc has gone.
	started <-chan struct{}
	// giveUp ends the latest start, if it's still going startGrace later. nil
	// before the first.
	giveUp func()
}

// outgoing is a message waiting for a plugin to finish starting.
type outgoing struct {
	method string
	params any
	event  bool // send only if it subscribed

	// For a request: reply gets the started call; done is closed when its
	// caller has given up.
	reply  chan begun
	done   <-chan struct{}
	onSent func(id int64)
}

type begun struct {
	wait func(context.Context) (json.RawMessage, error)
	err  error
}

// NewHost makes a host. Load starts it.
func NewHost(o Options) *Host {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.Changed == nil {
		o.Changed = func() {}
	}
	if o.Say == nil {
		o.Say = func(string) {}
	}
	if o.Gone == nil {
		o.Gone = func(string) {}
	}
	return &Host{o: o, plugins: map[string]*hosted{}, said: map[string]bool{}, open: map[string]map[int64]*MCPCall{}, programs: map[int]Program{}}
}

func readInstalled(id string) (*Manifest, error) { return Read(paths.PluginDir(id)) }

// Load builds the catalogue from reg and starts every plugin activated on
// startup.
func (h *Host) Load(reg Registry) { h.apply(reg) }

// Reload rebuilds the catalogue from reg. A plugin that is gone, disabled or
// refused is stopped; one whose manifest or grant changed is stopped and
// goes back to idle, started again by its activation. The rest carry on.
//
// An id in restart is stopped and started afresh even when nothing about it
// changed, so a plugin reinstalled with the same manifest but a rebuilt
// program runs the new build, and one that had stopped after crashing gets
// its crash count back.
func (h *Host) Reload(reg Registry, restart ...string) { h.apply(reg, restart...) }

// SetReserved replaces what InOut uses, for the next Reload: the server
// reads the keys setting again before each one.
func (h *Host) SetReserved(r Reserved) {
	h.mu.Lock()
	h.o.Reserved = r
	h.mu.Unlock()
}

// SetSettings replaces the settings plugins start with, and tells each
// running plugin whose plugins.<id> object changed its whole object again
// with settings/changed, and every one when token use changed, with
// tokenUse/changed. One still starting has it queued, as it started with the
// old ones. Never blocks.
func (h *Host) SetSettings(s settings.Settings) {
	h.mu.Lock()
	defer h.mu.Unlock()
	old, was := h.o.Settings.Plugins, tokenUse(h.o.Settings)
	h.o.Settings = s
	for id, hs := range h.plugins {
		if use := tokenUse(s); use != was {
			params := map[string]any{"tokenUse": use}
			switch hs.state {
			case StateRunning:
				_ = hs.proc.Peer().Notify("tokenUse/changed", params)
			case StateStarting:
				h.queue(hs, outgoing{method: "tokenUse/changed", params: params})
			}
		}
		now := pluginSettings(s.Plugins, id)
		if sameJSON(pluginSettings(old, id), now) {
			continue
		}
		params := map[string]any{"settings": now}
		switch hs.state {
		case StateRunning:
			_ = hs.proc.Peer().Notify("settings/changed", params)
		case StateStarting:
			h.queue(hs, outgoing{method: "settings/changed", params: params})
		}
	}
}

// tokenUse is the setting as plugins are told it, high when it isn't set.
func tokenUse(s settings.Settings) string {
	if s.TokenUse == "low" {
		return "low"
	}
	return "high"
}

// SetTheme replaces the colours plugins start with, and tells each running
// plugin that subscribed to theme/changed. Never blocks.
func (h *Host) SetTheme(colours map[string]string, light bool) {
	h.mu.Lock()
	h.o.Theme = colours
	h.mu.Unlock()
	h.Event("theme/changed", map[string]any{"theme": colours, "light": light})
}

// pluginSettings is plugin id's object in plugins, or {} when it has none.
func pluginSettings(plugins map[string]json.RawMessage, id string) json.RawMessage {
	if raw, ok := plugins[id]; ok && len(raw) > 0 {
		return raw
	}
	return json.RawMessage("{}")
}

// sameJSON says a and b are the same JSON, spacing aside.
func sameJSON(a, b json.RawMessage) bool {
	var ca, cb bytes.Buffer
	if json.Compact(&ca, a) != nil || json.Compact(&cb, b) != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(ca.Bytes(), cb.Bytes())
}

func (h *Host) apply(reg Registry, restart ...string) {
	h.mu.Lock()
	res := h.o.Reserved
	h.mu.Unlock()
	for _, b := range Builtins() {
		if in, listed := reg.Plugins[b.ID]; b.KeepsFolder {
			keepFolder(b, !listed || in.Enabled)
		}
	}
	cat := Build(reg, readInstalled, res)
	var logs, say []string
	for _, r := range cat.Refused {
		logs = append(logs, fmt.Sprintf("plugin %s refused: %s", r.ID, r.Detail))
	}
	for _, d := range cat.Dropped {
		logs = append(logs, fmt.Sprintf("plugin %s: %s dropped: %s", d.Plugin, d.What, d.Reason))
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	for _, d := range cat.Dropped {
		key := d.Plugin + "\x00" + d.What
		if !d.ByInOut || h.said[key] {
			continue
		}
		h.said[key] = true
		name := d.Plugin
		if p := cat.Find(d.Plugin); p != nil {
			name = displayName(p.Manifest)
		}
		say = append(say, fmt.Sprintf("%s %s is InOut's own now, so it was dropped", possessive(name), d.What))
	}
	old := h.plugins
	next := map[string]*hosted{}
	var failed []outgoing
	var gone []string
	for _, p := range cat.Plugins {
		id := p.Manifest.ID
		if hs := old[id]; hs != nil {
			if !slices.Contains(restart, id) && reflect.DeepEqual(*hs.p.Manifest, *p.Manifest) && slices.Equal(hs.p.Installed.Granted, p.Installed.Granted) {
				hs.p = p
				next[id] = hs
				continue
			}
		}
		hs := &hosted{p: p, state: StateIdle}
		if prev := old[id]; prev != nil {
			hs.prev, failed = h.retire(prev, "it was reloaded", failed)
			gone = append(gone, id)
		}
		next[id] = hs
		if slices.Contains(p.Manifest.Activation, "startup") {
			h.launch(hs)
		}
	}
	for id, hs := range old {
		if next[id] == nil {
			_, failed = h.retire(hs, "it was removed or turned off", failed)
			gone = append(gone, id)
		}
	}
	h.plugins = next
	h.cat = cat
	h.mu.Unlock()

	failAll(failed, errors.New("the plugin was reloaded"))
	for _, id := range gone {
		h.o.Gone(id)
	}
	for _, l := range logs {
		h.o.Logf("%s", l)
	}
	for _, s := range say {
		h.o.Say(s)
	}
	h.o.Changed()
}

// retire stops hs's process, if it has one, in the background, and makes
// anything still running for hs stale. It returns a channel closed once
// the process has gone (nil if there was none, and no older copy is still
// stopping), and failed with hs's pending requests added. Called with h.mu held.
func (h *Host) retire(hs *hosted, why string, failed []outgoing) (<-chan struct{}, []outgoing) {
	hs.gen++
	if hs.timer != nil {
		hs.timer.Stop()
	}
	failed = append(failed, hs.pending...)
	hs.pending = nil
	proc := hs.proc
	hs.proc, hs.subs = nil, nil
	hs.state = StateIdle
	if proc == nil {
		// A start may be in flight: it stops its own process, and the
		// replacement waits for that. With none ever made, an older copy
		// hs was waiting for may still be stopping: the replacement waits
		// for that instead.
		if hs.started == nil {
			return hs.prev, failed
		}
		hs.giveUp()
		return hs.started, failed
	}
	id := hs.p.Manifest.ID
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		h.plog(id, "inout: stopping: %s", why)
		proc.Stop()
		h.plog(id, "inout: stopped")
	}()
	return proc.Exited(), failed
}

// launch starts hs's process in the background; it is starting until it
// answers initialize. Called with h.mu held.
func (h *Host) launch(hs *hosted) bool {
	if h.closed {
		return false
	}
	hs.state = StateStarting
	hs.gen++
	gen := hs.gen
	stop := make(chan struct{})
	hs.giveUp = sync.OnceFunc(func() { time.AfterFunc(startGrace, func() { close(stop) }) })
	prev := hs.prev
	hs.prev = nil
	m := hs.p.Manifest
	id := m.ID
	granted := slices.Clone(hs.p.Installed.Granted)
	if granted == nil {
		granted = []string{}
	}
	s := pluginSettings(h.o.Settings.Plugins, id)
	l := Launch{
		Manifest: m,
		DataDir:  paths.PluginData(id),
		LogPath:  paths.PluginLog(id),
		Env:      h.o.Env,
		Init: InitParams{
			API: APILevel, APICompatible: APICompatible, InOut: h.o.Version, Plugin: id,
			Granted: granted, PluginDir: m.Dir, DataDir: paths.PluginData(id),
			Asks:     slices.Sorted(maps.Keys(AskPermission)),
			Settings: s, TokenUse: tokenUse(h.o.Settings), Theme: h.o.Theme,
		},
		Handlers: h.handlers(m, granted),
		Began: func(pid int) {
			h.programsMu.Lock()
			defer h.programsMu.Unlock()
			h.programs[pid] = Program{ID: id, Name: displayName(m), granted: granted}
		},
		Ended: func(pid int) {
			h.programsMu.Lock()
			defer h.programsMu.Unlock()
			delete(h.programs, pid)
		},
		Stop: stop,
	}
	done := make(chan struct{})
	hs.started = done
	h.wg.Add(1)
	go h.run(hs, gen, prev, l, done)
	return true
}

// run starts the process and, once it has answered initialize, sends it
// everything that waited.
func (h *Host) run(hs *hosted, gen int, prev <-chan struct{}, l Launch, done chan<- struct{}) {
	defer h.wg.Done()
	defer close(done)
	id := l.Manifest.ID
	if prev != nil {
		<-prev
	}
	h.plog(id, "inout: starting")
	proc, res, err := Start(l)

	h.mu.Lock()
	if h.closed || !h.current(hs, gen) {
		h.mu.Unlock()
		if proc != nil {
			proc.Stop()
		}
		return
	}
	if err != nil {
		h.mu.Unlock()
		h.crashed(hs, gen, err.Error())
		return
	}
	subs, notes := subscriptions(l.Init.Granted, res.Subscribe)
	hs.proc, hs.subs, hs.lastSubs, hs.state, hs.why = proc, subs, subs, StateRunning, ""
	hs.answers = res.Answers
	dropped := hs.dropped
	h.flush(hs)
	h.wg.Add(1)
	h.mu.Unlock()

	go func() {
		defer h.wg.Done()
		<-proc.Exited()
		h.crashed(hs, gen, proc.Reason())
	}()
	for _, n := range notes {
		h.plog(id, "inout: %s", n)
	}
	if dropped > 0 {
		h.plog(id, "inout: %d messages dropped while it started", dropped)
	}
	h.plog(id, "inout: started")
	h.o.Changed()
}

// subscriptions is the events of names that the plugin may hear, and a
// line for each it may not.
func subscriptions(granted, names []string) (map[string]bool, []string) {
	subs := map[string]bool{}
	var notes []string
	for _, n := range names {
		perm, known := EventPermission[n]
		switch {
		case !known:
			notes = append(notes, fmt.Sprintf("left out %s: no such event", n))
		case !permitted(granted, perm):
			notes = append(notes, fmt.Sprintf("left out %s: needs %s", n, perm))
		default:
			subs[n] = true
		}
	}
	return subs, notes
}

// flush sends hs's pending messages, in order, to its now running process.
// Called with h.mu held; nothing here waits on the plugin.
func (h *Host) flush(hs *hosted) {
	peer := hs.proc.Peer()
	for _, o := range hs.pending {
		switch {
		case o.reply != nil:
			select {
			case <-o.done:
				continue // its caller gave up
			default:
			}
			wait, err := peer.Begin(o.method, o.params, o.onSent)
			o.reply <- begun{wait, err}
		case o.event && !hs.subs[o.method]:
		default:
			// A failure means it is going; its watcher reports that.
			_ = peer.Notify(o.method, o.params)
		}
	}
	hs.pending, hs.dropped = nil, 0
}

// queue adds o to hs's pending list, unless the list is full. Called with
// h.mu held.
func (h *Host) queue(hs *hosted, o outgoing) bool {
	if len(hs.pending) >= QueueLimit {
		hs.dropped++
		return false
	}
	hs.pending = append(hs.pending, o)
	return true
}

func (h *Host) current(hs *hosted, gen int) bool {
	return h.plugins[hs.p.Manifest.ID] == hs && hs.gen == gen
}

// crashed handles an exit nobody asked for, or a failed start: it restarts
// the plugin after its backoff, or stops it for good.
func (h *Host) crashed(hs *hosted, gen int, why string) {
	h.mu.Lock()
	if h.closed || !h.current(hs, gen) {
		h.mu.Unlock()
		return
	}
	id := hs.p.Manifest.ID
	hs.proc, hs.subs = nil, nil
	hs.why = why
	hs.gen++
	wait, stop := hs.crashes.record(time.Now())
	if stop {
		n := len(hs.crashes.at)
		line := fmt.Sprintf("%s stopped after %d crashes: inout plugin doctor %s", displayName(hs.p.Manifest), n, id)
		if hs.p.Builtin {
			// InOut's own: nothing to install or doctor, so said in its words.
			line = fmt.Sprintf("%s stopped working after %d crashes", displayName(hs.p.Manifest), n)
		}
		hs.state, hs.stopped = StateStopped, line
		failed, dropped := hs.pending, hs.dropped
		hs.pending, hs.dropped = nil, 0
		h.mu.Unlock()

		failAll(failed, errors.New(line))
		h.o.Gone(id)
		h.o.Logf("plugin %s stopped after %d crashes: %s", id, n, why)
		h.plog(id, "inout: crashed: %s", why)
		if dropped > 0 {
			h.plog(id, "inout: %d messages dropped while it restarted", dropped)
		}
		h.plog(id, "inout: stopped after %d crashes", n)
		h.o.Say(line)
		h.o.Changed()
		return
	}
	hs.state = StateStarting
	g := hs.gen
	hs.timer = time.AfterFunc(wait, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if !h.closed && h.current(hs, g) {
			h.launch(hs)
		}
	})
	h.mu.Unlock()

	h.o.Gone(id)
	h.o.Logf("plugin %s crashed, starting it again in %v: %s", id, wait, why)
	h.plog(id, "inout: crashed, starting again in %v: %s", wait, why)
	h.o.Changed()
}

// failAll answers every waiting request in pending with err.
func failAll(pending []outgoing, err error) {
	for _, o := range pending {
		if o.reply != nil {
			o.reply <- begun{err: err}
		}
	}
}

// Catalogue is what the accepted plugins add.
func (h *Host) Catalogue() Catalogue {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cat
}

// State is plugin id's state (idle, starting, running, stopped or refused)
// and why: the last crash's reason, or the refusal. An id the host doesn't
// know gives "".
func (h *Host) State(id string) (state, why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if hs := h.plugins[id]; hs != nil {
		return hs.state, hs.why
	}
	for _, r := range h.cat.Refused {
		if r.ID == id {
			return StateRefused, r.Reason
		}
	}
	return "", ""
}

// PerPlugin is an event's params that differ by plugin: Event calls it with
// each plugin's id it sends the event to.
type PerPlugin func(plugin string) any

// Event sends event name to every running plugin that subscribed to it and
// holds its permission, and starts each idle one activated by it. Never
// blocks.
func (h *Host) Event(name string, params any) { h.event("", name, params) }

// EventTo is Event for plugin id alone.
func (h *Host) EventTo(id, name string, params any) { h.event(id, name, params) }

// event is Event for plugin only, or for every plugin when that's "".
func (h *Host) event(only, name string, params any) {
	perm, known := EventPermission[name]
	if !known {
		return
	}
	h.mu.Lock()
	launched := false
	for _, p := range h.cat.Plugins {
		hs := h.plugins[p.Manifest.ID]
		if hs == nil || only != "" && p.Manifest.ID != only {
			continue
		}
		allowed := permitted(hs.p.Installed.Granted, perm)
		params := params
		if f, ok := params.(PerPlugin); ok {
			params = f(p.Manifest.ID)
		}
		switch hs.state {
		case StateRunning:
			if allowed && hs.subs[name] {
				_ = hs.proc.Peer().Notify(name, params)
			}
		case StateIdle:
			if !slices.Contains(hs.p.Manifest.Activation, "event:"+name) || !h.launch(hs) {
				continue
			}
			launched = true
			fallthrough
		case StateStarting:
			// A restart takes only what its last start subscribed to; a
			// first start's subscriptions aren't known yet.
			if allowed && (hs.lastSubs == nil || hs.lastSubs[name]) {
				h.queue(hs, outgoing{method: name, params: params, event: true})
			}
		}
	}
	h.mu.Unlock()
	if launched {
		h.o.Changed()
	}
}

// Answering is the running plugins that answer method, one of AskPermission's,
// and hold the permission it takes.
func (h *Host) Answering(method string) []string {
	perm, known := AskPermission[method]
	if !known {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, p := range h.cat.Plugins {
		hs := h.plugins[p.Manifest.ID]
		if hs != nil && hs.state == StateRunning && slices.Contains(hs.answers, method) && permitted(hs.p.Installed.Granted, perm) {
			out = append(out, p.Manifest.ID)
		}
	}
	return out
}

// Send sends plugin one of its own notifications (command/run,
// panel/opened and the like), starting it first for command/run and
// panel/opened. A stopped plugin gives its stopped line.
func (h *Host) Send(plugin, method string, params any) error {
	h.mu.Lock()
	hs, err := h.find(plugin)
	if err != nil {
		h.mu.Unlock()
		return err
	}
	launched := false
	switch hs.state {
	case StateRunning:
		err = hs.proc.Peer().Notify(method, params)
		h.mu.Unlock()
		return err
	case StateIdle:
		if method != "command/run" && method != "panel/opened" {
			h.mu.Unlock()
			return nil // nothing to tell a plugin that isn't running
		}
		launched = h.launch(hs)
	}
	if !h.queue(hs, outgoing{method: method, params: params}) {
		err = fmt.Errorf("%s is starting and has too much waiting for it", displayName(hs.p.Manifest))
	}
	h.mu.Unlock()
	if launched {
		h.o.Changed()
	}
	return err
}

// find is plugin's hosted entry, or the error to give for it: its stopped
// line, its refusal, or that there's no such plugin. Called with h.mu held.
func (h *Host) find(plugin string) (*hosted, error) {
	hs := h.plugins[plugin]
	if hs == nil {
		for _, r := range h.cat.Refused {
			if r.ID == plugin {
				return nil, fmt.Errorf("plugin %s was refused: %s", plugin, r.Reason)
			}
		}
		if h.closed {
			return nil, errors.New("InOut is stopping")
		}
		return nil, fmt.Errorf("no plugin %s", plugin)
	}
	if hs.state == StateStopped {
		return nil, errors.New(hs.stopped)
	}
	return hs, nil
}

// Request sends plugin a request and waits for its answer, starting the
// plugin first if need be. The limit is ctx's, or RequestWait when ctx has
// none; past it the answer is "<Name> didn't answer in time".
func (h *Host) Request(ctx context.Context, plugin, method string, params any) (json.RawMessage, error) {
	return h.request(ctx, plugin, method, params, nil)
}

// request is Request that tells onSent the request's id before it is sent.
// onSent may run with the host's lock held, so it must not call the host.
func (h *Host) request(ctx context.Context, plugin, method string, params any, onSent func(id int64)) (json.RawMessage, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, RequestWait)
		defer cancel()
	}
	h.mu.Lock()
	hs, err := h.find(plugin)
	if err != nil {
		h.mu.Unlock()
		return nil, err
	}
	name := displayName(hs.p.Manifest)
	gaveUp := func() error {
		if errors.Is(ctx.Err(), context.Canceled) {
			return &Error{CodeTimedOut, "the call was cancelled before " + name + " answered"}
		}
		return &Error{CodeTimedOut, name + " didn't answer in time"}
	}
	timedOut := func(err error) error {
		var e *Error
		if errors.As(err, &e) && e.Code == CodeTimedOut {
			return gaveUp()
		}
		return err
	}
	if hs.state == StateRunning {
		wait, err := hs.proc.Peer().Begin(method, params, onSent)
		h.mu.Unlock()
		if err != nil {
			return nil, err
		}
		res, err := wait(ctx)
		return res, timedOut(err)
	}
	launched := false
	if hs.state == StateIdle {
		launched = h.launch(hs)
	}
	reply := make(chan begun, 1)
	queued := h.queue(hs, outgoing{method: method, params: params, reply: reply, done: ctx.Done(), onSent: onSent})
	h.mu.Unlock()
	if launched {
		h.o.Changed()
	}
	if !queued {
		return nil, fmt.Errorf("%s is starting and has too much waiting for it", name)
	}
	if requestQueued != nil {
		requestQueued(ctx)
	}
	select {
	case b := <-reply:
		if b.err != nil {
			return nil, b.err
		}
		res, err := b.wait(ctx)
		return res, timedOut(err)
	case <-ctx.Done():
		// flush checks done and sends under the lock, so once we hold it
		// the request has either been sent (and its reply is waiting) or
		// never will be. One that was sent must be waited for, which
		// forgets it in the peer.
		h.mu.Lock()
		var b begun
		select {
		case b = <-reply:
		default:
		}
		h.mu.Unlock()
		if b.wait != nil {
			res, err := b.wait(ctx)
			return res, timedOut(err)
		}
		return nil, gaveUp()
	}
}

// CallTool sends a Claude's tool call to the plugin whose tool it is,
// starting the plugin if need be, and waits up to MCPToolWait from now for
// its answer (MCP content and isError, as it sent them). A stopped plugin
// gives its stopped line, and one that goes with the call open fails it at
// once with its reason.
func (h *Host) CallTool(ctx context.Context, call MCPCall) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, MCPToolWait)
	defer cancel()
	p, _, ok := h.Catalogue().Tool(call.Tool)
	if !ok {
		return nil, fmt.Errorf("no plugin has the tool %s", call.Tool)
	}
	id, name := p.Manifest.ID, displayName(p.Manifest)
	if len(call.Args) == 0 {
		call.Args = json.RawMessage("{}")
	}
	entry := &call
	sent := false
	res, err := h.request(ctx, id, "mcp/call", call, func(n int64) {
		h.openMu.Lock()
		defer h.openMu.Unlock()
		if h.open[id] == nil {
			h.open[id] = map[int64]*MCPCall{}
		}
		h.open[id][n] = entry
		sent = true
	})
	h.openMu.Lock()
	for n, c := range h.open[id] {
		if c == entry {
			delete(h.open[id], n)
		}
	}
	wasSent := sent
	h.openMu.Unlock()
	var e *Error
	if err != nil && wasSent && !errors.As(err, &e) {
		// Not an answer and not a timeout: the plugin went with the call
		// open. Its reason's first line; the rest is in its log.
		why, _, _ := strings.Cut(err.Error(), "\n")
		return nil, fmt.Errorf("%s stopped: %s", name, why)
	}
	return res, err
}

// OpenCall is the mcp/call with this id that the host sent plugin and
// hasn't had answered.
func (h *Host) OpenCall(plugin string, id int64) (MCPCall, bool) {
	h.openMu.Lock()
	defer h.openMu.Unlock()
	if c := h.open[plugin][id]; c != nil {
		return *c, true
	}
	return MCPCall{}, false
}

// Closed says Stop has been called: nothing more is sent to any plugin.
func (h *Host) Closed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed
}

// Stop stops every plugin at once and returns when they have all gone.
func (h *Host) Stop() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		h.wg.Wait()
		return
	}
	h.closed = true
	var procs []*Process
	var failed []outgoing
	for _, hs := range h.plugins {
		hs.gen++
		if hs.timer != nil {
			hs.timer.Stop()
		}
		failed = append(failed, hs.pending...)
		hs.pending = nil
		if hs.proc != nil {
			procs = append(procs, hs.proc)
		} else if hs.giveUp != nil {
			hs.giveUp()
		}
	}
	h.mu.Unlock()

	failAll(failed, errors.New("InOut is stopping"))
	var wg sync.WaitGroup
	for _, p := range procs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Stop()
		}()
	}
	wg.Wait()
	h.wg.Wait()
}

// handlers serve the calls of plugin m, granted granted.
func (h *Host) handlers(m *Manifest, granted []string) Handlers {
	id := m.ID
	serve := func(method string, params json.RawMessage) (any, error) {
		perm, known := MethodPermission[method]
		if !known {
			return nil, &Error{CodeNoMethod, "no such method: " + method}
		}
		if also := MethodAlsoPermitted[method]; !permitted(granted, perm) && (also == "" || !permitted(granted, also)) {
			return nil, &Error{CodeNotPermitted, fmt.Sprintf("%s needs the %s permission", method, perm)}
		}
		if method == "log" {
			return h.serveLog(id, params)
		}
		if slices.Contains(panelMethods, method) {
			var p struct {
				Panel string `json:"panel"`
			}
			if len(params) > 0 {
				if err := json.Unmarshal(params, &p); err != nil {
					return nil, &Error{CodeBadParams, err.Error()}
				}
			}
			if p.Panel == "" {
				return nil, &Error{CodeBadParams, method + " needs a panel"}
			}
			if !m.hasPanel(p.Panel) {
				return nil, &Error{CodeNoSuchThing, fmt.Sprintf("%s has no panel %q", displayName(m), p.Panel)}
			}
		}
		if slices.Contains(spaceMethods, method) {
			var p struct {
				Space string `json:"space"`
			}
			if len(params) > 0 {
				if err := json.Unmarshal(params, &p); err != nil {
					return nil, &Error{CodeBadParams, err.Error()}
				}
			}
			if p.Space == "" {
				return nil, &Error{CodeBadParams, method + " needs a space"}
			}
			if !m.hasSpace(p.Space) {
				return nil, &Error{CodeNoSuchThing, fmt.Sprintf("%s has no space %q", displayName(m), p.Space)}
			}
		}
		if slices.Contains(listMethods, method) {
			var p struct {
				List string `json:"list"`
			}
			if len(params) > 0 {
				if err := json.Unmarshal(params, &p); err != nil {
					return nil, &Error{CodeBadParams, err.Error()}
				}
			}
			if p.List == "" {
				return nil, &Error{CodeBadParams, method + " needs a list"}
			}
			if !m.hasList(p.List) {
				return nil, &Error{CodeNoSuchThing, fmt.Sprintf("%s has no list %q", displayName(m), p.List)}
			}
		}
		fn := h.o.Methods[method]
		if fn == nil {
			return nil, &Error{CodeNoMethod, "no such method: " + method}
		}
		return fn(Caller{Plugin: id, Granted: slices.Clone(granted)}, params)
	}
	return Handlers{
		Request: serve,
		Notification: func(method string, params json.RawMessage) {
			if _, err := serve(method, params); err != nil {
				h.plog(id, "inout: notification %s: %v", method, err)
			}
		},
		Logf: func(format string, args ...any) { h.plog(id, "inout: "+format, args...) },
	}
}

var logLevels = []string{"info", "warn", "error"}

// serveLog writes a plugin's log call into its log, as one line.
func (h *Host) serveLog(id string, params json.RawMessage) (any, error) {
	var p struct {
		Level string `json:"level"`
		Text  string `json:"text"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &Error{CodeBadParams, err.Error()}
	}
	if !slices.Contains(logLevels, p.Level) {
		return nil, &Error{CodeBadParams, fmt.Sprintf("level %q: want info, warn or error", p.Level)}
	}
	h.plog(id, "%s: %s", p.Level, strings.Join(strings.Fields(p.Text), " "))
	return nil, nil
}

// plog appends one line to plugin id's log.
func (h *Host) plog(id, format string, args ...any) {
	line := strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", "\n  ")
	h.logMu.Lock()
	defer h.logMu.Unlock()
	path := paths.PluginLog(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), line)
}

// displayName is the plugin's name, as the strip says it.
func displayName(m *Manifest) string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}
