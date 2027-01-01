package spend

// The test here reads InOut's own code and fails when something in it could
// spend tokens without asking the tokenUse setting first. It goes by names, so
// it's there to catch a slip and not somebody hiding one. It doesn't see a
// function that asks for one thing and then spends on another, Asked where it
// should be Start, or anything outside internal and cmd.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// plainTools are programs that call no model. A call that names one of them
// in quotes needs no line in reviewed.
var plainTools = []string{"afplay", "defaults", "fc-cache", "fc-list", "git", "lsof", "osascript", "ps"}

// spot is a function with so many calls in it that start a program or put
// text in a session, and why it needn't ask first.
type spot struct {
	n   int
	why string
}

// reviewed are the functions that start a program or put text in a session
// without asking, by file and name.
var reviewed = map[string]spot{
	// Programs.
	"cmd/inout/main.go becomeSmallTools":                        {1, "becomes the small tools program, for the same session"},
	"internal/app/motion.go linuxReduceMotion":                  {1, "reads the desktop's Reduce motion"},
	"internal/app/open.go openTarget":                           {1, "opens a file or address in the user's own program"},
	"internal/builtin/decisions/check/check.go Command":         {1, "a check's claude, which Claude.Run refuses to start without a Permit"},
	"internal/builtin/decisions/pane/clipboard.go runClipboard": {1, "the clipboard's program"},
	"internal/builtin/improvements/improve.go command.run":      {1, "runs inout improve, which asks the server"},
	"internal/builtin/links/open.go startCommand":               {1, "opens a link in the user's own program"},
	"internal/builtin/run/run.go Exec":                          {1, "becomes the command the user picked"},
	"internal/claudewire/repair.go repairMCP":                   {1, "claude mcp get, which calls no model"},
	"internal/claudewire/wire.go KnowsStops":                    {1, "claude --version, which calls no model"},
	"internal/claudewire/wire.go RegisterMCP":                   {1, "claude mcp add and remove, which call no model"},
	"internal/cli/clicked.go openWith":                          {1, "opens the terminal's own address, or the terminal"},
	"internal/cli/editdraft.go openEditor":                      {1, "the user's editor"},
	"internal/cli/plugin.go pluginCmd.build":                    {1, "a plugin's build command, as the user installs it"},
	"internal/cli/pluginhook.go hookRun.run":                    {1, "a plugin's hook: plugins are told the setting"},
	"internal/client/client.go canReplace":                      {1, "inout version"},
	"internal/clipboard/clipboard.go Copy":                      {1, "the clipboard's program"},
	"internal/clipboard/clipboard.go Paste":                     {1, "the clipboard's program"},
	"internal/desktop/light.go Light":                           {1, "reads whether the desktop is light"},
	"internal/holder/holder.go Run":                             {2, "a tab's program: what opens the tab is what asks"},
	"internal/holder/reexec.go execImage":                       {1, "becomes the inout installed now"},
	"internal/holder/reexec.go probeResume":                     {1, "inout hold --can-resume"},
	"internal/holdcmd/holdcmd.go becomeSmall":                   {1, "becomes the small holder, for the same tab"},
	"internal/holderbin/holderbin.go try":                       {1, "the small holder, asked for its version"},
	"internal/oneshot/oneshot.go Run":                           {1, "calls a model, and refuses to without a Permit"},
	"internal/plugin/process.go Start":                          {1, "a plugin's program: plugins are told the setting"},
	"internal/roles/roles.go claudePlugins":                     {1, "claude plugin list, which calls no model"},
	"internal/server/clicked.go macClickable":                   {1, "terminal-notifier, which shows a notification"},
	"internal/server/sharedtools.go sharedProgram.start":        {1, "runs the sessions' InOut tools, which call no model"},
	"internal/server/update.go binaryProtocol":                  {1, "inout version"},
	"internal/server/waits.go wait.askGH":                       {1, "gh, reading only, for a wait the session set: it calls no model"},
	"internal/starting/starting.go Detached":                    {1, "InOut's own server"},
	"internal/tabprog/swap.go NewSwap":                          {1, "becomes the inout installed now"},
	"internal/tabprog/swap.go installedBuild":                   {1, "inout version"},
	"internal/toolrelay/toolrelay.go Main":                      {1, "becomes inout mcp again, for the same session"},
	"internal/toolrelay/toolrelay.go startWhole":                {1, "inout mcp, which calls no model"},
	"internal/update/probe.go command":                          {1, "a downloaded inout, asked for its version and hold --can-resume"},

	// Text in sessions.
	"internal/cli/hook.go writeOutput":                        {2, "passes on what the server's hook answer has, and the note on flagging the tab"},
	"internal/cli/pluginhook.go writePluginHookOutput":        {2, "passes on what plugins' hooks say: plugins are told the setting"},
	"internal/mcp/server.go newServer":                        {1, "how to use InOut's tools, without which they're used wrongly"},
	"internal/server/board.go Server.typeCard":                {1, "the user starts a card"},
	"internal/server/calls.go Server.startSession":            {1, "an agent starts a session, as part of the user's work"},
	"internal/server/calls.go tabInput.typeText":              {1, "types what an agent or the user sends"},
	"internal/server/client.go client.handle":                 {1, "the user pastes"},
	"internal/server/deliver.go Server.handOver":              {8, "what plugins queued, their instructions, what a main agent may do, and what the project is about; aboutAsk and devNote ask for themselves"},
	"internal/server/whosetab.go hookRefused":                 {1, "tells a Claude why InOut refuses it, with each prompt until the user answers, then only as a session starts"},
	"internal/server/forum.go Server.typeWake":                {1, "types a wake that mayWake let through"},
	"internal/server/harnesscalls.go Server.makeProject":      {1, "the user or an agent makes a project"},
	"internal/server/harnesscalls.go Server.carryOnIn":        {1, "the user or an agent carries a session on elsewhere"},
	"internal/server/harnesscalls.go Server.putMainAbove":     {1, "the user or an agent makes a session a project"},
	"internal/server/improve.go Server.openImprover":          {1, "the weekly run, whose Runner has asked"},
	"internal/server/notesline.go Server.notesLine":           {1, "the user sends a line of the notes, and sends it on themselves"},
	"internal/server/stopsall.go Server.typeResting":          {1, "what stopped carries on, which the user asks for, and the closing questions and loose ends, a tour, for which askClosing, finishLooseEnds and askTour ask the setting first"},
	"internal/server/server.go Server.registerTabCalls":       {1, "an agent opens a tab for its own work"},
	"internal/server/plugins.go Server.registerPluginMethods": {1, "a plugin opens a tab: plugins are told the setting"},
	"internal/server/calls.go Server.openSession":             {1, "what openSession was given, which is looked at where it's called"},
	"internal/server/client.go client.newTabIn":               {1, "the user opens a tab"},
	"internal/server/devservers.go Server.launchDev":          {1, "a project's dev server, in a command tab: the user agreed to the command, and a session or the user asks for it"},
	"internal/server/tabs.go Tabs.newRecord":                  {1, "the user opens a Claude"},
	"internal/server/tabs.go Tabs.openingRecord":              {1, "what Open was given, which is looked at where it's called"},
	"internal/server/tabs.go Tabs.OpenFor":                    {1, "the user or an agent opens a Claude"},

	"internal/claudeplugin/plugin/hooks/watch.ts": {1, "gives Claude what the server queued for it"},
}

// notAsked are the uses on the list that nothing asks about yet, and why.
var notAsked = map[Use]string{
	Stopped:  "goes out as a forum post, which wakes the main agent whatever the setting is",
	TakenOut: "a guard, which low never makes weaker: internal/unseen adds the words wherever others' words go out",
}

const howTo = `
InOut's token use is a setting (tokenUse, low or high), and on low InOut spends
none of the user's plan by itself. So what starts a model, starts a turn in a
session or adds text to one asks internal/spend first:

  1. Put it on the list in internal/spend/list.go: what it is, and what low does.
  2. Before it spends anything, in the server (s.spend) or a plugin (its own Gate):
       permit, err := gate.Start(ctx, spend.YourUse)   InOut wants to, by itself
       permit, err := gate.Asked(ctx, spend.YourUse)   the user has just asked for it
       text := gate.Text(spend.YourUse, full, short)   words added to a session
       if gate.MayWake(spend.YourUse, needsAnswer)     a turn started in one
     Run a model with oneshot.Run, which takes the permit.
  3. Where the user would miss it on low, say spend.Off.

If it can't spend tokens, or the user or their agent is who asks, add its line to
reviewed in internal/spend/source_test.go with the reason.`

// models are the ways to a model that aren't a program.
var models = regexp.MustCompile(`api\.anthropic\.com|api\.openai\.com|generativelanguage\.googleapis|openrouter\.ai|anthropic-sdk|openai-go|bedrockruntime`)

// use is one call found: what it is, for the message, and where.
type use struct{ what, at string }

func TestWhatSpendsTokensAsksFirst(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string][]use{}
	asks := map[string]bool{}  // functions that ask
	named := map[string]bool{} // uses named outside this package
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				// The switch itself, and what only the tests run.
				if rel == "internal/spend" || rel == "internal/testprocs" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			switch {
			case strings.Contains(rel, ".test.ts"), strings.HasSuffix(rel, "_test.go"):
			case strings.HasSuffix(rel, ".ts"), strings.HasSuffix(rel, ".tsx"):
				src, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				for i, line := range strings.Split(string(src), "\n") {
					if strings.Contains(line, "prompt.submit(") || models.MatchString(line) {
						found[rel] = append(found[rel], use{strings.TrimSpace(line), fmt.Sprintf("%s:%d", rel, i+1)})
					}
				}
			case strings.HasSuffix(rel, ".go"):
				file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
				if err != nil {
					return err
				}
				look(fset, rel, file, found, asks, named)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(found) < 20 {
		t.Fatalf("only %d places found in the code, so it isn't being read as it should", len(found))
	}

	var keys []string
	for k := range found {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		ok, is := reviewed[k]
		if is && len(found[k]) == ok.n || !is && asks[k] {
			continue
		}
		var lines []string
		for _, u := range found[k] {
			lines = append(lines, "  "+u.at+": "+u.what)
		}
		said := "doesn't ask whether it may, and isn't in reviewed"
		if is {
			said = fmt.Sprintf("has %d such calls, and reviewed says %d (%s): look at the new one, then change the number", len(found[k]), ok.n, ok.why)
		}
		t.Errorf("This may spend the user's tokens: %s %s.\n%s\n%s", k, said, strings.Join(lines, "\n"), howTo)
	}
	for k := range reviewed {
		if len(found[k]) == 0 {
			t.Errorf("reviewed in internal/spend/source_test.go has %q, which starts no program and adds no text now: take its line out, or put its new name in", k)
		}
	}

	// A use nobody names is one whose check has been taken out.
	names := useNames(t)
	for _, e := range List() {
		why, waiting := notAsked[e.Use]
		switch name := names[e.Use]; {
		case named[name] && waiting:
			t.Errorf("spend.%s is asked about now: take it out of notAsked in internal/spend/source_test.go", name)
		case !named[name] && !waiting:
			t.Errorf("Nothing asks about spend.%s (%s) any more. If it still happens, its check has been taken out: put it back. If it's gone, take it off the list in internal/spend/list.go.\n%s", name, e.What, howTo)
		case waiting && why == "":
			t.Errorf("spend.%s is in notAsked with no reason", name)
		}
	}
}

// look adds what file has to found, asks and named.
func look(fset *token.FileSet, rel string, file *ast.File, found map[string][]use, asks, named map[string]bool) {
	add := func(key, what string, at token.Pos) {
		found[key] = append(found[key], use{what, fmt.Sprintf("%s:%d", rel, fset.Position(at).Line)})
	}
	in := func(name string, node ast.Node) {
		key := rel + " " + name
		called, built := map[ast.Expr]bool{}, map[ast.Expr]bool{}
		ast.Inspect(node, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				called[n.Fun] = true
				if what := spends(rel, n); what != "" {
					add(key, what, n.Pos())
				}
				if gateCall(n) {
					asks[key] = true
				}
			case *ast.SelectorExpr:
				x, ok := n.X.(*ast.Ident)
				if ok && x.Name == "spend" {
					named[n.Sel.Name] = true
				}
				// One handed on is called somewhere this can't see.
				if ok && (x.Name == "syscall" && (n.Sel.Name == "Exec" || n.Sel.Name == "ForkExec") || x.Name == "exec" && n.Sel.Name == "Cmd" && built[n] ||
					!called[n] && (x.Name == "exec" && (n.Sel.Name == "Command" || n.Sel.Name == "CommandContext") || x.Name == "os" && n.Sel.Name == "StartProcess")) {
					add(key, x.Name+"."+n.Sel.Name, n.Pos())
				}
			case *ast.CompositeLit:
				built[n.Type] = true
				if s, ok := n.Type.(*ast.SelectorExpr); ok && s.Sel.Name == "ServerOptions" {
					add(key, "instructions for every session", n.Pos())
				}
				if id, ok := n.Type.(*ast.Ident); ok && id.Name == "hookAnswer" && strings.HasPrefix(rel, "internal/server/") {
					for _, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Context" {
								add(key, "text for a session's hook", n.Pos())
							}
						}
					}
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && k.Name == "AdditionalContext" {
					add(key, "text in a hook's output", n.Pos())
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && models.MatchString(n.Value) {
					add(key, n.Value, n.Pos())
				}
			}
			return true
		})
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				typ := d.Recv.List[0].Type
				if star, ok := typ.(*ast.StarExpr); ok {
					typ = star.X
				}
				if id, ok := typ.(*ast.Ident); ok {
					name = id.Name + "." + name
				}
			}
			in(name, d)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.ValueSpec:
					in(s.Names[0].Name, s)
				case *ast.ImportSpec:
					in("import", s)
				}
			}
		}
	}
}

// spends is what call does that may spend tokens, "" for nothing.
func spends(rel string, call *ast.CallExpr) string {
	server := strings.HasPrefix(rel, "internal/server/")
	switch f := call.Fun.(type) {
	case *ast.Ident:
		switch {
		case server && f.Name == "startOnClaude":
			return "starts an agent with a prompt"
		case f.Name == "specificOutput":
			return "text in a hook's output"
		case f.Name == "append" && rel == "internal/server/deliver.go" && len(call.Args) > 0:
			// What a hook answers with is put together from these.
			if to, ok := call.Args[0].(*ast.Ident); ok && (to.Name == "texts" || to.Name == "notes") {
				return "text for a session's hook"
			}
			if _, ok := call.Args[0].(*ast.CompositeLit); ok {
				return "text for a session's hook"
			}
		}
	case *ast.SelectorExpr:
		x, _ := f.X.(*ast.Ident)
		name := f.Sel.Name
		switch {
		case x != nil && x.Name == "exec" && (name == "Command" || name == "CommandContext"):
			at := 0
			if name == "CommandContext" {
				at = 1
			}
			if len(call.Args) > at {
				if lit, ok := call.Args[at].(*ast.BasicLit); ok {
					program, _ := strconv.Unquote(lit.Value)
					if slices.Contains(plainTools, program) {
						return ""
					}
					return "starts " + program
				}
			}
			return "starts a program"
		case x != nil && (x.Name == "pty" && strings.HasPrefix(name, "Start") || x.Name == "os" && name == "StartProcess"):
			return "starts a program"
		case server && name == "Paste":
			return "types text into a tab"
		case server && (name == "Open" || name == "OpenFor") && isTabs(f.X):
			return "opens a tab, which may have a prompt"
		case server && name == "openSession":
			return "opens a session with a prompt"
		}
	}
	return ""
}

// isTabs is whether x is the server's tabs: tabs, s.tabs or c.srv.tabs.
func isTabs(x ast.Expr) bool {
	if s, ok := x.(*ast.SelectorExpr); ok {
		return s.Sel.Name == "tabs"
	}
	id, ok := x.(*ast.Ident)
	return ok && id.Name == "tabs"
}

// gateCall is whether call asks a Gate, or goes through what does.
func gateCall(call *ast.CallExpr) bool {
	f, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch f.Sel.Name {
	case "firstMessage":
		return true
	case "Start", "Asked", "Text", "MayWake":
	default:
		return false
	}
	for _, a := range call.Args {
		if s, ok := a.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok && x.Name == "spend" {
				return true
			}
		}
	}
	return false
}

// useNames is the name in the code of each Use on the list.
func useNames(t *testing.T) map[Use]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "list.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	out := map[Use]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		s, ok := n.(*ast.ValueSpec)
		if !ok || len(s.Values) != 1 {
			return true
		}
		if typ, ok := s.Type.(*ast.Ident); ok && typ.Name == "Use" {
			v, _ := strconv.Unquote(s.Values[0].(*ast.BasicLit).Value)
			out[Use(v)] = s.Names[0].Name
		}
		return true
	})
	return out
}
