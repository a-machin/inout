package app

// This file keeps settings.json and the person's themes off the keys. The
// window goes by a copy of them in memory, which a change is made to at once.
// The files themselves are written and read again behind it, one thing at a
// time and in the order asked, and the copy is replaced by what they have.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/configfile"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/theme"
)

// files is the copy: as the files were last read, with the changes made here
// since. It's replaced whole, never changed in place, as work beside Update
// may have hold of it.
type files struct {
	settings settings.File
	themes   configfile.Folder
	changes  []settingslog.Change // newest first
}

func readFiles(settingsFile, themeDir, changesFile string) files {
	var changes []settingslog.Change
	var err error
	if changesFile != "" {
		changes, err = settingslog.Changes(changesFile, 0)
	}
	if err != nil {
		log.Printf("app: reading what was changed in the settings: %v", err)
	}
	return files{settings.Read(settingsFile), theme.Files(themeDir).Hold(), changes}
}

// same is whether the settings and themes are, whatever was changed on the way.
func (f files) same(g files) bool { return f.settings.Same(g.settings) && f.themes.Same(g.themes) }

// fileWork is something to do to the files, off the keys.
type fileWork struct {
	// do runs beside Update, so it must not touch the Model. nil only reads
	// the files again.
	do func() error
	// then is called in Update with what do gave, once the window has taken the
	// files as they are now. Without one, an error is said.
	then func(m *Model, err error) tea.Cmd
	// ending is the save that then goes on to, for when the window ends before
	// then is called.
	ending *endingSave
	// apart is for work after which the window takes nothing from the files.
	apart bool
}

// endingSave is a save that waits on something being looked for first.
type endingSave struct {
	// wanted is asked at the end of each Update: whoever asked for the save may
	// have left it since, or typed more.
	wanted  func() bool
	dropped atomic.Bool
	// write saves it. The Model may still be in use, so it mustn't touch it.
	write func() error
}

// changes reports whether w leaves the files different from the copy as it
// was when w was asked for.
func (w fileWork) changes() bool { return w.do != nil && !w.apart }

// fileWorker does the work.
type fileWorker struct {
	// background is on in the real program. Without it all the work is done at
	// the end of the Update that asked, so a test finds it in the file.
	background bool
	out        bool // a command is on its way; Update's own

	mu      sync.Mutex // for waiting
	waiting []fileWork
	doing   sync.Mutex   // one thing at a time
	last    *fileWorkMsg // what was done last, until Update has it; mu's
}

// fileWorkMsg is one thing done, and the files after it when read is true.
type fileWorkMsg struct {
	work  fileWork
	err   error
	files files
	read  bool
}

// later has w done, after what's waiting already.
func (m *Model) later(w fileWork) {
	if why := m.showsOnly; why != "" {
		w.ending = nil
		if w.changes() {
			w.do = func() error { return errors.New(why) }
		}
	}
	if w.ending != nil {
		m.endings = append(m.endings, w.ending)
	}
	f := &m.worker
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.waiting); w.do == nil && w.then == nil && n > 0 && !f.waiting[n-1].apart {
		return // that one reads them too
	}
	f.waiting = append(f.waiting, w)
}

// showsOnly is why a window on srv can only show things, "" when it can do them all.
func showsOnly(srv Server) string {
	if s, ok := srv.(interface{ ShowsOnly() string }); ok {
		return s.ShowsOnly()
	}
	return ""
}

// takeShowsOnly notes whether the window on srv only shows things. One that does
// saves nothing of what it was already waiting to.
func (m *Model) takeShowsOnly(srv Server) {
	if m.showsOnly = showsOnly(srv); m.showsOnly != "" {
		m.saver.mu.Lock()
		m.saver.want = nil
		m.saver.mu.Unlock()
	}
}

// next does the first thing waiting, if there is one, and reads the files
// after it.
func (f *fileWorker) next(read func() files) (msg fileWorkMsg, ok bool) {
	f.doing.Lock()
	defer f.doing.Unlock()
	f.mu.Lock()
	if len(f.waiting) == 0 {
		f.mu.Unlock()
		return msg, false
	}
	msg.work = f.waiting[0]
	f.waiting = f.waiting[1:]
	f.mu.Unlock()
	if msg.work.do != nil {
		msg.err = msg.work.do()
	}
	f.mu.Lock()
	f.last = &msg
	f.mu.Unlock()
	if !msg.work.apart && !f.changeWaits() {
		msg.files, msg.read = read(), true
	}
	return msg, true
}

// busy reports whether anything is waiting or on its way.
func (f *fileWorker) busy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.out || len(f.waiting) > 0
}

func (f *fileWorker) changeWaits() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range f.waiting {
		if w.changes() {
			return true
		}
	}
	return false
}

// finish does all that's waiting, as the window ends, and reports whether
// there was anything, and why the first that couldn't be saved wasn't. When
// another InOut won't let go of the settings it's given up after one wait.
func (f *fileWorker) finish() (any bool, failed error) {
	defer func() {
		f.mu.Lock()
		f.last = nil // it's been told here
		f.mu.Unlock()
	}()
	f.doing.Lock() // one on its way when the window went is told to nobody else
	f.mu.Lock()
	msg := f.last
	f.last = nil
	f.mu.Unlock()
	f.doing.Unlock()
	for {
		if msg == nil {
			one, ok := f.next(func() files { return files{} })
			if !ok {
				return any, failed
			}
			msg = &one
		}
		err := msg.err
		if e := msg.work.ending; err == nil && e != nil && !e.dropped.Load() {
			err = e.write()
		}
		msg, any = nil, true
		if err == nil {
			continue
		}
		log.Printf("app: saving as the window closed: %v", err)
		if errors.Is(err, settingslog.ErrNotNoted) {
			continue // it's saved
		}
		if failed == nil {
			failed = err
		}
		if errors.Is(err, settings.ErrLocked) {
			f.mu.Lock()
			f.waiting = nil
			f.mu.Unlock()
		}
	}
}

// leavingQuiet is how long leaving waits for a save before it says so.
const leavingQuiet = 700 * time.Millisecond

// finishWork is finish as the window is left, with the server told. The
// window has gone, so what it says goes to the terminal it was in.
func (m *Model) finishWork(say io.Writer) {
	said := make(chan struct{})
	wait := time.AfterFunc(leavingQuiet, func() {
		defer close(said)
		fmt.Fprintln(say, "InOut is saving your settings. Another InOut is using them, so this can take up to 10 seconds.")
	})
	any, err := m.worker.finish()
	if !wait.Stop() {
		<-said
	}
	var since *settingslog.Since
	switch {
	case err == nil:
	case errors.As(err, &since) || errors.Is(err, settingslog.ErrStepped) || errors.Is(err, settingslog.ErrUndone):
		fmt.Fprintf(say, "Your last undo in the settings wasn't done: %v.\n", err)
	default:
		fmt.Fprintf(say, "Your last change to the settings wasn't saved: %s\n", leavingWhy(err))
	}
	if !any {
		return
	}
	m.settingSaved(nil)
	if m.turning != "" { // it may have been waiting behind a save
		m.send(protocol.Message{Type: protocol.TypeThemeSide, ID: m.turning, Light: m.light})
	}
}

// leavingWhy is err in words for someone whose window has closed, who can't
// try again from there.
func leavingWhy(err error) string {
	if errors.Is(err, settings.ErrLocked) {
		return "another InOut was still saving its own."
	}
	return err.Error()
}

// startWork is the command for the next thing waiting, nil when there's none
// or one is on its way.
func (m *Model) startWork() tea.Cmd {
	for _, e := range m.endings {
		e.dropped.Store(!e.wanted())
	}
	m.placeFormsBack()
	file, dir, changes, f := m.settingsFile, m.themeDir(), m.settingsLog, &m.worker
	read := func() files { return readFiles(file, dir, changes) }
	if !f.background {
		var cmds []tea.Cmd
		for {
			msg, ok := f.next(read)
			if !ok {
				return tea.Batch(cmds...)
			}
			cmds = append(cmds, m.workDone(msg))
		}
	}
	if f.out || !f.busy() {
		return nil
	}
	f.out = true
	return func() tea.Msg {
		msg, _ := f.next(read) // Left may have done it
		return msg
	}
}

// workDone is a thing done. What was read isn't taken when a change has been
// made here since, which it hasn't got: that one's own answer has both.
func (m *Model) workDone(msg fileWorkMsg) tea.Cmd {
	m.worker.out = false
	defer func() { // once then has asked for what follows, so that it's never in neither
		m.worker.mu.Lock()
		m.worker.last = nil
		m.worker.mu.Unlock()
		m.endings = slices.DeleteFunc(m.endings, func(e *endingSave) bool { return e == msg.work.ending })
	}()
	if msg.read && !m.worker.changeWaits() {
		m.takeFiles(msg.files)
	}
	switch {
	case msg.work.then != nil:
		return tea.Batch(msg.work.then(m, msg.err), m.motionRead())
	case msg.err != nil:
		m.sayNotSaved(msg.err)
	}
	return m.motionRead()
}

// takeFiles makes f, just read, the window's. When it's what the window has
// already there's nothing to work out or draw again.
func (m *Model) takeFiles(f files) {
	if !sameChanges(f.changes, m.files.changes) {
		m.files.changes = f.changes
		defer func() {
			if m.placeShowing() {
				m.placeTook()
			}
		}()
	}
	if m.settingsFile == "" {
		return // it goes by what it started with
	}
	if m.filesTaken && f.same(m.files) {
		m.setOnDisk = m.set
		return
	}
	m.files, m.filesTaken = f, true
	_ = m.settingsFromFiles(m.setOnDisk) // which says it when settings.json won't read
	if m.placeShowing() {
		m.settingsRead()
	}
}

// changeSetting makes one change to settings.json: the window has it at once,
// and the file is written behind it, then the server told. When the write fails
// that's said, and the old value comes back. With a copy that won't read there's
// nothing to show at once, but the file may have been put right since, so it's
// tried. The error is why it can't be.
func (m *Model) changeSetting(key string, value any) error {
	file, log, declared := m.settingsFile, m.settingsLog, m.declared()
	next, err := m.files.settings.With(key, value)
	return m.settingChange(next, err, func() error { return makeSetting(file, log, key, value, declared) }, nil)
}

// clearSetting is changeSetting that takes the setting out of the file, so
// it's its default again.
func (m *Model) clearSetting(key string) error {
	file, log, declared := m.settingsFile, m.settingsLog, m.declared()
	next, err := m.files.settings.Without(key)
	return m.settingChange(next, err, func() error {
		return makeChange(file, log, settingslog.Change{Move: settings.Move{Name: key}, Declared: declared})
	}, nil)
}

// settingChange takes next, the copy with a change made to it, or err for one
// it couldn't be made to, and has write make it to the file. done is told how
// that went, nil for settingSaved.
func (m *Model) settingChange(next settings.File, err error, write func() error, done func(*Model, error)) error {
	if done == nil {
		done = (*Model).settingSaved
	}
	if m.settingsFile == "" {
		return errors.New("this window has none")
	}
	if err != nil {
		m.savesDue++
		var box *Input // the one it was typed in, if it was
		typed := ""
		if p := m.settingsPage; p != nil && p.input != nil {
			box, typed = p.input, p.input.Value()
		}
		m.later(fileWork{do: write, then: func(m *Model, err error) tea.Cmd {
			if p := m.settingsPage; err == nil && box != nil && p != nil && p.input == box && box.Value() == typed {
				p.input = nil // saved
			}
			done(m, err)
			m.savedOne()
			return nil
		}})
		return nil
	}
	pair := m.set.Theme.Pair()
	s, err := next.Settings(m.set)
	if err != nil {
		return err
	}
	if s.Theme.Pair() && !pair {
		// From one theme: the side that's like it, until the computer says.
		m.light = theme.IsLight(m.theme)
		if m.themes != nil {
			m.light = theme.IsLight(m.themes.base)
		}
	}
	m.files.settings = next
	m.takeSettings(s)
	if m.placeShowing() {
		m.settingsRead()
	}
	file := m.settingsFile
	var now settings.File
	m.savesDue++
	m.later(fileWork{do: func() error {
		err := write()
		now = settings.Read(file)
		return err
	}, then: func(m *Model, err error) tea.Cmd {
		if (err == nil || errors.Is(err, settingslog.ErrNotNoted)) && m.worker.changeWaits() {
			// What was read after it isn't taken yet, but it's what there is to go
			// back to: s may have a change that was refused.
			if s, err := now.Settings(m.setOnDisk); err == nil {
				m.setOnDisk = s
			}
		}
		done(m, err)
		m.savedOne()
		return nil
	}})
	return nil
}

// settingSaved tells the server of a change once it's in the file, or says
// why it isn't.
func (m *Model) settingSaved(err error) {
	if errors.Is(err, settingslog.ErrNotNoted) {
		m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		m.saySaving(sentence(err.Error()), true)
		return
	}
	if err != nil {
		m.sayNotSaved(err)
		return
	}
	m.send(protocol.Message{Type: protocol.TypeSettingsChanged})
}

// sayNotSaved says why a change isn't in settings.json: under the settings
// page's rows while it's open, or in the strip. For a file that won't read
// it's what's wrong in it, with its line.
func (m *Model) sayNotSaved(err error) {
	if m.themes != nil {
		m.themes.said = "" // that it worked
	}
	if bad := m.files.settings.Err(); bad != nil && errors.Is(err, settings.ErrUnreadable) {
		m.sayUnreadable(bad)
		return
	}
	// Without the names of the files written on the way: the reason fits then.
	if at := (*fs.PathError)(nil); errors.As(err, &at) {
		err = at.Err
	} else if at := (*os.LinkError)(nil); errors.As(err, &at) {
		err = at.Err
	} else if no := (*settings.NoWayBack)(nil); errors.As(err, &no) {
		err = no
	}
	m.saySaving("Couldn't save settings.json: "+err.Error(), false)
}

// saySaving says how a save went, kept when it's in the file all the same.
func (m *Model) saySaving(why string, kept bool) {
	if m.placeShowing() {
		m.settingsPage.said, m.settingsPage.kept, m.notice = why, kept, ""
		return
	}
	m.notice = why
}
