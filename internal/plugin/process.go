package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/starting"
)

// The time limits, queue size and backoff the spec fixes. Package variables
// so tests can shorten them; read when a process starts or is stopped.
var (
	// InitWait is how long a plugin has to answer initialize. Past it, it has
	// crashed.
	InitWait = 5*time.Second + starting.Stall
	// ShutdownWait is how long a plugin has after shutdown before SIGTERM,
	// and after SIGTERM before SIGKILL.
	ShutdownWait = 2 * time.Second
	// Backoff is the wait before each restart after a crash. One crash more
	// than it holds stops the plugin.
	Backoff = []time.Duration{time.Second, 2 * time.Second}
	// CrashWindow is how long a crash counts towards stopping a plugin.
	CrashWindow = 5 * time.Minute
	// QueueLimit is how many messages may wait to be written to a plugin
	// before it is stopped.
	QueueLimit = 1000
)

// outputGrace is how long the process and its stdout may outlive each other
// before the host gives up on the other: a plugin that closes its stdout but
// keeps running is ended, and an exit isn't held up by a child that still
// has the pipe open.
const outputGrace = 500 * time.Millisecond

// stderrLines is how many of a plugin's last stderr lines go in its reason.
const stderrLines = 20

// InitParams are the initialize request's params. Start fills the API
// levels, Plugin, PluginDir and DataDir when they're left empty.
type InitParams struct {
	API           int               `json:"api"`
	APICompatible int               `json:"apiCompatible"`
	InOut         string            `json:"inout"`
	Plugin        string            `json:"plugin"`
	Granted       []string          `json:"granted"`
	PluginDir     string            `json:"pluginDir"`
	DataDir       string            `json:"dataDir"`
	Settings      json.RawMessage   `json:"settings"`
	TokenUse      string            `json:"tokenUse"` // "low" or "high"
	Theme         map[string]string `json:"theme"`
	// Asks are the requests a plugin can say it answers..
	Asks []string `json:"asks"`
	// Placed is that a tab record always says who put the tab where it is, so
	// one with none is one InOut doesn't know of. Start sets it.
	Placed bool `json:"placed"`
}

// InitResult is a plugin's answer to initialize.
type InitResult struct {
	API       int      `json:"api"`
	Subscribe []string `json:"subscribe"`
	// Answers are those of InitParams' Asks it answers.
	Answers []string `json:"answers,omitempty"`
}

// Launch is everything Start needs to run one plugin.
type Launch struct {
	Manifest *Manifest
	DataDir  string
	LogPath  string // its stderr is appended here
	// Env is the environment it starts from; INOUT_* variables but
	// INOUT_DECISIONS_DIR are always taken out. nil means os.Environ().
	Env      []string
	Init     InitParams
	Handlers Handlers
	// Began and Ended, when set, are told its process id: once it has started,
	// and once it and its process group have gone.
	Began, Ended func(pid int)
	// Stop, when set, is closed to give up on it before it has answered
	// initialize.
	Stop <-chan struct{}
}

// Process is one running plugin process and the peer that talks to it.
type Process struct {
	cmd    *exec.Cmd
	peer   *Peer
	stdin  *os.File
	stdout *os.File
	limit  int
	ended  func(pid int) // Launch.Ended

	initID     atomic.Int64  // the initialize call's id, once sent
	ready      chan struct{} // closed once Start has accepted initialize's answer
	initFailed chan struct{} // closed when Start gives up
	stopping   atomic.Bool
	reaped     chan struct{} // closed as soon as Wait returns
	exited     chan struct{} // closed once it has gone and its peer is closed

	logPath string
	logFrom int64 // where this run's stderr starts in the log

	mu     sync.Mutex
	why    string // set by whoever ended it, before it went
	reason string // set once it has gone

	qmu     sync.Mutex
	qcond   *sync.Cond
	queue   [][]byte
	qclosed bool
}

// Start runs the plugin and has it answer initialize. On any failure the
// process is gone by the time Start returns.
func Start(l Launch) (*Process, InitResult, error) {
	m := l.Manifest
	argv := m.Argv(m.Run.Command)
	if len(argv) == 0 {
		return nil, InitResult{}, errors.New("its manifest has no run.command")
	}
	if err := os.MkdirAll(l.DataDir, 0o755); err != nil {
		return nil, InitResult{}, fmt.Errorf("make its data folder: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(l.LogPath), 0o755); err != nil {
		return nil, InitResult{}, fmt.Errorf("make its log's folder: %w", err)
	}
	logf, err := os.OpenFile(l.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, InitResult{}, fmt.Errorf("open its log: %w", err)
	}
	defer logf.Close()
	from, _ := logf.Seek(0, io.SeekEnd)

	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, InitResult{}, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, InitResult{}, err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = m.Dir
	cmd.Env = pluginEnv(l)
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = logf
	// Its own process group, so signals reach anything it started too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	inR.Close()
	outW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		return nil, InitResult{}, fmt.Errorf("start %s: %w", argv[0], err)
	}
	if l.Began != nil {
		l.Began(cmd.Process.Pid)
	}

	p := &Process{
		cmd:        cmd,
		stdin:      inW,
		stdout:     outR,
		limit:      QueueLimit,
		ended:      l.Ended,
		ready:      make(chan struct{}),
		initFailed: make(chan struct{}),
		reaped:     make(chan struct{}),
		exited:     make(chan struct{}),
		logPath:    l.LogPath,
		logFrom:    from,
	}
	p.qcond = sync.NewCond(&p.qmu)
	h := p.gate(l.Handlers)
	h.Answer = p.enqueueAnswer
	p.peer = NewPeer(p.enqueue, h)
	readDone := make(chan struct{})
	go p.write()
	go p.read(readDone)
	go p.wait(readDone)

	res, err := p.initialize(l)
	if err != nil {
		close(p.initFailed)
		p.Kill()
		return nil, InitResult{}, err
	}
	close(p.ready)
	return p, res, nil
}

// decisionsDir is where decisions are kept when it isn't the user's own folder.
// Without it, a plugin in a trial InOut would use theirs.
const decisionsDir = "INOUT_DECISIONS_DIR="

// pluginEnv is the launch's environment less every INOUT_* variable but
// decisionsDir, plus the plugin's own and its manifest's run.env.
func pluginEnv(l Launch) []string {
	base := l.Env
	if base == nil {
		base = os.Environ()
	}
	var env []string
	for _, kv := range base {
		if !strings.HasPrefix(kv, "INOUT_") || strings.HasPrefix(kv, decisionsDir) {
			env = append(env, kv)
		}
	}
	m := l.Manifest
	env = append(env,
		"INOUT_PLUGIN_ID="+m.ID,
		"INOUT_PLUGIN_DIR="+m.Dir,
		"INOUT_PLUGIN_DATA="+l.DataDir,
		"INOUT_PLUGIN_API="+strconv.Itoa(APILevel),
	)
	for _, k := range slices.Sorted(maps.Keys(m.Run.Env)) {
		env = append(env, k+"="+m.Run.Env[k])
	}
	return env
}

// gate refuses the plugin's requests, and drops its notifications, when
// they were sent before it answered initialize. Whether they were is decided
// as each is read (Handlers.Refuse), in order with the answer. One sent after
// answering waits until Start has accepted the answer, then is served, or
// refused if Start turned the plugin down.
func (p *Process) gate(h Handlers) Handlers {
	notReady := &Error{CodeNotReady, "initialize hasn't been answered yet"}
	out := h
	out.Refuse = func(method string) *Error {
		id := p.initID.Load()
		if id == 0 || slices.Contains(p.peer.Pending(), id) {
			return notReady
		}
		return nil
	}
	accepted := func() bool {
		select {
		case <-p.ready:
			return true
		case <-p.initFailed:
		case <-p.exited:
		}
		return false
	}
	out.Request = func(method string, params json.RawMessage) (any, error) {
		if !accepted() {
			return nil, notReady
		}
		if h.Request == nil {
			return nil, &Error{CodeNoMethod, "no such method: " + method}
		}
		return h.Request(method, params)
	}
	out.Notification = func(method string, params json.RawMessage) {
		if !accepted() {
			if h.Logf != nil {
				h.Logf("plugin notification %s dropped: initialize wasn't accepted", method)
			}
			return
		}
		if h.Notification != nil {
			h.Notification(method, params)
		}
	}
	return out
}

func (p *Process) initialize(l Launch) (InitResult, error) {
	params := l.Init
	params.Placed = true
	if params.API == 0 {
		params.API = APILevel
	}
	if params.APICompatible == 0 {
		params.APICompatible = APICompatible
	}
	if params.Plugin == "" {
		params.Plugin = l.Manifest.ID
	}
	if params.PluginDir == "" {
		params.PluginDir = l.Manifest.Dir
	}
	if params.DataDir == "" {
		params.DataDir = l.DataDir
	}
	if params.Granted == nil {
		params.Granted = []string{}
	}
	if len(params.Settings) == 0 {
		params.Settings = json.RawMessage("{}")
	}
	if params.Theme == nil {
		params.Theme = map[string]string{}
	}

	wait := InitWait
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	go func() {
		select {
		case <-l.Stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	raw, err := p.peer.CallID(ctx, "initialize", params, func(id int64) { p.initID.Store(id) })
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Code == CodeTimedOut {
			return InitResult{}, fmt.Errorf("it didn't answer initialize within %v", wait)
		}
		return InitResult{}, fmt.Errorf("it didn't answer initialize: %w", err)
	}
	var res InitResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return InitResult{}, fmt.Errorf("its answer to initialize isn't one: %w", err)
	}
	if res.API < APICompatible || res.API > APILevel {
		return InitResult{}, fmt.Errorf("it speaks plugin API %d; this InOut speaks %d to %d", res.API, APICompatible, APILevel)
	}
	return res, nil
}

// Peer is the JSON-RPC peer talking to the process. It is closed, failing
// every waiting call with Reason, the moment the process goes.
func (p *Process) Peer() *Peer { return p.peer }

// Exited is closed once the process has gone and its peer is closed.
func (p *Process) Exited() <-chan struct{} { return p.exited }

// Reason is why the process went, then the last lines of its stderr. It is
// empty while it runs.
func (p *Process) Reason() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reason
}

// Stop asks the process to shut down, then sends SIGTERM after ShutdownWait
// and SIGKILL after another. It returns once the process has gone.
func (p *Process) Stop() {
	wait := ShutdownWait
	p.stopping.Store(true)
	p.setWhy("it was asked to stop")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		p.peer.Call(ctx, "shutdown", nil)
	}()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		select {
		case <-p.exited:
			return
		case <-time.After(wait):
		}
		p.signal(sig)
	}
	<-p.exited
}

// Kill ends the process with SIGKILL and returns once it has gone.
func (p *Process) Kill() {
	p.setWhy("it was killed")
	p.signal(syscall.SIGKILL)
	<-p.exited
}

// fail ends the process for why, without waiting.
func (p *Process) fail(why string) {
	p.setWhy(why)
	p.signal(syscall.SIGKILL)
}

func (p *Process) setWhy(why string) {
	p.mu.Lock()
	if p.why == "" {
		p.why = why
	}
	p.mu.Unlock()
}

// signal sends sig to the process's group, unless it has already been
// reaped (its pid may then belong to something else).
func (p *Process) signal(sig syscall.Signal) {
	select {
	case <-p.reaped:
		return
	default:
	}
	pid := p.cmd.Process.Pid
	syscall.Kill(-pid, sig)
	syscall.Kill(pid, sig)
}

// enqueue is the peer's send: the line waits for the writer. A queue that
// reaches its limit ends the process.
func (p *Process) enqueue(line []byte) error {
	p.qmu.Lock()
	if p.qclosed {
		p.qmu.Unlock()
		return errors.New("the plugin has gone")
	}
	p.queue = append(p.queue, line)
	full := len(p.queue) >= p.limit
	p.qmu.Unlock()
	p.qcond.Broadcast() // the writer and answers waiting for room share it
	if full {
		p.fail("its queue filled")
		return errors.New("its queue filled")
	}
	return nil
}

// enqueueAnswer is the peer's send for its answers to the plugin's own
// calls. While half the queue is taken it waits for room rather than
// ending the process: a plugin that sends calls faster than it reads their
// answers is slowed down (its calls wait behind this one), and the other
// half is left for what the server sends it. An answer that waits
// RequestWait with no room is a plugin that has stopped reading, which is
// ended as "its queue filled".
func (p *Process) enqueueAnswer(line []byte) error {
	deadline := time.Now().Add(RequestWait)
	wake := time.AfterFunc(RequestWait, func() {
		p.qmu.Lock()
		p.qmu.Unlock() // so the broadcast can't land between a check and Wait
		p.qcond.Broadcast()
	})
	defer wake.Stop()
	p.qmu.Lock()
	for len(p.queue) >= max(p.limit/2, 1) && !p.qclosed {
		if !time.Now().Before(deadline) {
			p.qmu.Unlock()
			p.fail("its queue filled")
			return errors.New("its queue filled")
		}
		p.qcond.Wait()
	}
	p.qmu.Unlock()
	return p.enqueue(line)
}

// write drains the queue into the process's stdin, one line at a time.
func (p *Process) write() {
	for {
		p.qmu.Lock()
		for len(p.queue) == 0 && !p.qclosed {
			p.qcond.Wait()
		}
		if p.qclosed {
			p.qmu.Unlock()
			return
		}
		line := p.queue[0]
		p.queue[0] = nil
		p.queue = p.queue[1:]
		p.qmu.Unlock()
		p.qcond.Broadcast() // an answer may be waiting for room
		if _, err := p.stdin.Write(line); err != nil {
			// It stopped reading for good; wait sees it go.
			p.qmu.Lock()
			p.queue = nil
			p.qmu.Unlock()
			p.qcond.Broadcast()
			return
		}
	}
}

// read serves the process's stdout. If it ends with the process still
// running, the process has outputGrace to exit before it's ended, unless it
// is being stopped, when Stop's own escalation decides.
func (p *Process) read(done chan<- struct{}) {
	p.peer.Serve(p.stdout)
	close(done)
	select {
	case <-p.exited:
		return
	case <-time.After(outputGrace):
	}
	if !p.stopping.Load() {
		p.fail("it closed its output")
	}
}

// wait reaps the process, then closes its peer with the reason so waiting
// calls fail at once.
func (p *Process) wait(readDone <-chan struct{}) {
	err := p.cmd.Wait()
	close(p.reaped)
	// Anything it started goes with it. While its group has members the
	// group's id can't be reused, so this can't reach a stranger.
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	if p.ended != nil {
		p.ended(p.cmd.Process.Pid)
	}
	// Let the reader take what it wrote before going, so an answer it sent
	// just before exiting still counts; then stop reading regardless.
	select {
	case <-readDone:
	case <-time.After(outputGrace):
	}
	p.stdout.Close()
	p.mu.Lock()
	why := p.why
	p.mu.Unlock()
	if why == "" {
		why = describeExit(err)
	}
	if tail := lastLines(p.logPath, p.logFrom, stderrLines); tail != "" {
		why += "\n" + tail
	}
	p.mu.Lock()
	p.reason = why
	p.mu.Unlock()
	p.peer.Close(errors.New(why))

	p.qmu.Lock()
	p.qclosed = true
	p.queue = nil
	p.qmu.Unlock()
	p.qcond.Broadcast()
	p.stdin.Close()
	close(p.exited)
}

// describeExit says how a process ended.
func describeExit(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return "it was ended by a signal (" + ws.Signal().String() + ")"
		}
		return fmt.Sprintf("it exited with status %d", ee.ExitCode())
	}
	if err != nil {
		return "it went: " + err.Error()
	}
	return "it exited with status 0"
}

// lastLines is the last n lines written to path from offset from on.
func lastLines(path string, from int64, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	// The last 64 KiB is plenty for 20 lines worth reading.
	if start := st.Size() - 64<<10; start > from {
		from = start
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// crashes counts a plugin's recent crashes to choose its backoff.
type crashes struct {
	at []time.Time
}

// record notes a crash at now. It says how long to wait before starting the
// plugin again, or to stop it: crashes older than CrashWindow are forgotten,
// the first waits Backoff[0], the second Backoff[1], and one more stops it.
func (c *crashes) record(now time.Time) (wait time.Duration, stop bool) {
	kept := c.at[:0]
	for _, t := range c.at {
		if now.Sub(t) <= CrashWindow {
			kept = append(kept, t)
		}
	}
	c.at = append(kept, now)
	if len(c.at) > len(Backoff) {
		return 0, true
	}
	return Backoff[len(c.at)-1], false
}
