package decisions

import (
	"net"
	"os"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
)

// TestMain keeps the tests away from the store of the InOut they are run in: a
// throwaway InOut's tab sets INOUT_DECISIONS_DIR, and store.Root would use it.
// A test that wants it sets it itself.
func TestMain(m *testing.M) {
	os.Unsetenv("INOUT_DECISIONS_DIR")
	fromInOut = func(net.Conn, deliver.Host) bool { return true } // the tests are the panes
	os.Exit(m.Run())
}
