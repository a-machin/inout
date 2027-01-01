package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/version"
)

// snapshotWait is the most time a snapshot gives the server.
const snapshotWait = 5 * time.Second

// asWindow connects to the throwaway's server as a window does (hello, then
// the welcome). It dials the socket itself rather than through client.Connect,
// which would start a server when none answers, or swap one from another build.
func asWindow() (net.Conn, error) {
	nc, err := net.DialTimeout("unix", paths.Socket(), time.Second)
	if err != nil {
		return nil, fmt.Errorf("no throwaway InOut answers on %s: %w", paths.Socket(), err)
	}
	nc.SetDeadline(time.Now().Add(snapshotWait))
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, Build: version.Version}); err != nil {
		nc.Close()
		return nil, err
	}
	return nc, nil
}

// until is the first message from nc of type want.
func until(nc net.Conn, want string) (protocol.Message, error) {
	dec := protocol.NewDecoder(nc)
	for {
		m, err := dec.Next()
		if err != nil {
			return protocol.Message{}, fmt.Errorf("waiting for the server's %s: %w", want, err)
		}
		switch m.Type {
		case protocol.TypeError:
			return protocol.Message{}, errors.New("the server refused: " + m.Text)
		case want:
			return m, nil
		}
	}
}

// snapshot is the first tabs message a window gets.
func snapshot() (protocol.Message, error) {
	nc, err := asWindow()
	if err != nil {
		return protocol.Message{}, err
	}
	defer nc.Close()
	return until(nc, protocol.TypeTabs)
}

// setForProject changes one of a project's own settings, as its page in
// Settings does.
func setForProject(project, name, text string) error {
	nc, err := asWindow()
	if err != nil {
		return err
	}
	defer nc.Close()
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeProjectSet, ID: "1", Project: project, Name: name, Text: text}); err != nil {
		return err
	}
	_, err = until(nc, protocol.TypeProjectSet)
	return err
}

// dumpTab is one tab as dump prints it: the facts this work added, and
// enough to tell the tab apart and see its state.
type dumpTab struct {
	ID        string                  `json:"id"`
	Name      string                  `json:"name"`
	ProjectID string                  `json:"projectId,omitempty"`
	Role      string                  `json:"role,omitempty"`
	Key       string                  `json:"key,omitempty"`
	Title     string                  `json:"title,omitempty"`
	State     string                  `json:"state,omitempty"`
	Since     int64                   `json:"since,omitempty"`
	NeedsYou  string                  `json:"needsYou,omitempty"`
	Look      string                  `json:"look,omitempty"`
	Tool      string                  `json:"tool,omitempty"`
	Branch    string                  `json:"branch,omitempty"`
	Context   int                     `json:"contextPercent,omitempty"`
	Created   int64                   `json:"created,omitempty"`
	Record    *protocol.SessionRecord `json:"record,omitempty"`
}

// dumped is what dump prints.
type dumped struct {
	Tabs     []dumpTab              `json:"tabs"`
	Projects []protocol.ProjectInfo `json:"projects"`
}

// dumpOf is m cut down to what dump prints: the tabs in the bar, and every
// project as it came.
func dumpOf(m protocol.Message) dumped {
	d := dumped{Tabs: []dumpTab{}, Projects: m.Projects}
	if d.Projects == nil {
		d.Projects = []protocol.ProjectInfo{}
	}
	for _, t := range m.Tabs {
		if t.FloatOf != "" || t.PanelOf != "" {
			continue
		}
		dt := dumpTab{ID: t.ID, Name: t.Name, ProjectID: t.ProjectID, Role: t.Role, Key: t.Key, Title: t.Title,
			State: t.State, Since: t.Since, NeedsYou: t.NeedsYou, Look: t.Look, Tool: t.Tool, Branch: t.Branch,
			Created: t.Created, Record: t.Record}
		if t.ContextWindow > 0 {
			dt.Context = t.ContextUsed * 100 / t.ContextWindow
		}
		d.Tabs = append(d.Tabs, dt)
	}
	return d
}

// dump prints the throwaway's facts as indented JSON.
func dump(w io.Writer) error {
	m, err := snapshot()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(dumpOf(m))
}
