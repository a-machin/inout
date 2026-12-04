package notes

import (
	"encoding/json"
	"io"
	"log"
	"sync"
)

// apiLevel is the plugin API level the built-in speaks.
const apiLevel = 1

// subscriptions are the events the built-in asks for in initialize.
var subscriptions = []string{}

// options are the built-in's settings, from plugins.notes in settings.json.
// Claude is the claude program the small Claude runs (tests point it at a
// fake one); it has no row on the settings page.
type options struct {
	Record   bool
	Model    string
	AskHours int
	Claude   string
}

func defaultOptions() options {
	return options{Record: true, Model: "haiku", AskHours: 4, Claude: "claude"}
}

// plugin is the built-in's main process, `inout builtin notes`.
type plugin struct {
	c   *client
	log *log.Logger

	mu      sync.Mutex
	opts    options
	optsSet bool
}

// Main is `inout builtin notes`: it speaks the plugin API over stdin and
// stdout, and logs to stderr, which is its log in InOut.
func Main(stdin io.Reader, stdout, stderr io.Writer) int {
	p := &plugin{log: log.New(stderr, "", 0)}
	p.c = newClient(stdout, p.handle, p.answer)
	if err := p.c.read(stdin); err != nil {
		p.log.Printf("reading from InOut: %v", err)
		return 1
	}
	return 0
}

// answer answers a request of InOut's. It runs on the reading loop, so it
// never calls InOut.
func (p *plugin) answer(method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var in struct {
			Settings json.RawMessage `json:"settings"`
		}
		json.Unmarshal(params, &in)
		p.setOptions(in.Settings)
		return map[string]any{"api": apiLevel, "subscribe": subscriptions}, nil
	case "shutdown":
		return nil, nil
	}
	return nil, errNoMethod(method)
}

// handle takes one notification from InOut, one at a time in the order
// they came.
func (p *plugin) handle(method string, params json.RawMessage) {
	switch method {
	case "settings/changed":
		var in struct {
			Settings json.RawMessage `json:"settings"`
		}
		json.Unmarshal(params, &in)
		p.setOptions(in.Settings)
	case "command/run":
		var in struct {
			Command string `json:"command"`
			Tab     string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		p.command(in.Command, in.Tab)
	}
}

// command runs one of the manifest's commands. notes.open, notes.record,
// notes.picker and notes.asks never come here: the window opens their
// space tab or list itself.
func (p *plugin) command(id, tab string) {
	switch id {
	default:
		// notes.line, notes.selection, notes.refresh, notes.ask and
		// notes.keep come with the parts they belong to.
	}
}

// setOptions reads the settings InOut gave: a setting left out is its
// default, and so is one of the wrong type, without losing the rest.
func (p *plugin) setOptions(raw json.RawMessage) {
	o := defaultOptions()
	var in map[string]json.RawMessage
	json.Unmarshal(raw, &in)
	setIf(in["record"], &o.Record)
	setIf(in["model"], &o.Model)
	setIf(in["askHours"], &o.AskHours)
	setIf(in["claude"], &o.Claude)
	p.mu.Lock()
	p.opts, p.optsSet = o, true
	p.mu.Unlock()
}

// setIf decodes raw into v, leaving v as it was if raw is missing or
// doesn't fit.
func setIf[T any](raw json.RawMessage, v *T) {
	var x T
	if len(raw) > 0 && json.Unmarshal(raw, &x) == nil {
		*v = x
	}
}

// options are the settings now, their defaults before initialize.
func (p *plugin) options() options {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.optsSet {
		return defaultOptions()
	}
	return p.opts
}
