package server

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/work"
)

// forumReadMax is the most characters of posts forum-read gives whole. A long
// forum would otherwise cost a session its whole context to look at.
const forumReadMax = 20_000

// shortPost is a post forum-read gives as one line.
type shortPost struct {
	ID        string   `json:"id"`
	At        int64    `json:"at"`
	From      string   `json:"from"`
	Kind      string   `json:"kind"`
	Summary   string   `json:"summary"`
	Affects   []string `json:"affects,omitempty"`
	ReplyTo   string   `json:"replyTo,omitempty"`
	NeedsUser bool     `json:"needsUser,omitempty"`
	Whole     string   `json:"whole"` // the call that gives all of it
}

// forumRead answers forum_read, oldest first: the posts asked for, without
// the notes of who was woken. The newest are whole, up to forumReadMax, and
// so is the first after since, which is how a session is told to read one
// post (work.ReadFrom). The rest are a line each. With an id it's that post
// and the ones in its conversation, all whole. The forum's own tab gets every
// post as it is: one still running an older build asks this.
func (s *Server) forumRead(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Since     string `json:"since"`
		Affecting string `json:"affecting"`
		Project   string `json:"project"`
		ID        string `json:"id"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	r, target, err := s.forumTarget("forum-read", caller, a.Project)
	if err != nil {
		return nil, err
	}
	pf, err := s.forumFor(target.ID)
	if err != nil {
		return nil, err
	}
	if a.ID != "" {
		a.Since, a.Affecting = "", ""
	}
	posts, err := pf.forum.Read(a.Since, a.Affecting)
	if err != nil {
		return nil, err
	}
	if r.Kind == "forum" {
		return append([]work.Post{}, posts...), nil
	}
	posts = slices.DeleteFunc(posts, work.Post.Woke)
	if a.ID != "" {
		if posts = work.Conversation(posts, a.ID); len(posts) == 0 {
			return nil, errors.New("no post is called " + a.ID)
		}
		return posts, nil
	}
	return shortPosts(posts), nil
}

// shortPosts is posts with all but the newest forumReadMax characters of them,
// and the first, as a line each.
func shortPosts(posts []work.Post) []any {
	out := make([]any, len(posts))
	left := forumReadMax
	for i, p := range slices.Backward(posts) {
		left -= len(p.Text)
		short := shortPost{ID: p.ID, At: p.At, From: p.From.Name(), Kind: p.Kind, Summary: p.Headline(),
			Affects: p.Affects, ReplyTo: p.ReplyTo, NeedsUser: p.NeedsUser, Whole: "forum_read id " + p.ID + " (or " + strings.TrimPrefix(work.ReadFrom(p.ID), "forum_read ") + ")"}
		if left >= 0 || i == 0 || i == len(posts)-1 || len(p.Text) <= len(short.Summary) {
			out[i] = p
		} else {
			out[i] = short
		}
	}
	return out
}

// forumView answers the forum's tab: the posts after since, and the id of the
// first that is new to A.
func (s *Server) forumView(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Since string `json:"since"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	_, target, err := s.forumTarget("forum-view", caller, "")
	if err != nil {
		return nil, err
	}
	pf, err := s.forumFor(target.ID)
	if err != nil {
		return nil, err
	}
	posts, err := pf.forum.Read(a.Since, "")
	if err != nil {
		return nil, err
	}
	return work.ForumView{Posts: posts, NewFrom: s.forumNewFrom(target)}, nil
}

// summaryOf is a post's summary as it is kept: one line, no longer than
// work.SummaryMax. One that's too long is cut rather than refused, as the
// post itself has it all.
func summaryOf(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return work.Post{Summary: s}.Headline()
}
