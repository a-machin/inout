package server

import (
	"regexp"
	"slices"
	"strings"
	"sync"
)

// mostRan is how many words of a command its shell gives.
const mostRan = 4

// variableFirst is VAR=value.
var variableFirst = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`) })

// isCommand reports whether ran, a command's first words as its shell gives
// them (zshenv), are those of typed. The shell leaves out any VAR=value in
// front, and a cd that something follows, and has a ? for a character that isn't
// a plain one, a space in quotes too.
func isCommand(typed, ran string) bool {
	words := shellWords(typed)
	for len(words) > 0 {
		if variableFirst().MatchString(words[0]) {
			words = words[1:]
			continue
		}
		next := slices.IndexFunc(words, func(w string) bool { return w == "&&" || w == ";" })
		if words[0] != "cd" || next < 0 || next == len(words)-1 {
			break
		}
		words = words[next+1:]
	}
	plain := func(r rune) rune {
		if r < '!' || r > '~' {
			return '?'
		}
		return r
	}
	for i := range words {
		words[i] = strings.Map(plain, words[i])
	}
	return ran != "" && strings.Join(words[:min(len(words), mostRan)], " ") == ran
}

// shellWords is a command in words, as zsh's (z) has them: quotes and $(...)
// hold a word together, and an operator is a word.
func shellWords(command string) []string {
	var out []string
	var word strings.Builder
	end := func() {
		if word.Len() > 0 {
			out = append(out, word.String())
			word.Reset()
		}
	}
	quote, depth := byte(0), 0
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case c == '\\' && quote != '\'' && i+1 < len(command):
			word.WriteByte(c)
			i++
			c = command[i]
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '$' && i+1 < len(command) && command[i+1] == '(':
			word.WriteByte(c)
			i++
			c = '('
			depth++
		case depth > 0:
			switch c {
			case '(':
				depth++
			case ')':
				depth--
			}
		case c == ' ' || c == '\t':
			end()
			continue
		case c == '<' || c == '>':
			if strings.Trim(word.String(), "0123456789") != "" { // else it's 2>
				end()
			}
			word.WriteByte(c)
			for i+1 < len(command) && (command[i+1] == c || command[i+1] == '&') {
				i++
				word.WriteByte(command[i])
			}
			end()
			continue
		case strings.IndexByte("|&;", c) >= 0:
			end()
			word.WriteByte(c)
			if i+1 < len(command) && c != ';' && command[i+1] == c {
				i++
				word.WriteByte(c)
			}
			end()
			continue
		}
		word.WriteByte(c)
	}
	end()
	return out
}
