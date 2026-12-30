package proc

import "golang.org/x/sys/unix"

// Boot is an id of this run of the computer, another after each restart, "" when
// that can't be read.
func Boot() string {
	id, _ := unix.Sysctl("kern.bootsessionuuid")
	return id
}
