package server

import (
	"log"

	"github.com/AaronMachin/inout/internal/linkscan"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/term"
)

// toCopy answers the copy menu with what a window can't see of tab m.Tab: the
// last thing its Claude said, whole, and the last link in what it has printed.
func (c *client) toCopy(m protocol.Message) {
	reply := protocol.Message{Type: protocol.TypeToCopy, ID: m.ID, Tab: m.Tab}
	if t := c.srv.tabs.Get(m.Tab); t != nil {
		if t.Term != nil {
			reply.Link = lastLink(t.Term)
		}
		if said := t.Record.Claude; said != nil && said.Transcript != "" {
			text, _, err := lastReply(readers.Claude(c.srv.tabs.homeOfClaude()), said.Transcript)
			if err != nil && there(said.Transcript) {
				log.Printf("server: can't read the last answer to copy it: %v", err)
			}
			reply.Text = text
		}
	}
	c.send(reply)
}

// lastLink is the last web address in tm, "" with none. A file isn't one: most
// of those are only names in passing.
func lastLink(tm *term.Term) string {
	links := tabLinks(tm)
	for i := len(links) - 1; i >= 0; i-- {
		if links[i].Kind != string(linkscan.File) {
			return links[i].Text
		}
	}
	return ""
}
