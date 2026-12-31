package tools

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// The kinds with no options, whose answer is the person's own: a question's
// words, an edit's text and an order's items in order.

// noOptions is whether a kind has no options, and so nothing to recommend.
func noOptions(kind string) bool { return kind == "question" || isDraftOrItems(kind) }

func isDraftOrItems(kind string) bool { return kind == kinds.Edit || kind == kinds.Order }

// draftRefusal is why an edit's draft or an order's items won't do, or "". On
// any other kind neither belongs.
func draftRefusal(in input) string {
	kind, _ := in["kind"].(string)
	for _, f := range []struct{ field, kind string }{{"draft", kinds.Edit}, {"items", kinds.Order}} {
		if in.has(f.field) && kind != f.kind {
			return fmt.Sprintf("decisions_add refused: %s is only for kind %s. Leave it out, or change the kind, and call again.", f.field, f.kind)
		}
	}
	switch kind {
	case kinds.Edit:
		return editRefusal(in["draft"])
	case kinds.Order:
		return orderRefusal(in["items"])
	}
	return ""
}

func editRefusal(v any) string {
	text, _ := v.(string)
	text = kinds.Tidy(text)
	if text == "" {
		return "decisions_add refused: an edit needs draft, the text you've written for the person to correct. Put the whole of it there and call again."
	}
	if strings.Count(text, "\n") >= kinds.DraftLines || utf8.RuneCountInString(text) > kinds.DraftLength {
		return fmt.Sprintf("decisions_add refused: draft is at most %d lines and %d characters. Ask about the part that matters, or save the text to a file, name it in sources and ask with kind choice.", kinds.DraftLines, kinds.DraftLength)
	}
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' || r == utf8.RuneError }) {
		return "decisions_add refused: draft is plain text, with no control or broken characters. Take them out and call again."
	}
	return ""
}

func orderRefusal(v any) string {
	list, _ := v.([]any)
	if len(list) < kinds.ItemsLeast || len(list) > kinds.ItemsMost {
		return fmt.Sprintf("decisions_add refused: an order needs items, %d to %d of them, in the order you'd put them. With more, ask about the ones that matter most.", kinds.ItemsLeast, kinds.ItemsMost)
	}
	seen := map[string]bool{}
	for i, x := range list {
		text, _ := x.(string)
		text = strings.TrimSpace(text)
		switch {
		case text == "":
			return fmt.Sprintf("decisions_add refused: item %d has no text.", i+1)
		case utf8.RuneCountInString(text) > kinds.ItemLength || strings.ContainsFunc(text, unicode.IsControl):
			return fmt.Sprintf("decisions_add refused: item %d must be one line of at most %d characters. Put the detail in the scenario.", i+1, kinds.ItemLength)
		case seen[text]:
			return fmt.Sprintf("decisions_add refused: item %d is there twice, so the order wouldn't say which is which.", i+1)
		}
		seen[text] = true
	}
	return ""
}

// itemsOf is an order's items as given, which orderRefusal has passed.
func itemsOf(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, trimmed(x))
	}
	return out
}

// ownAnswer fills a in with the person's own words for d: a question's, or
// words of their own on any kind, an edit's text, or an order.
func ownAnswer(a *store.Answer, d *store.Decision, text string, order []int) error {
	switch {
	case len(order) > 0:
		if d.Kind != kinds.Order || !kinds.IsOrder(order, len(d.Items)) {
			return fmt.Errorf("that isn't an order of %s's items", d.ID)
		}
		a.Order = slices.Clone(order)
		a.Text, a.Says = kinds.OrderText(d.Items, order), kinds.SaysOrder(order)
	case strings.TrimSpace(text) == "":
		return errors.New("give an option or an answer")
	case d.Kind == kinds.Edit:
		a.Text = kinds.Edited(d.Draft, text)
		a.Says = kinds.SaysEdit(d.Draft, a.Text)
	default:
		a.Text = strings.TrimSpace(text)
	}
	return nil
}

// answerLines is the answer to an edit or an order as Claude reads it, or nil
// for any other. The text is here in full, so the JSON after it leaves it out
// (withoutText).
func answerLines(d *store.Decision) []string {
	a := d.Answer
	switch {
	case a == nil || a.Says == "":
		return nil
	case d.Kind == kinds.Edit && a.Says == kinds.AsWritten:
		return []string{"Chosen: as written. Use draft below as it is."}
	case d.Kind == kinds.Edit:
		return []string{"Chosen: " + a.Says + ". Use this text, not your draft:", a.Text, "(end of the text)"}
	case d.Kind == kinds.Order:
		return []string{"Chosen: " + a.Says + ".", a.Text}
	}
	return nil
}

// withoutText is d as Claude reads it: without the answer's text, when
// answerLines has said it, or what the person kept for themselves.
func withoutText(d *store.Decision) *store.Decision {
	own := withoutKept(d)
	if answerLines(d) == nil {
		return own
	}
	short, answer := *own, *own.Answer
	answer.Text = ""
	short.Answer = &answer
	return &short
}

// withoutKept is d without what the person had typed or moved and didn't send.
func withoutKept(d *store.Decision) *store.Decision {
	if !isDraftOrItems(d.Kind) {
		return d
	}
	clean := func(a *store.Answer) *store.Answer {
		if a == nil {
			return nil
		}
		short := *a
		short.Kept = ""
		return &short
	}
	own := *d
	own.Answer, own.TakenBack = clean(d.Answer), clean(d.TakenBack)
	if r := d.ReopenedBy; r != nil {
		by := *r
		by.Was = clean(r.Was)
		own.ReopenedBy = &by
	}
	return &own
}
