package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Each session in a project is told as it starts what the project is about.
func TestASessionIsToldWhatItsProjectIsAbout(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "worker", "loose")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["worker"], p.ID, "builder", "1B1", "")
	start := func(who string) string {
		return srv.handOver(ids[who], claude.Event{Name: "SessionStart", Source: "startup"}).Context
	}
	if got := start("worker"); strings.Contains(got, "about") && strings.Contains(got, "Kitchen timer") {
		t.Errorf("told before anybody said: %q", got)
	}
	about := "Rings when\nthe eggs are done."
	if err := srv.changeProjectSettings(p.ID, "about", &about, by{}); err != nil {
		t.Fatal(err)
	}
	const want = `This session is in the InOut project "Kitchen timer". What the project is about: "Rings when the eggs are done."`
	if got := start("worker"); !strings.Contains(got, want) {
		t.Errorf("told %q", got)
	}
	// A repo's own project goes by its folder, as in the window.
	if err := srv.work.SetHome(p.ID, "/src/egg-timer"); err != nil {
		t.Fatal(err)
	}
	if got := start("worker"); !strings.Contains(got, `InOut project "egg-timer"`) {
		t.Errorf("told %q", got)
	}
	if got := start("loose"); strings.Contains(got, "Kitchen") {
		t.Errorf("one at the top level was told %q", got)
	}
}

func TestProjectCreateTakesAnAbout(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	create := func(args map[string]any) string {
		raw, _ := json.Marshal(args)
		return srv.call(protocol.Message{Type: protocol.TypeCall, Op: "project-create", Caller: ids["harness"], Args: raw}).Error
	}
	before := len(srv.work.List())
	if got := create(map[string]any{"name": "Too long", "shape": "planned", "about": strings.Repeat("é", 501)}); !strings.Contains(got, "500") {
		t.Errorf("a long one gave %q", got)
	}
	if len(srv.work.List()) != before {
		t.Error("it made the project all the same")
	}
	if got := create(map[string]any{"name": "Odd", "shape": "planned", "about": "Bell\x1b[2J"}); got == "" || len(srv.work.List()) != before {
		t.Errorf("odd characters gave %q", got)
	}
	const about = "Rings when the eggs are done."
	if got := create(map[string]any{"name": "Kitchen timer", "shape": "planned", "about": about}); got != "" {
		t.Fatal(got)
	}
	for _, p := range srv.projectsList() {
		if p.ID == "kitchen-timer" && p.About == about {
			// Carrying on in it leaves what it says.
			srv.setAbout(p.ID, "Something else.")
			if got, _ := srv.projectAbout(p.ID); got != about {
				t.Errorf("carrying on made it %q", got)
			}
			return
		}
	}
	t.Errorf("projects_list has %+v", srv.projectsList())
}
