// Package shellcmd reads a shell command an agent is about to run, to say
// which programs it would start. It reads enough of the shell for that and no
// more: what it can't make sense of, it takes as harmless.
package shellcmd

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// KillsByName is what command uses to stop programs by matching their names,
// or "" when it doesn't: pkill, killall, or kill given what pgrep, pidof or a
// search of ps finds. Only what would be run counts: not a word in a message, a
// pattern or a file's name, and not what runs on another computer or in a
// container.
func KillsByName(command string) string { return find(command, 0) }

// maxDepth is how many commands inside commands are read.
const maxDepth = 10

// maxBrackets is how many brackets inside brackets are read.
const maxBrackets = 100

func find(src string, depth int) string {
	// Looked for as written, so every other command costs only this.
	if depth > maxDepth || !strings.Contains(src, "kill") {
		return ""
	}
	l := lexer{src: src}
	l.read()
	for _, c := range append(l.commands, l.bracketed...) {
		if name := runs(c, depth); name != "" {
			return name
		}
	}
	for _, inside := range l.inside {
		if name := find(inside, depth+1); name != "" {
			return name
		}
	}
	return ""
}

var (
	// before is what can come before a command without being one.
	before     = []string{"if", "then", "elif", "else", "while", "until", "do", "!", "{", "coproc"}
	assignment = regexp.MustCompile(`^[A-Za-z_]\w*\+?=`)
	shells     = []string{"sh", "bash", "zsh", "dash", "ksh"}
	// starters run the command in their arguments. Each has the letters of its
	// options that take the word after them.
	starters = map[string]string{
		"sudo": "ugpChDRrtTU", "doas": "uC", "env": "uCP", "nohup": "", "command": "", "exec": "a", "builtin": "",
		"nice": "n", "xargs": "nPILsEdaJRS", "timeout": "sk", "gtimeout": "sk", "caffeinate": "tw", "setsid": "", "stdbuf": "ioe",
		"time": "fo", "watch": "n",
	}
	// takeNext are their long options that do.
	takeNext = []string{"--signal", "--kill-after", "--user", "--group", "--max-args", "--max-procs", "--delimiter", "--arg-file", "--adjustment", "--unset", "--chdir", "--interval"}
)

// onFound is what KillsByName says of a kill given what a pattern finds.
const onFound = "kill on whatever pgrep, pidof or a search of ps finds"

// byName is put in a word in place of a $(...) that finds programs by name.
const byName = "\x00"

// command is a simple command: its words, with their quotes taken off, and
// what is piped into it. brackets is how many ( ) it's in.
type command struct {
	words    []string
	fed      found
	brackets int
}

// found is what a pipeline has in it so far.
type found struct {
	names  bool // pgrep or pidof
	ps     bool
	search bool // something that picks lines by a pattern
}

func (f found) byName() bool { return f.names || f.ps && f.search }

// and is f with the simple command words after it in the pipeline.
func (f found) and(words []string) found {
	name, args, _ := program(words)
	switch name {
	case "pgrep", "pidof":
		// The children of a process, or the one in a file, are known. Those of
		// process 1 are everyone's whose parent has gone.
		known := name == "pgrep" && len(args) == 2 && (args[0] == "-P" && args[1] != "1" || args[0] == "-F")
		f.names = f.names || !known
	case "ps":
		if slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, byName) }) {
			f.names = true
		} else if !givenIDs(args) {
			f.ps = true
		}
	case "grep", "egrep", "fgrep", "rg", "ag":
		f.search = true
	case "awk", "gawk", "mawk", "sed":
		// Not one that only picks a column, or compares numbers.
		f.search = f.search || slices.ContainsFunc(args, func(arg string) bool {
			return strings.ContainsAny(arg, "/~") || strings.Contains(strings.ReplaceAll(arg, " ", ""), `=="`)
		})
	}
	return f
}

// givenIDs reports whether ps with args lists only the processes it names by
// id: -p 12, or 12 by itself.
func givenIDs(args []string) bool {
	for i, arg := range args {
		if arg == "--pid" || strings.HasPrefix(arg, "-") && strings.HasSuffix(arg, "p") && !strings.Contains(arg, "o") {
			return true
		}
		id := arg != "" && (arg[0] == '$' || strings.Trim(arg, "0123456789") == "")
		if id && (i == 0 || !strings.HasPrefix(args[i-1], "-")) {
			return true
		}
	}
	return false
}

// program is the program the simple command words runs, past what only starts
// it, such as sudo, and its arguments. xargs is whether it gets more of them
// from what it's fed.
func program(words []string) (name string, args []string, xargs bool) {
	words, _, xargs = past(words)
	if len(words) == 0 {
		return "", nil, xargs
	}
	return path.Base(words[0]), words[1:], xargs
}

// past is words from the program they run, and the variables set for it on the
// way there. xargs is as program's.
func past(words []string) (rest, set []string, xargs bool) {
	for len(words) > 0 {
		if assignment.MatchString(words[0]) {
			set = append(set, words[0])
			words = words[1:]
			continue
		}
		if slices.Contains(before, words[0]) {
			words = words[1:]
			continue
		}
		name, args := path.Base(words[0]), words[1:]
		if words[0] == "function" && len(args) > 0 {
			words = args[1:] // its name
			continue
		}
		takes, starts := starters[name]
		if !starts || name == "command" && len(args) > 0 && (args[0] == "-v" || args[0] == "-V") { // says where it is
			return words, set, xargs
		}
		xargs = xargs || name == "xargs"
		if words = afterOptions(args, takes); strings.HasSuffix(name, "timeout") && len(words) > 0 {
			words = words[1:] // how long
		}
	}
	return nil, set, xargs
}

// runs is what the simple command c uses to stop programs by name.
func runs(c command, depth int) string {
	name, args, xargs := program(c.words)
	switch {
	case name == "pkill" || name == "killall":
		if len(args) != 1 || args[0] != "--help" && args[0] != "--version" {
			return name
		}
	case name == "kill":
		if len(args) > 0 && args[0] == "-0" || len(args) > 1 && args[0] == "-s" && args[1] == "0" {
			return "" // only asks whether they're running
		}
		if xargs && c.fed.byName() || slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, byName) }) {
			return onFound
		}
	case slices.Contains(shells, name):
		return find(script(args), depth+1)
	case name == "eval":
		return find(strings.Join(args, " "), depth+1)
	case name == "trap":
		if args = afterOptions(args, ""); len(args) > 0 {
			return find(args[0], depth+1)
		}
	case name == "find":
		starts := func(arg string) bool {
			return slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, arg)
		}
		for i, arg := range args {
			if !starts(arg) {
				continue
			}
			run := args[i+1:]
			if n := slices.IndexFunc(run, func(arg string) bool { return arg == ";" || arg == "+" || starts(arg) }); n >= 0 {
				run = run[:n]
			}
			if name := runs(command{words: run}, depth); name != "" {
				return name
			}
		}
	}
	return ""
}

// afterOptions is args past its options, takes being the letters of those
// whose value is the next word.
func afterOptions(args []string, takes string) []string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		opt := args[0]
		args = args[1:]
		if opt == "--" {
			break
		}
		value := slices.Contains(takeNext, opt) ||
			!strings.HasPrefix(opt, "--") && len(opt) > 1 && strings.IndexByte(takes, opt[len(opt)-1]) >= 0
		if value && len(args) > 0 {
			args = args[1:]
		}
	}
	return args
}

// script is what a shell given args is told to run with -c, "" when it isn't.
func script(args []string) string {
	c := false
	for len(args) > 0 && (strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[0], "+")) {
		opt := args[0]
		args = args[1:]
		if !strings.HasPrefix(opt, "--") {
			c = c || opt[0] == '-' && strings.Contains(opt, "c")
			if strings.HasSuffix(opt, "o") && len(args) > 0 {
				args = args[1:]
			}
		}
	}
	if c && len(args) > 0 {
		return args[0]
	}
	return ""
}

// lexer splits src into its simple commands. bracketed is those in $(...),
// `...` and <(...), and inside what is to be read as commands of its own: what
// a shell is given in a here-document.
type lexer struct {
	src       string
	at        int
	commands  []command
	bracketed []command
	inside    []string
	depth     int  // how many brackets this is in
	closes    bool // it ends at the ) that closes them
	open      int  // the ( read here that no ) has closed
	piped     bool // the next command is fed by the last
	last      found
	defines   bool // it defines a function
	finds     bool // a pipeline in it finds programs by name

	words   []string
	prefix  int // how many of them come before the command: if, !
	word    strings.Builder
	started bool // there is a word, though it may be empty: ''
	skip    bool // the next word is a redirect's file
	docNext bool // the next word ends a here-document
	tabs    bool // which may be indented, for <<-
	docs    []doc

	test    bool // in [[ ... ]], where ( | & and < are part of a pattern
	cases   int  // the case commands this is in
	pattern bool // before the ) of one of their patterns
}

// doc is a here-document that starts on the next line. command is the index
// of the command it's given to.
type doc struct {
	end     string
	tabs    bool
	command int
}

func (l *lexer) endWord() {
	if !l.started {
		return
	}
	w := l.word.String()
	l.word.Reset()
	l.started = false
	switch {
	case l.docNext:
		l.docNext = false
		l.docs = append(l.docs, doc{w, l.tabs, len(l.commands)})
	case l.skip:
		l.skip = false
	case l.pattern:
		if w == "esac" {
			l.pattern = false
			l.cases--
		}
	default:
		l.words = append(l.words, w)
		l.keyword(w)
	}
}

// keyword notes w, the word just read, when it starts or ends a case or a
// [[ ... ]].
func (l *lexer) keyword(w string) {
	if l.test {
		l.test = w != "]]"
		return
	}
	for l.prefix < len(l.words)-1 && slices.Contains(before, l.words[l.prefix]) {
		l.prefix++
	}
	switch words := l.words[l.prefix:]; {
	case len(words) == 1 && w == "[[":
		l.test = true
	case len(words) == 1 && w == "esac" && l.cases > 0:
		l.cases--
	case len(words) == 3 && words[0] == "case" && w == "in":
		l.cases++
		l.pattern = true
		l.words, l.prefix = nil, 0
	}
}

// endCommand ends the command being read. One with no words still counts, so
// that a here-document's command keeps its place.
func (l *lexer) endCommand() {
	l.endWord()
	l.skip, l.docNext, l.test = false, false, false
	c := command{words: l.words, brackets: l.open}
	if len(c.words) > 0 {
		if l.piped {
			c.fed = l.last
		}
		if l.piped = false; c.words[0] != "}" { // which ends what was in the braces
			l.last = c.fed.and(c.words)
		}
		l.finds = l.finds || l.last.byName()
	}
	l.commands = append(l.commands, c)
	l.words, l.prefix = nil, 0
}

func (l *lexer) add(s string) {
	l.word.WriteString(s)
	l.started = true
}

func (l *lexer) addByte(c byte) {
	l.word.WriteByte(c)
	l.started = true
}

// peek reports whether what comes next is s.
func (l *lexer) peek(s string) bool { return strings.HasPrefix(l.src[l.at:], s) }

func (l *lexer) read() {
	for l.at < len(l.src) {
		c := l.src[l.at]
		switch {
		case l.quoted(false):
		case l.peek("<(") || l.peek(">("):
			l.at++
			l.add("()")
			l.brackets(true)
		case c == '\n' && (l.test || l.pattern):
			l.at++
			l.endWord()
			l.readDocs()
		case c == '\n':
			l.at++
			l.endCommand()
			l.readDocs()
		case c == ' ' || c == '\t' || c == '\r':
			l.at++
			l.endWord()
		case c == '#' && !l.started:
			if n := strings.IndexByte(l.src[l.at:], '\n'); n >= 0 {
				l.at += n
			} else {
				l.at = len(l.src)
			}
		case strings.IndexByte(";&|)<>", c) >= 0 && (l.test && l.word.String() == "]]" || l.pattern && l.word.String() == "esac"):
			l.endWord() // and c is read again, outside it
		case l.test:
			l.at++
			l.addByte(c)
		case l.pattern && (c == '(' || c == '|'):
			l.at++
			l.endWord()
		case l.pattern && c == ')':
			l.at++
			l.endWord()
			l.pattern = false
		case l.pattern:
			l.at++
			l.addByte(c)
		case l.started && l.peek("()"):
			// A function's name. What it does is read as if it were run.
			l.defines = true
			l.at += 2
			l.word.Reset()
			l.started = false
			l.endCommand()
		case c == '(' && l.started || l.peek("((") && (len(l.words) == 0 || l.words[0] == "for"):
			// A list, name=(a b), a pattern, *(a|b), or a sum: words, not commands.
			l.add("()")
			l.brackets(false)
		case l.cases > 0 && (l.peek(";;") || l.peek(";&")):
			l.at += 2
			if l.peek("&") {
				l.at++
			}
			l.endCommand()
			l.pattern = true
		case c == '<' || c == '>' || l.peek("&>"):
			l.redirect()
		case c == ')' && l.closes && l.open == 0:
			l.endCommand()
			return
		case l.peek("||"):
			l.at += 2
			l.endCommand()
		case c == '|':
			l.at++
			if l.peek("&") {
				l.at++
			}
			l.endCommand()
			l.piped = true
		case strings.IndexByte(";&()", c) >= 0:
			l.at++
			l.endCommand()
			if c == '(' {
				l.open++
			} else if c == ')' {
				l.open--
			}
		default:
			l.at++
			l.addByte(c)
		}
	}
	l.endCommand()
}

// quoted reads one quoted or substituted piece of a word, inDouble when it's
// inside double quotes. It reports false, having read nothing, at anything
// else.
func (l *lexer) quoted(inDouble bool) bool {
	switch {
	case l.peek("\\"):
		l.at++
		if l.at == len(l.src) {
			return true
		}
		c := l.src[l.at]
		l.at++
		if c == '\n' {
			return true
		}
		if inDouble && strings.IndexByte("$`\"\\", c) < 0 {
			l.add("\\")
		}
		l.addByte(c)
	case l.peek("$("):
		l.at++
		l.substitute(l.brackets(true))
	case l.peek("`"):
		l.at++
		var b strings.Builder
		for l.at < len(l.src) && l.src[l.at] != '`' {
			if l.src[l.at] == '\\' && l.at+1 < len(l.src) {
				l.at++
			}
			b.WriteByte(l.src[l.at])
			l.at++
		}
		l.at = min(l.at+1, len(l.src))
		l.substitute(l.within(&lexer{src: b.String()}, true))
	case inDouble:
		return false
	case l.peek("$'"):
		l.at += 2
		l.add("")
		for l.at < len(l.src) && l.src[l.at] != '\'' {
			if l.src[l.at] == '\\' && l.at+1 < len(l.src) {
				l.at++
			}
			l.addByte(l.src[l.at])
			l.at++
		}
		l.at = min(l.at+1, len(l.src))
	case l.peek("'"):
		l.at++
		n := strings.IndexByte(l.src[l.at:], '\'')
		if n < 0 {
			n = len(l.src) - l.at
		}
		l.add(l.src[l.at : l.at+n])
		l.at = min(l.at+n+1, len(l.src))
	case l.peek(`"`):
		l.at++
		l.add("")
		for l.at < len(l.src) && l.src[l.at] != '"' {
			if !l.quoted(true) {
				l.addByte(l.src[l.at])
				l.at++
			}
		}
		l.at = min(l.at+1, len(l.src))
	default:
		return false
	}
	return true
}

// brackets reads the commands between the ( here and its ), past both. A lexer
// of its own finds the end, so a ) in quotes or a here-document isn't it. With
// run false they aren't commands, though they may have some in them.
func (l *lexer) brackets(run bool) (finds bool) {
	in := lexer{src: l.src, at: l.at + 1, closes: true}
	finds = l.within(&in, run)
	l.at = min(in.at+1, len(l.src))
	return finds
}

// substitute puts a $(...) in the word, finds being whether it finds programs
// by name.
func (l *lexer) substitute(finds bool) {
	if finds {
		l.add(byName)
	} else {
		l.add("$()")
	}
}

// within reads in, which is inside this, and is whether it finds programs by
// name.
func (l *lexer) within(in *lexer, run bool) (finds bool) {
	in.depth = l.depth + 1
	if in.depth > maxBrackets {
		in.at = len(in.src)
		return false
	}
	in.read()
	if run {
		l.bracketed = append(l.bracketed, in.commands...)
	}
	l.bracketed = append(l.bracketed, in.bracketed...)
	l.inside = append(l.inside, in.inside...)
	return in.finds
}

// redirect reads a redirect up to its file, which isn't one of the command's
// words. Nor is the number before it: 2>.
func (l *lexer) redirect() {
	if strings.Trim(l.word.String(), "0123456789") == "" {
		l.word.Reset()
		l.started = false
	}
	l.endWord()
	switch {
	case l.peek("<<<"):
		l.at += 3
	case l.peek("<<"):
		l.at += 2
		if l.tabs = l.peek("-"); l.tabs {
			l.at++
		}
		l.docNext = true
		return
	default:
		l.at++
		for l.at < len(l.src) && strings.IndexByte(">&|", l.src[l.at]) >= 0 {
			l.at++
		}
	}
	l.skip = true
}

// readDocs reads the here-documents that start on this line. They're what a
// program is given to read, unless that's a shell.
func (l *lexer) readDocs() {
	docs := l.docs
	l.docs = nil
	for _, d := range docs {
		var body strings.Builder
		for l.at < len(l.src) {
			line, _, _ := strings.Cut(l.src[l.at:], "\n")
			l.at = min(l.at+len(line)+1, len(l.src))
			if d.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == d.end {
				break
			}
			body.WriteString(line + "\n")
		}
		if d.command < len(l.commands) && readsScript(l.commands[d.command].words) {
			l.inside = append(l.inside, body.String())
		}
	}
}

// readsScript reports whether words is a shell that runs what it's given to
// read.
func readsScript(words []string) bool {
	return len(words) > 0 && slices.Contains(shells, path.Base(words[0])) && script(words[1:]) == "" &&
		(slices.Contains(words, "-s") || !slices.ContainsFunc(words[1:], func(arg string) bool { return !strings.HasPrefix(arg, "-") }))
}
