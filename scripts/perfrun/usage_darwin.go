package main

import (
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// rusageInfo is the kernel's rusage_info_v1 (sys/resource.h). Times are in
// ticks of hw.tbfrequency.
type rusageInfo struct {
	UUID                                [16]byte
	User, System                        uint64
	IdleWakeups, InterruptWakeups       uint64
	PageIns, Wired, Resident, Footprint uint64
	Started, Exited                     uint64
	ChildUser, ChildSystem              uint64
	_                                   [4]uint64
}

var ticksASecond = sync.OnceValue(func() uint64 {
	if f, err := unix.SysctlUint64("hw.tbfrequency"); err == nil && f > 0 {
		return f
	}
	return uint64(time.Second)
})

// usage asks the kernel for what proc_pid_rusage gives.
func usage(pid int) (used, bool) {
	const sysProcInfo, callPidRusage, rusageInfoV1 = 336, 9, 1
	var r rusageInfo
	if _, _, e := syscall.Syscall6(sysProcInfo, callPidRusage, uintptr(pid), rusageInfoV1, 0, uintptr(unsafe.Pointer(&r)), 0); e != 0 {
		return used{}, false
	}
	took := func(ticks uint64) time.Duration {
		return time.Duration(float64(ticks) / float64(ticksASecond()) * float64(time.Second))
	}
	return used{cpu: took(r.User + r.System), kids: took(r.ChildUser + r.ChildSystem), kb: int(r.Footprint / 1024)}, true
}
