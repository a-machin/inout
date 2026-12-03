//go:build !darwin

package holder

import (
	"os"
	"strconv"
)

// processCwd is pid's current folder, from /proc where there is one.
func processCwd(pid int) (string, error) {
	return os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
}
