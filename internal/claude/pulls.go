package claude

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/linkscan"
)

// PullHow is what a conversation has to do with a pull request, the least
// first.
type PullHow int

const (
	PullNone   PullHow = iota
	PullSeen           // it's somewhere in it, what commands printed included
	PullOn             // Claude Code says it's the session's
	PullOpened         // it ran the command that opened it
)

// Pull is a pull request as a conversation has it.
type Pull struct {
	How  PullHow
	Name string    // "example/shelf #51"
	At   time.Time // when it was opened, else last came up; zero when nothing says
}

var (
	pullMaker = regexp.MustCompile(`\b(?:gh\s+pr|glab\s+mr)\s+(?:create|new)\b`)
	lineTime  = regexp.MustCompile(`"timestamp":"([^"]+)"`)
)

// FindPull looks for asked in the conversation at path. It looks at each line
// as it's written and decodes only the few that open a pull request, as most
// of a transcript is what tools printed. more is asked before each line, and
// an error from it stops the reading and is given back.
func FindPull(path string, asked linkscan.AskedPull, more func() error) (Pull, error) {
	f, size, err := openTranscript(path)
	if err != nil {
		return Pull{}, err
	}
	defer f.Close()
	in := bufio.NewReaderSize(io.NewSectionReader(f, 0, size), 256<<10)
	p := pullFinder{asked: asked}
	var long []byte
	for {
		if err := more(); err != nil {
			return Pull{}, err
		}
		line, err := in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, line...)
			continue
		}
		if err == io.EOF {
			return p.best, nil // the last is still being written
		}
		if err != nil {
			return Pull{}, err
		}
		if len(long) > 0 {
			long = append(long, line...)
			line, long = long, long[:0]
		}
		p.line(line)
	}
}

type pullFinder struct {
	asked  linkscan.AskedPull
	best   Pull
	making []string // the calls that are opening one
}

func (p *pullFinder) line(line []byte) {
	if bytes.Contains(line, []byte(`"tool_use"`)) && pullMaker.Match(line) {
		var e conversation.Entry
		decodeEntry(line, false, &e)
		for _, part := range e.Parts {
			if part.Call != nil && pullMaker.MatchString(part.Call.Command) {
				p.making = append(p.making, part.Call.ID)
			}
		}
	}
	if !bytes.Contains(line, []byte("/pull/")) && !bytes.Contains(line, []byte("/merge_requests/")) {
		return
	}
	name := p.asked.In(string(line))
	if name == "" {
		return
	}
	got := Pull{How: PullSeen, Name: name}
	if m := lineTime.FindSubmatch(line); m != nil {
		got.At, _ = time.Parse(time.RFC3339, string(m[1]))
	}
	if bytes.Contains(line, []byte(`"type":"pr-link"`)) && !bytes.Contains(line, []byte(`"message":`)) {
		got.How = PullOn
	}
	if len(p.making) > 0 {
		var e conversation.Entry
		decodeEntry(line, false, &e)
		for _, part := range e.Parts {
			// The command prints it last, after anything it has to say.
			if r := part.Result; r != nil && r.Status != conversation.Failed && slices.Contains(p.making, r.CallID) && p.asked.In(linkscan.LastPull(r.Text)) != "" {
				got.How = PullOpened
			}
		}
	}
	if got.How > p.best.How || got.How == p.best.How && got.How != PullOpened {
		p.best = got
	}
}
