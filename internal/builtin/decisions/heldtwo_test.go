package decisions

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// InOut killed and started again quickly has two serves for a moment. What
// either writes to held.json leaves the other's alone.
func TestTwoServesKeepEachOthersHeldAnswers(t *testing.T) {
	x := holdRig(t)
	dir, root := t.TempDir(), filepath.Dir(x.st.Dir())
	for range 3 {
		x.add(choice("Where it lives", "s1", readyWith(1)))
	}
	held := func(id string) toSend { return toSend{x.st.Dir(), x.read(id)} }
	key := func(id string) string { return x.st.Dir() + "/" + id }

	old := heldFileIn(dir)
	old.add(held("d1"))
	now := heldFileIn(dir)
	now.putBackAll(root)
	eq(t, "d1, put back", x.read("d1").State, "open")
	now.add(held("d2"))
	old.add(held("d3"))
	old.drop([]string{key("d1"), key("d3")}) // as the old one's holds end

	heldFileIn(dir).putBackAll(root)
	eq(t, "d2, held by the new one", x.read("d2").State, "open")
	eq(t, "d3, let go", x.read("d3").State, "ready")
}

// Answered again in the new serve, a decision the old one was holding is the new
// one's, whatever the old one then lets go of.
func TestTheOldServeLetsGoOfItsOwnAnswerOnly(t *testing.T) {
	x := holdRig(t)
	dir, root := t.TempDir(), filepath.Dir(x.st.Dir())
	x.add(choice("Where it lives", "s1", readyWith(1)))
	old := heldFileIn(dir)
	old.add(toSend{x.st.Dir(), x.read("d1")})
	now := heldFileIn(dir)
	now.putBackAll(root)
	d := x.read("d1")
	one := 1
	d.State, d.Answer = "ready", &store.Answer{Option: &one, AnsweredAt: "2030-01-01T00:00:00.000Z"}
	if err := x.st.Write(d); err != nil {
		t.Fatal(err)
	}
	now.add(toSend{x.st.Dir(), d})
	old.drop([]string{x.st.Dir() + "/d1"})
	heldFileIn(dir).putBackAll(root)
	eq(t, "d1", x.read("d1").State, "open")
}

// A serve that is stopping sends nothing more: the next one has its answers.
func TestAStoppingServeSendsNoHeldAnswer(t *testing.T) {
	x := holdRig(t)
	x.add(choice("Where it lives", "s1", nil))
	x.h.Focus("w1", "t1")
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
	x.running(1)
	x.holds.Close()
	x.clock.fire(0)
	eq(t, "sent", len(x.snd.sent()), 0)
	x.holds.Hold("w1", "t1", "s1", []string{"k"}, []string{"d2"}, func(deliver.Hold) { t.Error("sent") })
	time.Sleep(20 * time.Millisecond)
	eq(t, "timers", len(x.holds.Running()), 2)
}

// Both writing at once, neither loses what the other wrote.
func TestTwoServesWriteAtOnce(t *testing.T) {
	dir := t.TempDir()
	var both sync.WaitGroup
	for _, who := range []string{"a", "b"} {
		both.Go(func() {
			f := heldFileIn(dir)
			for i := range 60 {
				f.saving(fmt.Sprint(who, i), "")
			}
		})
	}
	both.Wait()
	eq(t, "kept", len(heldFileIn(dir).read()), 120)
}

// A serve stuck with the lock doesn't stop another from starting.
func TestAStuckServeDoesNotHoldUpAnother(t *testing.T) {
	x := holdRig(t)
	dir := t.TempDir()
	x.add(choice("Where it lives", "s1", readyWith(1)))
	heldFileIn(dir).add(toSend{x.st.Dir(), x.read("d1")})
	unlock, err := lockFile(filepath.Join(dir, "held.json.lock"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { heldFileIn(dir).putBackAll(filepath.Dir(x.st.Dir())); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("it waits for the lock")
	}
	unlock()
	<-done
	eq(t, "d1", x.read("d1").State, "open")
}

// Serve itself ends its countdowns as it stops, and leaves the answer for the next.
func TestServeStoppedLeavesItsHeldAnswerOnDisk(t *testing.T) {
	r := startServeWith(t, twoTabs, nil)
	r.add(repo, choice("Where it lives", "s1", nil))
	r.notify("window/focus", map[string]any{"window": "w1", "tab": "t1"})
	p := r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	p.until("the decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	p.act(pane.Action{Do: "strip-answer", Folder: r.folder(), ID: "d1", Option: 2, Session: "s1"})
	p.until("held", func(s pane.Snapshot) bool { return len(s.StripHolds) == 1 })
	r.close()
	time.Sleep(deliver.HoldFor + time.Second)
	eq(t, "still held", len(heldFileIn(r.dir).read()), 1)
	if h := r.read("d1").HeldFor; h != nil {
		t.Errorf("sent: %+v", h)
	}
}
