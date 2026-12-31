package server

// This file is what tells a saved command with a password or key in it from one
// that asks for it. The checks for what looks like a secret are those of the
// rest of InOut. Here is what they'd be wrong about in a command.

import (
	"regexp"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/savedcommands"
	"github.com/AaronMachin/inout/internal/setupfile"
)

const secretInCommand = "this looks like it has a password or key in it, so it isn't saved. Put a blank there, such as {token}, and it's asked for each time"

// askedFor stands for a blank, or a variable of the shell's, while a command is
// looked at.
const askedFor = "\x01"

// secretPatterns are made when first needed.
type secretPatterns struct {
	// variable is $TOKEN or ${TOKEN}, loud one in capitals, and runs $(a command).
	variable, loud, runs *regexp.Regexp
	// prints is a command that prints its own words, and printed what of those
	// is no secret.
	prints, printed *regexp.Regexp
	// named is a name and a value that's asked for: --token {t}, sam:{p},
	// "key": "{k}". sounds is a name that a secret goes with, or one letter.
	named, sounds *regexp.Regexp
	// git is a git command, address one that may have a secret in it, and
	// commit a commit's name.
	git, address, commit *regexp.Regexp
	// key is a --key, and file one that's a file.
	key, file *regexp.Regexp
	rest      []harmless
}

// harmless is what gives nothing away, and what takes its place.
type harmless struct {
	find *regexp.Regexp
	with string
}

var commandSecrets = sync.OnceValue(func() secretPatterns {
	re := regexp.MustCompile
	const value = askedFor + `(?:[:/._-]*` + askedFor + `)*(?:\.[a-z0-9]{2,5})?`
	return secretPatterns{
		variable: re(`^\$(?:\w+|\{\w+(?::\?[^}]*)?\})`),
		loud:     re(`^\$(?:[A-Z_][A-Z0-9_]*\b|\{[A-Z_][A-Z0-9_]*\})`),
		runs:     re(`^\$\(([^()]*)\)`),
		prints:   re(`\b(?:echo|printf|print)\s+([^|;&]*)|<<<\s*([^|;&]*)`),
		printed:  re(`[\w.-]+:` + askedFor + `|` + askedFor + `|(?:^|\s)-\w+|%s|\\n|[\s:"']`),
		named: re(`(?i)(\bauthorization[\\"']*: *[\\"']*[a-z]{3,10} +|[\w-]+[\\"']* *[:=] *|(?:^|\s)--?[\w-]+ +)[\\"']*` +
			value + `[\\"']*($|[\s,;}@&|)])`),
		sounds:  re(`(?i)pass|pwd|token|secret|key|auth|cred|cookie|session|^\s*-\w\s*$`),
		git:     re(`\bgit\s[^;&|]*`),
		address: re(`(?i)\b(?:config|clone|remote)\b|://|header|token|secret|passw`),
		commit:  re(`\b[0-9a-f]{40}\b`),
		key:     re(`(^|\s)--(?:private-)?key[= ](\S+)`),
		file: re(`^(?:(?:~?/|\./)[\w./` + askedFor + `-]+|[\w./` + askedFor + `-]+\.(?:pem|crt|cer|pub|html?|json|ya?ml|txt|csv|md|js|css|xml|png|jpe?g|gif|svg|webp|pdf|zip|t?gz|mp[34])|` +
			`(?:[\w.-]+/|` + askedFor + `/)+` + askedFor + `)$`),
		rest: []harmless{
			{re(`://(?:` + askedFor + `?:)?` + askedFor + `@`), "://"},
			{re(`(^|\s)-\w` + askedFor + `($|\s)`), "$1-$2"},
			// Who signs in, with no password: ssh://git@host. A token there has digits.
			{re(`\b((?:ssh|git|sftp)://)[a-z][\w.-]{0,19}@`), "$1"},
			{re(`://[a-z][a-z._-]{0,19}@`), "://"},
			{re(`\bsha256:[0-9a-f]{64}\b`), "-"},
			{re(`(\bsort (?:[^;&|]*\s)?)--key[= ]\d[\d.,a-z]{0,7}($|\s)`), "$1-$2"}, // a column
			{re(`(\baws [^;&|]*)--secret-id[= ]\S+`), "$1-"},                        // a secret's name
		},
	}
})

// hasSecretIn reports whether a command looks like it has a password or key in
// it. It's said to whoever saves it, so one that's wrong costs them a blank.
func hasSecretIn(text string) bool {
	var b strings.Builder
	for _, p := range savedcommands.Parts(text) {
		if p.Blank {
			b.WriteString(askedFor)
		} else {
			b.WriteString(strings.ReplaceAll(p.Text, askedFor, "?"))
		}
	}
	return secretIn(b.String())
}

// secretIn is hasSecretIn for text with askedFor for each blank.
func secretIn(text string) bool {
	p := commandSecrets()
	text = withVariables(text)
	for was := ""; was != text; { // one may end with the space that the next starts with
		was = text
		text = p.named.ReplaceAllStringFunc(text, func(found string) string {
			m := p.named.FindStringSubmatch(found)
			if name := m[1]; !p.sounds.MatchString(name) {
				// It may be the secret itself, so it's still looked at.
				return strings.TrimRight(name, `\"' :=`) + " - " + m[2]
			}
			return " - " + m[2]
		})
	}
	text = p.git.ReplaceAllStringFunc(text, func(run string) string {
		if p.address.MatchString(run) {
			return run
		}
		return p.commit.ReplaceAllString(run, "-")
	})
	text = p.key.ReplaceAllStringFunc(text, func(found string) string {
		if m := p.key.FindStringSubmatch(found); p.file.MatchString(strings.Trim(m[2], `"'`)) {
			return m[1] + "-"
		}
		return found
	})
	for _, h := range p.rest {
		text = h.find.ReplaceAllString(text, h.with)
	}
	text = strings.ReplaceAll(text, askedFor, "x")
	return setupfile.Said(text) == setupfile.NotSaid || cleanSecrets(text) != text
}

// withVariables is text with askedFor for each variable and $(command) whose
// value the shell would put there. In single quotes it wouldn't, but one in
// capitals that doesn't start them is for the shell at the other end of an ssh.
func withVariables(text string) string {
	p := commandSecrets()
	var out strings.Builder
	single, double := false, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\' && !single && i+1 < len(text):
			out.WriteByte(c)
			i++
		case c == '\'' && !double:
			single = !single
		case c == '"' && !single:
			double = !double
		case c == '$':
			v := ""
			if single {
				if strings.IndexByte(` ="`, text[i-1]) >= 0 {
					v = p.loud.FindString(text[i:])
				}
			} else if m := p.runs.FindStringSubmatch(text[i:]); m != nil && !p.printsWords(m[1]) && !secretIn(m[1]) {
				v = m[0]
			} else {
				v = p.variable.FindString(text[i:])
			}
			if v != "" {
				out.WriteString(askedFor)
				i += len(v) - 1
				continue
			}
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

// printsWords reports whether run prints words that are written in it, as in
// $(echo -n sam:hunter2 | base64).
func (p secretPatterns) printsWords(run string) bool {
	for _, m := range p.prints.FindAllStringSubmatch(withVariables(run), -1) {
		if p.printed.ReplaceAllString(m[1]+m[2], "") != "" {
			return true
		}
	}
	return false
}
