package grab

import (
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Commands are found by where they are: after a prompt mark, in Claude's own
// line for one it ran, or in a block of nothing else.

// span is bytes start to end of a line.
type span struct{ start, end int }

// started is how a command after a prompt mark starts: not with a digit, so
// "$ 5" is money.
const started = "([A-Za-z_./~({\"'\\[].*)$"

var (
	// promptRe are the prompts that mean the same in an agent's session as in a
	// shell.
	promptRe = []*regexp.Regexp{
		regexp.MustCompile(`^\s*[$%]\s+` + started),
		regexp.MustCompile(`^[~/]\S*\s+[$%]\s+` + started),
		regexp.MustCompile(`^(?:\([\w.-]+\)\s+)?\[?[\w.-]+@[\w.-]+[ :].*?[$%#]\s+` + started),
	}
	// shellRe are the ones that don't: ❯ is where Ash types to Claude.
	shellRe = []*regexp.Regexp{
		regexp.MustCompile(`^➜\s+\S+\s+(?:git:\(\S*\)\s*)?(?:✗\s*)?` + started),
		regexp.MustCompile(`^(?:.*\s)?❯\s+` + started),
	}
	// toolRe are Claude's own lines for a command it runs, and toolRow the start
	// of one.
	toolRe = []*regexp.Regexp{
		regexp.MustCompile(`^\s*[⏺●•]\s+Bash\((.+)\)$`),
		regexp.MustCompile(`^\s*⎿\s+\$\s+(.+)$`),
	}
	toolRow = regexp.MustCompile(`^\s*(?:[⏺●•]\s+Bash\(|⎿\s+\$\s)`)
	// farRight is what some prompts have at the end of the row: a tick, the time
	// or how long the last command took.
	farRight = regexp.MustCompile(`\s{4,}(?:[✔✓✗✘].*|\d{1,2}:\d{2}\S*|\d+(?:\.\d+)?m?s)$`)
)

// commands is the command in each of lines, empty for none.
func (s Screen) commands(lines []line) []span {
	out := make([]span, len(lines))
	for i, l := range lines {
		if l.unsure {
			continue
		}
		c := s.prompted(l.text)
		if !(s.Agent && toolRow.MatchString(l.text)) && (goesOver(l.text[c.start:c.end]) || s.Agent && i+1 < len(lines) && s.mayWrap(lines[i:i+2])) {
			continue
		}
		out[i] = c
	}
	if !s.Agent {
		return out
	}
	for i := 0; i < len(lines); i++ {
		from := i
		for i < len(lines) && strings.TrimSpace(lines[i].text) != "" {
			i++
		}
		block := lines[from:i]
		if slices.ContainsFunc(block, func(l line) bool { return !comment(l.text) && !reads(l.text) }) || s.mayWrap(block) {
			continue
		}
		for j, l := range block {
			if !comment(l.text) {
				text := strings.TrimRight(l.text, " ")
				out[from+j] = span{len(text) - len(strings.TrimLeft(text, " ")), len(text)}
			}
		}
	}
	return out
}

// mayWrap reports whether a row of block may be the rest of the one above, as
// its first word wouldn't have fitted there.
func (s Screen) mayWrap(block []line) bool {
	for i := 1; i < len(block); i++ {
		if strings.TrimSpace(block[i].text) == "" {
			continue
		}
		segs := block[i-1].segs
		above := s.Rows[segs[len(segs)-1].row].Text
		if ansi.StringWidth(above)+1+ansi.StringWidth(strings.Fields(block[i].text)[0]) > s.Cols-agentMargin {
			return true
		}
	}
	return false
}

// goesOver reports whether a command goes on over the next line.
func goesOver(text string) bool {
	return strings.HasSuffix(text, "&&") || strings.HasSuffix(text, "|") || strings.HasSuffix(text, `\`)
}

// prompted is the command after text's prompt mark.
func (s Screen) prompted(text string) span {
	if s.Agent {
		for _, re := range toolRe {
			if m := re.FindStringSubmatchIndex(text); m != nil {
				return span{m[2], m[3]}
			}
		}
	}
	res := promptRe
	if !s.Agent {
		res = slices.Concat(promptRe, shellRe)
	}
	for _, re := range res {
		m := re.FindStringSubmatchIndex(text)
		if m == nil {
			continue
		}
		command := strings.TrimRight(farRight.ReplaceAllString(text[m[2]:m[3]], ""), " ")
		if strings.HasPrefix(command, "git:(") {
			continue // the prompt's own, with nothing typed after it
		}
		return span{m[2], m[2] + len(command)}
	}
	return span{}
}

func comment(text string) bool { return strings.HasPrefix(strings.TrimSpace(text), "# ") }

// programs start a line that may be a command with no prompt mark.
var programs = strings.Fields(`apt apt-get artisan awk aws brew bun bundle cargo cat cd chmod chown claude code codex
	composer cp curl deno docker docker-compose echo export find gh git go grep helm inout jq kill kubectl ln ls make mkdir mv
	mysql node npm npx nvim open php pip pip3 pnpm poetry psql pytest python python3 rails rake redis-cli rg rm rsync ruby
	rustup sail scp sed source sqlite3 ssh sudo tail tar terraform tmux touch unzip uv vim wget yarn`)

// sentence are words a sentence has and a command hardly ever does.
var sentence = strings.Fields(`the an is are was to of and or for its it that this with you your then so if when sure which
	should will can into from`)

// alsoWords are the programs that are words too, so they need something after
// them that a sentence wouldn't have.
var alsoWords = strings.Fields(`cat claude code export find go kill make node open source tail touch`)

var (
	evidence = regexp.MustCompile(`^-|[/.=~*$|]|^''$`)
	goDoes   = strings.Fields(`build env fmt generate get install list mod run test tool version vet work`)
	setsVar  = regexp.MustCompile(`^(?:[A-Z_][A-Z0-9_]*=\S*\s+)+`)
)

var quoted = regexp.MustCompile(`'[^']*'|"[^"]*"`)

// reads reports whether a line of an agent's reads as a command: a program's
// name and something after it, or a script, and not a sentence.
func reads(text string) bool {
	text = setsVar.ReplaceAllString(strings.TrimSpace(text), "")
	if text == "" {
		return false
	}
	if goesOver(text) {
		return false
	}
	folder := strings.HasSuffix(text, " .") || strings.HasSuffix(text, "/...") || strings.HasSuffix(text, "$?")
	if strings.ContainsAny(text[len(text)-1:], `.,:;?!\`) && !folder {
		return false
	}
	words := strings.Fields(quoted.ReplaceAllString(text, "''"))
	if !strings.HasPrefix(text, "./") && (len(words) < 2 || !slices.Contains(programs, words[0])) {
		return false
	}
	if slices.Contains(alsoWords, words[0]) && !slices.ContainsFunc(words[1:], evidence.MatchString) &&
		!(words[0] == "go" && slices.Contains(goDoes, words[1])) && !(words[0] == "make" && len(words) == 2) {
		return false
	}
	return !slices.ContainsFunc(words[1:], func(w string) bool { return slices.Contains(sentence, strings.ToLower(w)) })
}
