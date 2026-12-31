package decisions

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
)

// Two answers are sent, Claude is given the first, and InOut and the plugin stop
// before either has heard so. Started again, with InOut remembering nothing, only
// the second goes.
func TestServeStartedAgainSendsOnlyWhatClaudeDoesNotHave(t *testing.T) {
	r := startServeWith(t, twoTabs, nil)
	path := r.transcript("s1", t.TempDir())
	r.add(repo, choice("Where it lives", "s1", readyWith(1)))
	p, _ := onTab1(t, r, func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	waitDelivers(t, r, 1)
	r.add(repo, choice("What it's called", "s1", readyWith(2)))
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	waitDelivers(t, r, 2)
	sent := delivers(t, r)
	eq(t, "the first", sent[0]["text"], any(deliver.Pointer([]string{`d1 ("Where it lives")`}, nil, nil)))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := json.Marshal(sent[0]["text"])
	fmt.Fprintf(f, `{"type":"user","timestamp":%q,"message":{"role":"user","content":%s}}`+"\n", now(), text)
	f.Close()
	r.close()

	again := startServeIn(t, r.home, r.dir, twoTabs, nil)
	got := waitDelivers(t, again, 1)
	waitFor(t, "d1 to be told", func() bool { return again.read("d1").ToldAt != "" })
	eq(t, "sent again", len(got), 1)
	eq(t, "the second", got[0]["id"], sent[1]["id"])
}
