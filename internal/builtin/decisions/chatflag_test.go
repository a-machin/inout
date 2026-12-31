package decisions

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// newerInOut is a serve in an InOut that flags questions asked in chat itself.
func newerInOut(t *testing.T) *paneRig {
	t.Helper()
	was := initParams
	initParams = `{"api":1,"asks":["claude/question"]}`
	defer func() { initParams = was }()
	return startServe(t, twoTabs)
}

// asksOf is InOut asking about question, at the end of a reply in tab 1: whether
// it's taken.
func asksOf(t *testing.T, r *paneRig, id int, path, question, reply string) bool {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"tab": "t1", "session": "s1", "cwd": "/work/pantry", "transcriptPath": path,
		"promptId": "p1", "question": question, "replyEnd": reply})
	fmt.Fprintf(r.pw, `{"jsonrpc":"2.0","id":%d,"method":"claude/question","params":%s}`+"\n", id, params)
	var got struct{ Taken *bool }
	waitFor(t, "the answer to claude/question", func() bool {
		m, ok := answers(t, r.out)[fmt.Sprint(id)]
		return ok && json.Unmarshal(m.Result, &got) == nil && got.Taken != nil
	})
	return *got.Taken
}

func TestInitializeSaysItAnswersQuestions(t *testing.T) {
	r := startServe(t, twoTabs)
	var init struct{ Answers []string }
	waitFor(t, "initialize", func() bool {
		m, ok := answers(t, r.out)["1"]
		return ok && json.Unmarshal(m.Result, &init) == nil
	})
	eq(t, "answers", init.Answers, []string{"claude/question"})
}

// A reply to what the person asked from the pane is the pane's; any other
// question is for InOut to flag, a pane question left with no reply or not.
func TestQuestionInChatIsThePanesOrInOuts(t *testing.T) {
	for i, x := range []struct {
		says, prompt string
		taken        bool
	}{
		{"nothing to do with the pane", "go", false},
		{"asked from the pane", deliver.Pointer(nil, []string{"d1"}, nil), true},
		{"with an answer whose title looks typed by the mod", deliver.Pointer([]string{`d1 ("On decision 3 · again")`}, nil, nil), false},
		{"typed into the tab by the mod", "On decision 3 · Where it lives: why here?", true},
	} {
		r := newerInOut(t)
		r.add(store.RepoKey("/work/pantry"), choice("Where it lives", "s1", func(d *store.Decision) {
			d.Thread = []store.ThreadEntry{{Who: "person", Text: "Why here?", At: now()}}
		}))
		// The transcript is a turn behind.
		path := transcript(t, [3]string{"assistant", "m0", "Done."}, [3]string{"user", "", x.prompt})
		if got := asksOf(t, r, 200+i, path, "Shall I drop the live tables too?", "Shall I drop the live tables too?"); got != x.taken {
			t.Errorf("%s: taken %v", x.says, got)
		}
		r.close()
	}
}

// A question that asks anything besides agreement keeps its flag.
func TestOnlyAgreementIsSettledByAgreeing(t *testing.T) {
	d := &store.Decision{ID: "d1", Title: "Where it lives"}
	for question, want := range map[string]bool{
		"Are you happy with d1?":                                 true,
		"Are you OK with \"Where it lives\"?":                    true,
		"**Is d1 fine as it is?**":                               true,
		"Do you agree with d1 (Where it lives)?":                 true,
		"Does d1 look right to you?":                             true,
		"Is it fine to drop the live tables, as d1 says?":        false,
		"Are you OK with me publishing d1 to the App Store now?": false,
		"Is d1 fine, but can I wipe the old rows?":               false,
		"Are you happy with d10?":                                false,
		"Are you happy with it?":                                 false,
	} {
		if got := (chatQuestion{Question: question, ReplyEnd: question}).onlyAsks(d, false); got != want {
			t.Errorf("%q: %v", question, got)
		}
	}
}

// With d1 in two repositories, one named by its number alone could be the other.
func TestAgreeingWithOneOfTwoSettlesOnlyTheOneNamed(t *testing.T) {
	d := &store.Decision{ID: "d1", Title: "Where it lives"}
	for question, want := range map[string]bool{
		"Are you happy with d1?":                 false,
		"Are you happy with \"Where it lives\"?": true,
		"Do you agree with d1 (Where it lives)?": true,
	} {
		if got := (chatQuestion{Question: question, ReplyEnd: question}).onlyAsks(d, true); got != want {
			t.Errorf("%q: %v", question, got)
		}
	}
}

// What can't be read is InOut's to flag, and still gets its answer.
func TestAQuestionThatCannotBeReadIsNotTaken(t *testing.T) {
	r := newerInOut(t)
	eq(t, "with no transcript", asksOf(t, r, 200, "/none.jsonl", "Shall I?", "Shall I?"), false)
	io.WriteString(r.pw, `{"jsonrpc":"2.0","id":201,"method":"claude/question","params":"what"}`+"\n")
	waitFor(t, "an answer", func() bool { return string(answers(t, r.out)["201"].Result) == `{"taken":false}` })
}

// On low the plugin's own notice is only for an InOut that doesn't flag them,
// and no InOut is asked which it is.
func TestTheNoticeIsForAnOlderInOut(t *testing.T) {
	was, wasInit := settle, initParams
	settle = 10 * time.Millisecond
	t.Cleanup(func() { settle, initParams = was, wasInit })
	for _, x := range []struct {
		init string
		told bool
	}{
		{`{"api":1,"tokenUse":"low"}`, true},
		{`{"api":1,"tokenUse":"low","asks":["something/else"]}`, true},
		{`{"api":1,"tokenUse":"low","asks":["claude/question"]}`, false},
	} {
		initParams = x.init
		r := startServe(t, twoTabs)
		waitFor(t, "low", func() bool { return lowTokenUse(r.dir) })
		path := transcript(t, [3]string{"user", "", "go"}, [3]string{"assistant", "m1", "Should I push this? I've left the branch as it is."})
		r.notify("claude/stop", map[string]any{"tab": "t1", "session": "s1", "cwd": r.home, "transcriptPath": path})
		told := func() bool { return strings.Contains(r.out.String(), "Claude asked you something in chat") }
		if x.told {
			waitFor(t, x.init+": the notice", told)
		} else if time.Sleep(300 * time.Millisecond); told() {
			t.Errorf("%s: told as well", x.init)
		}
		if n := len(hostCalls(t, r, "claude/questionSettled")); n > 0 {
			t.Errorf("%s: called claude/questionSettled %d times", x.init, n)
		}
		r.close()
	}
}

// Agreeing with a call, or parking a decision, sends Claude nothing, so InOut is
// told when that settles the question it flagged: the only one in the reply,
// naming that decision, with no prompt since.
func TestSettlingInThePaneTakesTheFlagDown(t *testing.T) {
	const byID, byTitle, other = "Are you happy with d1?", "Is where it lives fine as it is?", "Shall I push this?"
	for _, x := range []struct {
		says, do, question, reply string
		prompted, want            bool
	}{
		{"by its id", "agree", byID, "It's built. " + byID, false, true},
		{"by its title", "agree", byTitle, byTitle, false, true},
		{"parked", "park", byID, byID, false, true},
		{"another question", "agree", other, "I went with the shelf (d1). " + other, false, false},
		{"another id", "agree", "Are you happy with d10?", "Are you happy with d10?", false, false},
		{"a second question", "agree", byID, byID + " And shall I push this?", false, false},
		{"another question that names it", "agree", "Shall I push the branch for d1 to main?", "Shall I push the branch for d1 to main?", false, false},
		{"two in one", "agree", "Are you happy with d1, and shall I push it?", "Are you happy with d1, and shall I push it?", false, false},
		{"its title inside a word", "agree", "Are you happy with somewhere it lives?", "Are you happy with somewhere it lives?", false, false},
		{"a reply InOut cut the start off", "agree", byID, strings.Repeat("x", 4000-len(byID)-1) + " " + byID, false, false},
		{"a prompt since", "agree", byID, byID, true, false},
		{"taken, so never flagged", "agree", byID, byID, false, false},
	} {
		r := newerInOut(t)
		r.add(repo, choice("Where it lives", "s1", func(d *store.Decision) {
			if x.do == "agree" {
				one := 1
				d.Section, d.State, d.DecidedBy = "claudes-call", "sent", "claude"
				d.Answer = &store.Answer{Option: &one, AnsweredAt: now()}
			}
		}))
		prompt := "go"
		if strings.HasPrefix(x.says, "taken") {
			prompt = "On decision 1 · Where it lives: why?"
		}
		asksOf(t, r, 200, transcript(t, [3]string{"user", "", prompt}), x.question, x.reply)
		if x.prompted {
			r.notify("claude/userPromptSubmit", map[string]any{"tab": "t1", "session": "s1"})
		}
		p, _ := onTab1(t, r, nil)
		p.act(pane.Action{Do: x.do, Folder: r.folder(), ID: "d1"})
		waitFor(t, x.says+": done", func() bool { d := r.read("d1"); return d.AgreedAt != "" || d.State == "parked" })
		told := func() bool { return len(hostCalls(t, r, "claude/questionSettled")) > 0 }
		if x.want {
			waitFor(t, x.says+": InOut told", told)
			if c := hostCalls(t, r, "claude/questionSettled")[0]; c["tab"] != "t1" || c["session"] != "s1" {
				t.Errorf("%s: told %v", x.says, c)
			}
		} else if time.Sleep(200 * time.Millisecond); told() {
			t.Errorf("%s: InOut was told it's settled", x.says)
		}
		r.close()
	}
}
