package away

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/work"
)

// The user left on 9 Dec at 18:00 and came back on 24 Dec at 9:00.
var (
	left = time.Date(2026, 12, 9, 18, 0, 0, 0, time.Local)
	back = time.Date(2026, 12, 24, 9, 0, 0, 0, time.Local)
)

// day is 14:02 on that day of December.
func day(d int) int64 { return time.Date(2026, 12, d, 14, 2, 0, 0, time.Local).Unix() }

func question(id, tab string, at int64) Decision {
	return Decision{ID: id, Dir: "shop", Title: "Question " + id, Tab: tab, State: "open", Section: "needs-you", Created: at, Updated: at}
}

func session(id, project string) Session {
	return Session{ID: id, Conversation: "c-" + id, Name: id, Project: project, State: "done", Since: day(8), Open: true}
}

func build(in Input) protocol.Away {
	in.From, in.To = left.Unix(), back.Unix()
	return Build(in)
}

func project(t *testing.T, a protocol.Away, id string) protocol.AwayProject {
	t.Helper()
	for _, p := range a.Projects {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no project %q in %+v", id, a.Projects)
	return protocol.AwayProject{}
}

func kinds(items []protocol.AwayItem) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Kind)
	}
	return strings.Join(out, " ")
}

func TestAProjectThatFinished(t *testing.T) {
	s := session("Login page", "recipe")
	s.Since, s.Summary, s.SummaryAt = day(12), "Sign-in works", day(11)
	a := build(Input{
		Projects: []Project{{ID: "recipe", Name: "Recipe app", About: "A site for recipes"}},
		Sessions: []Session{s},
		Posts: map[string][]work.Post{"recipe": {
			{ID: "p1", At: day(8), Kind: "status", Text: "before", From: work.From{Key: "1A1"}},
			{ID: "p2", At: day(12), Kind: "status", Text: "Sign-in is done", From: work.From{Key: "1A1"}},
			{ID: "p3", At: day(12), Kind: "note", Text: "a note", From: work.From{Key: "1A1"}},
		}},
		Cards: map[string][]board.Card{"recipe": {{ID: "b1", Title: "Add sign-in", Column: "done", Moved: day(12)}, {ID: "b2", Title: "Old", Column: "done", Moved: day(2)}}},
	})
	p := project(t, a, "recipe")
	if got := kinds(p.Facts); got != "finished card post" {
		t.Fatalf("facts %q", got)
	}
	if !p.Finished || len(p.Left) != 0 || len(p.Questions) != 0 {
		t.Fatalf("%+v", p)
	}
	if f := p.Facts[0]; f.Tab != "Login page" || !strings.Contains(f.Text, "Sign-in works") || !strings.Contains(f.Source, "11 Dec") {
		t.Fatalf("the session's fact is %+v", f)
	}
}

func TestASessionWithNoSummarySaysSo(t *testing.T) {
	s := session("Login page", "recipe")
	s.Since = day(12)
	p := project(t, build(Input{Projects: []Project{{ID: "recipe"}}, Sessions: []Session{s}}), "recipe")
	if !strings.Contains(p.Facts[0].Text, "no summary was written") {
		t.Fatalf("%+v", p.Facts[0])
	}
}

func TestWhatKeepsAProjectFromBeingFinished(t *testing.T) {
	for name, change := range map[string]func(*Input){
		"a card to do":      func(in *Input) { in.Cards = map[string][]board.Card{"recipe": {{ID: "b1", Column: "todo"}}} },
		"a session working": func(in *Input) { in.Sessions[0].State = "working" },
		"one that stopped":  func(in *Input) { in.Sessions[0].State = "error" },
		"one that's paused": func(in *Input) { in.Sessions[0].State = "paused" },
		"a session waiting": func(in *Input) { in.Sessions[0].Waiting = true },
		"a question":        func(in *Input) { in.Decisions = []Decision{question("d1", "s", day(10))} },
		"it always stays":   func(in *Input) { in.Projects[0].Stays = true },
		"a board not read":  func(in *Input) { in.Projects[0].Unread = true },
		"it's archived":     func(in *Input) { in.Projects[0].Archived, in.Projects[0].ArchivedAt = true, day(13) },
		"nothing was in it": func(in *Input) { in.Sessions = nil },
	} {
		in := Input{Projects: []Project{{ID: "recipe"}}, Sessions: []Session{session("s", "recipe")}}
		change(&in)
		if p := project(t, build(in), "recipe"); p.Finished {
			t.Errorf("%s: it's said to be finished", name)
		}
	}
}

func TestWhatHappenedToSessions(t *testing.T) {
	stopped, paused, closed, before := session("stopped", "p"), session("paused", "p"), session("closed", "p"), session("before", "p")
	stopped.State, stopped.Since, stopped.Why = "error", day(12), "usage limit until 9pm"
	paused.State, paused.Since = "paused", day(12)
	closed.Open, closed.ClosedAt, closed.Why = false, day(13), "close_tab"
	before.Open, before.ClosedAt = false, day(3)
	p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{stopped, paused, closed, before}}), "p")
	if got := kinds(p.Facts); got != "stopped stopped closed" {
		t.Fatalf("facts %q", got)
	}
}

func TestDecisionsMadeWhileAway(t *testing.T) {
	answered, called, old := question("d1", "s", day(8)), question("d2", "s", day(12)), question("d3", "s", day(5))
	answered.State, answered.AnsweredAt, answered.Answer = "sent", day(11), "Use the blue one"
	called.Section = "claudes-call"
	old.State, old.AnsweredAt = "sent", day(6)
	p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{session("s", "p")}, Decisions: []Decision{answered, called, old}}), "p")
	if got := kinds(p.Facts); got != "answered called" {
		t.Fatalf("facts %q", got)
	}
	if !strings.Contains(p.Facts[0].Source, "Use the blue one") {
		t.Fatalf("source %q", p.Facts[0].Source)
	}
	if len(p.Questions) != 0 {
		t.Fatalf("questions %+v", p.Questions)
	}
}

func TestAProjectWhereNothingHappenedSaysNothing(t *testing.T) {
	p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{session("s", "p")}}), "p")
	if len(p.Facts)+len(p.Questions)+len(p.Left) != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestMostThatNeedsHimFirst(t *testing.T) {
	busy := session("busy", "busy")
	busy.Since = day(12)
	a := build(Input{
		Projects:  []Project{{ID: "quiet", Name: "a"}, {ID: "busy", Name: "b"}, {ID: "asks", Name: "c"}},
		Sessions:  []Session{busy, session("s", "asks")},
		Decisions: []Decision{question("d1", "s", day(10))},
	})
	var got []string
	for _, p := range a.Projects {
		got = append(got, p.ID)
	}
	if !slices.Equal(got, []string{"asks", "busy", "quiet"}) {
		t.Fatalf("order %v", got)
	}
}

func TestAnArchivedProjectShowsOnlyWhenItHappenedMeanwhile(t *testing.T) {
	a := build(Input{Projects: []Project{{ID: "now", Archived: true, ArchivedAt: day(12)}, {ID: "long ago", Archived: true, ArchivedAt: day(1)}}})
	if len(a.Projects) != 1 || a.Projects[0].ID != "now" || kinds(a.Projects[0].Facts) != "archived" {
		t.Fatalf("%+v", a.Projects)
	}
}

func shop(commits ...Commit) map[string]Repo {
	return map[string]Repo{"/work/shop": {Main: "main", Commits: commits,
		Tips: map[string]string{"main": "m9", "login": "l9", "basket": "b9", "stacked": "b9"}}}
}

func onBranch(id, project, branch string) Session {
	s := session(id, project)
	s.Repo, s.Branch = "/work/shop", branch
	return s
}

func TestMergesGoToTheProjectTheyCameFrom(t *testing.T) {
	a := build(Input{
		Projects: []Project{{ID: "one", Repo: "/work/shop"}, {ID: "two", Repo: "/work/shop"}},
		Sessions: []Session{onBranch("s1", "one", "login"), onBranch("s2", "two", "gone-since")},
		Repos: shop(
			Commit{ID: "a1", Merged: "l9", At: day(12), Subject: "Bring in sign-in"},
			Commit{ID: "a2", Merged: "x1", At: day(13), Subject: "Merge branch 'gone-since'"},
			Commit{ID: "a3", Merged: "x2", At: day(13), Subject: "Merge the login page, at last"},
			Commit{ID: "a4", At: day(13), Subject: "Fix a typo"},
			Commit{ID: "a5", Merged: "l9", At: day(2), Subject: "Merge login"},
		),
	})
	if got := project(t, a, "one").Facts; len(got) != 1 || !strings.Contains(got[0].Source, "a1") {
		t.Errorf("one has %+v", got)
	}
	if got := project(t, a, "two").Facts; len(got) != 1 || !strings.Contains(got[0].Source, "a2") {
		t.Errorf("two has %+v", got)
	}
	// Two that can't be tied to either are said to be the repo's.
	if len(a.Repos) != 1 || a.Repos[0].Name != "shop" || kinds(a.Repos[0].Facts) != "merged commit" {
		t.Errorf("the repo has %+v", a.Repos)
	}
}

func TestTheOnlyProjectOfARepoHasItsCommits(t *testing.T) {
	a := build(Input{Projects: []Project{{ID: "one", Repo: "/work/shop"}}, Repos: shop(Commit{ID: "a4", At: day(13), Subject: "Fix a typo"})})
	if len(a.Repos) != 0 || kinds(project(t, a, "one").Facts) != "commit" {
		t.Fatalf("%+v", a)
	}
}

// Each rule folds the question it is for, and gives its reason.
func TestQuestionsThatNoLongerMatter(t *testing.T) {
	closed := session("closed", "p")
	closed.Open, closed.OnPurpose, closed.ClosedAt = false, true, day(14)
	gone := onBranch("gone", "p", "deleted-one")
	gone.FolderGone, gone.BranchSeen = true, day(11)
	replacement := question("d9", "open", day(11))
	replacement.State, replacement.AnsweredAt, replacement.Supersedes = "sent", day(12), "d4"
	p := project(t, build(Input{
		Projects: []Project{{ID: "p", Repo: "/work/shop"}},
		Sessions: []Session{closed, onBranch("merged", "p", "login"), gone, session("open", "p")},
		Decisions: []Decision{question("d1", "closed", day(10)), question("d2", "merged", day(10)),
			question("d3", "gone", day(10)), question("d4", "open", day(10)), replacement},
		Repos: shop(Commit{ID: "a1", Merged: "l9", At: day(12), Subject: "Merge login"}),
	}), "p")
	want := map[string]string{"d1": "the session was closed on 14 Dec", "d2": "its branch was merged on 12 Dec",
		"d3": "its branch was deleted", "d4": "replaced by a later question"}
	if len(p.Questions) != len(want) {
		t.Fatalf("questions %+v", p.Questions)
	}
	for _, q := range p.Questions {
		id := strings.TrimPrefix(q.Text, "Question ")
		if q.Why != want[id] {
			t.Errorf("%s: %q, want %q", id, q.Why, want[id])
		}
	}
}

// The number the spec gives: of questions known to be live, none is folded.
func TestNoLiveQuestionIsFolded(t *testing.T) {
	merge := Commit{ID: "a1", Merged: "l9", At: day(12), Subject: "Merge login"}
	closed := func(change func(*Session)) Session {
		s := session("s", "p")
		s.Open, s.OnPurpose, s.ClosedAt = false, true, day(14)
		change(&s)
		return s
	}
	branch := func(name string, change func(*Session)) Session {
		s := onBranch("s", "p", name)
		change(&s)
		return s
	}
	nothing := func(*Session) {}
	later := func(change func(*Decision)) []Decision {
		d := question("d2", "s", day(11))
		d.State, d.AnsweredAt = "sent", day(12)
		change(&d)
		return []Decision{question("d1", "s", day(10)), d}
	}
	d1 := []Decision{question("d1", "s", day(10))}
	for name, tc := range map[string]struct {
		sessions  []Session
		decisions []Decision
		repos     map[string]Repo
	}{
		"its session is open":                       {[]Session{session("s", "p")}, d1, nil},
		"its session crashed":                       {[]Session{closed(func(s *Session) { s.OnPurpose = false })}, d1, nil},
		"asked again after its session closed":      {[]Session{closed(nothing)}, []Decision{question("d1", "s", day(15))}, nil},
		"its conversation is open in another tab":   {[]Session{closed(nothing), func() Session { s := session("other", "p"); s.Conversation = "c-s"; return s }()}, d1, nil},
		"asked after the merge":                     {[]Session{branch("login", nothing)}, []Decision{question("d1", "s", day(13))}, shop(merge)},
		"commits since the merge":                   {[]Session{branch("login", nothing)}, d1, shop(Commit{ID: "a1", Merged: "l5", At: day(12), Subject: "Merge login"})},
		"a branch with no commits of its own yet":   {[]Session{branch("stacked", nothing)}, d1, shop(Commit{ID: "a1", Merged: "b9", At: day(12), Subject: "Merge basket"})},
		"a session on main":                         {[]Session{branch("main", nothing)}, d1, shop(Commit{ID: "a1", Merged: "m9", At: day(12), Subject: "Merge main"})},
		"merged, but the session waits on the user": {[]Session{branch("login", func(s *Session) { s.Waiting = true })}, d1, shop(merge)},
		"merged, but the session is working":        {[]Session{branch("login", func(s *Session) { s.State = "working" })}, d1, shop(merge)},
		"the folder is still there":                 {[]Session{branch("unborn", nothing)}, d1, shop()},
		"only the folder has gone":                  {[]Session{branch("login", func(s *Session) { s.FolderGone = true })}, d1, shop()},
		"git didn't answer":                         {[]Session{branch("deleted-one", func(s *Session) { s.FolderGone, s.BranchSeen = true, day(11) })}, d1, nil},
		"asked after its branch was deleted":        {[]Session{branch("deleted-one", func(s *Session) { s.FolderGone, s.BranchSeen = true, day(9) })}, d1, shop()},
		"changed after its replacement": {[]Session{session("s", "p")}, func() []Decision {
			l := later(func(d *Decision) { d.Supersedes = "d1" })
			l[0].Updated = day(13)
			return l
		}(), nil},
		"no branch is known":                    {[]Session{branch("", func(s *Session) { s.FolderGone, s.BranchSeen = true, day(11) })}, d1, shop()},
		"a later one in its group was answered": {[]Session{session("s", "p")}, later(func(*Decision) {}), nil},
		"its replacement isn't answered":        {[]Session{session("s", "p")}, later(func(d *Decision) { d.Supersedes, d.State, d.AnsweredAt = "d1", "open", 0 }), nil},
		"another repo's d1 was replaced":        {[]Session{session("s", "p")}, later(func(d *Decision) { d.Supersedes, d.Dir = "d1", "elsewhere" }), nil},
	} {
		p := project(t, build(Input{Projects: []Project{{ID: "p", Repo: "/work/shop"}}, Sessions: tc.sessions, Decisions: tc.decisions, Repos: tc.repos}), "p")
		found := false
		for _, q := range p.Questions {
			if q.Text == "Question d1" {
				found = true
				if q.Why != "" {
					t.Errorf("%s: folded, as %q", name, q.Why)
				}
			}
		}
		if !found {
			t.Errorf("%s: the question isn't there at all", name)
		}
	}
}

func TestASessionWaitingNowIsAQuestion(t *testing.T) {
	s := session("Login page", "p")
	s.State, s.Asks, s.Since = "needs_you", "Push to main?", day(12)
	p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{s}}), "p")
	if len(p.Questions) != 1 || p.Questions[0].Why != "" || !strings.Contains(p.Questions[0].Text, "Push to main?") {
		t.Fatalf("%+v", p.Questions)
	}
}

// A flag, or a plugin's word, counts as waiting whatever the session's state,
// once: a decision it's about is in the list already.
func TestASessionThatFinishedButFlaggedIsAQuestion(t *testing.T) {
	s := session("Login page", "p")
	s.Since, s.Waiting, s.Asks = day(12), true, "Which way?"
	p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{s}}), "p")
	if len(p.Questions) != 1 || !strings.Contains(p.Questions[0].Text, "Which way?") || kinds(p.Facts) != "finished" {
		t.Fatalf("%+v", p)
	}
	// Its own flag may be about something else, so both show.
	d1 := []Decision{question("d1", "Login page", day(10))}
	p = project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{s}, Decisions: d1}), "p")
	if len(p.Questions) != 2 {
		t.Fatalf("%+v", p.Questions)
	}
	s.Asks = "" // only a plugin's call, which is about the decision
	p = project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{s}, Decisions: d1}), "p")
	if len(p.Questions) != 1 || p.Questions[0].Text != "Question d1" {
		t.Fatalf("%+v", p.Questions)
	}
}

func TestNoOpenQuestionGoesWithoutAWord(t *testing.T) {
	a := build(Input{
		Projects:  []Project{{Name: "Top level", Stays: true}, {ID: "old", Archived: true, ArchivedAt: day(1)}},
		Sessions:  []Session{session("top", ""), session("s", "old"), session("lost", "a project that's gone")},
		Decisions: []Decision{question("d1", "top", day(10)), question("d2", "s", day(10)), question("d3", "lost", day(10))},
	})
	if len(a.Projects) != 1 || len(a.Projects[0].Questions) != 1 || a.Shelved != 1 || a.Loose != 1 {
		t.Fatalf("%+v", a)
	}
}

func TestQuestionsFromUnknownSessionsAreCounted(t *testing.T) {
	a := build(Input{Projects: []Project{{ID: "p"}}, Decisions: []Decision{question("d1", "nobody", day(10)), question("d2", "", day(1))}})
	if a.Loose != 2 {
		t.Fatalf("%d", a.Loose)
	}
}

func TestAwayFor(t *testing.T) {
	at := func(d, h int) int64 { return time.Date(2026, 12, d, h, 0, 0, 0, time.Local).Unix() }
	for _, tc := range []struct {
		name     string
		from, to int64
		gone     bool
	}{
		{"never used", 0, at(24, 9), false},
		{"a weekend", at(11, 17), at(14, 9), false},
		{"two days", at(10, 9), at(12, 9), false},
		{"fifteen days", at(9, 9), at(24, 9), true},
		{"the clock went back", at(24, 9), at(9, 9), false},
	} {
		if got := Gone(tc.from, tc.to); got != tc.gone {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// A merge's subject names one branch: one that only ends the same is another.
func TestTheBranchAMergeNames(t *testing.T) {
	for subject, want := range map[string]bool{
		"Merge branch 'login'":                         true,
		"Merge branch 'login' into main":               true,
		"Merge remote-tracking branch 'origin/login'":  true,
		"Merge remote-tracking branch 'github/login'":  true,
		"Merge pull request #7 from sam/login":         true,
		"Merge login: people can sign in":              true,
		"Merge branch 'feature/login'":                 false,
		"Merge pull request #8 from sam/feature/login": false,
	} {
		if got := (Commit{Merged: "x1", Subject: subject}).from("login", ""); got != want {
			t.Errorf("%q: %v", subject, got)
		}
	}
}

func needsHim(id, tab, text string, at int64) work.Post {
	return work.Post{ID: id, At: at, From: work.From{Tab: tab, Key: tab, Title: "Login page"}, Kind: "question", Text: text, Summary: text, NeedsUser: true}
}

func reply(id, to, key, tab, kind, text string) work.Post {
	return work.Post{ID: id, At: day(12), From: work.From{Key: key, Tab: tab}, Kind: kind, Text: text, ReplyTo: to}
}

// A post that says it needs the user is a question until it's answered: by them, by
// a main agent saying it's settled, or in the decisions pane.
func TestAPostThatNeedsHimIsAQuestion(t *testing.T) {
	const asks = "Which colour should the login button be?"
	pane := func(state string, answered int64) Decision {
		d := question("d1", "s", day(10))
		d.Title, d.State, d.AnsweredAt = "The colour of the login button", state, answered
		return d
	}
	other := question("d1", "s", day(10))
	other.Title = "Whether to keep the old form"
	closed := session("s", "p")
	closed.Open, closed.OnPurpose, closed.ClosedAt = false, true, day(14)
	flagged := session("s", "p")
	flagged.Waiting, flagged.Asks = true, "Which colour for the login button?"
	near := pane("sent", day(12))
	near.Title = "Which colour for the logout button"
	for name, c := range map[string]struct {
		later     []work.Post
		decisions []Decision
		session   Session
		want      string // the questions' kinds
		why       string
	}{
		"nobody answered":                     {want: "post"},
		"the user replied":                    {later: []work.Post{reply("p2", "p1", "A", "", "note", "green")}},
		"the user replied to an answer":       {later: []work.Post{reply("p2", "p1", "1B", "x", "note", "either"), reply("p3", "p2", "A", "", "note", "green")}},
		"the user wrote something else":       {later: []work.Post{reply("p2", "", "A", "", "note", "green")}, want: "post"},
		"a main agent says it's settled":      {later: []work.Post{reply("p2", "p1", "main", "m", "status", "Settled: green.")}},
		"a main agent says it'll ask":         {later: []work.Post{reply("p2", "p1", "main", "m", "note", "I'll ask.")}, want: "post"},
		"another session says it's settled":   {later: []work.Post{reply("p2", "p1", "1B", "x", "status", "Settled: green.")}, want: "post"},
		"it says so itself":                   {later: []work.Post{reply("p2", "p1", "s", "s", "status", "Settled: green.")}},
		"asked again":                         {later: []work.Post{func() work.Post { p := needsHim("p2", "s", asks, day(12)); p.ReplyTo = "p1"; return p }()}, want: "post"},
		"in the pane too, open":               {decisions: []Decision{pane("open", 0)}, want: "question"},
		"in the pane too, answered":           {decisions: []Decision{pane("sent", day(12))}},
		"answered in the pane before":         {decisions: []Decision{pane("sent", day(9))}, want: "post"},
		"something else is open in the pane":  {decisions: []Decision{other}, want: "question post"},
		"one much like it is answered":        {decisions: []Decision{near}, want: "post"},
		"flagged on the tab too":              {session: flagged, want: "asks"},
		"its session was closed since":        {session: closed, want: "post", why: "the session was closed on 14 Dec"},
		"its session isn't known, still asks": {session: session("other", "p"), want: "post"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.session.ID == "" {
				c.session = session("s", "p")
			}
			p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{c.session}, Decisions: c.decisions,
				Posts: map[string][]work.Post{"p": append([]work.Post{needsHim("p1", "s", asks, day(10))}, c.later...)}}), "p")
			if got := kinds(p.Questions); got != c.want {
				t.Fatalf("questions %q, want %q: %+v", got, c.want, p.Questions)
			}
			if c.want != "" && p.Questions[len(p.Questions)-1].Why != c.why {
				t.Errorf("why %q", p.Questions[len(p.Questions)-1].Why)
			}
			if c.want == "post" && (p.Questions[0].Post == "" || p.Questions[0].Tab != "" || p.Finished != (c.why != "")) {
				t.Errorf("%+v, finished %v", p.Questions[0], p.Finished)
			}
			if c.want == "post" && strings.Contains(kinds(p.Facts), "post") && c.later == nil {
				t.Errorf("it's a question and something that happened: %+v", p.Facts)
			}
		})
	}
}

// One that names its decision is that question, whatever its words.
func TestAPostThatNamesItsDecisionIsCountedOnce(t *testing.T) {
	d := question("d7", "s", day(10))
	p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{session("s", "p")}, Decisions: []Decision{d},
		Posts: map[string][]work.Post{"p": {needsHim("p1", "main", "The help pages need a name. Asked in d7.", day(10))}}}), "p")
	if got := kinds(p.Questions); got != "question" {
		t.Fatalf("questions %q", got)
	}
}

// A post its author took back whole is left out, what it asked too. One with
// only some words put right stays.
func TestAPostTakenBackIsLeftOut(t *testing.T) {
	for wrong, want := range map[string]string{"": "", "needs a name": "post"} {
		fix := reply("p2", "p1", "s", "s", "status", "It has a name already.")
		fix.Corrects, fix.Wrong = "p1", wrong
		p := project(t, build(Input{Projects: []Project{{ID: "p"}}, Sessions: []Session{session("s", "p")},
			Posts: map[string][]work.Post{"p": {needsHim("p1", "s", "The page needs a name", day(10)), fix}}}), "p")
		if got := kinds(p.Questions); got != want {
			t.Errorf("with %q wrong the questions are %q, want %q", wrong, got, want)
		}
	}
}
