package deliver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// stamp is a transcript timestamp as Claude Code writes it.
func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// said is an assistant transcript line with text, written at.
func said(id, text string, at time.Time) string {
	return `{"type":"assistant","timestamp":"` + stamp(at) + `","message":{"id":"` + id + `","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
}

// appendLine adds a line to the transcript at path.
func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Error(err)
		return
	}
	defer f.Close()
	if _, err := f.WriteString(line); err != nil {
		t.Error(err)
	}
}

// waitFor sets how long ReplyAfter waits for a reply, and how often it looks,
// for the rest of the test.
func waitFor(t *testing.T, wait, step time.Duration) {
	wasWait, wasStep := replyWait, replyStep
	replyWait, replyStep = wait, step
	t.Cleanup(func() { replyWait, replyStep = wasWait, wasStep })
}

func TestReplyAfterSkipsTheTurnBefore(t *testing.T) {
	waitFor(t, 100*time.Millisecond, 10*time.Millisecond)
	at := time.Now()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	lines := said("m1", "Yes, d1 is answered.", at.Add(-30*time.Second)) + said("m2", "It is safe.", at.Add(3*time.Second))
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReplyAfter(path, at)
	if err != nil || got != "It is safe." {
		t.Errorf("got %q, %v", got, err)
	}
	// An entry with no timestamp is too old.
	old := `{"type":"assistant","message":{"id":"m0","content":[{"type":"text","text":"No time."}]}}` + "\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = ReplyAfter(path, at)
	if err != nil || got != "" {
		t.Errorf("an entry with no timestamp: got %q, %v", got, err)
	}
}

func TestReplyAfterWaitsForTheFlush(t *testing.T) {
	waitFor(t, 2*time.Second, 50*time.Millisecond)
	at := time.Now()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(said("m1", "The turn before.", at.Add(-30*time.Second))), 0o644); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		appendLine(t, path, said("m2", "It is safe.", time.Now()))
	}()
	got, err := ReplyAfter(path, at)
	if err != nil || got != "It is safe." {
		t.Errorf("got %q, %v", got, err)
	}
}

// askedQuestion hands a question from session s1 to tab t1 and returns it.
func askedQuestion(t *testing.T, r *rig) *store.Decision {
	t.Helper()
	q := r.question(r.here, "s1")
	q.Thread = []store.ThreadEntry{{Who: "person", Text: "is this safe?", At: "t"}}
	r.write(r.here, q)
	if _, _, err := r.s.Send("t1", "s1", nil, []*store.Decision{q}, nil); err != nil {
		t.Fatal(err)
	}
	r.s.Delivered("t1", "s1", []string{r.lastID()})
	return q
}

func TestStopKeepsWaitingWhenNoNewReply(t *testing.T) {
	waitFor(t, 50*time.Millisecond, 10*time.Millisecond)
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(said("m1", "The turn before.", time.Now().Add(-30*time.Second))), 0o644); err != nil {
		t.Fatal(err)
	}
	q := askedQuestion(t, r)
	r.s.Stop("t1", "s1", path)
	r.s.stops.Wait()
	if got := r.get(r.here, q.ID); len(got.Thread) != 1 {
		t.Fatalf("a stop with no new reply wrote %+v", got.Thread[1:])
	}
	appendLine(t, path, said("m2", "It is safe.", time.Now()))
	r.s.Stop("t1", "s1", path)
	r.s.stops.Wait()
	got := r.get(r.here, q.ID)
	if len(got.Thread) != 2 || got.Thread[1].Who != "claude" || got.Thread[1].Text != "It is safe." {
		t.Errorf("thread %+v", got.Thread)
	}
}

func TestStopStoresTheReplyNotTheTurnBefore(t *testing.T) {
	waitFor(t, 2*time.Second, 20*time.Millisecond)
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	// Claude's reply to d1's answer, from the turn before.
	if err := os.WriteFile(path, []byte(said("m1", "Thanks, I will use the project root.", time.Now().Add(-28*time.Second))), 0o644); err != nil {
		t.Fatal(err)
	}
	q := askedQuestion(t, r)
	// The stop arrives before Claude Code has written the reply.
	go func() {
		time.Sleep(250 * time.Millisecond)
		appendLine(t, path, said("m2", "It is safe.", time.Now()))
	}()
	r.s.Stop("t1", "s1", path)
	r.s.stops.Wait()
	got := r.get(r.here, q.ID)
	if len(got.Thread) != 2 || got.Thread[1].Text != "It is safe." {
		t.Errorf("thread %+v", got.Thread)
	}
}

func TestStopReturnsAtOnce(t *testing.T) {
	waitFor(t, 2*time.Second, 20*time.Millisecond)
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(said("m1", "The turn before.", time.Now().Add(-30*time.Second))), 0o644); err != nil {
		t.Fatal(err)
	}
	askedQuestion(t, r)
	start := time.Now()
	r.s.Stop("t1", "s1", path)
	if took := time.Since(start); took >= 100*time.Millisecond {
		t.Errorf("Stop took %v", took)
	}
	appendLine(t, path, said("m2", "It is safe.", time.Now()))
	r.s.stops.Wait()
}

func TestStopDropsQuestionsForAClosedTab(t *testing.T) {
	waitFor(t, 150*time.Millisecond, 10*time.Millisecond)
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(said("m1", "The turn before.", time.Now().Add(-30*time.Second))), 0o644); err != nil {
		t.Fatal(err)
	}
	q := askedQuestion(t, r)
	r.s.Stop("t1", "s1", path)
	r.s.Closed("t1")
	r.s.stops.Wait()
	r.mu.Lock()
	left := len(r.s.replies["t1"])
	r.mu.Unlock()
	if left != 0 {
		t.Errorf("%d questions put back for a closed tab", left)
	}
	appendLine(t, path, said("m2", "It is safe.", time.Now()))
	r.s.Stop("t1", "s1", path)
	r.s.stops.Wait()
	if got := r.get(r.here, q.ID); len(got.Thread) != 1 {
		t.Errorf("a stop after the tab closed wrote %+v", got.Thread[1:])
	}
}

// line is a transcript line of the given type and message content, written
// at.
func line(typ, id, content string, at time.Time) string {
	return `{"type":"` + typ + `","timestamp":"` + stamp(at) + `","message":{"id":"` + id + `","content":` + content + `}}` + "\n"
}

func TestReplyAfterWaitsPastAToolCall(t *testing.T) {
	waitFor(t, 2*time.Second, 50*time.Millisecond)
	at := time.Now()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	turn := said("m0", "The turn before.", at.Add(-30*time.Second)) +
		said("msg_01", "Let me check the deploy file.", at) +
		line("assistant", "msg_01", `[{"type":"tool_use","id":"toolu_1","name":"Read","input":{"file_path":"deploy.yml"}}]`, at) +
		line("user", "", `[{"type":"tool_result","tool_use_id":"toolu_1","content":"accounts: staging, live"}]`, at)
	if err := os.WriteFile(path, []byte(turn), 0o644); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		now := time.Now()
		appendLine(t, path, line("assistant", "msg_02", `[{"type":"thinking","thinking":"They want to know what staging is."}]`, now)+
			said("msg_02", "Staging is the account the preview builds use.", now)+
			said("msg_02", "It has no customer data.", now))
	}()
	got, err := ReplyAfter(path, at)
	want := "Staging is the account the preview builds use.\n\nIt has no customer data."
	if err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestReplyAfterWaitsForTheWholeMessage(t *testing.T) {
	// Two reads a step apart only see a gap shorter than the step.
	waitFor(t, 2*time.Second, 400*time.Millisecond)
	at := time.Now()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(said("msg_02", "Staging is the account the preview builds use.", at)), 0o644); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		appendLine(t, path, said("msg_02", "It has no customer data.", time.Now()))
	}()
	got, err := ReplyAfter(path, at)
	want := "Staging is the account the preview builds use.\n\nIt has no customer data."
	if err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestReplyAfterTakesATurnEndedBySystem(t *testing.T) {
	waitFor(t, 2*time.Second, 500*time.Millisecond)
	at := time.Now()
	path := filepath.Join(t.TempDir(), "t.jsonl")
	turn := said("msg_02", "It is safe.", at) + `{"type":"system","subtype":"stop_hook_summary","timestamp":"` + stamp(at) + `"}` + "\n"
	if err := os.WriteFile(path, []byte(turn), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got, err := ReplyAfter(path, at)
	if err != nil || got != "It is safe." {
		t.Errorf("got %q, %v", got, err)
	}
	if took := time.Since(start); took >= 400*time.Millisecond {
		t.Errorf("a turn ended by a system line waited %v", took)
	}
}
