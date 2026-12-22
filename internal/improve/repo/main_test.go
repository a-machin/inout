package repo

import (
	"testing"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// TestMain splits a whole run: these tests start git a great many times, and
// mostly wait for it.
func TestMain(m *testing.M) {
	run := testprocs.Guard()
	run.Exit(run.Tests(m, 3))
}
