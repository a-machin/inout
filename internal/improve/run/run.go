package run

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/digest"
	"github.com/AaronMachin/inout/internal/improve/repo"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/timetext"
)

// ProjectName is the project every run's session is in.
const ProjectName = "Weekly suggestions"

// OldProjectName is what InOut called that project before. One that still has
// it is found by it and given the new name.
const OldProjectName = "Weekly improvements"

const (
	// quietLimit is how long a session can do nothing before its run fails.
	quietLimit = 2 * time.Hour
	// Every is how often the server calls Tick. A longer gap means the
	// machine slept, which isn't the session being quiet.
	Every = time.Minute
	// digestsKept is how many runs keep their digest, which quotes the user.
	digestsKept = 8
	// shutLimit is how long a session's tab is closed before its run fails:
	// time to reopen one closed by mistake.
	shutLimit = 10 * time.Minute
	// slowStart is how long a session can take to begin before the user is
	// told to look at it.
	slowStart = 5 * time.Minute
	// neverBegan is how long after that such a session's run fails.
	neverBegan = 24 * time.Hour
	// unreadLimit is how many looks in a row a run.json can't be read before
	// the run is let go of. Fewer may be a passing trouble.
	unreadLimit = 5
	week        = 7 * 24 * time.Hour
)

// Opening is the session a run asks for.
type Opening struct {
	Key, Title, Cwd, Prompt string
	Asker                   Asker
}

// Asker is an agent that asked for a run, or somebody not known to be the user. The
// zero one is the user, or their settings.
type Asker struct {
	Agent bool
	Tab   string // the agent's tab, "" when it isn't known
}

// Tab is what a run's session is doing.
type Tab struct {
	Open    bool
	ID      string // its id now, another one once it was closed and reopened
	Begun   bool   // has started work; one that hasn't may be asking to trust its folder
	Working bool
	Waiting bool      // on the user: a question or a permission prompt
	Changed time.Time // when its screen last changed
}

// Runner starts the weekly runs and follows them. Its functions are the
// server's, or a test's.
type Runner struct {
	Now      func() time.Time
	Settings func() (settings.Settings, error)
	Open     func(Opening) (improve.Session, error)
	Look     func(tab string) Tab
	Close    func(tab string) // closes a finished run's session, if it's idle
	Notify   func(text string)
	// CanStart is whether there's a Claude for a run Tick would start. While
	// there isn't, nothing is tried or said, and the run is still due. nil is
	// always.
	CanStart func() bool
	// Spend is asked before a run is started, and says when one InOut started
	// is to end. nil is one that's always high.
	Spend *spend.Gate
	// End ends a run's session, whatever it's doing, and leaves its tab.
	// The error is that it may still be going: it's tried again next Tick.
	End func(tab string) error

	mu sync.Mutex // held for a whole Tick or Start, so there is one run at a time

	// What has been counted while watching the session in quietTab. How long
	// it has been quiet is in last-run.json, as Seen.Quiet.
	quietTab string
	changed  time.Time
	ticked   time.Time
	stuck    time.Duration // how long it has been open without beginning
	shut     time.Duration // how long its tab has been closed
	unread   int           // looks in a row at a run.json that couldn't be read
}

// Tick looks at the newest run, tells the user when it has finished or
// failed, and starts this week's when it's due.
func (r *Runner) Tick(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	l, err := r.last(now)
	if err != nil {
		log.Printf("improve: %v", err)
		return
	}
	set, setErr := r.Settings()
	if err := r.follow(ctx, &l, now, set, setErr); err != nil {
		if ctx.Err() == nil {
			log.Printf("improve: run %s: %v", l.Current.ID, err)
		}
		return
	}
	if low := r.low(); low != l.Low {
		if l.Low = low; !low {
			// Whatever fell due on low went by, even if its time is moved now.
			l.Skipped = now
		}
		if err := l.save(); err != nil {
			log.Printf("improve: %v", err)
			return
		}
	}
	// Settings that can't be read may be ones that switch the run off.
	if setErr != nil || !set.Improvements.Enabled || !l.due(now, set.Improvements) {
		return
	}
	if r.low() {
		if err := l.skipTo(now); err != nil {
			log.Printf("improve: %v", err)
		}
		return
	}
	waits := ""
	switch l.Current.State {
	case improve.Digesting, improve.Analysing:
		// One started by hand just before the due time isn't late.
		if Slot(now, set.Improvements).Sub(l.Tried) < tryAgain {
			return
		}
		waits = "Weekly suggestions: run " + l.Current.ID + " is still going, so no new run. Look at the session " + sessionKey(l.Current.ID) +
			": it may be waiting for you. Closing its tab gives up on it, ten minutes later"
	case improve.Ready:
		waits = "Weekly suggestions: last week's changes are still waiting, so no new run. " + openKey(set)
	}
	if waits != "" {
		if slot := Slot(now, set.Improvements); !l.Told.Equal(slot) {
			l.Told = slot
			if err := l.save(); err != nil {
				log.Printf("improve: %v", err)
				return
			}
			r.Notify(waits)
		}
		return
	}
	if r.CanStart != nil && !r.CanStart() {
		return
	}
	if _, err := r.start(ctx, &l, now, set, setErr, false, Asker{}); err != nil {
		log.Printf("improve: %v", err)
	}
}

// Start starts a run now and gives its id. Without force it is refused when
// none is due or the last one waits for the user; with it, only while a run
// is still going. byHand is that the user asked, and not an agent: on low token
// use only they can.
func (r *Runner) Start(ctx context.Context, force, byHand bool) (string, error) {
	return r.startAs(ctx, force, byHand, Asker{Agent: !byHand})
}

// StartFor is Start for the agent in tab, "" when that isn't known.
func (r *Runner) StartFor(ctx context.Context, force bool, tab string) (string, error) {
	return r.startAs(ctx, force, false, Asker{Agent: true, Tab: tab})
}

func (r *Runner) startAs(ctx context.Context, force, byHand bool, asker Asker) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	l, err := r.last(now)
	if err != nil {
		return "", err
	}
	set, setErr := r.Settings()
	if err := r.follow(ctx, &l, now, set, setErr); err != nil {
		return "", err
	}
	asked := l
	if byHand {
		asked.Skipped = time.Time{} // one that low let go by is theirs to start
	}
	switch state := l.Current.State; {
	case state == improve.Digesting || state == improve.Analysing:
		return "", fmt.Errorf("run %s is still going", l.Current.ID)
	case force:
	case state == improve.Ready:
		return "", fmt.Errorf("run %s is still waiting for you to review it (--force starts another anyway)", l.Current.ID)
	case !asked.owed(now, set.Improvements):
		return "", fmt.Errorf("the next run isn't due until %s (--force starts one now)", dueAt(l.next(now, set.Improvements), "Monday 2 January"))
	}
	return r.start(ctx, &l, now, set, setErr, byHand, asker)
}

func (r *Runner) low() bool { return r.Spend != nil && r.Spend.Level() == spend.Low }

// leave is a Permit for a run, which is to be done with once its session has
// been started: from then on follow ends it.
func (r *Runner) leave(ctx context.Context, byHand bool) (*spend.Permit, error) {
	gate := r.Spend
	if gate == nil {
		gate = spend.New(spend.High)
	}
	if byHand {
		return gate.Asked(ctx, spend.Weekly)
	}
	return gate.Start(ctx, spend.Weekly)
}

// last is last-run.json, made when it isn't there. One that can't be read is
// started afresh rather than taken to mean a run is due.
func (r *Runner) last(now time.Time) (Last, error) {
	l, err := readLast()
	if err == nil {
		// The clock was ahead when these were written. Left as they are, no
		// run would be due until it caught up.
		if l.At.After(now) || l.Tried.After(now) || l.Skipped.After(now) || l.Current.Stuck.After(now) {
			l.At, l.Tried, l.Current.Stuck = earlier(l.At, now), earlier(l.Tried, now), earlier(l.Current.Stuck, now)
			l.Skipped = earlier(l.Skipped, now)
			return l, l.save()
		}
		return l, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		log.Printf("improve: starting last-run.json afresh: %v", err)
	}
	if l, err = first(now); err != nil {
		return Last{}, err
	}
	return l, l.save()
}

// follow brings l up to date with the newest run, failing one that has
// stopped, and tells the user what became of it.
func (r *Runner) follow(ctx context.Context, l *Last, now time.Time, set settings.Settings, setErr error) error {
	if l.Current.ID == "" {
		return nil
	}
	run, err := improve.ReadRun(l.Current.ID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		if r.unread++; r.unread < unreadLimit {
			return err
		}
	}
	r.unread = 0
	if err != nil {
		// Let go of, whatever is wrong with it, or no run would ever start
		// again.
		gone, was := *l, l.Current
		gone.Current = Seen{}
		if !errors.Is(err, os.ErrNotExist) || was.State == improve.Digesting {
			gone.Tried = now // it failed: the next try is a day from here
		}
		if err := gone.save(); err != nil {
			return err
		}
		*l = gone
		switch {
		case !errors.Is(err, os.ErrNotExist):
			log.Printf("improve: %v", err)
			r.Notify("Weekly suggestions: run " + was.ID + " can't be read, so InOut has stopped following it" + r.again(*l, now, set))
		case was.State == improve.Digesting:
			r.Notify("Weekly suggestions didn't start: InOut stopped part-way" + r.again(*l, now, set))
		}
		return nil // its folder was deleted otherwise, by the user
	}
	tab := Tab{}
	if run.Session.Tab != "" {
		tab = r.Look(run.Session.Tab)
	}
	if old := run.Session.Tab; tab.Open && tab.ID != "" && tab.ID != old {
		// Kept in run.json, where the Weekly suggestions tab finds its session.
		err := improve.UpdateRun(ctx, run.ID, func(now *improve.Run) error {
			if now.Session.Tab == old {
				now.Session.Tab = tab.ID
			}
			run = *now
			return nil
		})
		if err != nil {
			return err
		}
	}
	why := ""
	switch run.State {
	case improve.Digesting:
		// start holds the lock while it digests, so nobody is.
		why = "InOut stopped while it was reading the week's transcripts"
	case improve.Analysing:
		before := l.Current
		if tab.Begun {
			// Remembered, as InOut forgets it when a Mac restart ends the
			// session, which then comes back with nothing to do.
			l.Current.Begun = true
		}
		r.watch(run.Session.Tab, tab, &l.Current, now)
		if l.Current != before {
			if err := l.save(); err != nil {
				return err
			}
		}
		stuck := l.Current.Stuck
		if stuck.IsZero() && r.stuck >= slowStart {
			// Remembered, so that restarting InOut doesn't start the day
			// again. Saved first, so it's said once.
			l.Current.Stuck = now
			if err := l.save(); err != nil {
				return err
			}
			r.Notify("Weekly suggestions: its session hasn't begun. It may be asking you to trust its folder, so look at the session " +
				run.Session.Key)
		}
		switch {
		case r.shut >= shutLimit:
			why = "its tab was closed"
		case l.Current.Quiet >= quietLimit:
			why = "its session did nothing for two hours"
		case !l.Current.Begun && !stuck.IsZero() && now.Sub(stuck) >= neverBegan:
			why = "its session never began"
		}
	}
	if r.low() && !run.ByHand && (run.State == improve.Digesting || run.State == improve.Analysing) {
		// What it has made so far stays in its own copy of the files.
		why = improve.StoppedByLow
		if run.Session.Tab != "" && r.End != nil {
			if err := r.End(run.Session.Tab); err != nil {
				return fmt.Errorf("ending it as token use is low: %w", err)
			}
		}
		if err := l.skipTo(now); err != nil {
			return err
		}
	}
	if why != "" {
		if run, err = fail(ctx, run.ID, run.State, why, now); err != nil {
			return err
		}
	}
	was := l.Current.State
	if run.State == was {
		return nil
	}
	text := ""
	switch run.State {
	case improve.Failed:
		l.Tried = now // the next try is a day from here
		text = "Weekly suggestions didn't finish: " + run.Error + r.again(*l, now, set)
	case improve.Ready, improve.Applied:
		d, err := repo.Open().Diff(ctx, run.ID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c := count(d)
		switch {
		case err != nil && run.State == improve.Applied:
			log.Printf("improve: %v", err)
			text = "Weekly suggestions: it finished with nothing for you to answer, but InOut couldn't read what it changed"
		case err != nil:
			log.Printf("improve: %v", err)
			text = "Weekly suggestions: ready to review, but InOut couldn't count the changes. " + openKey(set)
		case c.changes == 0:
			text = "Weekly suggestions: nothing to change this week"
		case run.State == improve.Ready:
			text = fmt.Sprintf("Weekly suggestions: %s to review. %s, or its tab in the global float (%s)",
				plural(left(d, run.Verdicts), "change"), openKey(set), cmp.Or(keys.Resolve(set).KeyFor(keys.GlobalFloat), "in the palette"))
		}
		if err == nil && c.changes > 0 && c.accepted+c.rejected == 0 && run.State == improve.Applied {
			text = "Weekly suggestions: every change it made is to a file InOut doesn't keep, so they can't be applied. " + openKey(set) + " shows them"
		}
		if !set.Improvements.Enabled || setErr != nil {
			day, _, _ := set.Improvements.When()
			off := day.String() + " runs are off (" + openKey(set) + ", then M, turns them on)"
			if setErr != nil {
				off = "No weekly run starts, as settings.json can't be read"
			}
			// In one notice, as a second takes the first one's place on the
			// screen, with what matters first, as InOut's own pop-up cuts it.
			switch {
			case text == "": // all answered before InOut looked
				text = off
			case err == nil && run.State == improve.Ready:
				if setErr == nil {
					off = day.String() + " runs are off: M there turns them on"
				}
				text = fmt.Sprintf("Weekly suggestions: %s to review, with %s. %s", plural(left(d, run.Verdicts), "change"), openKey(set), off)
			case err == nil && c.changes == 0:
				text = off + ". " + text
			default:
				text += ". " + off
			}
		}
		if was == improve.Ready {
			text = "" // the user has just reviewed it
		}
	}
	l.Current.State = run.State
	switch run.State {
	case improve.Ready, improve.Applied, improve.Discarded:
		if run.ID != l.ID {
			l.ID = run.ID
			if run.Started != nil {
				l.At = *run.Started
			}
		}
	}
	// Saved first, so it's never said twice.
	if err := l.save(); err != nil {
		return err
	}
	if text != "" {
		r.Notify(text)
	}
	return nil
}

// openKey is the key that opens the Weekly suggestions page, as the settings have
// it, or where to find it when it has none.
func openKey(set settings.Settings) string {
	return cmp.Or(keys.CommandKey(set, "improvements.show", "I"), "Weekly suggestions in the palette")
}

// dueAt is when a run is due, its day written as layout has it.
func dueAt(t time.Time, layout string) string { return t.Format(layout) + " at " + timetext.Time(t) }

// again is what a notification of a run that failed says comes next.
func (r *Runner) again(l Last, now time.Time, set settings.Settings) string {
	if !set.Improvements.Enabled || !l.owed(now, set.Improvements) {
		return ""
	}
	day, due := l.Tried.Add(tryAgain), l.next(now, set.Improvements)
	switch {
	case !day.After(now):
		return ". It's trying again now"
	case due.Before(day):
		return ". It tries again on " + dueAt(due, "Monday")
	}
	return ". It tries again tomorrow"
}

// watch counts how long the session seen is of, in tab and as t says, has done
// nothing (seen.Quiet), been open without beginning (stuck) or been closed
// (shut), while a server was watching. Time the machine was asleep, or InOut
// wasn't running, isn't counted, and a session waiting on the user isn't quiet.
func (r *Runner) watch(tab string, t Tab, seen *Seen, now time.Time) {
	passed := min(max(now.Sub(r.ticked), 0), Every)
	if tab != r.quietTab {
		if r.quietTab != "" { // else this server has only just started
			seen.Quiet = 0
		}
		r.stuck, r.shut, r.changed = 0, 0, time.Time{}
	}
	if t.Open {
		r.shut = 0
	} else {
		r.shut += passed
	}
	switch {
	case t.Open && !seen.Begun:
		seen.Quiet = 0
		r.stuck += passed
	case t.Working && r.changed.IsZero():
		// Its screen's first look, so there's no telling whether it changes.
	case t.Waiting || t.Working && !t.Changed.Equal(r.changed):
		seen.Quiet = 0
	default:
		seen.Quiet += passed
	}
	r.quietTab, r.changed, r.ticked = tab, t.Changed, now
}

// fail makes run id failed, unless it has moved on from state meanwhile, and
// gives the run as it now is.
func fail(ctx context.Context, id, state, why string, now time.Time) (improve.Run, error) {
	var out improve.Run
	err := improve.UpdateRun(ctx, id, func(run *improve.Run) error {
		if run.State == state {
			run.State, run.Error, run.Finished = improve.Failed, why, &now
		}
		out = *run
		return nil
	})
	return out, err
}

// start does a run's steps up to its session starting. Whatever goes wrong
// is told to the user as well as returned.
func (r *Runner) start(ctx context.Context, l *Last, now time.Time, set settings.Settings, setErr error, byHand bool, asker Asker) (string, error) {
	permit, err := r.leave(ctx, byHand)
	if err != nil {
		return "", err
	}
	defer permit.Done()
	// work ends when token use becomes low, and ctx only with the server.
	work := permit.Context()
	tried := l.Tried
	l.Tried = now
	if err := l.save(); err != nil {
		return "", err
	}
	s, err := repo.Open().StartRun(work, now)
	if err != nil {
		if work.Err() != nil {
			// The server is stopping, so this wasn't a try: the next one makes
			// it. Or token use became low, and nothing was begun.
			l.Tried = tried
			if errors.Is(context.Cause(work), spend.ErrLow) {
				l.Low, l.Skipped = true, now // it may be high again by now, and this isn't made up for
			}
			return "", errors.Join(err, l.save())
		}
		r.Notify("Weekly suggestions didn't start: " + err.Error() + r.again(*l, now, set))
		return "", err
	}
	// From here follow says what becomes of it, in this server or the next.
	l.Current = Seen{ID: s.ID, State: improve.Digesting}
	if err := l.save(); err != nil {
		return "", err
	}
	err = improve.UpdateRun(ctx, s.ID, func(run *improve.Run) error {
		run.State, run.Started, run.Base, run.Head = improve.Digesting, &now, s.Base, s.Base
		run.ByHand = byHand
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := r.begin(work, l, s.ID, now, set, setErr, asker); err != nil {
		if ctx.Err() != nil {
			return "", err // the server is stopping: the next one fails it
		}
		if errors.Is(context.Cause(work), spend.ErrLow) {
			// Said here, as it may be high again by now, and not made up for then.
			l.Low, l.Skipped = true, now
			_, ferr := fail(ctx, s.ID, improve.Digesting, improve.StoppedByLow, now)
			return "", errors.Join(spend.ErrLow, ferr, r.follow(ctx, l, now, set, setErr))
		}
		if _, ferr := fail(ctx, s.ID, improve.Digesting, err.Error(), now); ferr != nil {
			return "", errors.Join(err, ferr)
		}
		return "", errors.Join(err, r.follow(ctx, l, now, set, setErr))
	}
	r.Notify("Weekly suggestions: reading your week. You'll hear when there's something to review")
	r.tidy(s.ID)
	return s.ID, nil
}

// begin writes run id's digest and starts its session.
func (r *Runner) begin(ctx context.Context, l *Last, id string, now time.Time, set settings.Settings, setErr error, asker Asker) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	d, err := digest.Build(ctx, digest.Options{
		Reader:  readers.Claude(home),
		Outputs: filepath.Join(home, ".claude", "projects"),
		Since:   digestFrom(now, *l),
		Now:     now,
		// Settings that can't be read may be ones that switch quotes off.
		Excerpts: setErr == nil && set.Improvements.Excerpts,
		Skip:     paths.Improvements(),
	})
	if err != nil {
		return fmt.Errorf("couldn't read the week's transcripts: %w", err)
	}
	dir := paths.ImprovementRun(id)
	text, err := repo.Open().Scrub(d.Markdown())
	if err != nil {
		return err
	}
	if err := claudewire.WriteFileAtomically(filepath.Join(dir, "digest.md"), text, 0o600); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	session, err := r.Open(Opening{Key: sessionKey(id), Title: ProjectName + " " + id, Cwd: paths.Improvements(), Prompt: prompt(id, dir), Asker: asker})
	if err != nil {
		return fmt.Errorf("couldn't start its session: %w", err)
	}
	// It has started, so it's noted whatever has ended meanwhile, or nothing
	// could end it.
	err = improve.UpdateRun(context.WithoutCancel(ctx), id, func(run *improve.Run) error {
		run.State, run.Session = improve.Analysing, session
		return nil
	})
	if err != nil {
		return err
	}
	l.Current.State, l.Project = improve.Analysing, session.Project
	return l.save()
}

// prompt is a session's first message. How to work is in the improver role.
func prompt(id, dir string) string {
	return fmt.Sprintf("This is weekly suggestions run %s. Its folder is %s: read digest.md there, propose changes in tree/, "+
		"write summary.md, and finish with `inout improve ready %s`. The user isn't watching, so don't stop to ask.", id, dir, id)
}

// digestFrom is how far back the digest goes: to the last run, so a week that
// was skipped is read too, but always a week and never more than four.
func digestFrom(now time.Time, l Last) time.Time {
	back := week
	if l.ID != "" {
		back = min(max(now.Sub(l.At), week), 4*week)
	}
	return now.Add(-back)
}

// tidy closes the sessions of the runs that are over, and deletes the digests
// of old ones. The rest of a run is kept.
func (r *Runner) tidy(current string) {
	runs, err := list(r.Now())
	if err != nil {
		log.Printf("improve: %v", err)
		return
	}
	for _, run := range runs {
		switch run.State {
		case improve.Applied, improve.Discarded, improve.Failed:
			if run.ID != current && run.Session.Tab != "" {
				r.Close(run.Session.Tab)
			}
		}
	}
	for _, run := range runs[min(digestsKept, len(runs)):] {
		if err := os.Remove(filepath.Join(paths.ImprovementRun(run.ID), "digest.md")); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("improve: %v", err)
		}
	}
}

// list is every run with a run.json that can be read, newest first. One from
// after now was made while the clock was ahead, so it goes last.
func list(now time.Time) ([]improve.Run, error) {
	entries, err := os.ReadDir(filepath.Join(paths.Improvements(), "runs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var runs []improve.Run
	for _, e := range entries {
		if run, err := improve.ReadRun(e.Name()); err == nil {
			runs = append(runs, run)
		}
	}
	started := func(r improve.Run) int64 {
		if r.Started == nil || r.Started.After(now) {
			return 0
		}
		return r.Started.UnixNano()
	}
	slices.SortStableFunc(runs, func(a, b improve.Run) int { return cmp.Compare(started(b), started(a)) })
	return runs, nil
}

// newest is the run started last. The error is os.ErrNotExist's kind when
// there are none.
func newest(now time.Time) (improve.Run, error) {
	runs, err := list(now)
	if err != nil {
		return improve.Run{}, err
	}
	if len(runs) == 0 {
		return improve.Run{}, os.ErrNotExist
	}
	return runs[0], nil
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
