package threshold

import (
	"os"
	"testing"
)

// TestMain keeps the tests away from the store of the InOut they are run in: a
// throwaway InOut's tab sets INOUT_DECISIONS_DIR, and store.Root would use it.
// A test that wants it sets it itself.
func TestMain(m *testing.M) {
	os.Unsetenv("INOUT_DECISIONS_DIR")
	os.Exit(m.Run())
}
