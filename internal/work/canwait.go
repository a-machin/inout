package work

import "regexp"

// readyToMerge finds a post that hands work over to be merged, over a line
// end or bold as well.
var readyToMerge = regexp.MustCompile(`(?i)\bready[\s*_]+to[\s*_]+(be[\s*_]+)?merged?\b`)

// CanWait reports whether p, which names the session called key in Affects,
// may wait for that session's next turn rather than wake it. Its author says
// so, by naming it in Later too. A question, a challenge, a contract, work
// that's ready to merge, the answer to what the session asked and anything
// from the user or InOut never wait, so a wrong name in Later can't hold one
// up. newestOnWorkstream is as in Names, and to is the post p replies to, if
// any.
func (p Post) CanWait(key string, newestOnWorkstream bool, to Post) bool {
	if !Names(p.Later, key, newestOnWorkstream) {
		return false
	}
	switch p.Kind {
	case "question", "challenge", "contract":
		return false
	}
	if p.From.Tab == "" && (p.From.Key == "A" || p.From.Key == "InOut") || readyToMerge.MatchString(p.Text) {
		return false
	}
	asked := to.Kind == "question" || to.Kind == "challenge"
	return !(asked && to.From.Key == key && to.From.Home == "")
}
