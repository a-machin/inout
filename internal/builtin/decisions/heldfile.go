package decisions

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

// heldFile is the answers serve is holding or handing over, on disk: their
// timers go with serve, so the next one puts them back to waiting for the user. An
// answer the user saved without sending isn't in it. It is by claim key, with when the
// answer was given, as another given since isn't the one held.
type heldFile struct {
	path string // "" keeps nothing

	mu   sync.Mutex
	held map[string]string // this serve's own
}

func heldFileIn(dir string) *heldFile {
	return &heldFile{path: filepath.Join(dir, "held.json"), held: map[string]string{}}
}

func (f *heldFile) add(ds ...toSend) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.change(func(disk map[string]string) {
		for _, x := range ds {
			if x.d.Answer != nil {
				f.keep(disk, x.dir+"/"+x.d.ID, x.d.Answer.AnsweredAt)
			}
		}
	})
}

func (f *heldFile) keep(disk map[string]string, key, at string) {
	f.held[key], disk[key] = at, at
}

// notYet starts the entry of an answer still being saved, whose time isn't known:
// after it is when the one it replaces was given, "" for none.
const notYet = "after:"

// saving keeps key before its answer is saved over the one given at was. add has
// it once it is.
func (f *heldFile) saving(key, was string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.change(func(disk map[string]string) { f.keep(disk, key, notYet+was) })
}

// isHeld is whether an answer given at answered is the one kept as at.
func isHeld(at, answered string) bool {
	if was, saving := strings.CutPrefix(at, notYet); saving {
		return answered != was
	}
	return answered == at
}

func (f *heldFile) drop(keys []string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.ContainsFunc(keys, func(k string) bool { return f.held[k] != "" }) {
		return
	}
	f.change(func(disk map[string]string) {
		for _, k := range keys {
			if at := f.held[k]; at != "" && disk[k] == at {
				delete(disk, k)
			}
			delete(f.held, k)
		}
	})
}

// change has f change what is on disk, under a lock. InOut killed and started again
// quickly has two serves for a moment, so only f's own keys may be touched. Called
// with mu held.
func (f *heldFile) change(do func(disk map[string]string)) {
	unlock, err := lockSoon(f.path + ".lock")
	if err != nil {
		log.Printf("what is held is kept without a lock: %v", err)
		unlock = func() {}
	}
	defer unlock()
	disk := f.read()
	do(disk)
	if err := f.write(disk); err != nil {
		log.Printf("what is held wasn't kept, so a restart now would leave it unsent: %v", err)
	}
}

// lockSoon is lockFile giving up after a second, so a serve stuck with the lock
// doesn't stop the next one from starting.
func lockSoon(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(time.Second); ; time.Sleep(5 * time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil // which lets go of it
		}
		if time.Now().After(end) {
			f.Close()
			return nil, err
		}
	}
}

// read is what is on disk. A file that can't be read is kept aside.
func (f *heldFile) read() map[string]string {
	disk := map[string]string{}
	b, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return disk
	}
	if err == nil {
		err = json.Unmarshal(b, &disk)
	}
	if err != nil || disk == nil {
		log.Printf("what was held when this last stopped can't be read, and is kept as %s.bad: %v", f.path, err)
		if err := os.Rename(f.path, f.path+".bad"); err != nil {
			log.Print(err)
		}
		return map[string]string{}
	}
	return disk
}

func (f *heldFile) write(disk map[string]string) error {
	if len(disk) == 0 {
		if err := os.Remove(f.path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(disk)
	if err != nil {
		return err
	}
	tmp := f.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

// putBackAll puts back what the last serve was holding when it stopped, in
// folders under root. One that went, or was answered again, is left alone.
func (f *heldFile) putBackAll(root string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.change(func(disk map[string]string) {
		for key, at := range disk {
			if err := putBackHeld(root, key, at); err != nil {
				log.Printf("%s was held when this last stopped, and couldn't be put back: %v", key, err)
				continue // for the next start
			}
			delete(disk, key)
		}
	})
}

// putBackHeld puts back the answer kept as key and at, if it's still the one there.
func putBackHeld(root, key, at string) error {
	dir, id := filepath.Split(key)
	dir = filepath.Clean(dir)
	if rel, err := filepath.Rel(root, dir); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return nil
	}
	st := store.Open(dir)
	d, err := st.Read(id)
	if err != nil {
		return err
	}
	if d.Answer == nil || !isHeld(at, d.Answer.AnsweredAt) {
		return nil
	}
	_, err = takeBack(st, id)
	return err
}

// takeBack is tools.TakeBack, with the words the user typed kept as the decision's
// draft. Called with the tools' lock held.
func takeBack(st *store.Store, id string) (back bool, err error) {
	d, back, err := tools.TakeBack(st, id)
	if err == nil && back {
		text, reason, option := wordsOf(d.TakenBack)
		pane.KeepWords(st.Dir(), d.ID, text, reason, option)
	}
	return back && err == nil, err
}
