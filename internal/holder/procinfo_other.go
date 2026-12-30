//go:build !darwin

package holder

import (
	"os"
	"strconv"
	"syscall"
)

// processCwd is pid's current folder, from /proc where there is one.
func processCwd(pid int) (string, error) {
	return os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
}

// RealPath is the path the kernel has for the folder that dir leads to, with no
// link in it. It looks dir up once.
func RealPath(dir string) (string, error) {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd())))
}
