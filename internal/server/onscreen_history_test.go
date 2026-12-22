package server

import (
	"encoding/json"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// The history calls a harness what the window does, asking or stopped, so its
// entries still say what it was once its tab has gone.
func TestHistoryNamesAHarness(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	go srv.readEvents()
	ts.update(ids["main"], func(r *store.TabRecord) bool { r.Name = "main SD-616"; return true })
	ts.update(ids["harness"], func(r *store.TabRecord) bool { r.Name = "Harness"; return true })
	for id, want := range map[string]string{ids["main"]: "Project harness", ids["harness"]: "Main harness"} {
		asks(t, ts, id, "Which?")
		srv.look(id, "see this")
		pid := pidOf(ts, id)
		syscall.Kill(pid, syscall.SIGKILL)
		eventually(t, 10*time.Second, "the stopped entry", func() bool {
			l := srv.history.list()
			return len(l) > 0 && l[0].Tab == id && l[0].Kind == protocol.NotifyStopped
		})
		for _, n := range srv.history.list() {
			if n.Tab != id {
				continue
			}
			b, _ := json.Marshal(n)
			if n.Name != want {
				t.Errorf("want something saying %s, the entry is %s (tab still listed: %v)", want, b, ts.Get(id) != nil)
			}
		}
	}
}
