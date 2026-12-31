package tools

import (
	"fmt"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// validateAnswer is the refusal text for a chat answer, or "" when it's fine.
func validateAnswer(in input, d *store.Decision) string {
	if d == nil {
		return fmt.Sprintf("decisions_answer refused: %s: no such decision in this session. decisions_list shows its open ones.", jsString(in["id"], in.has("id")))
	}
	if contains([]string{"sent", "superseded", "withdrawn", store.StateClarityCheck}, d.State) {
		return fmt.Sprintf("decisions_answer refused: %s %s.", d.ID, settledWord(d.State))
	}
	if why := asksForStep(d, "decisions_answer"); why != "" {
		return why
	}
	if !in.has("option") == isBlank(in["text"]) {
		return "decisions_answer refused: give an option or text, one of them."
	}
	if in.has("option") {
		found := false
		if n, ok := in["option"].(float64); ok {
			for _, o := range d.Options {
				if float64(o.ID) == n {
					found = true
				}
			}
		}
		if !found {
			return fmt.Sprintf("decisions_answer refused: option %s is not one of %s's options.", jsString(in["option"], true), d.ID)
		}
	}
	if v, ok := in["condition"]; ok {
		if _, isText := v.(string); !isText {
			return "decisions_answer refused: condition must be a sentence, or left out."
		}
	}
	if isBlank(in["quote"]) {
		return "decisions_answer refused: quote is required: the person's chat message, verbatim."
	}
	return ""
}

// answer records an answer the person gave in chat: sent at once, since
// Claude already has it, the quote in the thread, and dependents reopened as
// for any changed answer.
func (c *call) answer() (string, bool) {
	d, instead := c.find()
	if instead != "" {
		return instead, true
	}
	if reason := validateAnswer(c.in, d); reason != "" {
		return reason, true
	}
	at := now()
	answer := &store.Answer{AnsweredAt: at}
	if c.in.has("option") {
		n := int(c.in["option"].(float64))
		answer.Option = &n
	} else {
		text := trimmed(c.in["text"])
		if d.Kind == kinds.Edit && strings.EqualFold(text, kinds.AsWritten) {
			text = d.Draft
		}
		var order []int
		switch d.Kind {
		case kinds.Edit:
			if text != d.Draft {
				text, _ = c.in["text"].(string) // its first line's indent and all
			}
		case kinds.Order:
			if order = kinds.OrderSaid(d.Items, text); order == nil {
				return fmt.Sprintf("decisions_answer refused: %s is an order, so text must be all %d of its items as they are written there, one a line, in the person's order.", d.ID, len(d.Items)), true
			}
		}
		if err := ownAnswer(answer, d, text, order); err != nil {
			return c.failed(err)
		}
	}
	if !isBlank(c.in["condition"]) {
		answer.Condition = trimmed(c.in["condition"])
	}
	previous := lastAnswer(d)
	d.State = "sent"
	d.SentAt = at
	d.Answer, d.TakenBack = answer, nil
	d.Thread = append(d.Thread, store.ThreadEntry{Who: "person", Text: "Answered in chat: " + trimmed(c.in["quote"]), At: at, SeenByMain: true})
	if err := c.st.Write(d); err != nil {
		return c.failed(err)
	}
	c.changed(d)
	var reopened []string
	if previous != nil && !sameAnswer(previous, answer) {
		r, err := reopenDependents(c.st, c.req.Session, d, previous, c.changed)
		if err != nil {
			return c.failed(err)
		}
		reopened = r.Reopened
	}
	text := fmt.Sprintf("Recorded %s as answered in chat and sent.", d.ID)
	if len(reopened) > 0 {
		text += " Reopened " + strings.Join(reopened, ", ") + "."
	}
	return text, false
}

func sameAnswer(a, b *store.Answer) bool {
	sameOption := (a.Option == nil) == (b.Option == nil) && (a.Option == nil || *a.Option == *b.Option)
	return sameOption && a.Text == b.Text && a.Condition == b.Condition
}
