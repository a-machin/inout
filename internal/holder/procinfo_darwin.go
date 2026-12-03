package holder

import (
	"bytes"
	"errors"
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
