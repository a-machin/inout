package server

// This file is what only the harness and main agents may do by themselves, and
// any other session once the user has said yes to it in InOut's window: making
// and archiving projects, moving, renaming and closing tabs it didn't open, and
// so on. The call is first made as it always was. When all that stops it is who
// asks, the user is asked about it, and it's made again with their yes.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// needsYes is a refusal that the user's yes takes away. op and args are the call
// refused, when that's one another call made (see asCall).
type needsYes struct {
	error
	op   string
	args json.RawMessage
}

func (e needsYes) Unwrap() error { return e.error }

// yesInWindow is what a yes counts as where a call wants the user's words.
const yesInWindow = "yes, in InOut's window"

// yesFirst is, for each call the user can say yes to, the question about it from
// the session in r. It refuses what the call would refuse anyway, so nobody is
// asked about something that can't be done.
var yesFirst = map[string]func(s *Server, r store.TabRecord, raw json.RawMessage) (questionArgs, error){
	"project-create":    askToCreate,
	"project-close":     askToArchive,
	"project-restore":   askToRestore,
	"project-set-repo":  askToSetRepo,
	"repo-home-create":  askToMakeHome,
	"role-write":        askToWriteRole,
	"move-tab":          askToMove,
	"update-tab":        askToUpdateTab,
	"close-tab":         askToCloseTab,
	"flag-tab":          askToFlag,
	"act":               askToStartMain,
	"reload-tab":        askToReload,
	"reload-all":        askToReloadAll,
	"carry-on":          askToCarryOn,
	"closing-questions": askToAskClosing,
	"goes":              askToStartGoes,
	"finish-up":         askToFinishUp,
	"finish-up-undo":    askToUndoFinishUp,
}

// yesFirstBy is yesFirst for calls where it matters which process makes them,
// pid, as a tab can hold both the user and an agent.
var yesFirstBy = map[string]func(s *Server, r store.TabRecord, pid int, raw json.RawMessage) (questionArgs, error){
	"dev-add":     askAboutDev("dev-add"),
	"dev-start":   askAboutDev("dev-start"),
	"dev-restart": askAboutDev("dev-restart"),
	"dev-stop":    askAboutDev("dev-stop"),
}

// takesYes is whether the user can say yes to call op.
func takesYes(op string) bool { return yesFirst[op] != nil || yesFirstBy[op] != nil }

// callAsking answers m, one that takesYes, once the user has said yes when it
// takes that.
func (c *client) callAsking(m protocol.Message) {
	c.answerLater(m, func() (any, error) {
		if err := c.srv.notItsTab(m, c.conn); err != nil {
			return nil, err
		}
		m.PID = callerPID(c.conn)
		return c.srv.callOrAsk(m, func(q questionArgs) (string, error) {
			raw, err := json.Marshal(q)
			if err != nil {
				return "", err
			}
			return c.srv.ask(protocol.Message{Args: raw}, peerPID(c.conn), c.ended)
		})
	})
}

var errChangedMeanwhile = errors.New("what it would do changed while the user was being asked, so nothing was done: try again")

func (s *Server) callOrAsk(m protocol.Message, ask asker) (any, error) {
	out, err := s.runFor(m, "", nil, nil)
	var no needsYes
	if !errors.As(err, &no) {
		return out, err
	}
	op, args := m.Op, m.Args
	if no.op != "" {
		op, args = no.op, no.args
	}
	question := func() (questionArgs, error) {
		r, err := s.callerRecord(op, m.Caller)
		if err != nil {
			return questionArgs{}, err
		}
		if by := yesFirstBy[op]; by != nil {
			return by(s, r, m.PID, args)
		}
		return yesFirst[op](s, r, args)
	}
	q, err := question()
	if err != nil {
		return nil, err
	}
	if err := saidYes(ask(s.numbered(q))); err != nil {
		if using, _ := q.about.([]string); op == "project-close" && len(using) > 0 {
			err = fmt.Errorf("%w (its dev servers are in use: %s)", err, strings.Join(using, ", "))
		}
		return nil, err
	}
	// The answer can take minutes, and was to what the question said.
	again, err := question()
	if err != nil {
		return nil, err
	}
	if q.now, again.now = "", ""; !reflect.DeepEqual(again, q) {
		return nil, errChangedMeanwhile
	}
	return s.runFor(m, op, args, q.about)
}

// saidYes is why answer, the ask call's, isn't a yes.
func saidYes(answer string, err error) error {
	switch {
	case err != nil:
		return err
	case answer == askNobody:
		return errors.New("InOut's window has to be open, as only the user can say yes to this, there")
	case answer == askLate:
		return errors.New("nobody answered in InOut's window, so nothing was changed")
	case answer != askYes:
		return errors.New("the user said no, so nothing was changed")
	}
	return nil
}

// givenYes is the user's yes to a call: with these args, and to what the
// question was about (questionArgs.about).
type givenYes struct {
	args  json.RawMessage
	about any
}

// runFor makes call m, with the user's yes to op with args when op isn't "". A
// session's calls go one at a time, so none goes through on another's yes. about
// is the question's.
func (s *Server) runFor(m protocol.Message, op string, args json.RawMessage, about any) (any, error) {
	one, _ := s.yesTurns.LoadOrStore(m.Caller, new(sync.Mutex))
	one.(*sync.Mutex).Lock()
	defer one.(*sync.Mutex).Unlock()
	if op != "" {
		s.yesTo.Store(op+" "+m.Caller, givenYes{args, about})
		defer s.yesTo.Delete(op + " " + m.Caller)
	}
	return s.run(m)
}

// hasYes is whether the user has said yes to the op tab caller is making now.
func (s *Server) hasYes(op, caller string) bool {
	_, yes := s.yesTo.Load(op + " " + caller)
	return yes
}

// saidYesTo is what the user's yes to the op tab caller is making now was about.
func (s *Server) saidYesTo(op, caller string) (about any, yes bool) {
	given, yes := s.yesTo.Load(op + " " + caller)
	if !yes {
		return nil, false
	}
	return given.(givenYes).about, true
}

// tabWords is tab r in a question: its name, and where it is. Its number is put
// in by numbered, as that shifts when other tabs come and go.
func (s *Server) tabWords(r store.TabRecord) string {
	where := "at the top level"
	if r.ProjectID != "" {
		where = "in " + s.projectWords(r.ProjectID)
	}
	return fmt.Sprintf("%s\x00%s\x00 %s", tabTitle(r), r.ID, where)
}

// numbered is q as it's shown: with each tab's number, for tabWords, and how
// things stand now.
func (s *Server) numbered(q questionArgs) questionArgs {
	parts := strings.Split(q.Body, "\x00")
	for i := 1; i < len(parts); i += 2 {
		parts[i] = s.andNumber(parts[i])
	}
	q.Body = strings.Join(parts, "")
	if q.now != "" {
		q.Body += "\n\n" + q.now
	}
	if q.after != "" {
		q.Whole = q.Body + "\n\n" + q.after
	}
	return q
}

// tabTitle is tab r's name, or its folder for a shell nobody has named: its name
// is then only its program's, such as zsh.
func tabTitle(r store.TabRecord) string {
	name := claude.OneLine(r.Name)
	if name != "" && (r.Kind != "shell" || r.Renamed) {
		return name
	}
	home, _ := os.UserHomeDir()
	return cmp.Or(claude.OneLine(tildePath(r.Cwd, home)), name, "with no name")
}

func (s *Server) projectWords(id string) string {
	if p, err := s.project(id); err == nil && p.Name != "" {
		return claude.OneLine(p.Name)
	}
	return id
}

func askToCreate(s *Server, r store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a projectCreateArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	if err := s.createRefused(r, a); err != nil {
		return q, err
	}
	if err := showsAll(a.Name); err != nil {
		return q, err
	}
	name, role, err := s.checkProject(&a)
	if err != nil {
		return q, err
	}
	does := fmt.Sprintf("It starts a Claude session there, as the role %s", role.Name)
	q.Title, q.Yes = fmt.Sprintf("Make the project %s?", name), "make it"
	if a.Project != "" {
		p, err := s.project(a.Project)
		if err != nil {
			return q, err
		}
		q.Title, q.Yes = fmt.Sprintf("Start a main agent in %s?", claude.OneLine(p.Name)), "start it"
		if p.Archived {
			if err := s.nameFree(p); err != nil {
				return q, err
			}
			does = "It's archived, and comes back. " + does
		}
	}
	if cwd := cmp.Or(a.Cwd, s.ownRepo(r)); cwd != "" && (a.Cwd != "" || a.Project == "") {
		does += ", in " + claude.OneLine(cwd)
	}
	does += "."
	if a.Agent != "" || a.Model != "" {
		does += " Its other sessions run " + claude.OneLine(strings.TrimSpace(a.Agent+" "+a.Model)) + "."
	}
	q.Body = does
	if a.Ticket != "" && a.Project == "" {
		q.Body = "Ticket: " + claude.OneLine(a.Ticket) + "\n" + q.Body
	}
	if a.About != "" {
		q.Body = "What it's about: " + a.About + "\n\n" + q.Body
	}
	if a.Prompt != "" {
		q.Whole = q.Body + "\n\nThe session is first told:\n" + a.Prompt
		q.Body += " What it's first told shows at v."
	}
	return q, nil
}

func askToArchive(s *Server, r store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		Project string `json:"project"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return q, err
		}
	}
	named := cmp.Or(a.Project, r.ProjectID)
	if named == "" {
		return q, errors.New("project_close needs a project")
	}
	p, err := s.projectNamed(named, false)
	if err != nil {
		return q, err
	}
	if p.Archived {
		return q, fmt.Errorf("%s is archived already", p.ID)
	}
	if blocked := s.closeBlocked(p.ID, r.ID, true); len(blocked) > 0 {
		return q, fmt.Errorf("can't close %s yet: %s", p.ID, strings.Join(blocked, ", "))
	}
	q.Title, q.Yes = fmt.Sprintf("Archive the project %s?", claude.OneLine(p.Name)), "archive it"
	var tabs []string
	for _, t := range s.tabs.Listed() {
		if t.Record.ProjectID == p.ID && (t.Record.InBar() && !ownKind(t.Record) || t.Record.FloatShell) {
			name := tabTitle(t.Record)
			if t.Record.ID == r.ID {
				name += " (the one asking)"
			}
			tabs = append(tabs, name)
		}
	}
	q.Body = "It has no session open."
	if len(tabs) > 0 {
		q.Body = "Its sessions and shells close: " + strings.Join(tabs, ", ") + "."
	}
	for _, why := range s.closeBlocked(p.ID, r.ID, false) {
		why, _, _ = strings.Cut(why, " (ask the user")
		q.Body += "\n" + claude.OneLine(why) + "."
	}
	if using := s.devUsedOutside(s.tabs.allRecords(), p.ID, r.ID, true); len(using) > 0 {
		q.about = using
		q.Body += "\nIts dev servers stop. " + usingWords(using)
	}
	q.Body += "\n\nIts forum, board and notes are kept. Restoring the project brings those back, but doesn't open its sessions again."
	return q, nil
}

func askToRestore(s *Server, _ store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		Project string `json:"project"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	if a.Project == "" {
		return q, errors.New("project_restore needs a project")
	}
	p, err := s.projectNamed(a.Project, true)
	if err != nil {
		return q, err
	}
	if !p.Archived {
		return q, fmt.Errorf("%s isn't archived", p.ID)
	}
	if err := s.nameFree(p); err != nil {
		return q, err
	}
	return questionArgs{Title: fmt.Sprintf("Bring back the project %s?", claude.OneLine(p.Name)), Yes: "bring it back",
		Body: "It's archived. It goes back in the list of projects."}, nil
}

// nameFree is why archived p can't come back: another project has its name.
func (s *Server) nameFree(p work.Project) error {
	if other := s.namedSame(p, p.Name); other != "" {
		return fmt.Errorf("can't restore %q: %s has that name now", p.Name, other)
	}
	return nil
}

// namedSame is the id of another open project called name, "" for none.
func (s *Server) namedSame(p work.Project, name string) string {
	for _, o := range s.projects() {
		if o.ID != p.ID && !o.Archived && work.SameName(o.Name, name) {
			return o.ID
		}
	}
	return ""
}

func askToSetRepo(s *Server, r store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		Project string `json:"project"`
		Repo    string `json:"repo"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	if a.Project = cmp.Or(a.Project, r.ProjectID); a.Project == "" {
		return q, errors.New("project_set_repo needs a project")
	}
	p, err := s.project(a.Project)
	if err != nil {
		return q, err
	}
	if p.Home != "" {
		return q, fmt.Errorf("%q is the home of %s, so its repo stays that", p.Name, p.Home)
	}
	repo := strings.TrimSpace(a.Repo)
	if repo != "" {
		if repo, err = s.resolveRepo(repo); err != nil {
			return q, err
		}
	}
	was := p.Repo
	if repo == "" {
		was = cmp.Or(p.Repo, p.LastRepo) // the one worked out from its tabs is forgotten too
	}
	if repo == was {
		return q, fmt.Errorf("%s has that already", p.ID)
	}
	about := "\n\nThis is the repo InOut lists the project under. No files or sessions move."
	if repo == "" {
		about += " With none set, InOut works it out from its sessions."
	}
	return questionArgs{Title: fmt.Sprintf("Change which repo %s is in?", claude.OneLine(p.Name)), Yes: "change it",
		Body: "Now: " + cmp.Or(claude.OneLine(was), "not set") + "\nIt would be: " + cmp.Or(claude.OneLine(repo), "not set") + about}, nil
}

func askToMakeHome(s *Server, _ store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		Repo    string `json:"repo"`
		Project string `json:"project"`
		Name    string `json:"name"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	if s.work == nil {
		return q, errors.New("projects aren't loaded")
	}
	repo, named, name, err := s.homeAsked(a.Repo, a.Project, a.Name)
	if err != nil {
		return q, err
	}
	p, found, err := s.homeChoice(repo, named, name)
	if err != nil {
		return q, err
	}
	where := "a new project called " + cmp.Or(name, filepath.Base(repo))
	if found {
		if main := s.tabs.mainID(p.ID); main != "" && p.Home == repo {
			return q, fmt.Errorf("%s has a main agent already, in %s of %s", repo, s.calledTab(main), s.projectWords(p.ID))
		}
		where = "the project " + claude.OneLine(p.Name)
	}
	return questionArgs{Title: fmt.Sprintf("Open a main agent for the repo %s?", filepath.Base(repo)), Yes: "open it",
		Body: fmt.Sprintf("It's a Claude session for the whole of %s. It answers questions about the repo and keeps notes on it that the repo's other sessions can read. It opens in %s.", claude.OneLine(repo), where)}, nil
}

// noneHidden refuses a role that has characters in it that don't show: it's kept
// as it's written, and the user is asked about what they see.
func noneHidden(content string) error {
	if first := unseen.First(content); first != "" {
		return fmt.Errorf("the role has characters in it that don't show, which the user couldn't see. The first is %s: take them out", first)
	}
	return nil
}

func askToWriteRole(_ *Server, _ store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	if a.Name == roles.Harness {
		return q, errors.New("the harness role is InOut's own and can't be written")
	}
	if err := noneHidden(a.Content); err != nil {
		return q, err
	}
	r, err := roles.Parse(a.Name, a.Content)
	if err != nil {
		return q, err
	}
	if _, err := os.Lstat(filepath.Join(paths.Roles(), a.Name+".md")); err == nil {
		return q, fmt.Errorf("a role called %s is already there", a.Name)
	}
	q = questionArgs{Title: fmt.Sprintf("Add the role %s?", a.Name), Yes: "add it",
		Body: strings.TrimSpace(r.Description + "\n\nA role is instructions a session can be started with. This only adds it, and starts nothing.")}
	q.Whole = q.Body + "\n\n" + a.Content
	q.Body += " The file shows at v."
	return q, nil
}

func askToMove(s *Server, from store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		ID      string `json:"id"`
		Project string `json:"project"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	if err := s.moveRefused(a.ID, a.Project); err != nil {
		return q, err
	}
	r, _ := s.tabs.listedRecord(a.ID)
	if r.ProjectID == a.Project {
		return q, errors.New("it's there already")
	}
	to := "the top level"
	if a.Project != "" {
		to = s.projectWords(a.Project)
	}
	q.Title, q.Yes = fmt.Sprintf("Move %s to %s?", tabTitle(r), to), "move it"
	q.Body = s.tabWords(r) + "."
	list := tabRecords(s.tabs.Listed())
	moving := family(list, a.ID)
	if a.ID != from.ID && moving[from.ID] {
		return q, errors.New("this session's own tab is under it, and would move too")
	}
	if under := len(moving) - 1; under > 0 {
		q.Body += fmt.Sprintf(" The %d under it move too.", under)
	}
	mains := 0
	for _, t := range list {
		if !moving[t.ID] || t.Key != "main" || t.ProjectID == a.Project {
			continue
		}
		if mains++; mains > 1 && a.Project != "" {
			return q, errors.New("those tabs hold more than one main agent")
		}
		if t.ProjectID != "" {
			q.Body += fmt.Sprintf("\n%s stops being the main agent of %s.", tabTitle(t), s.projectWords(t.ProjectID))
		}
	}
	if s.emptiedBy(r.ProjectID, moving) {
		q.Body += "\n\n" + s.projectWords(r.ProjectID) + " is archived, as nothing else is open in it."
	}
	return q, nil
}

// emptiedBy is whether project goes to the archive once the tabs in moving
// have left it.
func (s *Server) emptiedBy(project string, moving map[string]bool) bool {
	p, err := s.project(project)
	return err == nil && !p.Archived && !s.staysOpen(p) && !s.hasSessions(project, moving)
}

func askToUpdateTab(s *Server, _ store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a updateTabArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	r, listed := s.tabs.listedRecord(a.ID)
	if !listed {
		return q, fmt.Errorf("no tab has the id %s", a.ID)
	}
	var does []string
	if a.Name != nil {
		does = append(does, "Name: "+cmp.Or(claude.OneLine(r.Name), "none")+" → "+cmp.Or(claude.OneLine(*a.Name), "none"))
	}
	if a.Group != nil {
		does = append(does, "Group: "+cmp.Or(claude.OneLine(r.Group), "none")+" → "+cmp.Or(claude.OneLine(*a.Group), "none"))
	}
	if a.Position > 0 {
		does = append(does, fmt.Sprintf("Place in the list: %d", a.Position))
	}
	if len(does) == 0 {
		return q, errors.New("give a name, a group or a position")
	}
	return questionArgs{Title: fmt.Sprintf("Change %s?", tabTitle(r)), Yes: "change it",
		Body: strings.Join(does, "\n") + "\n\nIt's " + s.tabWords(r) + "."}, nil
}

func askToCloseTab(s *Server, from store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	tab := s.tabs.Get(a.ID)
	if tab == nil {
		return q, fmt.Errorf("no tab has the id %s", a.ID)
	}
	r := tab.Record
	q.Title, q.Yes = fmt.Sprintf("Close %s?", tabTitle(r)), "close it"
	q.Body = "It's " + s.tabWords(r) + ". What runs in it ends, even if it's in the middle of something."
	if using := s.devTabUsers(r, from.ID); len(using) > 0 {
		q.about = using
		q.Body += "\n" + usingWords(using)
	}
	if r.Key == "main" && r.ProjectID != "" {
		q.Body += "\nIt's the main agent of " + s.projectWords(r.ProjectID) + ", which is left without one."
	}
	if why := s.closeHeld(a.ID, false); why != nil {
		q.Body += "\nIt " + why.Error() + "."
	}
	if r.InBar() && !ownKind(r) {
		q.Body += "\n\nClosed tabs can open it again."
	}
	return q, nil
}

func askToFlag(s *Server, _ store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	r, listed := s.tabs.listedRecord(a.ID)
	if !listed {
		return q, fmt.Errorf("no tab has the id %s", a.ID)
	}
	line := claude.FlagLine(a.Text)
	if line == "" {
		on := r
		if !s.isShell(a.ID) {
			on, _ = s.tabs.listedRecord(s.lookTab(a.ID))
		}
		if c := on.Claude; c == nil || c.Look == "" && !c.LookFlagged && !c.LookAt.After(c.LookCleared) && c.Asked == "" {
			return q, errors.New(noFlag)
		}
		says := ""
		if on.Claude.Look != "" {
			says = "The flag says: " + claude.OneLine(on.Claude.Look) + "\n\n"
		}
		return questionArgs{Title: fmt.Sprintf("Clear the flag on %s?", tabTitle(r)), Yes: "clear it", Body: says + "It's " + s.tabWords(r) + "."}, nil
	}
	return questionArgs{Title: fmt.Sprintf("Flag %s as needing you?", tabTitle(r)), Yes: "flag it",
		Body: "It would say: " + line + "\n\nIt's " + s.tabWords(r) + "."}, nil
}

func askToStartMain(s *Server, r store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a actRequest
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	id, err := s.actProject(r, a.On)
	if err != nil {
		return q, err
	}
	return questionArgs{Title: fmt.Sprintf("Start %s's main agent?", s.projectWords(id)), Yes: "start it",
		Body: "It isn't running. It starts a session, and your window goes to it."}, nil
}

// mayTouchNow is mayTouch, or the user's yes, for from's op on target.
func (s *Server) mayTouchNow(op string, from, target store.TabRecord) error {
	err := mayTouch(op, from, target, s.mainOf)
	if err == nil || errors.Is(err, errNotOpenedHere) && s.hasYes(op, from.ID) {
		return nil
	}
	said := fmt.Errorf("%s %w", s.calledTab(target.ID), err)
	if errors.Is(err, errNotOpenedHere) && yesFirst[op] != nil {
		return needsYes{error: said}
	}
	return said
}

// registerAlwaysAsked adds the calls the user is asked about whoever makes
// them, the harness included.
func (s *Server) registerAlwaysAsked() {
	yes := func(op, caller string) error {
		if _, err := s.callerRecord(op, caller); err != nil {
			return err
		}
		if !s.hasYes(op, caller) {
			return needsYes{error: errors.New("only the user can say yes to this, in InOut's window")}
		}
		return nil
	}
	s.calls["reload-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a tabNamed
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if err := yes("reload-tab", caller); err != nil {
			return nil, err
		}
		return s.reloadSaid(a.ID)
	}
	s.calls["reload-all"] = func(caller string, _ json.RawMessage) (any, error) {
		if err := yes("reload-all", caller); err != nil {
			return nil, err
		}
		said, _ := s.reloadAllSaid() // some may have been, so it's no error
		return said, nil
	}
	s.calls["closing-questions"] = s.closingCall
	s.calls["carry-on"] = func(caller string, _ json.RawMessage) (any, error) {
		if err := yes("carry-on", caller); err != nil {
			return nil, err
		}
		return s.carryOnForAgent(), nil
	}
	s.calls["finish-up"] = func(caller string, _ json.RawMessage) (any, error) {
		if err := yes("finish-up", caller); err != nil {
			return nil, err
		}
		return s.finishAsked(), nil
	}
	s.calls["finish-up-undo"] = func(caller string, _ json.RawMessage) (any, error) {
		if err := yes("finish-up-undo", caller); err != nil {
			return nil, err
		}
		return s.finishUndo(), nil
	}
}

// closingCall asks another session its closing questions for caller's agent. It
// starts a turn there, so it takes what typing into that tab does, or the user's
// yes.
func (s *Server) closingCall(caller string, raw json.RawMessage) (any, error) {
	var a tabNamed
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	tab, err := s.touch("closing-questions", caller, a.ID)
	if err != nil {
		return nil, err
	}
	if err := s.askClosing(a.ID, byAgent); err != nil {
		return nil, fmt.Errorf("%s wasn't asked: it %w", claude.OneLine(tab.Record.Name), err)
	}
	return "ok", nil
}

func askToAskClosing(s *Server, _ store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a tabNamed
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	tab := s.tabs.Get(a.ID)
	if tab == nil {
		return q, fmt.Errorf("no tab has the id %s", a.ID)
	}
	if err := s.closingRefused(tab, byAgent); err != nil {
		return q, fmt.Errorf("%s wasn't asked: it %w", claude.OneLine(tab.Record.Name), err)
	}
	return questionArgs{Title: fmt.Sprintf("Ask %s its closing questions?", tabTitle(tab.Record)), Yes: "ask it",
		Body: "It's " + s.tabWords(tab.Record) + ". It's asked what it didn't test, what the next one should know and what got in its way, which starts a turn there and uses tokens."}, nil
}

// tabNamed is what a call about one tab is sent.
type tabNamed struct {
	ID string `json:"id"`
}

func askToReload(s *Server, r store.TabRecord, raw json.RawMessage) (q questionArgs, err error) {
	var a tabNamed
	if err := json.Unmarshal(raw, &a); err != nil {
		return q, err
	}
	tab := s.tabs.Get(a.ID)
	if tab == nil {
		return q, fmt.Errorf("no tab has the id %s", a.ID)
	}
	if !tab.Term.HasHolder() {
		return q, errors.New("it has no holder")
	}
	t := tab.Record
	what := "It moves onto the InOut now installed and keeps running."
	switch {
	case isView(t):
		what = "It starts again on the InOut now installed, unless something is half written in it."
	case t.SpaceTab():
		what = "Its program starts again, as it's now installed. Anything typed there that it hasn't kept is lost."
	case tab.Term.Build() == "" && t.Claude != nil:
		what = "Its program is from an older InOut and has to restart, which cuts off what it's doing. Claude resumes the same session, if its conversation is still there."
	case tab.Term.Build() == "":
		what = "Its program is from an older InOut and has to restart, which cuts off what it's doing."
	}
	q = questionArgs{Title: fmt.Sprintf("Update %s to the newest InOut?", tabTitle(t)), Yes: "update it", Body: "It's " + s.tabWords(t) + ". " + what}
	if t.ID == r.ID {
		q.Body += "\nIt's the tab that's asking."
	}
	return q, nil
}

func askToReloadAll(s *Server, _ store.TabRecord, _ json.RawMessage) (questionArgs, error) {
	list := s.tabs.List()
	old := 0
	for _, t := range list {
		if t.Term.HasHolder() && t.Term.Build() == "" {
			old++
		}
	}
	q := questionArgs{Title: "Update every tab to the newest InOut?", Yes: "update them",
		Body: "They move onto the InOut now installed and keep running. Forum, board and notes tabs start again, unless something is half written, and so does a plugin's tab whose program has changed.",
		now:  fmt.Sprintf("There are %d, floating terminals included.", len(list))}
	if old > 0 {
		q.Body += fmt.Sprintf(" %d from an older InOut have to restart their program, which cuts off what it's doing.", old)
	}
	return q, nil
}

func askToCarryOn(s *Server, _ store.TabRecord, _ json.RawMessage) (q questionArgs, err error) {
	stopped := s.toCarryOn()
	if len(stopped) == 0 {
		return q, errors.New(s.noneToCarryOn())
	}
	var names []string
	for _, t := range stopped {
		if len(names) == carryOnNamed {
			names = append(names, fmt.Sprintf("and %d more", len(stopped)-carryOnNamed))
			break
		}
		names = append(names, s.whichTab(t.Record))
	}
	return questionArgs{Title: "Carry on the stopped sessions?", Yes: "carry on",
		Body: fmt.Sprintf("InOut types %q and Enter into every session that's still stopped by a failed sign-in, or by a usage limit that has lifted. If you haven't signed in again they stop again. Those in a project that you or its budget asked to stop are left out.", carryOnText),
		now:  "Stopped now: " + strings.Join(names, ", ") + "."}, nil
}

// carryOnNamed is how many of the stopped sessions the question names.
const carryOnNamed = 8
