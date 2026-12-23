package vt

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

// InOut patch, see PATCHES.md.
//
// The parser keeps what a string sequence (OSC, DCS, SOS, PM, APC) holds in a
// buffer of a fixed size, and drops what doesn't fit. Upstream makes that 4 MB
// for every emulator. Here it starts small, grows as a string fills it, still
// to 4 MB and no further, and is let go once a long string is over.

const (
	firstStrRoom = 1 << 10  // what a new parser has room for
	keptStrRoom  = 64 << 10 // the most it keeps between sequences
	maxStrRoom   = 4 << 20
)

// newParser gives e a parser with little room for strings. It's only for
// between sequences: the parser before it takes what it was reading with it.
func (e *Emulator) newParser() {
	e.parser = ansi.NewParser()
	e.parser.SetParamsSize(parser.MaxParamsSize)
	e.setStrRoom(firstStrRoom)
	e.parser.SetHandler(ansi.Handler{
		Print:     e.handlePrint,
		Execute:   e.handleControl,
		HandleCsi: e.handleCsi,
		HandleEsc: e.handleEsc,
		// InOut patch: restoreNines, see strutf8.go.
		HandleDcs: func(cmd ansi.Cmd, params ansi.Params, data []byte) {
			e.restoreNines(data)
			e.handleDcs(cmd, params, data)
		},
		HandleOsc: func(cmd int, data []byte) {
			e.restoreNines(data)
			e.handleOsc(cmd, data)
		},
		HandleApc: e.handleApc,
		HandlePm:  e.handlePm,
		HandleSos: e.handleSos,
	})
}

func (e *Emulator) setStrRoom(n int) {
	e.parser.SetDataSize(n)
	e.strRoom = n
}

// growStrRoom makes room for the next byte of the string being read, if
// there's none left and it may have more. The parser must be in a string.
func (e *Emulator) growStrRoom() {
	held := e.parser.Data()
	if len(held) < e.strRoom || e.strRoom >= maxStrRoom {
		return
	}
	e.setStrRoom(min(2*e.strRoom, maxStrRoom))
	copy(e.parser.Data(), held) // it keeps its length, not what it held
}

// dropStrRoom lets go of what a long string took, once it's over. A new
// parser, as one can't be told it holds nothing.
func (e *Emulator) dropStrRoom() {
	if e.strRoom > keptStrRoom && e.parser.State() == parser.GroundState {
		e.newParser()
	}
}

func inString(s parser.State) bool {
	switch s {
	case parser.OscStringState, parser.DcsStringState, parser.SosStringState, parser.PmStringState, parser.ApcStringState:
		return true
	}
	return false
}
