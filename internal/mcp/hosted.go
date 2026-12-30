package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"runtime/debug"
	"slices"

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
	m.AddReceivingMiddleware(guarded(tab, conn), s.lateTools)
	err = m.Run(ctx, &sdk.IOTransport{Reader: conn, Writer: conn, MaxLineLength: toolrelay.MaxMessage})
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
		return nil
	}
	return err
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

// lateTools passes a call to a tool there isn't on as a plugin's. The session
// was told the plugins' tools as it started, and after a restart they may not be
// back yet when it connects again.
func (s *server) lateTools(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		call, ok := req.(*sdk.CallToolRequest)
		if !ok || call.Params == nil || s.hasPlugins(call.Params.Name) || slices.Contains(plugin.BuiltinTools, call.Params.Name) {
			return next(ctx, method, req)
		}
		return s.pluginToolHandler(call.Params.Name)(ctx, call)
	}
}
