package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"net"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// retryWait is how long a pane waits before trying serve's socket again.
const retryWait = time.Second

// gotoWait is how long the pane waits for InOut to answer goto.
const gotoWait = 3 * time.Second

// paneConfig is what the pane needs from its environment.
type paneConfig struct {
	Socket string            // INOUT_SOCKET, where goto goes
	Tab    string            // INOUT_TAB_ID, the caller of goto
	Colour map[string]string // INOUT_COLOUR_*, keyed by the name after that prefix, in lower case
}

func paneConfigFrom(getenv func(string) string) paneConfig {
	c := paneConfig{Socket: getenv("INOUT_SOCKET"), Tab: getenv("INOUT_TAB_ID"), Colour: map[string]string{}}
	for _, name := range []string{"text", "muted", "accent", "selected", "highlight", "border", "done"} {
		c.Colour[name] = getenv("INOUT_COLOUR_" + strings.ToUpper(name))
	}
	return c
}

// waitingMsg says serve couldn't be reached.
type waitingMsg struct{}

// gotoDone is the end of a goto call.
type gotoDone struct{ Err error }

// paneModel is the panel's Bubble Tea model: the list of Claude tabs.
type paneModel struct {
	cfg     paneConfig
	tabs    []paneTab
	focused string
	cursor  int
	waiting bool
	status  string
	width   int
	height  int
	seen    bool
}

func newPane(cfg paneConfig) paneModel {
	return paneModel{cfg: cfg, waiting: true, width: 40, height: 20}
}

func (m paneModel) Init() tea.Cmd { return nil }

func (m paneModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case waitingMsg:
		m.waiting = true
	case snapshotMsg:
		var onID string
		if m.cursor < len(m.tabs) {
			onID = m.tabs[m.cursor].ID
		}
		m.tabs, m.focused, m.waiting = msg.Tabs, msg.Focused, false
		switch {
		case !m.seen:
			// The first list puts the cursor on the tab A is on.
			m.cursor = 0
			for i, t := range m.tabs {
				if t.ID == m.focused {
					m.cursor = i
				}
			}
			m.seen = true
		default:
			for i, t := range m.tabs {
				if t.ID == onID {
					m.cursor = i
				}
			}
		}
		m.cursor = max(0, min(m.cursor, len(m.tabs)-1))
	case gotoDone:
		m.status = ""
		if msg.Err != nil {
			m.status = msg.Err.Error()
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "j", "down":
			m.cursor = max(min(m.cursor+1, len(m.tabs)-1), 0)
		case "k", "up":
			m.cursor = max(m.cursor-1, 0)
		case "enter":
			if m.cursor < len(m.tabs) {
				return m, gotoTab(m.cfg, m.tabs[m.cursor].ID)
			}
		}
	}
	return m, nil
}

func (m paneModel) colour(name string) color.Color {
	if c := m.cfg.Colour[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}

func (m paneModel) View() tea.View {
	muted := lipgloss.NewStyle().Foreground(m.colour("muted"))
	var lines []string
	switch {
	case m.waiting:
		lines = append(lines, muted.Render("Waiting for tally"))
	case len(m.tabs) == 0:
		lines = append(lines, muted.Render("No Claude tabs"))
	}
	for i, t := range m.tabs {
		base := lipgloss.NewStyle().Foreground(m.colour("text"))
		if i == m.cursor {
			base = base.Background(m.colour("selected"))
		}
		markStyle := base
		mark := " "
		if t.ID == m.focused {
			mark = "●"
			markStyle = base.Foreground(m.colour("accent"))
		}
		count := fmt.Sprintf("%d", t.Count)
		room := max(m.width-4-lipgloss.Width(count), 1)
		name := lipgloss.NewStyle().MaxWidth(room).Render(numbered(t.Number, t.Name))
		gap := strings.Repeat(" ", max(room-lipgloss.Width(name), 0))
		// Each piece is styled on its own, so the selected background runs
		// the whole row.
		row := base.Render(" ") + markStyle.Render(mark) + base.Render(" "+name+gap+" "+count)
		lines = append(lines, row)
	}
	if m.status != "" {
		lines = append(lines, "", muted.Render(lipgloss.NewStyle().MaxWidth(m.width).Render(m.status)))
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

// gotoTab asks InOut to take the window to tab id, as `inout goto` does: one
// call on the socket, one line back.
func gotoTab(cfg paneConfig, id string) tea.Cmd {
	return func() tea.Msg { return gotoDone{Err: sendGoto(cfg, id)} }
}

func sendGoto(cfg paneConfig, id string) error {
	if cfg.Socket == "" || cfg.Tab == "" {
		return errors.New("not running in an InOut tab, so there's no window to switch")
	}
	c, err := net.DialTimeout("unix", cfg.Socket, gotoWait)
	if err != nil {
		return errors.New("InOut didn't answer")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(gotoWait))
	call := map[string]any{"type": "call", "op": "goto", "caller": cfg.Tab, "args": map[string]string{"id": id}}
	b, _ := json.Marshal(call)
	if _, err := c.Write(append(b, '\n')); err != nil {
		return errors.New("InOut didn't answer")
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return errors.New("InOut didn't answer")
	}
	var reply struct {
		Type, Error string
	}
	if json.Unmarshal(line, &reply) != nil || reply.Type != "reply" {
		return errors.New("InOut gave an answer this didn't understand")
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	return nil
}

// runPane is `tally pane`.
func runPane(getenv func(string) string) error {
	cfg := paneConfigFrom(getenv)
	p := newProgram(newPane(cfg))
	sock := filepath.Join(getenv("INOUT_PLUGIN_DATA"), panelSocket)
	go keepConnected(sock, p.Send)
	_, err := p.Run()
	return err
}

// keepConnected reads snapshots from serve's socket and passes them to send,
// trying again every second while there's nothing to reach.
func keepConnected(sock string, send func(tea.Msg)) {
	for {
		c, err := net.Dial("unix", sock)
		if err == nil {
			sc := bufio.NewScanner(c)
			sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
			for sc.Scan() {
				var s snapshotMsg
				if json.Unmarshal(sc.Bytes(), &s) == nil {
					send(s)
				}
			}
			c.Close()
		}
		send(waitingMsg{})
		time.Sleep(retryWait)
	}
}

// numbered is a tab's name after its number, which InOut gives as 0 for one it
// shows no number for, such as a harness.
func numbered(number int, name string) string {
	if number == 0 {
		return name
	}
	return fmt.Sprintf("%d %s", number, name)
}
