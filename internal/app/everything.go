package app

// This file is the Everything block, at the top of column 1: picking it
// shows every project's sessions in column 2. 1C fills it.

// everythingBlock is the Everything block.
type everythingBlock struct{ emptyBlock }

func newEverythingBlock() *everythingBlock { return &everythingBlock{} }

func (*everythingBlock) Title(m *Model) (left, right string) {
	return "EVERYTHING", "^⇧g what needs you"
}

// Rows is two rows inside the border: the block is a summary, not a list.
func (*everythingBlock) Rows(m *Model, w, avail int) int { return 4 }
