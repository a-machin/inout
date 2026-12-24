package settings

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestWithEntryLeavesTheRestAsWritten(t *testing.T) {
	for _, c := range []struct {
		raw, name string
		value     any
		want      string
	}{
		{``, "claude-4.5", 5, `{"claude-4.5":5}`},
		{`{"a": "x", "claude-4.5": 1}`, "claude-4.5", 2, `{"a":"x","claude-4.5":2}`},
		{`{"a": 1, "b": 2, "a": 3}`, "a", nil, `{"b":2}`},
		{`{"a": 1}`, "a", nil, ``},
		{`{"a": 1}`, "z", nil, `{"a":1}`},
		{`[1]`, "a", 1, `{"a":1}`},
	} {
		var raw json.RawMessage
		if c.raw != "" {
			raw = json.RawMessage(c.raw)
		}
		got, err := WithEntry(raw, c.name, c.value)
		if err != nil || string(got) != c.want {
			t.Errorf("%s with %s=%v is %s, %v; want %s", c.raw, c.name, c.value, got, err, c.want)
		}
	}
}

func TestEntriesAsWritten(t *testing.T) {
	got, ok := Entries(json.RawMessage(`{"b": "x", "a": 1, "b": 2}`))
	if !ok || len(got) != 2 || got[0].Name != "b" || string(got[0].Value) != "2" || got[1].Name != "a" {
		t.Errorf("%v %v", got, ok)
	}
	if _, ok := Entries(json.RawMessage(`5`)); ok {
		t.Error("5 isn't a table")
	}
	if got, ok := Entries(nil); !ok || len(got) != 0 {
		t.Errorf("none is %v %v", got, ok)
	}
}

func TestWithItem(t *testing.T) {
	const list = `[{"name": "a", "odd": 1}, 5, {"name": "b"}]`
	raw := func(s string) json.RawMessage {
		if s == "" {
			return nil
		}
		return json.RawMessage(s)
	}
	for _, c := range []struct {
		list    string
		at      int
		was, to string
		want    string
	}{
		{list, 0, ``, `{"name":"c"}`, `[{"name":"a","odd":1},5,{"name":"b"},{"name":"c"}]`},
		{list, 2, `{"name": "b"}`, `{"name":"B"}`, `[{"name":"a","odd":1},5,{"name":"B"}]`},
		{list, 0, `{"name": "b"}`, ``, `[{"name":"a","odd":1},5]`}, // it has moved
		{`[5]`, 0, `5`, ``, ``},
		{``, 0, ``, `{"name":"c"}`, `[{"name":"c"}]`},
		{`{}`, 0, ``, `{"name":"c"}`, `[{"name":"c"}]`},
	} {
		got, err := WithItem(raw(c.list), c.at, raw(c.was), raw(c.to))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %s, %v; want %s", c.list, got, err, c.want)
		}
	}
	if _, err := WithItem(raw(list), 0, raw(`{"name": "gone"}`), nil); !errors.Is(err, ErrMoved) {
		t.Errorf("one that's gone gives %v", err)
	}
}
