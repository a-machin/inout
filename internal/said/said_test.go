package said

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
)

const day = 24 * time.Hour

var start = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func user(at time.Time, text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":%q}}`+"\n", at.Format(time.RFC3339), text)
}

func reply(at time.Time, text string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"content":[{"type":"text","text":%q}]}}`+"\n", at.Format(time.RFC3339), text)
}

func output(text string) string {
	return fmt.Sprintf(`{"type":"user","message":{"content":[{"type":"tool_result","content":%q}]}}`+"\n", text)
}

type fixture struct {
	t         *testing.T
	x         *Index
	dir, root string
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, dir: filepath.Join(t.TempDir(), "search"), root: t.TempDir()}
	f.x = Open(f.dir, claude.NewReader(f.root))
	f.x.rest = 0
	return f
}

func (f *fixture) path(session string) string {
	return filepath.Join(f.root, "-work", session+".jsonl")
}

func (f *fixture) add(session string, lines ...string) {
	f.t.Helper()
	os.MkdirAll(filepath.Dir(f.path(session)), 0o700)
	file, err := os.OpenFile(f.path(session), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		f.t.Fatal(err)
	}
	defer file.Close()
	file.WriteString(strings.Join(lines, ""))
}

func (f *fixture) update(sessions ...string) bool {
	f.t.Helper()
	changed, err := f.x.Update(context.Background(), sessions)
	if err != nil {
		f.t.Fatal(err)
	}
	return changed
}

func (f *fixture) find(query, about, session string) (Hit, bool) {
	hits, err := f.x.Search(Words(query), map[string]string{session: about})
	if err != nil {
		f.t.Fatal(err)
	}
	hit, ok := hits[session]
	return hit, ok
}

func TestFindsWhatWasSaid(t *testing.T) {
	f := newFixture(t)
	f.add("s1",
		user(start, "Move the docs site"),
		output("CloudFront certificate in the output"),
		reply(start.Add(day), "The CloudFront\ncertificate has to be in us-east-1."),
		reply(start.Add(2*day), "Which certificate does CloudFront use?"),
		reply(start.Add(3*day), "Done."))
	if !f.update("s1") {
		t.Fatal("reading something new is a change")
	}
	hit, ok := f.find("cloudfront CERTIFICATE", "", "s1")
	if !ok || !hit.Phrase || !hit.Claude || !hit.At.Equal(start.Add(day)) || hit.Line != "The CloudFront certificate has to be in us-east-1." {
		t.Fatalf("the whole phrase wins over newer words apart: %+v %v", hit, ok)
	}
	if hit, ok = f.find("certificate use", "", "s1"); !ok || hit.Phrase || !hit.At.Equal(start.Add(2*day)) {
		t.Fatalf("all the words in one message: %+v %v", hit, ok)
	}
	if _, ok = f.find("docs certificate", "", "s1"); ok {
		t.Fatal("words in different messages don't match")
	}
	if hit, ok = f.find("kitchen certificate", "Kitchen Timer", "s1"); !ok || !strings.Contains(hit.Line, "Which certificate") {
		t.Fatalf("a word in the project's name counts: %+v %v", hit, ok)
	}
	if _, ok = f.find("output", "", "s1"); ok {
		t.Fatal("tool output isn't searched")
	}
	if _, ok = f.find("do", "", "s1"); ok {
		t.Fatal("two letters are too few to search the text")
	}
	if _, ok = f.find("certificate", "", "s2"); ok {
		t.Fatal("a session that isn't there")
	}
}

func TestLongLineIsCutRoundTheMatch(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, strings.Repeat("é before ", 200)+"the certificate here "+strings.Repeat("after ü ", 200)))
	f.update("s1")
	hit, ok := f.find("certificate", "", "s1")
	if !ok || !strings.Contains(hit.Line, "the certificate here") || len([]rune(hit.Line)) > lineLength+2 ||
		!strings.HasPrefix(hit.Line, "…") || !strings.HasSuffix(hit.Line, "…") || strings.ContainsRune(hit.Line, '\uFFFD') {
		t.Fatalf("%q", hit.Line)
	}
}

func TestReadsOnAndRestarts(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "first thing"))
	f.update("s1")
	if f.update("s1") {
		t.Fatal("nothing new is no change")
	}
	f.x = Open(f.dir, claude.NewReader(f.root)) // a server restart
	f.x.rest = 0
	f.add("s1", user(start, "second thing"))
	f.x.read = 0
	f.update("s1")
	if want := int64(len(user(start, "second thing"))); f.x.read != want {
		t.Fatalf("read %d bytes, want only the new %d", f.x.read, want)
	}
	for _, q := range []string{"first thing", "second thing"} {
		if _, ok := f.find(q, "", "s1"); !ok {
			t.Errorf("%q isn't found", q)
		}
	}
	// Text written before its place was saved isn't there twice.
	file, _ := os.OpenFile(filepath.Join(f.dir, "said-0.txt"), os.O_APPEND|os.O_WRONLY, 0)
	file.WriteString("0\t1\ta\tleft over\n")
	file.Close()
	f.add("s1", user(start, "third thing"))
	f.update("s1")
	if _, ok := f.find("left over", "", "s1"); ok {
		t.Error("what a crash left is still there")
	}
	// A transcript written again from the start is read from the start.
	os.WriteFile(f.path("s1"), []byte(user(start, "anew")), 0o600)
	f.update("s1")
	if _, ok := f.find("first thing", "", "s1"); ok {
		t.Error("the old text is still there")
	}
	if _, ok := f.find("anew", "", "s1"); !ok {
		t.Error("the new text isn't found")
	}
}

func TestForgetsWhatHasGone(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "one thing"))
	f.add("s2", user(start, "two things"))
	f.add("s3", user(start, "not InOut's"))
	f.update("s1", "s2", "../s3", "")
	os.Remove(f.path("s2"))
	if !f.update("s1", "s2") {
		t.Fatal("one going is a change")
	}
	text := func() string {
		t.Helper()
		files, _ := filepath.Glob(filepath.Join(f.dir, "said-*.txt"))
		if len(files) != 1 {
			t.Fatalf("kept %v", files)
		}
		b, _ := os.ReadFile(files[0])
		return string(b)
	}
	if got := text(); !strings.Contains(got, "one thing") || strings.Contains(got, "two things") {
		t.Fatalf("kept %q", got)
	}
	f.add("s1", user(start, "one more"))
	f.update("s1")
	if _, ok := f.find("one more", "", "s1"); !ok {
		t.Error("it doesn't carry on after one has gone")
	}
	f.update()
	if got := text(); got != "" {
		t.Fatalf("a tab that left the record keeps %q", got)
	}
}

func TestKeptPrivateAndRedacted(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "the key is AKIAIOSFODNN7EXAMPLE for the bucket"))
	f.update("s1")
	info, err := os.Stat(f.dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder %v %v", info.Mode(), err)
	}
	files, _ := os.ReadDir(f.dir)
	if len(files) != 2 {
		t.Errorf("files %v", files)
	}
	for _, e := range files {
		info, _ := e.Info()
		b, _ := os.ReadFile(filepath.Join(f.dir, e.Name()))
		if info.Mode().Perm() != 0o600 || strings.Contains(string(b), "AKIA") {
			t.Errorf("%s: %v %s", e.Name(), info.Mode(), b)
		}
	}
	if _, ok := f.find("for the bucket", "", "s1"); !ok {
		t.Error("the rest is kept")
	}
}

func TestStopsWhenAsked(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "one"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.x.Update(ctx, []string{"s1"}); err == nil {
		t.Fatal("a stopped read says so")
	}
	f.update("s1")
	if _, ok := f.find("one", "", "s1"); !ok {
		t.Fatal("it carries on the next time")
	}
}

// One transcript that can't be read doesn't keep the rest from being read.
func TestCarriesOnPastOneItCantRead(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "one thing"))
	f.add("s2", user(start, "two things"))
	if err := os.Chmod(f.path("s1"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.x.Update(context.Background(), []string{"s1", "s2"}); err == nil {
		t.Error("it says nothing of the one it can't read")
	}
	if _, ok := f.find("two things", "", "s2"); !ok {
		t.Error("the one after it isn't read")
	}
}

// The place the build before the shared reader saved is where this one carries
// on: nothing is skipped, and nothing is there twice.
func TestCarriesOnFromTheBuildBefore(t *testing.T) {
	f := newFixture(t)
	read := user(start, "first thing")
	f.add("s1", read, reply(start, "second thing"), user(start, "third thing"))
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	text := "0\t1796810400\ta\tfirst thing\n"
	index := fmt.Sprintf(`{"text":"said-0.txt","size":%d,"next":1,"convs":{"s1":{"n":0,"path":%q,"read":%d,"last":1796810400}}}`, len(text), f.path("s1"), len(read))
	for name, body := range map[string]string{"said-0.txt": text, "index.json": index} {
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.update("s1")
	got, err := os.ReadFile(filepath.Join(f.dir, "said-0.txt"))
	if want := text + "0\t1796810400\tc\tsecond thing\n0\t1796810400\ta\tthird thing\n"; err != nil || string(got) != want {
		t.Fatalf("%v, kept\n%s\nwant\n%s", err, got, want)
	}
}

// One written again that's longer than what was read is read from the start,
// when there's no line end where the last read stopped.
func TestWrittenAgainAndLonger(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "first thing"))
	f.update("s1")
	if err := os.WriteFile(f.path("s1"), []byte(user(start, "anew, and rather longer than it was before")), 0o600); err != nil {
		t.Fatal(err)
	}
	f.update("s1")
	if _, ok := f.find("rather longer", "", "s1"); !ok {
		t.Error("the new text isn't found")
	}
	if _, ok := f.find("first thing", "", "s1"); ok {
		t.Error("the old text is still found")
	}
	f.update("s1")
	files, _ := filepath.Glob(filepath.Join(f.dir, "said-*.txt"))
	if len(files) != 1 {
		t.Fatalf("kept %v", files)
	}
	if b, _ := os.ReadFile(files[0]); strings.Contains(string(b), "first thing") {
		t.Error("the old text is still kept")
	}
}

func TestWhatALineSays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	say := func(line string) (m message, ok bool) {
		if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := claude.NewReader("").Read(path, 0, conversation.Messages, func(e *conversation.Entry) bool {
			m, ok = messageIn(e)
			return true
		}); err != nil {
			t.Fatal(err)
		}
		return m, ok
	}
	for _, c := range []struct {
		name, line, want string
		claude           bool
	}{
		{"typed", `{"type":"user","timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":"move the certificate"}}`, "move the certificate", false},
		{"typed in blocks, with a reminder", `{"type":"user","message":{"content":[{"type":"text","text":"look<system-reminder>secret</system-reminder>"}]}}`, "look", false},
		{"Claude", `{"type":"assistant","message":{"model":"m","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"It has to be in us-east-1."},{"type":"tool_use","name":"Bash","input":{"command":"ls"}}]}}`, "It has to be in us-east-1.", true},
		{"typed while Claude worked", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"and the docs"}}`, "and the docs", false},
		{"a tool's output", `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"certificate"}]}}`, "", false},
		{"only a tool call", `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{}}]}}`, "", false},
		{"a skill's text", `{"type":"user","isMeta":true,"message":{"content":"certificate"}}`, "", false},
		{"a compaction summary", `{"type":"user","isCompactSummary":true,"message":{"content":"certificate"}}`, "", false},
		{"a subagent", `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"certificate"}]}}`, "", false},
		{"another session", `{"type":"user","origin":{"kind":"peer"},"message":{"content":"certificate"}}`, "", false},
		{"Claude Code's own", `{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"API error"}]}}`, "", false},
		{"an interruption", `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, "", false},
		{"not JSON", `{"type":"user"`, "", false},
	} {
		m, ok := say(c.line)
		if ok != (c.want != "") || m.text != c.want || m.agent != c.claude {
			t.Errorf("%s: %+v %v", c.name, m, ok)
		}
	}
	m, _ := say(`{"type":"user","timestamp":"2026-12-09T10:00:00Z","message":{"content":"hi"}}`)
	if m.at.Unix() != 1796810400 {
		t.Errorf("at %d", m.at.Unix())
	}
}

// Within gives one session's matches, newest first, and how many there are.
func TestWithinASession(t *testing.T) {
	f := newFixture(t)
	f.add("s1", user(start, "Why does the prefix not work?"), reply(start.Add(time.Minute), "The Prefix was bound twice."),
		reply(start.Add(2*time.Minute), "Nothing about it."), user(start.Add(3*time.Minute), "Then fix the prefix, "+strings.Repeat("please ", 100)))
	f.add("s2", user(start, "Another prefix."))
	f.update("s1", "s2")
	hits, all, err := f.x.Within("s1", Words("prefix"), 2)
	if err != nil || all != 3 || len(hits) != 2 {
		t.Fatalf("%d of %d, %v: %+v", len(hits), all, err, hits)
	}
	if h := hits[0]; h.Claude || !h.At.Equal(start.Add(3*time.Minute)) || !strings.HasPrefix(h.Line, "Then fix the prefix, please") || len([]rune(h.Line)) > lineLength+2 {
		t.Errorf("the newest: %+v", h)
	}
	if h := hits[1]; !h.Claude || h.Line != "The Prefix was bound twice." {
		t.Errorf("the one before: %+v", h)
	}
	if hits, all, _ := f.x.Within("s1", Words("prefix twice"), 5); all != 1 || len(hits) != 1 {
		t.Errorf("every word has to be there: %+v", hits)
	}
	for _, q := range []string{"", "pr"} {
		if hits, all, err := f.x.Within("s1", Words(q), 5); err != nil || all != 0 || hits != nil {
			t.Errorf("%q found %d", q, all)
		}
	}
	if _, all, err := f.x.Within("unknown", Words("prefix"), 5); err != nil || all != 0 {
		t.Errorf("a session it hasn't: %d, %v", all, err)
	}
}

func TestExtract(t *testing.T) {
	q := Words("PREFIX key")
	if got := q.Extract("Bind the key as a Prefix"); got != "Bind the key as a Prefix" {
		t.Errorf("%q", got)
	}
	long := strings.Repeat("word ", 100) + "prefix key " + strings.Repeat("more ", 100)
	if got := q.Extract(long); !strings.Contains(got, "prefix key") || len([]rune(got)) > lineLength+2 {
		t.Errorf("%q", got)
	}
	if got := q.Extract("only the prefix"); got != "" {
		t.Errorf("without every word: %q", got)
	}
}
