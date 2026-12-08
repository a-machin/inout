package notes

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// notYet is the strip's line when a follow-up comes while Claude is still
// answering.
const notYet = "Claude hasn't finished answering this Ask yet"

// askSocket is the follow-ups' socket in the data folder, which the Claude
// tab's answer card sends to.
const askSocket = "ask.sock"

// listenAsks takes follow-ups from the answer card on <data>/ask.sock, each
// connection one JSON line {"tab","text"} in and one line out: {} once it's
// typed, {"error": "…"} when it's refused. It stops when the built-in ends.
func (p *plugin) listenAsks(data string) {
	if data == "" {
		return
	}
	path := filepath.Join(data, askSocket)
	os.Remove(path) // one left by a run that ended without cleaning up
	ln, err := net.Listen("unix", path)
	if err != nil {
		p.log.Printf("taking follow-ups: %v", err)
		return
	}
	// Only A can type into Asks, whatever the umask.
	if err := os.Chmod(path, 0o600); err != nil {
		p.log.Printf("taking follow-ups: %v", err)
		ln.Close()
		return
	}
	go func() {
		<-p.ctx.Done()
		ln.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go p.serveFollowUp(conn)
		}
	}()
}

// maxFollowUp is the longest line the socket reads.
const maxFollowUp = 64 << 10

func (p *plugin) serveFollowUp(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(callWait + time.Second))
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 4096), maxFollowUp)
	if !sc.Scan() {
		return
	}
	var in struct {
		Tab  string `json:"tab"`
		Text string `json:"text"`
	}
	reply := map[string]string{}
	if err := json.Unmarshal(sc.Bytes(), &in); err != nil {
		reply["error"] = "Couldn't read the follow-up"
	} else if err := p.followUp(in.Tab, in.Text); err != nil {
		reply["error"] = err.Error()
	}
	b, _ := json.Marshal(reply)
	conn.Write(append(b, '\n'))
}

// followUp asks A, in the Ask's tab, whether to type text into the Ask in
// tab id as their next question, once its Claude has finished answering.
func (p *plugin) followUp(id, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("Nothing to ask")
	}
	if _, ok := p.askOf(id); !ok {
		return errors.New("This Ask has closed")
	}
	t, ok := p.tab(id)
	if !ok {
		return errors.New("This Ask has closed")
	}
	if t.State != "done" {
		p.say(id, notYet)
		return errors.New(notYet)
	}
	if err := p.c.call("tab/send", map[string]any{"tab": id, "text": text, "enter": true, "as": "Asks"}, nil); err != nil {
		p.log.Printf("asking a follow-up in tab %s: %v", id, err)
		return errors.New("Couldn't type into the Ask")
	}
	return nil
}
