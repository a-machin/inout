package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

// The setting for the weekly suggestions says when they last ran and when
// they run next, as the page has the settings now.
func TestTheWeeklySettingSaysWhenItRuns(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	if err := os.MkdirAll(paths.Improvements(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Improvements(), "last-run.json"), []byte(`{"id": "2026-W51", "at": "2026-12-14T09:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h, _ := settingsPageHarness(t, `{"improvements": {"enabled": true}}`)
	goToRow(t, h, "Weekly suggestions for instructions")
	says := func() string { return h.m.saysMore(h.m.rowNow()) }
	if s := says(); !strings.Contains(s, "It last ran on 14 Dec.") || !strings.Contains(s, "The next") || !strings.Contains(pageText(t, h), "14 Dec.") {
		t.Errorf("it says %q on\n%s", s, pageText(t, h))
	}
	h, _ = settingsPageHarness(t, `{"improvements": {"enabled": false}}`)
	goToRow(t, h, "Weekly suggestions for instructions")
	if s := says(); s != "It last ran on 14 Dec." {
		t.Errorf("off, it says %q", s)
	}
}
