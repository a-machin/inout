package toolrelay

import (
	"bytes"
	"encoding/json"
	"io"
)

// The program that runs every session's tools could mix two sessions up, so what goes
// through it is checked at both ends. For each connection InOut's server makes up a key
// and gives it to the small program only. That puts it in each request. The shared
// program sends on, with each call, the key its request had, and InOut refuses one that
// isn't that session's. The answer has the request's key as well, and the small program
// passes on none with another. The key is in no log, and Claude never sees it.

// KeyLen is how long a key is, and MetaKey what it's called in a message's _meta.
const (
	KeyLen  = 26 // crypto/rand's Text
	MetaKey = "inout/session"
)

// keyed is a connection through the shared program.
type keyed struct {
	io.ReadWriteCloser
	key string
}

// keyOf is the key of connection c, "" for one to a whole program of the session's own.
func keyOf(c io.ReadWriteCloser) string {
	switch c := c.(type) {
	case *both:
		return keyOf(c.ReadWriteCloser)
	case *keyed:
		return c.key
	}
	return ""
}

// NeedsKey are the requests whose answers are checked: every one with something of the
// session's in it.
func NeedsKey(method string) bool {
	return method == "initialize" || method == "server/discover" || method == "tools/list" || method == "tools/call"
}

// WithKey is line, with key in it when it's a request. One that isn't as a request
// should be is left as it is, and does nothing at the other end.
func WithKey(line []byte, key string) []byte {
	var m map[string]json.RawMessage
	if key == "" || json.Unmarshal(line, &m) != nil || m["method"] == nil || m["id"] == nil {
		return line
	}
	params, meta := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if raw := m["params"]; raw != nil && json.Unmarshal(raw, &params) != nil {
		return line
	}
	if raw := params["_meta"]; raw != nil && json.Unmarshal(raw, &meta) != nil {
		return line
	}
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	if meta == nil {
		meta = map[string]json.RawMessage{}
	}
	meta[MetaKey], _ = json.Marshal(key)
	params["_meta"] = plain(meta)
	m["params"] = plain(params)
	return append(plain(m), '\n')
}

// withoutKey is the answer to request asked with the key taken out, and whether it had
// this one. An error can't have one, so Claude is told only that there was an error: it
// may be another session's, and the library's repeat what was sent, key and all. A
// tool's own errors are results, which do have it. One to an opening request has nothing
// of a session's in it, and is passed on: Claude goes by it, as when it says which
// versions of the protocol there are.
func withoutKey(line []byte, key string, asked *pending) ([]byte, bool) {
	var m, result, meta map[string]json.RawMessage
	if json.Unmarshal(line, &m) != nil {
		return nil, false
	}
	if m["result"] == nil {
		if asked.says && !bytes.Contains(line, []byte(key)) && !bytes.Contains(line, []byte(MetaKey)) {
			return line, true
		}
		return failed(asked.id, asked.call, noKey), true
	}
	var has string
	if json.Unmarshal(m["result"], &result) != nil || json.Unmarshal(result["_meta"], &meta) != nil || json.Unmarshal(meta[MetaKey], &has) != nil || has != key {
		return nil, false
	}
	if delete(meta, MetaKey); len(meta) > 0 {
		result["_meta"] = plain(meta)
	} else {
		delete(result, "_meta")
	}
	m["result"] = plain(result)
	return append(plain(m), '\n'), true
}

// plain is m as JSON, with each character as it came.
func plain(m map[string]json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(m)
	return bytes.TrimRight(b.Bytes(), "\n")
}
