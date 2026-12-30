package holder

import (
	"bytes"
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// The kernel's proc_info call, as libproc's proc_pidinfo makes it, asking
// for PROC_PIDVNODEPATHINFO: struct proc_vnodepathinfo, whose first member
// is the current folder's vnode_info_path (a 152-byte vnode_info, then a
// MAXPATHLEN path).
const (
	sysProcInfo           = 336
	procInfoCallPIDInfo   = 2
	procPIDVnodePathInfo  = 9
	vnodeInfoSize         = 152
	maxPathLen            = 1024
	procVnodePathInfoSize = 2 * (vnodeInfoSize + maxPathLen)
)

// processCwd is pid's current folder, asked of the kernel directly.
func processCwd(pid int) (string, error) {
	var buf [procVnodePathInfoSize]byte
	n, _, errno := syscall.Syscall6(sysProcInfo, procInfoCallPIDInfo, uintptr(pid), procPIDVnodePathInfo, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if errno != 0 {
		return "", errno
	}
	if n != uintptr(len(buf)) {
		return "", errors.New("proc_info returned a short answer")
	}
	path := buf[vnodeInfoSize : vnodeInfoSize+maxPathLen]
	if i := bytes.IndexByte(path, 0); i >= 0 {
		path = path[:i]
	}
	if len(path) == 0 {
		return "", errors.New("proc_info returned no folder")
	}
	return string(path), nil
}

// RealPath is the path the kernel has for the folder that dir leads to: with
// no link in it, and each letter as it is on the disk. It looks dir up once.
func RealPath(dir string) (string, error) {
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", &os.PathError{Op: "open", Path: dir, Err: err}
	}
	defer syscall.Close(fd)
	var buf [maxPathLen]byte
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETPATH, uintptr(unsafe.Pointer(&buf[0]))); errno != 0 {
		return "", &os.PathError{Op: "look up", Path: dir, Err: errno}
	}
	path, _, _ := bytes.Cut(buf[:], []byte{0})
	return string(path), nil
}
