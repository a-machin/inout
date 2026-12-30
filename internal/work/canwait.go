package work

import "regexp"

// readyToMerge finds a post that hands work over to be merged, such as "ready
// for you to merge", over a line end or bold as well.
var readyToMerge = regexp.MustCompile(`(?i)\bready(\b|_)[^.]{0,40}(\b|_)merg`)

// CanWait reports whether p, which names the session in tab, called key, in Affects,
// may wait for that session's next turn rather than wake it. Its author says
// so, by naming it in Later too. A question, a challenge, a contract, work
// that's ready to merge, the answer to what the session asked, a reply from
// another project (what it answers is in that one's forum) and anything from
// the user or InOut never wait, so a wrong name in Later can't hold one up.
// newestOnWorkstream is as in Names, and to is the post p replies to, if
// any.
func (p Post) CanWait(tab, key string, newestOnWorkstream bool, to Post) bool {
	if !(key != "" && Names(p.Later, key, newestOnWorkstream)) && !contains(p.Later, tab) {
		return false
	}
	switch p.Kind {
	case "question", "challenge", "contract":
		return false
	}
	if p.From.Tab == "" && (p.From.Key == "A" || p.From.Key == "InOut") || readyToMerge.MatchString(p.Text) || readyToMerge.MatchString(p.Summary) {
		return false
	}
	if p.From.Home != "" && p.ReplyTo != "" {
		return false
	}
	asked := to.Kind == "question" || to.Kind == "challenge"
	return !(asked && (to.From.Tab == tab || key != "" && to.From.Key == key) && to.From.Home == "")
}
