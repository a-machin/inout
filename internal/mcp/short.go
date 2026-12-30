package mcp

import (
	"context"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// shortSchemas leaves out of the tool list what an agent doesn't need to get a
// call right, as every session that loads the tools pays for it on each of
// them: that no other field is taken, which a call with one is told; that a
// list or a text may be null, as leaving it out does the same; and fields that
// have gone. Calls are still checked against the whole schema.
func shortSchemas(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		list, ok := res.(*sdk.ListToolsResult)
		if err != nil || !ok {
			return res, err
		}
		short := *list
		short.Tools = make([]*sdk.Tool, len(list.Tools))
		for i, t := range list.Tools {
			short.Tools[i] = t
			if whole, ok := t.InputSchema.(*jsonschema.Schema); ok {
				one := *t
				one.InputSchema = shortSchema(whole)
				short.Tools[i] = &one
			}
		}
		return &short, nil
	}
}

// gone is the fields that are taken only to say what to do instead.
var gone = []string{"argv"}

func shortSchema(whole *jsonschema.Schema) *jsonschema.Schema {
	s := *whole
	s.AdditionalProperties = nil
	if len(whole.Properties) == 0 {
		return &s
	}
	s.Properties = make(map[string]*jsonschema.Schema, len(whole.Properties))
	for name, p := range whole.Properties {
		if slices.Contains(gone, name) && p.Type == "" && p.Types == nil {
			continue
		}
		one := *p
		if len(p.Types) == 2 && p.Types[0] == "null" {
			one.Type, one.Types = p.Types[1], nil
		}
		s.Properties[name] = &one
	}
	return &s
}
