package record

import (
	"testing"

	"github.com/AaronMachin/inout/internal/testprocs"
)

func TestMain(m *testing.M) {
	run := testprocs.Guard()
	run.Exit(m.Run())
}
