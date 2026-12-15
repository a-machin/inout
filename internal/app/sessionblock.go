package app

// This file is the Session block, column 2 under the list: what the open
// session is and what it's doing. 1E fills it.

// sessionBlock is the Session block.
type sessionBlock struct{ emptyBlock }

func newSessionBlock() *sessionBlock { return &sessionBlock{} }

func (*sessionBlock) Title(m *Model) (left, right string) { return "SESSION", "" }

// Rows is nine rows inside the border, for 1E's details of the session.
func (*sessionBlock) Rows(m *Model, w, avail int) int { return 11 }
