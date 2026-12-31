package server

// This file is what the log of slow moments needs in the server: names that
// are safe to write in it, and a connection that counts what goes out.

import (
	"net"

	"github.com/AaronMachin/inout/internal/protocol"
)

// timedInput is what the log calls the inputs worth timing, by what they
// are to input. The rest wait on purpose, as text typed for a Claude does.
var timedInput = map[string]string{
	"a key": "key", "a paste": "paste", "a wheel notch": "wheel", "a mouse event": "mouse",
	"the pointer": "pointer", "a resize": "resize", "a history request": "history", "a step back in time": "rewind",
}

// fromWindows are the types of message a window sends. The log has any other
// as "other": a type nobody knows could say anything.
var fromWindows = map[string]bool{}

func init() {
	for _, t := range []string{
		protocol.TypeGoodMoment,
		protocol.TypeHello, protocol.TypeShow, protocol.TypeKey, protocol.TypePaste, protocol.TypeWheel, protocol.TypeMouse,
		protocol.TypeHistory, protocol.TypeRewind, protocol.TypeNew, protocol.TypeClose, protocol.TypeRename, protocol.TypeMove, protocol.TypeRestart,
		protocol.TypeShutdown, protocol.TypeReload, protocol.TypeReloadAll, protocol.TypePick, protocol.TypePopupAnswer,
		protocol.TypeCommand, protocol.TypePanel, protocol.TypeDock, protocol.TypeNotifications, protocol.TypePin, protocol.TypeUnpin,
		protocol.TypeClearAgentNotes, protocol.TypeRecord, protocol.TypeToCopy, protocol.TypePoints, protocol.TypePointsDismiss, protocol.TypeStuckDismiss, protocol.TypeWhenStuck, protocol.TypeDecides, protocol.TypeImprove, protocol.TypeActive, protocol.TypeReopen, protocol.TypeOpenWhere,
		protocol.TypeFind, protocol.TypeFinished, protocol.TypeClosedTabs, protocol.TypeSettingsChanged, protocol.TypeProject, protocol.TypeNext,
		protocol.TypePrevious, protocol.TypeGoToNumber, protocol.TypeMoveTab, protocol.TypeNewProject, protocol.TypeArchiveProject,
		protocol.TypeRestoreProject, protocol.TypeRepoHome, protocol.TypeRenameProject, protocol.TypeHarness, protocol.TypeForum,
		protocol.TypeForumAt, protocol.TypeForumSeen, protocol.TypeForumAll, protocol.TypeAway, protocol.TypeBoard, protocol.TypeNotes, protocol.TypeSpaceTab,
		protocol.TypeSpace, protocol.TypeSpaceHide, protocol.TypeUncover, protocol.TypeEscUnused, protocol.TypeEscUsed,
		protocol.TypeListRows, protocol.TypeListClose, protocol.TypeListChosen, protocol.TypeListOpened, protocol.TypeInputAnswer,
		protocol.TypeSide, protocol.TypeSideClose, protocol.TypeSplits, protocol.TypeShell, protocol.TypeAgents, protocol.TypeThemeSide, protocol.TypeProjectSet, protocol.TypeAct, protocol.TypeCarryOn, protocol.TypeEndWaits, protocol.TypeFocusMode,
		protocol.TypeClosing, protocol.TypeLooseEnds, protocol.TypeTour, protocol.TypeClosingHold, protocol.TypeFinishUp, protocol.TypeFinishLook, protocol.TypeFinishUndo, protocol.TypeGoes, protocol.TypeCommands, protocol.TypeCarryAt, protocol.TypeStopPrograms, protocol.TypeDevServer,
	} {
		fromWindows[t] = true
	}
}

// typeName is t for the log.
func typeName(t string) string {
	if fromWindows[t] {
		return t
	}
	return "other"
}

// countedConn counts the bytes written to it. Only the writer, and an answer
// written before there is one, uses n.
type countedConn struct {
	net.Conn
	n int
}

func (c *countedConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.n += n
	return n, err
}
