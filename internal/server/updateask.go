package server

// This file is a new release being the user's to say yes to: what the question
// says, and what comes of each answer. With autoUpdate on there's no question.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/update"
	"github.com/AaronMachin/inout/internal/version"
)

// notesMost is about how many rows of a release's notes the question shows, at
// notesWide letters a row. Its box has to fit an ordinary window, or there's no
// saying yes from there.
const (
	notesMost = 16
	notesWide = 50
)

// offerUpdate asks about release tag, unless the user has said "not now" to it
// lately, and installs it on a yes. The question waits for a window, and for as
// long as it takes, until the next look. It reports true when the updater should
// stop, as checkForUpdate does.
func (s *Server) offerUpdate(ctx context.Context, tag string) bool {
	u := s.upd
	if !update.LoadState(u.statePath).MayAsk(tag, s.clock()) {
		return false
	}
	ctx, over := context.WithTimeout(ctx, u.every)
	defer over()
	q := questionArgs{Title: "InOut " + tag + " is out. Install it?", Yes: "install it", No: "not now", stays: true, hush: true,
		Body: "You have " + s.build + ". Your tabs keep running, and inout update --undo puts this one back."}
	q.More, q.Whole = "what's new", releaseNotes(u.notes(ctx, tag), update.Page(version.Releases, tag))
	for {
		answer, err := s.put(q, "", os.Getpid(), ctx.Done())
		switch {
		case err != nil: // the server is stopping
			return true
		case ctx.Err() != nil:
			return s.hasStopped()
		case answer == askYes:
			return s.installAgreed(tag)
		case answer != askNobody:
			err := update.Edit(u.statePath, func(st *update.State) { st.NotNow, st.NotNowAt = tag, s.clock() })
			if err != nil {
				log.Printf("server: update: noting not now: %v", err)
			}
			return false
		}
		if !s.sleep(u.poll) {
			return true
		}
	}
}

// installAgreed installs tag, which the user has said yes to. They're told what
// comes of it either way, as they asked.
func (s *Server) installAgreed(tag string) bool {
	s.toast("Downloading InOut " + tag)
	res, err := s.runUpdate(update.Options{Only: tag, Force: true})
	switch {
	case s.hasStopped():
		return true
	case res.Installed:
		return s.swapWhenIdle(res.To, true)
	case errors.Is(err, update.ErrBusy):
		s.toast("InOut is being updated already")
	case err != nil:
		s.toast(fmt.Sprintf("InOut %s wasn't installed, so this one stays: %v", tag, err))
	default:
		s.toast(fmt.Sprintf("InOut %s wasn't installed: %s", tag, res.Note))
	}
	return false
}

// hasStopped is whether the server is stopping.
func (s *Server) hasStopped() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

var notesLink = onceRegexp(`\[([^\]]*)\]\([^)]*\)`)

// releaseNotes is a release's notes as the question shows them, plain and no more
// than notesMost rows, and where all of them are.
func releaseNotes(notes, page string) string {
	all := "All of it is at " + page
	var lines []string
	rows := 0
	for _, l := range strings.Split(strings.TrimSpace(notes), "\n") {
		l = strings.TrimSpace(strings.TrimLeft(l, "#"))
		l = strings.NewReplacer("**", "", "`", "").Replace(notesLink().ReplaceAllString(l, "$1"))
		if l == "" && (len(lines) == 0 || lines[len(lines)-1] == "") {
			continue
		}
		if rows += 1 + len(l)/notesWide; rows > notesMost {
			lines = append(lines, "...")
			break
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return all
	}
	return strings.Join(lines, "\n") + "\n\n" + all
}

// askChoices is what a question's keys say: y, n and, where it has a word of its
// own for it, v.
func askChoices(a questionArgs) []protocol.Choice {
	no := a.No
	if no == "" {
		no = "don't"
	}
	out := []protocol.Choice{{Key: "y", Label: a.Yes}, {Key: "n", Label: no}}
	if a.More != "" {
		out = append(out, protocol.Choice{Key: "v", Label: a.More})
	}
	return out
}

// askedQuiet is how long the user has to have been still for a swap they've
// said yes to, which is only so it isn't in the middle of a word.
const askedQuiet = 3 * time.Second
