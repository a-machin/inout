// Package linkscan finds links (URLs and file paths) in terminal scrollback
// and Claude transcripts, and classifies and shortens them for display.
package linkscan

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Kind says what a link points at.
type Kind string

const (
	PR       Kind = "pull request"
	Artifact Kind = "artifact"
	Web      Kind = "web"
	File     Kind = "file"
)

// Link is one link found in text. Text is the URL, or the path with its
// :line[:col] stripped. Line is 0 when there was none.
type Link struct {
	Text string
	Kind Kind
	Line int
}

var (
	urlRe  = regexp.MustCompile("https?://[^\\s<>\"'`]+")
	pathRe = regexp.MustCompile(`(?:~/|/|\./)?[\w.@+-]+(?:/[\w.@+-]+)*(?::(\d+)(?::\d+)?)?`)
	extRe  = regexp.MustCompile(`\.[A-Za-z0-9]*[A-Za-z][A-Za-z0-9]*$`)
)

// Span is a link and where it is in the text: from byte Start up to End, its
// :line[:col] included.
type Span struct {
	Start, End int
	Link       Link
}

// Find returns the links in s in order of appearance, duplicates kept.
func Find(s string) []Link {
	var out []Link
	for _, f := range Spans(s) {
		out = append(out, f.Link)
	}
	return out
}

// Spans is Find with where each link is.
func Spans(s string) []Span {
	urls := scanURLs(s)
	all := append([]Span(nil), urls...)

	// Blank out URLs so paths inside them are not found a second time.
	masked := []byte(s)
	for _, u := range urls {
		for i := u.Start; i < u.End; i++ {
			masked[i] = ' '
		}
	}
	all = append(all, scanPaths(string(masked))...)

	sort.SliceStable(all, func(i, j int) bool { return all[i].Start < all[j].Start })
	return all
}

// FindURLs returns only the web-kind links (URLs) in s, for tool output.
func FindURLs(s string) []Link {
	var out []Link
	for _, f := range scanURLs(s) {
		out = append(out, f.Link)
	}
	return out
}

func scanURLs(s string) []Span {
	var out []Span
	for _, m := range urlRe.FindAllStringIndex(s, -1) {
		text := trimURL(s[m[0]:m[1]])
		if text == "" || strings.HasSuffix(text, "://") {
			continue
		}
		out = append(out, Span{m[0], m[0] + len(text), Link{Text: text, Kind: Classify(text)}})
	}
	return out
}

// trimURL drops trailing punctuation and a closing bracket with no opener.
func trimURL(u string) string {
	for u != "" {
		last := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?'\"*", last) >= 0:
		case last == ')' && strings.Count(u, ")") > strings.Count(u, "("):
		case last == ']' && strings.Count(u, "]") > strings.Count(u, "["):
		default:
			return u
		}
		u = u[:len(u)-1]
	}
	return u
}

func scanPaths(s string) []Span {
	var out []Span
	for _, m := range pathRe.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[0], m[1]
		pathEnd := end
		line := 0
		if m[2] >= 0 {
			pathEnd = m[2] - 1 // the colon before the line number
			line, _ = strconv.Atoi(s[m[2]:m[3]])
		} else {
			// A trailing full stop is sentence punctuation, not part of the path.
			for pathEnd > start && s[pathEnd-1] == '.' {
				pathEnd--
			}
			end = pathEnd
		}
		if start > 0 {
			p := s[start-1]
			if p == ':' || p == '_' || (p >= '0' && p <= '9') || (p >= 'a' && p <= 'z') || (p >= 'A' && p <= 'Z') {
				continue
			}
		}
		path := s[start:pathEnd]
		if !strings.Contains(path, "/") || !extRe.MatchString(path[strings.LastIndexByte(path, '/')+1:]) {
			continue
		}
		out = append(out, Span{start, end, Link{Text: path, Kind: File, Line: line}})
	}
	return out
}

// Classify says what kind of link a URL is.
func Classify(rawURL string) Kind {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Web
	}
	if _, _, ok := prParts(u); ok {
		return PR
	}
	if artifactID(u) != "" {
		return Artifact
	}
	return Web
}

// prParts returns the repository path and the number label (#41 or !12)
// when u is a GitHub pull request or GitLab merge request. Both are
// recognised on any host, so GitHub Enterprise and self-hosted GitLab
// count too: owner/repo/pull/41 is GitHub's shape wherever it's served.
func prParts(u *url.URL) (repo, num string, ok bool) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if i := indexOf(parts, "-"); i >= 2 && i+2 < len(parts) && parts[i+1] == "merge_requests" && isNumber(parts[i+2]) {
		return strings.Join(parts[:i], "/"), "!" + parts[i+2], true
	}
	if len(parts) >= 4 && parts[2] == "pull" && isNumber(parts[3]) {
		return parts[0] + "/" + parts[1], "#" + parts[3], true
	}
	return "", "", false
}

func artifactID(u *url.URL) string {
	if u.Hostname() != "claude.ai" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case len(parts) >= 2 && parts[0] == "artifact":
		return parts[1]
	case len(parts) >= 3 && parts[0] == "public" && parts[1] == "artifacts":
		return parts[2]
	}
	return ""
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// Short is the compact label shown for a link.
func Short(l Link) string {
	if l.Kind == File {
		if l.Line > 0 {
			return l.Text + ":" + strconv.Itoa(l.Line)
		}
		return l.Text
	}
	u, err := url.Parse(l.Text)
	if err != nil {
		text := l.Text
		if i := strings.Index(text, "://"); i >= 0 {
			text = text[i+3:]
		}
		return strings.TrimRight(text, "/")
	}
	switch l.Kind {
	case PR:
		if repo, num, ok := prParts(u); ok {
			return repo + " " + num
		}
	case Artifact:
		if id := artifactID(u); id != "" {
			if len(id) > 8 {
				id = id[:8]
			}
			return "claude.ai artifact " + id
		}
	}
	return strings.TrimRight(u.Host+u.Path, "/")
}
