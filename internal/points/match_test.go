package points

import (
	"strings"
	"testing"
)

// replies are made-up replies about three points: the map, the colours and
// search. want is each point's state, "-" for none. missed is how many of them
// the reply did answer, in other words, which is allowed. No point may ever be
// done that the reply doesn't say is.
var replies = []struct {
	name   string
	reply  string
	named  bool
	want   string
	missed int
	asked  bool // it's how a session answers when asked, so it counts for the rate
}{
	{"as asked", "All looked at.\n\n1. Done - it stays put\n2. Disagree - four is the fewest that work\n3. Answered - it's in the menu", false, "done disagreed done", 0, true},
	{"one left out", "1. Done - it stays put\n3. Done: it's back", false, "done - done", 0, true},
	{"bold", "**1. Done** - it stays put\n**2.** **Done.** Down to four\n### 3. Doing: tests next", false, "done done doing", 0, true},
	{"bulleted", "- 1. Done, it stays put\n- 2. Not done - needs your pick\n- 3. Done", false, "done not-done done", 0, true},
	{"ticks", "1. ✅ Done\n2. ✓ done\n3. In progress", false, "done done doing", 0, true},
	{"by name", "Point 1: done - it stays put\nPoint 2: disagree\npoint 3 - doing", false, "done disagreed doing", 0, true},
	{"a table", "| # | State | Note |\n|---|---|---|\n| 1 | Done | stays put |\n| 2 | the colours | done |\n| 3 | Not done | |", false, "done done not-done", 0, true},
	{"the word last", "1. The map stays put - done\n2. Colours: done.\n3. Search - not done", false, "done done not-done", 0, true},
	{"in words", "1. The map stays put now\n2. Done - down to four\n3. Search is in the menu", false, "- done -", 2, true},
	{"with a commit", "1. Done in abc1234\n2. Done (four colours)\n3. Done!", false, "done done done", 0, true},
	{"prose", "I've fixed the map, cut the colours to four and put search back.", false, "- - -", 3, false},

	{"done but", "1. Done, but it still jumps on a phone\n2. Done except the header\n3. Done apart from the tests", false, "doing doing doing", 0, true},
	{"done, taken back on the next line", "1. Done - it stays put\n   though I couldn't test it on a phone\n2. Done", false, "doing done -", 0, true},
	{"only some of it", "1. Done for the login page\n2. Partly done\n3. Nearly done", false, "doing doing doing", 0, true},
	{"to come", "1. Done once you merge it\n2. Will be done tomorrow\n3. Done? Not sure", false, "doing - -", 0, true},
	{"undone", "1. Not done\n2. Undone\n3. Isn't done", false, "not-done - -", 0, true},
	{"asking", "1. Do you want it done?\n2. Should this be done: yes or no?\n3. Donetsk is on the map", false, "- - -", 0, false},
	{"its own steps", "What I'd do next:\n1. Run the tests\n2. Push the branch\n3. Tell Sam it's done", false, "- - -", 0, false},
	{"told twice", "1. Done\n2. Done\n\nStill to do:\n1. Not done on a phone", false, "not-done done -", 0, true},
	{"in code", "```\n1. Done\n2. Done\n```\n> 3. Done", false, "- - -", 0, false},
	{"numbers past the last", "4. Done\n12. Done\n0. Done", false, "- - -", 0, false},
	{"dates and sizes", "1.5 done\n2 done\n3 files done", false, "- - -", 0, false},
	{"the word last, taken back", "1. The map doesn't move but the pins do - done\n2. It failed twice: done", false, "doing doing -", 0, false},

	{"doubt after it", "1. Done - desktop, not done on the phone\n2. Done, not merged\n3. Done without the tests", false, "doing doing doing", 0, false},
	{"more doubt", "1. Done (mostly)\n2. Done, then reverted\n3. Done tomorrow", false, "doing doing doing", 0, false},
	{"when", "1. Done by Friday\n2. Done after the merge\n3. Done or not?", false, "doing doing doing", 0, false},
	{"for part of it, after a stop", "1. Done - for the login page\n2. Done: in the header\n| 3 | Done | Not started on phone |", false, "doing doing doing", 0, false},
	{"under it, after a gap", "1. Done\n\n   But not on a phone\n2. Done\n   - phone: not done\n3. Done\n   1. the header can't move", false, "doing doing doing", 0, false},
	{"decimals", "2.1: done\n1.5x zoom: done\n3.2 Header - done\nPoint 2.1: done\nPoint 100: done", false, "- - -", 0, false},
	{"two on a line", "1. the map I left alone 2. colours: done\nPoint 1 is open, point 2: done", false, "- - -", 0, false},
	{"a thing called done", "1. Done button: investigating\n2. Done screen - which one do you mean?\n3. Done", false, "- - done", 0, false},
	{"by name, in part", "Point B1: done, but not the header\nPoint b2 done", true, "doing done -", 0, false},
	{"a paragraph after", "1. Done\n2. Done\n3. Done\n\nI haven't pushed it.", false, "done done done", 0, false},

	{"another list's names", "Point A1: done\nPoint C2: done\nPoint 3: done", true, "- - -", 0, false},
	{"another list's in the first reply", "Point A1: done\n   and more\n2. Done", false, "- done -", 0, false},
	{"under way", "1. Done - desktop; mobile in progress\n2. Done\n   - mobile: in progress\n3. Done - first 2 of 3", false, "doing doing doing", 0, false},
	{"more to come", "1. Done - header now, footer to come\n2. Done - awaiting your OK\n3. Done - halfway through the pages", false, "doing doing doing", 0, false},
	{"a paragraph between", "1. Done - it stays put.\n\nThe phone version isn't done yet.\n\n2. Done\n\nAll good.\n\n3. Done", false, "doing done done", 0, false},
	{"what's next", "1. Done\n2. Done\n3. Done\n\nI haven't pushed it. Next I'd:\n1. Push\n2. Tell Sam", false, "done done done", 0, false},
	{"its parts straight under it", "Point B2: done\n1. Desktop: done\n2. Phone: not done", true, "- doing -", 0, false},
	{"its parts after a blank line", "Point B2: done\n\n1. Desktop: done\n2. Phone: not done", true, "- doing -", 0, false},
	{"its parts, one on two lines", "Point B2: done\n\n1. Desktop: done\n2. Phone:\nnot done yet", true, "- doing -", 0, false},
	{"its parts in a table", "Point B2: done\n\n| 1 | Desktop: done |\n| 2 | Phone: not done |", true, "- doing -", 0, false},
	{"taken back before another list's", "Point B2: done\n\nThe phone version isn't done yet.\n\nPoint C1: done", true, "- doing -", 0, false},
	{"a later reply by number", "1. Done\n2. Done\n3. Done", true, "- - -", 0, false},
	{"a later reply by name", "That's it.\n\nPoint B2: done - four now", true, "- done -", 0, false},
}

func TestAnswers(t *testing.T) {
	answered, missed := 0, 0
	for _, r := range replies {
		got := Answers(r.reply, 3, "B", r.named)
		var states []string
		for i, want := range strings.Fields(r.want) {
			state := "-"
			if a, ok := got[i+1]; ok {
				state = string(a.State)
			}
			states = append(states, state)
			if state == string(Done) && want != string(Done) {
				t.Errorf("%s: point %d shows as done and isn't", r.name, i+1)
			}
			if r.asked && state != "-" {
				answered++
			}
		}
		if s := strings.Join(states, " "); s != r.want {
			t.Errorf("%s: %s, want %s", r.name, s, r.want)
		}
		if r.asked {
			missed += r.missed
		}
	}
	t.Logf("answered in other words, so shown as no answer: %d of %d", missed, answered+missed)
	if missed*5 >= answered+missed {
		t.Errorf("%d of %d answers are missed, which is 1 in 5 or more", missed, answered+missed)
	}
}

func TestAnswerKeepsWhatWasSaid(t *testing.T) {
	got := Answers("2. **Disagree** - four is the fewest that work", 3, "B", false)
	if got[2].Said != "Disagree - four is the fewest that work" {
		t.Errorf("said %q", got[2].Said)
	}
}
