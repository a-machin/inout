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

// forumReadLines is the most posts forum-read gives as a line each.
const forumReadLines = 100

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
	Corrects  string   `json:"corrects,omitempty"`
	Corrected []string `json:"corrected,omitempty"`
}

// correctedPost is a post forum-read gives whole that has been corrected since.
type correctedPost struct {
	work.Post
	Corrected []string `json:"corrected"` // each correction, by its id, and what it says
}

// leftOut stands in forum-read's answer for the posts it leaves out.
type leftOut struct {
	LeftOut int    `json:"leftOut"` // how many
	Posts   string `json:"posts"`   // the first and the last of them
	Read    string `json:"read"`    // the call that gives the newest of them
	Else    string `json:"else"`    // for a session whose tool is from before it had before
}

// forumRead answers forum_read, oldest first: the posts asked for, without
// the notes of who was woken. The newest are whole, up to forumReadMax, and
// so is the first after since, which is how a session is told to read one
// post (work.ReadFrom). The newest forumReadLines of the rest are a line each,
// and a leftOut stands for any older. Before gives the posts before one, the
// same way. With an id it's that post
// and the ones in its conversation, all whole. The forum's own tab gets every
// post as it is: one still running an older build asks this.
func (s *Server) forumRead(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Since     string `json:"since"`
		Before    string `json:"before"`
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
		a.Since, a.Before, a.Affecting = "", "", ""
	}
	posts, err := pf.forum.Read(a.Since, a.Affecting)
	if err != nil {
		return nil, err
	}
	if r.Kind == "forum" {
		return append([]work.Post{}, posts...), nil
	}
	fixes, err := pf.fixes()
	if err != nil {
		return nil, err
	}
	if a.Before != "" {
		if posts, err = postsBefore(pf.forum, posts, a.Before); err != nil {
			return nil, err
		}
	}
	posts = slices.DeleteFunc(posts, work.Post.Woke)
	if a.ID != "" {
		if posts = work.Conversation(posts, a.ID); len(posts) == 0 {
			return nil, errors.New("no post is called " + a.ID)
		}
		out := make([]any, len(posts))
		for i, p := range posts {
			out[i] = p
		}
		return s.readBy(caller, pf, fixes, out), nil
	}
	asked := ""
	if a.Since != "" {
		asked += " since " + a.Since
	}
	if a.Affecting != "" {
		asked += " affecting " + a.Affecting
	}
	project := ""
	if a.Project != "" {
		project = " project " + a.Project
	}
	return s.readBy(caller, pf, fixes, shortPosts(posts, asked, project)), nil
}

// postsBefore is those of posts that come before the post called id in forum.
func postsBefore(forum *work.Forum, posts []work.Post, id string) ([]work.Post, error) {
	all, err := forum.Read("", "")
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for i, p := range all {
		at[p.ID] = i
	}
	end, ok := at[id]
	if !ok {
		return nil, errors.New("no post is called " + id)
	}
	return slices.DeleteFunc(posts, func(p work.Post) bool { return at[p.ID] >= end }), nil
}

// shortPosts is posts with all but the newest forumReadMax characters of them,
// and the first, as a line each, and all but the newest forumReadLines of
// those left out. asked is what else was asked for, for the call that gives
// the ones left out, and project the project named, for every call.
func shortPosts(posts []work.Post, asked, project string) []any {
	out := make([]any, len(posts))
	left, lines := forumReadMax, 0
	for i, p := range slices.Backward(posts) {
		left -= len(p.Text)
		if left < 0 && i < len(posts)-1 {
			lines++
		}
		if i > 0 && lines > forumReadLines {
			note := leftOut{LeftOut: i, Posts: posts[1].ID + " to " + p.ID, Read: "forum_read before " + posts[i+1].ID + asked + project,
				Else: "if your forum_read has no before: since a post's id gives the one after it whole"}
			return append([]any{posts[0], note}, out[i+1:]...)
		}
		short := shortPost{ID: p.ID, At: p.At, From: p.From.Name(), Kind: p.Kind, Summary: p.Headline(),
			Affects: p.Affects, ReplyTo: p.ReplyTo, Corrects: p.Corrects, NeedsUser: p.NeedsUser, Whole: "forum_read id " + p.ID + project + " (or " + strings.TrimPrefix(work.ReadFrom(p.ID), "forum_read ") + ")"}
		if left >= 0 || i == 0 || i == len(posts)-1 || len(p.Text) <= len(short.Summary) {
			out[i] = p
		} else {
			out[i] = short
		}
	}
	return out
}

// forumView answers the forum's tab: the posts after since, the id of the first
// that is new to A, and the one they went to in the window.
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
	return work.ForumView{Posts: posts, NewFrom: s.forumNewFrom(target), GoTo: s.takeForumAt(target.ID), Told: s.toldOf(pf)}, nil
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
