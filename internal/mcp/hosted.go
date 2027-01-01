package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/cli"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/toolrelay"
)

// Via is how the tools reach InOut's server, and what they're told of the
// program Claude started.
type Via struct {
	Call      cli.Caller
	Reachable func(context.Context) bool
	Folder    string // the folder that program is in, "" for this process's own
}

// Host runs the tools for a session of tab in the program every session shares
// (internal/toolshost), over conn: its Claude started a small program
// (internal/toolrelay), which passes on what each says. It returns once conn has
// closed. A panic in a tool closes conn, as it would otherwise end every session's
// tools.
func Host(ctx context.Context, tab string, env func(string) string, via Via, conn io.ReadWriteCloser) (err error) {
	defer func() {
		if p := recover(); p != nil {
			conn.Close()
			err = panicked("starting", p)
		}
	}()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s := &server{tab: tab, env: env, via: via}
	m := newServer(s)
	if s.toolsMissing || s.rulesMissing {
		go s.addToolsLater(ctx, m)
	}
	m.AddReceivingMiddleware(keyed, new(limits).middleware, guarded(tab, conn), s.lateTools)
	err = m.Run(ctx, &sdk.IOTransport{Reader: conn, Writer: conn, MaxLineLength: toolrelay.MaxMessage + 1<<10})
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
		return nil
	}
	if err != nil {
		// The library's words have some of the message in them, and this is logged.
		return errors.New("its connection ended: a message was too long, or not one InOut's tools could read")
	}
	return nil
}

type keyInCtx struct{}

// KeyOf is the key that came with the request ctx is for (see toolrelay.MetaKey), ""
// for one that had none. ok is false when ctx is for no request.
func KeyOf(ctx context.Context) (key string, ok bool) {
	key, ok = ctx.Value(keyInCtx{}).(string)
	return key, ok
}

// keyed takes a request's key out of it, for the calls that are made for it, and puts
// it in the answer. A tool's error becomes an answer that says so, as an error has
// nowhere for the key.
func keyed(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		key := ""
		if p := req.GetParams(); p != nil && !reflect.ValueOf(p).IsNil() {
			key, _ = p.GetMeta()[toolrelay.MetaKey].(string)
			delete(p.GetMeta(), toolrelay.MetaKey)
		}
		res, err := next(context.WithValue(ctx, keyInCtx{}, key), method, req)
		if key == "" {
			return res, err
		}
		switch {
		case err != nil && method == "tools/call":
			says := text(err.Error())
			says.IsError = true
			res, err = says, nil
		case err != nil || !toolrelay.NeedsKey(method):
			return res, err
		}
		meta := maps.Clone(res.GetMeta())
		if meta == nil {
			meta = map[string]any{}
		}
		meta[toolrelay.MetaKey] = key
		res.SetMeta(meta)
		return res, err
	}
}

// Every session's calls are held by one program, so each has a limit on its own.
// mostCalls run at once, and mostOthers of what else it asks, and the rest wait their
// turn. A call that would take what they hold over mostHeld is refused. That's far over
// what an agent does: it's eight of the largest messages, or two thousand small calls.
// Each counts until its answer has been sent, as a list of the tools is much larger
// than the message that asks for it.
const (
	mostCalls  = 100
	mostOthers = 16
	mostHeld   = 32 << 20
	callCosts  = 16 << 10 // at the least, whatever is in it
)

type limits struct {
	held            atomic.Int64
	once            sync.Once
	running, others chan struct{}
}

func (l *limits) middleware(next sdk.MethodHandler) sdk.MethodHandler {
	l.once.Do(func() { l.running, l.others = make(chan struct{}, mostCalls), make(chan struct{}, mostOthers) })
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		if strings.HasPrefix(method, "notifications/") {
			return next(ctx, method, req)
		}
		turn, size := l.others, int64(0)
		if call, ok := req.(*sdk.CallToolRequest); ok && call.Params != nil {
			turn, size = l.running, int64(callCosts+len(call.Params.Arguments))
		}
		if l.held.Add(size) > mostHeld && size > 0 {
			l.held.Add(-size)
			res := text("This session has too many calls under way, so nothing was done. Try again once some have been answered.")
			res.IsError = true
			return res, nil
		}
		select {
		case turn <- struct{}{}:
		case <-ctx.Done():
			l.held.Add(-size)
			return nil, ctx.Err()
		}
		// It's over once this has returned and the library has let go of ctx, which it
		// does when the answer has gone. One that's cancelled is let go of at once.
		var ends atomic.Int32
		end := func() {
			if ends.Add(1) == 2 {
				l.held.Add(-size)
				<-turn
			}
		}
		context.AfterFunc(ctx, end)
		defer end()
		return next(ctx, method, req)
	}
}

var errToolFailed = errors.New("InOut's tool failed")

// panicked is panic p as an error. It leaves out what p says, which can have some
// of the call in it.
func panicked(doing string, p any) error {
	return fmt.Errorf("InOut's tools failed (%T) at %s\n%s", p, doing, debug.Stack())
}

// guarded ends the session's connection when a request panics.
func guarded(tab string, conn io.Closer) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (res sdk.Result, err error) {
			defer func() {
				if p := recover(); p != nil {
					conn.Close()
					log.Printf("mcp: tab %s: %v", tab, panicked(method, p))
					res, err = nil, errToolFailed
				}
			}()
			return next(ctx, method, req)
		}
	}
}

// What a call to a plugin's tool the session hasn't been given is told.
const (
	stillStarting = "InOut is still starting and doesn't know this plugin's tools yet, so nothing was done. Try again in a few seconds."
	noSuchTool    = "No plugin has a tool called %q that this session can use, so nothing was done."
)

// lateTools answers a call to a plugin's tool the session hasn't been given. Its
// Claude was told the tools as it started, and may call one before these, which
// started after a restart, have them. That one isn't passed on, as the plugin's tools
// haven't been gone through yet: it could be one that's turned off (see addPluginTools).
func (s *server) lateTools(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		call, ok := req.(*sdk.CallToolRequest)
		if !ok || call.Params == nil || slices.Contains(plugin.BuiltinTools, call.Params.Name) {
			return next(ctx, method, req)
		}
		given, known := s.plugins(call.Params.Name)
		if given {
			return next(ctx, method, req)
		}
		why := stillStarting
		if known {
			why = fmt.Sprintf(noSuchTool, call.Params.Name)
		}
		res := text(why)
		res.IsError = true
		return res, nil
	}
}
