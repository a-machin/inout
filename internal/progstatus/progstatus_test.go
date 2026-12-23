package progstatus

// The section names in these tests are those of the Program Status Protocol,
// revision 0.4.

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const wantReply = "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\"

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// report gives t live reports, each written as it is after "OSC 7501 ;".
func report(t *Tracker, bodies ...string) {
	for _, b := range bodies {
		t.Handle([]byte("7501;"+b), false)
	}
}

func tracked(bodies ...string) *Tracker {
	t := new(Tracker)
	report(t, bodies...)
	return t
}

func wantRecords(t *testing.T, tr *Tracker, want ...Record) {
	t.Helper()
	if got := tr.Records(); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
		t.Errorf("records\n got %+v\nwant %+v", got, want)
	}
}

// States: each state, and what no report means.
func TestStates(t *testing.T) {
	for _, s := range []State{Idle, Working, Blocked, Done, Error} {
		tr := tracked("state=" + string(s))
		wantRecords(t, tr, Record{State: s})
		if got := tr.Status(); got.State != s || got.Main != s || got.From.State != s {
			t.Errorf("%s: status %+v", s, got)
		}
	}
	if got := new(Tracker).Status(); got != (Status{}) || got.State != Unknown {
		t.Errorf("with no report: %+v, want unknown", got)
	}
}

// Keys: state is required, and one that isn't known drops the whole report.
func TestStateMissingOrNotKnown(t *testing.T) {
	for _, body := range []string{"", "app=x", "state=", "state=paused", "state=Idle", "state", "state=idle:state=paused"} {
		tr := tracked("state=working:app=first", body)
		wantRecords(t, tr, Record{State: Working, App: "first"})
	}
}

// Keys: kind counts with blocked only.
func TestKinds(t *testing.T) {
	for _, tc := range []struct {
		body string
		want Kind
	}{
		{"state=blocked:kind=permission", Permission},
		{"state=blocked:kind=question", Question},
		{"state=blocked:kind=auth", Auth},
		{"kind=auth:state=blocked", Auth},
		{"state=blocked", ""},
		{"state=blocked:kind=", ""},
		{"state=blocked:kind=payment", ""},
		{"state=blocked:kind=auth:kind=payment", ""},
		{"state=working:kind=permission", ""},
		{"state=done:kind=permission", ""},
	} {
		got := tracked(tc.body).Records()
		if len(got) != 1 || got[0].Kind != tc.want {
			t.Errorf("%s: %+v, want kind %q", tc.body, got, tc.want)
		}
	}
}

// Keys: progress is a whole number from 0 to 100, with working or blocked.
func TestProgress(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
		has  bool
	}{
		{"state=working:progress=0", 0, true},
		{"state=working:progress=40", 40, true},
		{"state=blocked:progress=100", 100, true},
		{"state=working", 0, false},
		{"state=working:progress=", 0, false},
		{"state=working:progress=101", 0, false},
		{"state=working:progress=-1", 0, false},
		{"state=working:progress=+5", 0, false},
		{"state=working:progress=4.5", 0, false},
		{"state=working:progress=lots", 0, false},
		{"state=working:progress=99999999999999999999999", 0, false},
		{"state=idle:progress=40", 0, false},
		{"state=done:progress=40", 0, false},
	} {
		got := tracked(tc.body).Records()
		if len(got) != 1 || got[0].Progress != tc.want || got[0].HasProgress != tc.has {
			t.Errorf("%s: %+v, want %d %v", tc.body, got, tc.want, tc.has)
		}
	}
}

// Syntax: malformed pairs are skipped, keys that aren't known ignored, the
// last of a repeated key wins and space round keys and values goes.
func TestSyntax(t *testing.T) {
	want := Record{State: Working, App: "brew"}
	for _, body := range []string{
		"state=working:app=brew",
		" state = working : app = brew ",
		"state=working:app=brew:",
		":state=working::app=brew",
		"state=working:nonsense:app=brew",
		"state=working:=x:app=brew",
		"state=working:app=brew:app=a b",
		"state=working:app=brew:App=other",
		"state=working:app=brew:app2=other",
		"state=working:app=brew:app=caf\u00e9",
		"state=working:app=brew:app=a;b",
		"state=working:app=brew:colour=red:later=1",
		"state=idle:app=npm:state=working:app=brew",
	} {
		tr := tracked(body)
		if got := tr.Records(); len(got) != 1 || got[0] != want {
			t.Errorf("%q: %+v, want %+v", body, got, want)
		}
	}
}

// Only OSC 7501 itself is read: the parser takes the digits a sequence
// starts with as its number, so 7501x comes here too.
func TestOtherSequences(t *testing.T) {
	for _, data := range []string{"", "7501", "7501x;state=idle", "07501;state=idle", "75011;state=idle", "state=idle"} {
		tr := new(Tracker)
		if reply, _ := tr.Handle([]byte(data), false); reply != "" {
			t.Errorf("%q got the reply %q", data, reply)
		}
		wantRecords(t, tr)
	}
}

// Syntax and Keys: msg and title are base64 of UTF-8, padded or not.
func TestText(t *testing.T) {
	for _, text := range []string{"a", "ab", "abc", "Apply 3 to add?", "日本語 ✳ 😀", "", "a: b; c\\"} {
		for _, enc := range []string{b64(text), strings.TrimRight(b64(text), "=")} {
			tr := tracked("state=working:title=" + enc + ":msg=" + enc)
			wantRecords(t, tr, Record{State: Working, Title: text, Msg: text})
		}
	}
	// The spec's own example.
	tr := tracked("state=blocked:kind=permission:app=terraform:msg=QXBwbHkgMyB0byBhZGQsIDEgdG8gY2hhbmdlLCAwIHRvIGRlc3Ryb3k/")
	wantRecords(t, tr, Record{State: Blocked, Kind: Permission, App: "terraform", Msg: "Apply 3 to add, 1 to change, 0 to destroy?"})
}

// Syntax: text that doesn't decode, or holds a control character, drops the
// whole report.
func TestBadTextDropsTheReport(t *testing.T) {
	bad := map[string]string{
		"not base64":     "a",
		"padded wrongly": "YQ=",
		"padding inside": "YQ==YQ==",
		"url alphabet":   "__-_",
		"not UTF-8":      base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe, 0xfd}),
		"escape":         b64("a\x1b[31m"),
		"newline":        b64("a\nb"),
		"tab":            b64("a\tb"),
		"nul":            b64("a\x00"),
		"delete":         b64("a\x7f"),
		"U+0080":         b64("a\u0080"),
		"U+009F":         b64("a\u009f"),
	}
	for name, enc := range bad {
		for _, key := range []string{"msg", "title"} {
			for _, body := range []string{
				"state=done:" + key + "=" + enc,
				"state=done:" + key + "=" + enc + ":" + key + "=" + b64("fine"),
				"state=clear:" + key + "=" + enc,
			} {
				tr := tracked("state=working:app=first", body)
				if got := tr.Records(); len(got) != 1 || got[0] != (Record{State: Working, App: "first"}) {
					t.Errorf("%s, %s: %+v, want it dropped", name, body, got)
				}
			}
		}
	}
}

// Limits: each at its limit, then one past it.
func TestLimits(t *testing.T) {
	seg := strings.Repeat("s", 32)
	// 4096 bytes with ESC ] before it and ESC \ after.
	whole := func(n int) string {
		s := "state=done:pad="
		return s + strings.Repeat("x", n-len("\x1b]7501;"+s+"\x1b\\"))
	}
	for _, tc := range []struct{ name, fits, over string }{
		{"whole sequence", whole(4096), whole(4097)},
		{"key", "state=done:" + strings.Repeat("k", 16) + "=1", "state=done:" + strings.Repeat("k", 17) + "=1"},
		{"msg decoded", "state=done:msg=" + b64(strings.Repeat("m", 2048)), "state=done:msg=" + b64(strings.Repeat("m", 2049))},
		{"title", "state=done:title=" + b64(strings.Repeat("t", 192)), "state=done:title=" + b64(strings.Repeat("t", 193))},
		{"app", "state=done:app=" + seg, "state=done:app=" + seg + "a"},
		{"id segment", "state=done:id=" + seg, "state=done:id=" + seg + "s"},
		{"id total", "state=done:id=" + seg + "/" + seg + "/" + seg + "/" + seg[:29], "state=done:id=" + seg + "/" + seg + "/" + seg + "/" + seg[:30]},
		{"id depth", "state=done:id=1/2/3/4/5/6/7/8", "state=done:id=1/2/3/4/5/6/7/8/9"},
	} {
		if got := tracked(tc.fits).Records(); len(got) != 1 || got[0].State != Done {
			t.Errorf("%s at its limit: %+v, want one done record", tc.name, got)
		}
		tr := tracked("state=working:app=first", tc.over)
		if got := tr.Records(); len(got) != 1 || got[0] != (Record{State: Working, App: "first"}) {
			t.Errorf("%s past its limit: %+v, want the report dropped", tc.name, got)
		}
	}
	// A pair that a later one replaces is still checked.
	tr := tracked("state=done:app=" + seg + "a:app=ok")
	wantRecords(t, tr)
}

// Limits: 256 records, the one updated longest ago going first.
func TestRecordLimit(t *testing.T) {
	tr := new(Tracker)
	for i := range 256 {
		report(tr, fmt.Sprintf("state=working:id=r%d", i))
	}
	report(tr, "state=done:id=r0") // now r1 is the oldest
	if n := len(tr.Records()); n != 256 {
		t.Fatalf("%d records, want 256", n)
	}
	report(tr, "state=working:id=new")
	ids := map[string]bool{}
	for _, r := range tr.Records() {
		ids[r.ID] = true
	}
	if len(ids) != 256 || !ids["new"] || !ids["r0"] || ids["r1"] {
		t.Errorf("%d records, new %v, r0 %v, r1 %v; want 256 with r1 gone", len(ids), ids["new"], ids["r0"], ids["r1"])
	}
}

// Records and ids: a report replaces its record, and only its own.
func TestReportReplacesItsRecord(t *testing.T) {
	tr := tracked(
		"state=blocked:kind=auth:progress=5:app=brew:title="+b64("T")+":msg="+b64("M"),
		"state=working:id=a",
		"state=working")
	wantRecords(t, tr, Record{State: Working}, Record{ID: "a", State: Working})
}

// Records and ids: an id that doesn't fit the grammar drops the report
// rather than changing the main record.
func TestBadIDs(t *testing.T) {
	for _, id := range []string{"", "/", "/a", "a/", "a//b", "a,b", "a=b"} {
		tr := tracked("state=working", "state=done:id="+id, "state=clear:id="+id)
		if got := tr.Records(); len(got) != 1 || got[0].State != Working {
			t.Errorf("id %q: %+v, want the report ignored", id, got)
		}
	}
}

// States: clear takes a record and those beneath it, or everything.
func TestClear(t *testing.T) {
	start := []string{"state=idle", "state=working:id=build", "state=done:id=build/test", "state=done:id=build/test/one", "state=error:id=building"}
	ids := func(tr *Tracker) string {
		var out []string
		for _, r := range tr.Records() {
			out = append(out, r.ID)
		}
		return strings.Join(out, ",")
	}
	for body, want := range map[string]string{
		"state=clear:id=build":            ",building",
		"state=clear:id=build/test":       ",build,building",
		"state=clear:id=none":             ",build,build/test,build/test/one,building",
		"state=clear":                     "",
		"state=clear:app=x:kind=question": "",
	} {
		tr := tracked(append(start, body)...)
		if got := ids(tr); got != want {
			t.Errorf("%s left %q, want %q", body, got, want)
		}
	}
	tr := tracked("state=working", "state=clear")
	wantRecords(t, tr)
	if got := tr.Status().State; got != Unknown {
		t.Errorf("after clear: %q, want unknown", got)
	}
}

// Keys: a record without app has its nearest parent's, the main record's last.
func TestAppFromParent(t *testing.T) {
	tr := tracked("state=working:app=deploy", "state=working:id=a", "state=working:id=a/b/c", "state=working:id=x:app=own", "state=working:id=x/y", "state=working:id=z:app=a/b")
	got := map[string]string{}
	for _, r := range tr.Records() {
		got[r.ID] = r.App
	}
	want := map[string]string{"": "deploy", "a": "deploy", "a/b/c": "deploy", "x": "own", "x/y": "own", "z": "deploy"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("apps %v, want %v", got, want)
	}
	if got := tracked("state=blocked:id=a", "state=idle:app=codex").Status().From.App; got != "codex" {
		t.Errorf("Status's record has app %q, want codex", got)
	}
}

// Records and ids: main and child records exist at the same time, and the
// terminal decides which to show.
func TestStatusWithChildren(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bodies  []string
		state   State
		main    State
		from    string
		working int
	}{
		{"a question before there is a main record", []string{"state=blocked:id=startup/trust:kind=permission"}, Blocked, Unknown, "startup/trust", 0},
		{"a child blocked under a working one", []string{"state=working", "state=blocked:id=a"}, Blocked, Working, "a", 0},
		{"both blocked", []string{"state=blocked", "state=blocked:id=a"}, Blocked, Blocked, "", 0},
		{"two children blocked, the last updated", []string{"state=idle", "state=blocked:id=b", "state=blocked:id=a", "state=blocked:id=b"}, Blocked, Idle, "b", 0},
		{"children working under an idle one", []string{"state=idle", "state=working:id=a", "state=working:id=a/b"}, Idle, Idle, "", 2},
		{"children working under a done one", []string{"state=done", "state=working:id=a"}, Done, Done, "", 1},
		{"a child failed under a working one", []string{"state=working", "state=error:id=a"}, Working, Working, "", 0},
		{"only a working child", []string{"state=working:id=a"}, Working, Unknown, "a", 1},
		{"only finished children", []string{"state=done:id=a", "state=error:id=b", "state=idle:id=c"}, Unknown, Unknown, "", 0},
	} {
		got := tracked(tc.bodies...).Status()
		if got.State != tc.state || got.Main != tc.main || got.From.ID != tc.from || got.From.State != tc.state || got.Working != tc.working {
			t.Errorf("%s: %+v, want %q, main %q, from %q, %d working", tc.name, got, tc.state, tc.main, tc.from, tc.working)
		}
	}
}

// States, Lifetime: exit and a new prompt drop working and blocked (and idle,
// which is left to the terminal), and keep done and error.
func TestExitAndPrompt(t *testing.T) {
	for name, event := range map[string]func(*Tracker){"exit": (*Tracker).Exit, "prompt": (*Tracker).Prompt} {
		for _, s := range []State{Idle, Working, Blocked, Done, Error} {
			tr := tracked("state="+string(s), "state="+string(s)+":id=a/b")
			event(tr)
			if s == Done || s == Error {
				wantRecords(t, tr, Record{State: s}, Record{ID: "a/b", State: s})
			} else if wantRecords(t, tr); tr.Status().State != Unknown {
				t.Errorf("%s after %s: %+v, want unknown", s, name, tr.Status())
			}
		}
	}
}

// Records and ids: a full reset removes every record.
func TestReset(t *testing.T) {
	tr := tracked("state=done", "state=error:id=a", "state=working:id=b")
	tr.Reset()
	wantRecords(t, tr)
	report(tr, "state=idle")
	wantRecords(t, tr, Record{State: Idle})
}

// Feature detection: the reply, and what isn't a query.
func TestQuery(t *testing.T) {
	tr := tracked("state=working")
	for _, q := range []string{"7501;?", "7501; ? "} {
		if got, _ := tr.Handle([]byte(q), false); got != wantReply {
			t.Errorf("%q: reply %q, want %q", q, got, wantReply)
		}
	}
	for _, q := range []string{"7501;", "7501;??", "7501;?;", "7501;state=idle", strings.Trim(wantReply, "\x1b]\\")} {
		if got, _ := tr.Handle([]byte(q), false); got != "" {
			t.Errorf("%q: reply %q, want none", q, got)
		}
	}
	if got := tracked("state=working", "?").Records(); len(got) != 1 || got[0].State != Working {
		t.Errorf("a query changed the records: %+v", got)
	}
}

// Replayed output: no reply is given, and what was reported is kept and
// marked, until that record's next live report.
func TestReplay(t *testing.T) {
	tr := new(Tracker)
	for _, body := range []string{"?", "state=idle", "state=working", "state=blocked:id=a"} {
		if got, _ := tr.Handle([]byte("7501;"+body), true); got != "" {
			t.Errorf("replayed %q got the reply %q", body, got)
		}
	}
	wantRecords(t, tr, Record{State: Working, Replayed: true}, Record{ID: "a", State: Blocked, Replayed: true})
	if got := tr.Status(); got.State != Blocked || !got.From.Replayed {
		t.Errorf("status %+v, want blocked and replayed", got)
	}
	report(tr, "state=working")
	wantRecords(t, tr, Record{State: Working}, Record{ID: "a", State: Blocked, Replayed: true})
	tr.Handle([]byte("7501;state=clear"), true)
	wantRecords(t, tr)
}

// States: "When the user interrupts or cancels a program, report idle".
func TestTurnEnd(t *testing.T) {
	want := map[[2]State]End{
		{Unknown, Done}: Finished, {Idle, Done}: Finished, {Working, Done}: Finished, {Blocked, Done}: Finished, {Error, Done}: Finished,
		{Unknown, Error}: Failed, {Idle, Error}: Failed, {Working, Error}: Failed, {Blocked, Error}: Failed, {Done, Error}: Failed,
		{Working, Idle}: Stopped, {Blocked, Idle}: Stopped,
	}
	all := []State{Unknown, Idle, Working, Blocked, Done, Error}
	for _, from := range all {
		for _, to := range all {
			if got := turnEnd(from, to); got != want[[2]State{from, to}] {
				t.Errorf("%q to %q: %q, want %q", from, to, got, want[[2]State{from, to}])
			}
		}
	}
}

// Handle says how the main record's turn ended, for live reports alone.
func TestHandleSaysHowATurnEnded(t *testing.T) {
	tr := new(Tracker)
	for _, step := range []struct {
		body   string
		replay bool
		want   End
	}{
		{"state=working", true, NotEnded},
		{"state=done", true, NotEnded},
		{"state=done", false, NotEnded}, // said again, so not news
		{"state=working", false, NotEnded},
		{"state=blocked:id=a", false, NotEnded},
		{"state=done:id=a", false, NotEnded}, // a child's
		{"state=clear:id=a", false, NotEnded},
		{"state=done", false, Finished},
		{"state=idle", false, NotEnded},
		{"state=working", false, NotEnded},
		{"state=idle", false, Stopped},
		{"state=working", true, NotEnded},
		{"state=error", false, Failed}, // it was working when it was replayed
		{"state=working", false, NotEnded},
		{"state=clear", false, NotEnded},
	} {
		if _, got := tr.Handle([]byte("7501;"+step.body), step.replay); got != step.want {
			t.Errorf("%s, replay %v: %q, want %q", step.body, step.replay, got, step.want)
		}
	}
}

// Syntax: "If a key repeats, the last value wins", an id's too.
func TestLastIDWins(t *testing.T) {
	wantRecords(t, tracked("state=done:id=/:id=a"), Record{ID: "a", State: Done})
	wantRecords(t, tracked("state=done:id=a:id=/"))
	long := strings.Repeat("s", 33)
	for _, over := range []string{long, "a/" + long, "1/2/3/4/5/6/7/8/9", strings.Repeat("s/", 64) + "s"} {
		wantRecords(t, tracked("state=done:id="+over+":id=a")) // a broken limit counts anywhere
	}
}

// Security: direction overrides and other invisible characters are taken out
// of text before it's shown.
func TestShown(t *testing.T) {
	for in, want := range map[string]string{
		"plain, café 日本語":           "plain, café 日本語",
		"a\u202egnp.exe\u202c":      "agnp.exe",
		"\u2066x\u2069\u200b\ufeff": "x",
		"tag\U000e0041":             "tag",
		"one\u2028two\u2029":        "onetwo",
		"\u3164\u115f\u034f":        "", // fillers that draw as nothing
		"a\U000e0101":               "a",
		"می\u200cخواهم":             "می\u200cخواهم", // Persian spelling needs it
		"\u0600":                    "\u0600",        // a sign that is drawn
		"❤\ufe0f":                   "❤\ufe0f",
		"👩\u200d💻":                  "👩\u200d💻", // the joiner that makes one emoji of two
	} {
		if got := Shown(in); got != want {
			t.Errorf("Shown(%q) = %q, want %q", in, got, want)
		}
	}
}

// What Handle is given is the parser's own buffer, reused for the next
// sequence.
func TestKeepsNothingOfItsInput(t *testing.T) {
	tr := new(Tracker)
	data := []byte("7501;state=working:id=abc:app=brew:msg=" + b64("hello"))
	tr.Handle(data, false)
	for i := range data {
		data[i] = '#'
	}
	wantRecords(t, tr, Record{ID: "abc", State: Working, App: "brew", Msg: "hello"})
}

func FuzzHandle(f *testing.F) {
	for _, s := range []string{"7501;?", "7501;state=working:id=a/b:app=x:progress=5:msg=aGk=:title=aGk", "7501;state=clear:id=a", "7501;state=blocked:kind=auth", "7501; : = :::", "7501;state=done:id=///", "\xff\x9c"} {
		f.Add([]byte(s), byte(0))
	}
	f.Fuzz(func(t *testing.T, data []byte, event byte) {
		tr := tracked("state=working:app=a", "state=blocked:id=a/b")
		reply, end := tr.Handle(data, event&1 != 0)
		if reply != "" && (reply != wantReply || event&1 != 0) {
			t.Fatalf("reply %q", reply)
		}
		if end != NotEnded && event&1 != 0 {
			t.Fatalf("a replayed turn ended: %q", end)
		}
		switch event >> 1 & 3 {
		case 1:
			tr.Exit()
		case 2:
			tr.Prompt()
		case 3:
			tr.Reset()
		}
		tr.Status()
		for _, r := range tr.Records() {
			for _, c := range r.Msg + r.Title + r.App + r.ID {
				if c < 0x20 || c >= 0x7f && c <= 0x9f {
					t.Fatalf("a control character in %+v", r)
				}
			}
			if len(r.Msg) > 2048 || len(r.Title) > 192 || len(r.App) > 32 || len(r.ID) > 128 {
				t.Fatalf("past a limit: %+v", r)
			}
			Shown(r.Msg)
		}
	})
}
