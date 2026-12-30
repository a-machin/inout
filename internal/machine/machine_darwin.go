package machine

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Read is the computer now.
func Read() (Reading, error) {
	r := Reading{At: time.Now(), Cores: runtime.NumCPU(), Pressure: OK}
	load, err := unix.SysctlRaw("vm.loadavg") // struct loadavg: three fixed point figures, then their scale
	if err != nil || len(load) < 24 {
		return Reading{}, fmt.Errorf("reading the load: %w", orShort(err))
	}
	if scale := binary.LittleEndian.Uint64(load[16:]); scale > 0 {
		r.Load = float64(binary.LittleEndian.Uint32(load)) / float64(scale)
	}
	swap, err := unix.SysctlRaw("vm.swapusage") // struct xsw_usage: total, free, used
	if err != nil || len(swap) < 24 {
		return Reading{}, fmt.Errorf("reading the swap in use: %w", orShort(err))
	}
	r.SwapTotal, r.SwapUsed = binary.LittleEndian.Uint64(swap), binary.LittleEndian.Uint64(swap[16:])
	if r.Total, err = unix.SysctlUint64("hw.memsize"); err != nil {
		return Reading{}, fmt.Errorf("reading the memory's size: %w", err)
	}
	// What follows isn't on every macOS: without it the rest still says a lot.
	if free, err := unix.SysctlUint32("kern.memorystatus_level"); err == nil {
		r.Free = int(free)
	}
	switch level, _ := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); level {
	case 2:
		r.Pressure = Warning
	case 4:
		r.Pressure = Critical
	}
	page := uint64(os.Getpagesize())
	if n, err := unix.SysctlUint64("vm.compressor.swapper.swapins_total"); err == nil {
		r.SwappedIn = n * page
	}
	if n, err := unix.SysctlUint64("vm.compressor.swapper.swapouts_total"); err == nil {
		r.SwappedOut = n * page
	}
	return r, nil
}

func orShort(err error) error {
	if err == nil {
		return fmt.Errorf("the answer was cut short")
	}
	return err
}

// Processes is every running program.
func Processes() ([]Process, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	list := make([]Process, 0, len(all))
	for _, k := range all {
		if pid := int(k.Proc.P_pid); pid > 0 {
			list = append(list, Process{pid, int(k.Eproc.Ppid), unix.ByteSliceToString(k.Proc.P_comm[:]), int(k.Eproc.Pgid), k.Proc.P_starttime.Nano()})
		}
	}
	return list, nil
}

// Began is pid's Process.Began now, 0 when it has gone.
func Began(pid int) int64 {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid {
		return 0
	}
	return k.Proc.P_starttime.Nano()
}

// Count is about how many programs run, give or take a few: the room the system
// says the list of them needs, which takes it a fifth of the time the list does.
func Count() (int, error) {
	mib := [3]int32{1, 14, 0} // kern.proc.all
	var size uintptr
	if _, _, e := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&mib)), uintptr(len(mib)), 0, uintptr(unsafe.Pointer(&size)), 0, 0); e != 0 {
		return 0, e
	}
	return int(size / unsafe.Sizeof(unix.KinfoProc{})), nil
}

// MostPrograms is how many programs the system lets the user run at once, 0
// when it won't say.
func MostPrograms() int {
	n, _ := unix.SysctlUint32("kern.maxprocperuid")
	return int(n)
}

// Started is when this process was made.
func Started() (time.Time, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", os.Getpid())
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(k.Proc.P_starttime.Unix()), nil
}

// path is where pid's executable is, "" if the system won't say.
func path(pid int) string {
	const sysProcInfo, callPidInfo, pidPathInfo = 336, 2, 11
	var b [4096]byte
	if _, _, e := syscall.Syscall6(sysProcInfo, callPidInfo, uintptr(pid), pidPathInfo, 0, uintptr(unsafe.Pointer(&b)), uintptr(len(b))); e != 0 {
		return ""
	}
	return unix.ByteSliceToString(b[:])
}

// rusageInfo is the kernel's rusage_info_v1 (sys/resource.h).
type rusageInfo struct {
	UUID                                [16]byte
	User, System                        uint64
	IdleWakeups, InterruptWakeups       uint64
	PageIns, Wired, Resident, Footprint uint64
	Started, Exited                     uint64
	ChildUser, ChildSystem              uint64
	_                                   [4]uint64
}

// Memory is pid's footprint: the memory that is its own, with what is
// compressed or swapped out. ok is false for one that has gone or belongs to
// someone else.
func Memory(pid int) (bytes uint64, ok bool) {
	const sysProcInfo, callPidRusage, rusageInfoV1 = 336, 9, 1
	var r rusageInfo
	if _, _, e := syscall.Syscall6(sysProcInfo, callPidRusage, uintptr(pid), rusageInfoV1, 0, uintptr(unsafe.Pointer(&r)), 0); e != 0 {
		return 0, false
	}
	return r.Footprint, true
}
