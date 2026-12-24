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

// KillsByName is the program in command that stops others by matching their
// names, "pkill" or "killall", or "" when it runs neither. Only what would be
// run counts: not a word in a message, a pattern or a file's name, and not
// what runs on another computer or in a container.
func KillsByName(command string) string { return find(command, 0) }

// maxDepth is how many commands inside commands are read.
const maxDepth = 10

// maxBrackets is how many brackets inside brackets are read.
const maxBrackets = 100

func find(src string, depth int) string {
	// Looked for as written, so every other command costs only this.
	if depth > maxDepth || !strings.Contains(src, "pkill") && !strings.Contains(src, "killall") {
		return ""
	}
	l := lexer{src: src}
	l.read()
	for _, words := range append(l.commands, l.bracketed...) {
		if name := runs(words, depth); name != "" {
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

// runs is the first of the two programs that the simple command words would run.
func runs(words []string, depth int) string {
	for len(words) > 0 {
		name := path.Base(words[0])
		if slices.Contains(before, words[0]) || assignment.MatchString(words[0]) {
			words = words[1:]
			continue
		}
		args := words[1:]
		if words[0] == "function" && len(args) > 0 {
			words = args[1:] // its name
			continue
		}
		takes, starts := starters[name]
		switch {
		case name == "pkill" || name == "killall":
			if len(args) == 1 && (args[0] == "--help" || args[0] == "--version") {
				return ""
			}
			return name
		case starts:
			if name == "command" && len(args) > 0 && (args[0] == "-v" || args[0] == "-V") {
				return "" // says where it is
			}
			if words = afterOptions(args, takes); strings.HasSuffix(name, "timeout") && len(words) > 0 {
				words = words[1:] // how long
			}
			continue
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
				if name := runs(run, depth); name != "" {
					return name
				}
			}
		}
		return ""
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

// lexer splits src into its simple commands, each as its words with the
// quotes taken off. bracketed is those in $(...) and <(...), and inside what
// is to be read as commands of its own: `...` and what a shell is given in a
// here-document.
type lexer struct {
	src       string
	at        int
	commands  [][]string
	bracketed [][]string
	inside    []string
	depth     int // how many brackets this is in: it ends at their )
	open      int // the ( read here that no ) has closed

	words   []string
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
	n := 0
	for n < len(l.words)-1 && slices.Contains(before, l.words[n]) {
		n++
	}
	switch words := l.words[n:]; {
	case len(words) == 1 && w == "[[":
		l.test = true
	case len(words) == 1 && w == "esac" && l.cases > 0:
		l.cases--
	case len(words) == 3 && words[0] == "case" && w == "in":
		l.cases++
		l.pattern = true
		l.words = nil
	}
}

// endCommand ends the command being read. One with no words still counts, so
// that a here-document's command keeps its place.
func (l *lexer) endCommand() {
	l.endWord()
	l.skip, l.docNext, l.test = false, false, false
	l.commands = append(l.commands, l.words)
	l.words = nil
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
		case c == ')' && l.depth > 0 && l.open == 0:
			l.endCommand()
			return
		case strings.IndexByte(";&|()", c) >= 0:
			if c == '(' {
				l.open++
			} else if c == ')' {
				l.open--
			}
			l.at++
			l.endCommand()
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
		l.add("$()")
		l.brackets(true)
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
		l.add("``")
		l.inside = append(l.inside, b.String())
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
func (l *lexer) brackets(run bool) {
	in := lexer{src: l.src, at: l.at + 1, depth: l.depth + 1}
	if in.depth > maxBrackets {
		l.at = len(l.src)
		return
	}
	in.read()
	l.at = min(in.at+1, len(l.src))
	if run {
		l.bracketed = append(l.bracketed, in.commands...)
	}
	l.bracketed = append(l.bracketed, in.bracketed...)
	l.inside = append(l.inside, in.inside...)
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
		if d.command < len(l.commands) && readsScript(l.commands[d.command]) {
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
