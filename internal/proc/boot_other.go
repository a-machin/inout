//go:build !darwin

package proc

import (
	"os"
	"strings"
)

// Boot is an id of this run of the computer, another after each restart, "" when
// that can't be read.
func Boot() string {
	id, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(id))
}
