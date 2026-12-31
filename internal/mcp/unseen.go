package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/unseen"
)

// noneUnseen takes what doesn't show out of every tool's answer: posts, cards,
// notes and the like are anyone's words, and the user couldn't see it. That it did
// is said beside the answer and not in it, as most are JSON.
func noneUnseen(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		answer, ok := res.(*sdk.CallToolResult)
		if err != nil || !ok || answer == nil {
			return res, err
		}
		clean, hidden, changed := *answer, 0, false
		clean.Content = nil
		for _, c := range answer.Content {
			if t, ok := c.(*sdk.TextContent); ok {
				one, n := *t, 0
				one.Text, n = unseen.Count(t.Text)
				hidden, changed, c = hidden+n, changed || one.Text != t.Text, &one
			}
			clean.Content = append(clean.Content, c)
		}
		if answer.StructuredContent != nil {
			// The same words again as a rule, so they count only by themselves.
			if raw, err := json.Marshal(answer.StructuredContent); err == nil {
				if out, n := cleanJSON(raw); n > 0 {
					clean.StructuredContent, hidden = out, max(hidden, n)
				}
			}
		}
		note := strings.Trim(unseen.Note(hidden), " ()") + " of this answer"
		switch {
		case hidden == 0 && !changed:
			return answer, nil
		case hidden == 0: // a folder's emoji, say, without a selector it had
			note = "some spaces or emoji in this answer are written more plainly than they were"
		}
		clean.Content = append(clean.Content, &sdk.TextContent{Text: "InOut: " + note + ", so words copied from it, a path say, may not match what's stored."})
		return &clean, nil
	}
}

// cleanJSON is raw without what doesn't show, however it was written, and how much
// was taken out.
func cleanJSON(raw json.RawMessage) (json.RawMessage, int) {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return raw, 0
	}
	plain, err := json.Marshal(v)
	if err != nil {
		return raw, 0
	}
	out, n := unseen.Count(string(plain))
	if n == 0 || !json.Valid([]byte(out)) {
		return raw, 0
	}
	return json.RawMessage(out), n
}
