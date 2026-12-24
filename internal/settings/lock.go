package settings

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// lockWait is how long a save waits for another program's.
var lockWait = 5 * time.Second

// ErrLocked is a save given up because another InOut had the lock too long.
var ErrLocked = errors.New("another InOut is still saving settings, so this wasn't saved: try again")

// Lock keeps f to this program until it's closed. The system lets it go when a
// program ends, however it does, so one that was killed holds nothing up.
func Lock(f *os.File) error {
	for until := time.Now().Add(lockWait); ; time.Sleep(10 * time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, syscall.EINTR):
		case !errors.Is(err, syscall.EWOULDBLOCK):
			return err
		case time.Now().After(until):
			return ErrLocked
		}
	}
}
