// Package fdpass passes open connections from one program to another, over a
// Unix socket that only those two have.
//
// On a Mac a socket on its way between two programs can be spoiled when the one
// that sent it closes its own copy (the kernel clears up what looks like it's in
// nobody's hands). So a sender keeps its copy until the other end has said that it
// has it.
package fdpass

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// ErrLost is that what was sent couldn't be had, as when this program has no room for
// more open files. What is sent after it can be.
var ErrLost = errors.New("the connections that came were lost")

// Pair is two Unix sockets joined to each other, which nothing else can reach.
func Pair() (a, b *net.UnixConn, err error) {
	syscall.ForkLock.RLock() // so no program that's being started gets them
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(fds[0])
		unix.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, fmt.Errorf("making a pair of sockets: %w", err)
	}
	conns, err := asConns(fds[:])
	if err != nil {
		return nil, nil, err
	}
	return conns[0].(*net.UnixConn), conns[1].(*net.UnixConn), nil
}

// Send passes conns on over over. They stay open here (see the package's own words
// on when to close them).
func Send(over *net.UnixConn, conns ...net.Conn) error {
	return withFiles(conns, nil, func(fds []int) error {
		var rights []byte
		if len(fds) > 0 {
			rights = unix.UnixRights(fds...)
		}
		// One byte goes with them, as they can't go with none.
		_, _, err := over.WriteMsgUnix([]byte{0}, rights, nil)
		return err
	})
}

// withFiles calls do with the file of each of conns, which stay open until it returns.
func withFiles(conns []net.Conn, fds []int, do func([]int) error) error {
	if len(conns) == 0 {
		return do(fds)
	}
	c, ok := conns[0].(syscall.Conn)
	if !ok {
		return errors.New("only a socket can be passed on")
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var inner error
	err = raw.Control(func(fd uintptr) { inner = withFiles(conns[1:], append(fds, int(fd)), do) })
	return errors.Join(err, inner)
}

// Receive is the connections sent over over by the next Send, up to most of them. One
// can have sent none. It's io.EOF when the other end has gone, and ErrLost when only those
// are lost. After another error over is no use.
func Receive(over *net.UnixConn, most int) ([]net.Conn, error) {
	raw, err := over.SyscallConn()
	if err != nil {
		return nil, err
	}
	// Read a byte at a time, as that is what each Send's connections go with.
	one, rights := make([]byte, 1), make([]byte, unix.CmsgSpace(4*8))
	var got, size, flags int
	var fds []int
	var inner error
	err = raw.Read(func(fd uintptr) bool {
		// A Mac can't be asked to mark them as this program's alone while it
		// receives them, so none can be started in between. The read never waits.
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		for {
			got, size, flags, _, inner = unix.Recvmsg(int(fd), one, rights, 0)
			if inner != unix.EINTR {
				break
			}
		}
		if inner == unix.EAGAIN {
			return false
		}
		switch inner {
		case nil:
			fds, inner = filesIn(rights[:size])
		case unix.EMFILE, unix.EMSGSIZE, unix.ENFILE, unix.ENOMEM, unix.ENOBUFS: // a Mac says either of the first two
			inner = fmt.Errorf("%w: %w", ErrLost, inner)
		}
		return true
	})
	if err = errors.Join(err, inner); err == nil {
		switch {
		case got == 0:
			err = io.EOF
		case len(fds) > most || flags&unix.MSG_CTRUNC != 0:
			err = fmt.Errorf("%w: there were more than %d, or than can be open", ErrLost, most)
		}
	}
	if err != nil {
		for _, fd := range fds {
			unix.Close(fd)
		}
		return nil, err
	}
	return asConns(fds)
}

// filesIn is the files that came with a message, marked as this program's alone.
func filesIn(rights []byte) (fds []int, err error) {
	if len(rights) == 0 {
		return nil, nil
	}
	parts, err := unix.ParseSocketControlMessage(rights)
	for _, p := range parts {
		some, bad := unix.ParseUnixRights(&p)
		fds, err = append(fds, some...), errors.Join(err, bad)
	}
	for _, fd := range fds {
		unix.CloseOnExec(fd)
	}
	return fds, err
}

// asConns is fds, all sockets, as connections. They're all closed if one can't be.
func asConns(fds []int) ([]net.Conn, error) {
	var conns []net.Conn
	var failed error
	for _, fd := range fds {
		f := os.NewFile(uintptr(fd), "socket")
		c, err := net.FileConn(f) // a copy
		f.Close()
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		conns = append(conns, c)
	}
	if failed != nil {
		failed = fmt.Errorf("%w: %w", ErrLost, failed)
		for _, c := range conns {
			c.Close()
		}
		return nil, failed
	}
	return conns, nil
}
