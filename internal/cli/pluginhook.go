package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/unseen"
)

// hookKillWait is how long a hook's program gets, after it is killed at its
// timeout, for anything it started to let go of its output.
const hookKillWait = 200 * time.Millisecond

// tookWait is how long a busy server has to take in how the hooks took a reply
// that asks something: without it, one sent back is flagged as well.
const tookWait = 2 * time.Second

// hookReply is the part of a plugin hook's output InOut reads.
type hookReply struct {
	HookSpecificOutput struct {
		AdditionalContext        string `json:"additionalContext"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// PluginHook is `inout plugin-hook`, which Claude Code runs for PreToolUse,
// Stop and SessionStart events with the event's JSON on stdin. In an InOut
// tab it runs the claudeHooks of the turned-on plugins that declare one for
// the event (and a matcher that is empty or the tool's name), in parallel,
// each in its plugin's folder with the event on its stdin and killed at its
// timeout, and prints one hook output for Claude Code: every plugin's
// additionalContext joined by a blank line in install order, the first
// permissionDecision of deny with its reason, or the first block with its
// reason. What isn't one JSON object is dropped, and what the event can't use
// is left out: a Stop takes a block, a SessionStart takes context, a
// PreToolUse takes context and a deny. It reads plugins.json and the
// manifests from disk. It calls the server only after a Stop: to say that a
// block has the session go on, or whoever waits for it would be told it has
// finished, and how a reply that asks the user something was taken. It always returns 0 and
// prints nothing else: anything on stdout changes what Claude does.
func PluginHook(stdin io.Reader, stdout io.Writer, env func(string) string) int {
	tab := env("INOUT_TAB_ID")
	if tab == "" || env("FLOATTERM_TAB_ID") != "" {
		return 0
	}
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	ev, err := claude.ParseEvent(bytes.NewReader(raw))
	if err != nil || !slices.Contains(pluginHookEvents, ev.Name) {
		return 0
	}
	runs := hooksFor(ev)
	if len(runs) == 0 {
		return 0
	}
	replies := make([]*hookReply, len(runs))
	var wg sync.WaitGroup
	for i, r := range runs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i] = r.run(raw, tab)
		}()
	}
	wg.Wait()
	writePluginHookOutput(stdout, ev.Name, replies)
	if ev.Name == "Stop" && ev.AgentID == "" {
		kept := slices.ContainsFunc(replies, func(r *hookReply) bool { return r != nil && r.Decision == "block" })
		if ev.InChat != nil {
			ctx, cancel := context.WithTimeout(context.Background(), tookWait)
			defer cancel()
			call(ctx, "stop-took", tab, map[string]any{"key": ev.InChat.Key, "kept": kept}, nil)
		}
		if kept {
			ctx, cancel := context.WithTimeout(context.Background(), forumWait)
			defer cancel()
			call(ctx, "goes-on", tab, nil, nil)
		}
	}
	return 0
}

// hookRun is one hook of one plugin, ready to run.
type hookRun struct {
	m    *plugin.Manifest
	hook plugin.ClaudeHook
}

// hooksFor is the hooks to run for ev: those of each built-in that isn't turned
// off, by id, then of each turned-on plugin that was granted claude.hooks, in
// install order. A plugin whose manifest can't be read is left out.
func hooksFor(ev claude.Event) []hookRun {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		return nil
	}
	var runs []hookRun
	add := func(m *plugin.Manifest) {
		for _, h := range m.ClaudeHooks {
			if h.Event == ev.Name && (h.Matcher == "" || h.Matcher == ev.ToolName) {
				runs = append(runs, hookRun{m, h})
			}
		}
	}
	for _, b := range plugin.Builtins() {
		if in, listed := reg.Plugins[b.ID]; listed && !in.Enabled {
			continue
		}
		if m, err := plugin.BuiltinManifest(b); err == nil {
			add(m)
		}
	}
	for _, id := range reg.IDs {
		in := reg.Plugins[id]
		if !in.Enabled || plugin.IsBuiltin(id) || !slices.Contains(in.Granted, "claude.hooks") {
			continue
		}
		m, err := plugin.ReadManifest(paths.PluginDir(id))
		if err != nil || m.ID != id || refused(m, in) {
			continue
		}
		add(m)
	}
	return runs
}

// refused says whether the server would refuse m installed as in: an API
// level this InOut doesn't speak, or a permission the manifest declares that
// wasn't granted. It uses the same rules (plugin.Check) as the server.
func refused(m *plugin.Manifest, in plugin.Installed) bool {
	for _, p := range plugin.Check(m, in, plugin.Catalogue{}, plugin.Reserved{}) {
		if p.Refuses {
			return true
		}
	}
	return false
}

// run starts the hook's command with the event on its stdin and returns what
// it printed, or nil when it failed, ran over its timeout or printed
// something other than one JSON object.
func (r hookRun) run(event []byte, tab string) *hookReply {
	argv := r.m.Argv(r.hook.Command)
	data := paths.PluginData(r.m.ID)
	if err := os.MkdirAll(data, 0o755); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(r.hook.Timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = r.m.Dir
	cmd.Env = append(os.Environ(),
		"INOUT_PLUGIN_ID="+r.m.ID,
		"INOUT_PLUGIN_DIR="+r.m.Dir,
		"INOUT_PLUGIN_DATA="+data,
		"INOUT_TAB_ID="+tab,
	)
	cmd.Stdin = bytes.NewReader(event)
	var out bytes.Buffer
	cmd.Stdout = &out
	// Its own process group, so the kill at the timeout takes anything the
	// command started with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = hookKillWait
	err := cmd.Run()
	// Whatever the command left running goes too, so nothing outlives the
	// hook. One that holds stdout open after the command exits makes Run
	// return ErrWaitDelay; the output it did write is still whole.
	if cmd.Process != nil { // nil when the command never started
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if (err != nil && !errors.Is(err, exec.ErrWaitDelay)) || ctx.Err() != nil {
		return nil
	}
	return parseHookReply(out.Bytes())
}

// parseHookReply is out as a reply, or nil unless it is exactly one JSON
// object.
func parseHookReply(out []byte) *hookReply {
	out = bytes.TrimSpace(out)
	if len(out) == 0 || out[0] != '{' {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	var r hookReply
	if err := dec.Decode(&r); err != nil || dec.More() {
		return nil
	}
	return &r
}

// writePluginHookOutput merges the replies (nil for a plugin that gave none)
// into Claude Code's hook output for event, and prints nothing when there is
// nothing to say.
func writePluginHookOutput(w io.Writer, event string, replies []*hookReply) {
	var contexts []string
	denyReason, blockReason := "", ""
	denied, blocked := false, false
	for _, r := range replies {
		if r == nil {
			continue
		}
		h := r.HookSpecificOutput
		if h.AdditionalContext != "" {
			contexts = append(contexts, unseen.Said(h.AdditionalContext))
		}
		if !denied && h.PermissionDecision == "deny" {
			denied, denyReason = true, unseen.Said(h.PermissionDecisionReason)
		}
		if !blocked && r.Decision == "block" {
			blocked, blockReason = true, unseen.Said(r.Reason)
		}
	}
	text := strings.Join(contexts, "\n\n")

	var out any
	switch event {
	case "Stop":
		if !blocked {
			return
		}
		out = struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}{"block", blockReason}
	case "SessionStart":
		if text == "" {
			return
		}
		out = specificOutput(event, text)
	case "PreToolUse":
		if text == "" && !denied {
			return
		}
		type specific struct {
			HookEventName            string `json:"hookEventName"`
			PermissionDecision       string `json:"permissionDecision,omitempty"`
			PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
			AdditionalContext        string `json:"additionalContext,omitempty"`
		}
		s := specific{HookEventName: event, AdditionalContext: text}
		if denied {
			s.PermissionDecision, s.PermissionDecisionReason = "deny", denyReason
		}
		out = struct {
			HookSpecificOutput specific `json:"hookSpecificOutput"`
		}{s}
	default:
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(out)
}
