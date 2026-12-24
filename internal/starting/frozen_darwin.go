package starting

import (
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// From sys/proc.h: the flag of a process that has become a program since it
// was copied, and p_stat for one that is stopped and one that has exited.
const (
	pExec = 0x4000
	sStop = 4
	sZomb = 5
)

// frozen is whether k is a child of parent that was copied from it at least
// age ago and has never become a program.
func frozen(k *unix.KinfoProc, parent int, age time.Duration) bool {
	at := time.Unix(k.Proc.P_starttime.Sec, int64(k.Proc.P_starttime.Usec)*1000)
	return int(k.Eproc.Ppid) == parent && k.Proc.P_flag&pExec == 0 && k.Proc.P_stat != sZomb && time.Since(at) >= age
}

// endFrozen kills parent's frozen children (see frozen) and gives their pids,
// each told to note first. A child is stopped before it's looked at again, so
// one that became its program in the meantime carries on.
func endFrozen(parent int, age time.Duration, note func(pid int)) []int {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.uid", syscall.Getuid())
	if err != nil {
		return nil
	}
	var pids []int
	for i := range all {
		if !frozen(&all[i], parent, age) {
			continue
		}
		pid := int(all[i].Proc.P_pid)
		syscall.Kill(pid, syscall.SIGSTOP)
		k := stoppedInfo(pid)
		if k == nil || !frozen(k, parent, age) {
			syscall.Kill(pid, syscall.SIGCONT)
			continue
		}
		note(pid)
		syscall.Kill(pid, syscall.SIGKILL)
		pids = append(pids, pid)
	}
	return pids
}

// stoppedInfo is what the kernel says of pid once it has stopped, or after
// 200 ms: one the kernel itself is holding can't stop, and would die before
// running any of its program. It's nil when pid has gone.
func stoppedInfo(pid int) *unix.KinfoProc {
	for deadline := time.Now().Add(200 * time.Millisecond); ; time.Sleep(5 * time.Millisecond) {
		k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil || int(k.Proc.P_pid) != pid {
			return nil
		}
		if k.Proc.P_stat == sStop || k.Proc.P_stat == sZomb || time.Now().After(deadline) {
			return k
		}
	}
}
