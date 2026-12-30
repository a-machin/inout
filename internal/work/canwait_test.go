package work

import "testing"

func TestCanWait(t *testing.T) {
	status := Post{ID: "p9", From: From{Tab: "t1", Key: "1A1"}, Kind: "status", Text: "The login route is done.", Affects: []string{"1B", "main"}, Later: []string{"1B"}}
	with := func(change func(*Post)) Post {
		p := status
		change(&p)
		return p
	}
	asked := Post{ID: "p3", From: From{Tab: "t2", Key: "1B2"}, Kind: "question", Text: "Which route?"}
	for name, c := range map[string]struct {
		p      Post
		key    string
		newest bool
		to     Post
		want   bool
	}{
		"named in later, by its workstream":    {p: status, key: "1B2", newest: true, want: true},
		"not the workstream's newest session":  {p: status, key: "1B1"},
		"named in affects alone":               {p: status, key: "main"},
		"a decision":                           {p: with(func(p *Post) { p.Kind = "decision" }), key: "1B2", newest: true, want: true},
		"a question":                           {p: with(func(p *Post) { p.Kind = "question" }), key: "1B2", newest: true},
		"a challenge":                          {p: with(func(p *Post) { p.Kind = "challenge" }), key: "1B2", newest: true},
		"a contract":                           {p: with(func(p *Post) { p.Kind = "contract" }), key: "1B2", newest: true},
		"ready to merge":                       {p: with(func(p *Post) { p.Text = "Branch login is **Ready to\nmerge**." }), key: "1B2", newest: true},
		"ready to be merged":                   {p: with(func(p *Post) { p.Text = "It's ready to be merged" }), key: "1B2", newest: true},
		"ready for merging":                    {p: with(func(p *Post) { p.Text = "Ready for you to merge" }), key: "1B2", newest: true},
		"ready to merge, in its summary":       {p: with(func(p *Post) { p.Summary = "The login work is ready to merge." }), key: "1B2", newest: true},
		"already and emerging":                 {p: with(func(p *Post) { p.Text = "It's already emerging" }), key: "1B2", newest: true, want: true},
		"an answer from another project":       {p: with(func(p *Post) { p.From.Home, p.ReplyTo = "Shop", "p3" }), key: "1B2", newest: true},
		"a post from another project":          {p: with(func(p *Post) { p.From.Home = "Shop" }), key: "1B2", newest: true, want: true},
		"ready_to_merge":                       {p: with(func(p *Post) { p.Text = "login: ready_to_merge" }), key: "1B2", newest: true},
		"merge in italics":                     {p: with(func(p *Post) { p.Text = "It's ready to _merge_" }), key: "1B2", newest: true},
		"ready, with its branch":               {p: with(func(p *Post) { p.Text = "Ready on branch basket-tokens, please merge" }), key: "1B2", newest: true},
		"from the user":                        {p: with(func(p *Post) { p.From = From{Key: "A"} }), key: "1B2", newest: true},
		"from InOut":                           {p: with(func(p *Post) { p.From = From{Key: "InOut"} }), key: "1B2", newest: true},
		"the answer to what it asked":          {p: with(func(p *Post) { p.ReplyTo = "p3" }), key: "1B2", newest: true, to: asked},
		"the answer to what another asked":     {p: with(func(p *Post) { p.ReplyTo = "p3" }), key: "1B2", newest: true, to: Post{ID: "p3", From: From{Key: "1C1"}, Kind: "question"}, want: true},
		"a follow-on from a status of its own": {p: with(func(p *Post) { p.ReplyTo = "p3" }), key: "1B2", newest: true, to: Post{ID: "p3", From: From{Key: "1B2"}, Kind: "status"}, want: true},
	} {
		if got := c.p.CanWait("t9", c.key, c.newest, c.to); got != c.want {
			t.Errorf("%s: CanWait = %v, want %v", name, got, c.want)
		}
	}
}
