package notes

import "errors"

// recordSource is notes.ask's source when the question was picked in an
// Ask's own record: it's asked in that Ask, not in a new one.
const recordSource = "record"

// followUp asks A, in the Ask's tab, whether to type text into the Ask in
// tab id as their next question, once its Claude has finished answering.
// When it can't, the bottom bar says why.
func (p *plugin) followUp(id, text string) {
	_, open := p.askOf(id)
	t, ok := p.tab(id)
	switch {
	case !open || !ok:
		p.say(id, "This quick question has closed")
	case t.State != "done":
		p.say(id, "Claude hasn't finished answering this question yet")
	default:
		if err := p.c.call("tab/send", map[string]any{"tab": id, "text": text, "enter": true, "as": "A quick question"}, nil); err != nil {
			p.log.Printf("asking a follow-up in tab %s: %v", id, err)
			why := "Couldn't type into the quick question's tab"
			var refused *rpcError
			if errors.As(err, &refused) && refused.Code == codeRefused {
				why = "Nothing was typed: " + refused.Message
			}
			p.say(id, why)
		}
	}
}
