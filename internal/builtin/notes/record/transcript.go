package record

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// TailBytes is how much of the end of a transcript is read first. Most turns sit
	// in the last few MB; the whole file is only read when the prompt isn't in there.
	TailBytes = 4 << 20
	// MaxTurn is what the turn given to Claude is cut to, keeping the prompt and the
	// end (where the outcome is).
	MaxTurn = 20000
	// MaxPrompt is what the prompt is cut to.
	MaxPrompt = 2000
)

// ReadTurn is the latest turn in the Claude Code transcript at path, as text for the
// small Claude: the branch, A's prompt, Claude's replies and the tools it ran with
// short results, redacted. ok is false when there's no prompt in the transcript.
func ReadTurn(transcript string) (turn string, ok bool, err error) {
	data, partial, err := readTail(transcript, TailBytes)
	if err != nil {
		return "", false, err
	}
	if turn, ok = turnFrom(data); ok || !partial {
		return turn, ok, nil
	}
	data, _, err = readTail(transcript, 0)
	if err != nil {
		return "", false, err
	}
	turn, ok = turnFrom(data)
	return turn, ok, nil
}

// readTail reads the last limit bytes of the file at path (all of it for 0), without
// the first line when that was cut part-way. partial says whether the file was cut.
func readTail(path string, limit int64) (data []byte, partial bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	from := int64(0)
	if limit > 0 && info.Size() > limit {
		from = info.Size() - limit
	}
	data, err = io.ReadAll(io.NewSectionReader(f, from, info.Size()-from))
	if err != nil {
		return nil, false, err
	}
	if from > 0 {
		// The first line was cut part-way.
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	return data, from > 0, nil
}

// An entry or block of the transcript, decoded loosely: anything in it can be some
// other type in a transcript we don't expect.
type object = map[string]any

func str(v any) string {
	s, _ := v.(string)
	return s
}

// truthy is Lua's truth: anything but missing, null and false.
func truthy(v any) bool { return v != nil && v != false }

// luaString is Lua's tostring for a value that should be a string.
func luaString(v any) string {
	switch v := v.(type) {
	case nil:
		return "nil"
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

var (
	interrupted      = regexp.MustCompile(`^[\t\n\v\f\r ]*\[Request interrupted`)
	taskNotification = regexp.MustCompile(`^[\t\n\v\f\r ]*<task-notification>`)
)

// promptText is the text of a user entry A typed, or false for anything else: tool
// results, skill text and other entries Claude Code adds (isMeta), background tasks
// and other sessions reporting back, and interruptions.
func promptText(entry object) (string, bool) {
	message, isObject := entry["message"].(object)
	if str(entry["type"]) != "user" || truthy(entry["isMeta"]) || truthy(entry["isSidechain"]) || !isObject {
		return "", false
	}
	if origin, ok := entry["origin"].(object); ok {
		if kind := str(origin["kind"]); kind == "peer" || kind == "task-notification" {
			return "", false
		}
	}
	var text string
	switch content := message["content"].(type) {
	case string:
		text = content
	case []any:
		var parts []string
		for _, b := range content {
			block, ok := b.(object)
			if !ok || block["type"] == "tool_result" {
				return "", false
			}
			if t, ok := block["text"].(string); ok && block["type"] == "text" {
				parts = append(parts, t)
			}
		}
		text = strings.Join(parts, "\n")
	default:
		return "", false
	}
	if interrupted.MatchString(text) || taskNotification.MatchString(text) {
		return "", false
	}
	return text, true
}

// What Claude did to a file, by the tool it used.
var edits = map[string]string{"Edit": "Edited", "MultiEdit": "Edited", "Write": "Wrote", "NotebookEdit": "Edited"}

// Looking around is routine; only a failure is worth passing on.
var quiet = map[string]bool{"Read": true, "Grep": true, "Glob": true, "LS": true, "TodoWrite": true, "ToolSearch": true}

// runeStart moves i forward to the start of a character, so a cut never leaves half
// of one (the floatterm cut bytes).
func runeStart(s string, i int) int {
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
}

// runeEnd moves i back to the start of a character.
func runeEnd(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// cut is text redacted and cut to limit bytes. Redacted before cutting, so a secret
// cut part-way can't slip through as a piece.
func cut(text string, limit int) string {
	text = Redact(text)
	if len(text) <= limit {
		return text
	}
	return text[:runeEnd(text, limit)] + " …"
}

// tail is the last limit bytes of text, redacted: where a command's outcome usually
// is.
func tail(text string, limit int) string {
	text = trim(Redact(text))
	if len(text) <= limit {
		return text
	}
	return "… " + text[runeStart(text, len(text)-limit):]
}

func resultText(content any) string {
	switch content := content.(type) {
	case string:
		return content
	case []any:
		var parts []string
		for _, b := range content {
			if block, ok := b.(object); ok && block["type"] == "text" {
				if t, ok := block["text"].(string); ok {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// encode is a tool's input as JSON, for its line.
func encode(input any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(input); err != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// describe is the turn's lines from the entries after its prompt.
func describe(entries []object) []string {
	var lines []string
	tools := map[string]string{}
	for _, entry := range entries {
		message, _ := entry["message"].(object)
		content, ok := message["content"].([]any)
		if truthy(entry["isSidechain"]) || !ok {
			continue
		}
		kind := str(entry["type"])
		for _, b := range content {
			block, ok := b.(object)
			if !ok {
				continue
			}
			text := str(block["text"])
			switch {
			case kind == "assistant" && block["type"] == "text" && trim(text) != "":
				lines = append(lines, "Claude: "+trim(Redact(text)))
			case kind == "assistant" && block["type"] == "tool_use":
				input, ok := block["input"].(object)
				if !ok {
					input = object{}
				}
				name, named := block["name"].(string)
				if named {
					tools[str(block["id"])] = name
				}
				switch {
				case name == "Bash":
					command := ""
					if input["command"] != nil {
						command = luaString(input["command"])
					}
					lines = append(lines, "$ "+cut(command, 400))
				case edits[name] != "":
					path := input["file_path"]
					if path == nil {
						path = input["notebook_path"]
					}
					if path == nil {
						path = "?"
					}
					lines = append(lines, edits[name]+" "+luaString(path))
				case !quiet[name]:
					lines = append(lines, "Tool "+luaString(block["name"])+": "+cut(encode(input), 200))
				}
			case kind == "user" && block["type"] == "tool_result":
				name, known := tools[str(block["tool_use_id"])]
				failed := block["is_error"] == true
				text := resultText(block["content"])
				switch {
				case name == "Bash" && failed:
					lines = append(lines, "  -> failed: "+tail(text, 400))
				case name == "Bash":
					lines = append(lines, "  -> ok: "+tail(text, 200))
				case failed:
					if !known {
						name = "tool"
					}
					lines = append(lines, "  -> "+name+" failed: "+tail(text, 200))
				case known && edits[name] == "" && !quiet[name]:
					lines = append(lines, "  -> "+cut(trim(text), 200))
				}
			}
		}
	}
	return lines
}

// turnFrom is the latest turn in transcript data (JSONL), or false when no prompt is
// in it. It walks back from the end, only decoding the lines that could be part of a
// turn; a line that doesn't decode (a half-written last one) is passed over.
func turnFrom(data []byte) (string, bool) {
	raw := bytes.Split(data, []byte("\n"))
	var entries []object
	var prompt, branch string
	found := false
	for i := len(raw) - 1; i >= 0; i-- {
		line := raw[i]
		if !bytes.Contains(line, []byte(`"type":"user"`)) && !bytes.Contains(line, []byte(`"type":"assistant"`)) {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.UseNumber()
		var entry object
		if dec.Decode(&entry) != nil || entry == nil || dec.Decode(new(any)) != io.EOF {
			continue
		}
		// The branch as the turn ended, as Claude may have switched during it.
		if branch == "" {
			branch = str(entry["gitBranch"])
		}
		if prompt, found = promptText(entry); found {
			break
		}
		entries = append(entries, entry)
	}
	if !found {
		return "", false
	}
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}

	head := "User: " + cut(trim(prompt), MaxPrompt)
	if branch != "" {
		head = "Branch: " + branch + "\n" + head
	}
	body := strings.Join(describe(entries), "\n")
	if len(head)+len(body) > MaxTurn {
		keep := MaxTurn - len(head)
		body = "(earlier part of the turn left out)\n…" + body[runeStart(body, len(body)-keep):]
	}
	return head + "\n" + body, true
}
