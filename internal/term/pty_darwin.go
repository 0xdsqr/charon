package term

import (
	"bytes"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// ioctls of pseudo-terminals, from sys/ttycom.h.
const (
	grant   = 0x20007454 // TIOCPTYGRANT
	unlock  = 0x20007452 // TIOCPTYUNLK
	getName = 0x40807453 // TIOCPTYGNAME
	setSize = 0x80087467 // TIOCSWINSZ
)

func ioctl(f *os.File, request uintptr, arg unsafe.Pointer) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var e syscall.Errno
	if err := c.Control(func(fd uintptr) { _, _, e = syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(arg)) }); err != nil {
		return err
	}
	if e != 0 {
		return e
	}
	return nil
}

type size struct{ rows, cols, width, height uint16 }

// start runs cmd with a new terminal of its own, and returns our end of it.
func start(cmd *exec.Cmd, s size) (_ *os.File, err error) {
	ours, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = ours.Close()
		}
	}()
	name := new([128]byte)
	for _, r := range []struct {
		request uintptr
		arg     unsafe.Pointer
	}{{grant, nil}, {unlock, nil}, {getName, unsafe.Pointer(name)}} {
		if err := ioctl(ours, r.request, r.arg); err != nil {
			return nil, os.NewSyscallError("ioctl", err)
		}
	}
	path, _, _ := bytes.Cut(name[:], []byte{0})
	theirs, err := os.OpenFile(string(path), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	defer theirs.Close()
	// Only now, as it has no size until the other end is open.
	if err := ioctl(theirs, setSize, unsafe.Pointer(&s)); err != nil {
		return nil, os.NewSyscallError("ioctl", err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, theirs, theirs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return ours, nil
}
