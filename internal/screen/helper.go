package screen

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/0xdsqr/charon/internal/video"
)

// A program started at boot is outside every desktop session, where macOS
// lets nothing see the screen. So on a Mac where charon host starts at boot,
// charon screen runs in the desktop session, and host hands it each viewer's
// connection over a socket: the connection itself, so that the pictures go
// straight from the helper to the network.

// errNeedsApproval is what a viewer is told while macOS says no.
var errNeedsApproval = errors.New("Charon has to be allowed on that Mac first, in System Settings, Privacy & Security, Screen Recording")

// Hand has the helper listening at path send the screen over c, and returns
// when it is done. Without a helper it sends the screen itself, if this
// program is in a desktop session.
func Hand(ctx context.Context, path string, c net.Conn, r io.Reader) error {
	h, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		if !video.InSession() {
			Refuse(c, video.ErrNoScreen)
			return video.ErrNoScreen
		}
		return Share(ctx, c, r)
	}
	defer h.Close()
	defer context.AfterFunc(ctx, func() { _ = h.Close() })()
	// Nothing can be left behind in r: a viewer says nothing until it has
	// been sent a picture.
	if err := give(h, c); err != nil {
		Refuse(c, errors.New("that Mac could not show its screen"))
		return err
	}
	// The helper closes its end when the viewer has left.
	_, _ = h.Read(make([]byte, 1))
	return nil
}

// Offer is the helper: it sends this Mac's screen over the connections handed
// to it at path until ctx is done. It first has macOS ask for the permissions
// it needs.
func Offer(ctx context.Context, path string, log func(format string, args ...any)) error {
	allowed := video.Allowed()
	if allowed {
		log("ready to show the screen")
	} else {
		ask(log)
		// A program learns that it has been allowed only by starting again.
		const every = 10 * time.Second
		defer time.AfterFunc(every, func() { restart(log) }).Stop()
	}
	return offer(ctx, path, log, func(ctx context.Context, c net.Conn) error {
		if !allowed {
			Refuse(c, errNeedsApproval)
			return errNeedsApproval
		}
		return Share(ctx, c, c)
	})
}

// asked is set in the environment once macOS has been told to ask, so that
// it does so once and not each time the helper starts again.
const asked = "CHARON_ASKED"

func ask(log func(format string, args ...any)) {
	if os.Getenv(asked) != "" {
		return
	}
	log("waiting to be allowed in System Settings, Privacy & Security")
	video.AskAllowed()
	video.AskControl()
}

func restart(log func(format string, args ...any)) {
	exe, err := os.Executable()
	if err == nil {
		_ = os.Setenv(asked, "1")
		err = syscall.Exec(exe, os.Args, os.Environ())
	}
	log("starting again: %v", err)
	os.Exit(1) // launchd starts it again
}

func offer(ctx context.Context, path string, log func(format string, args ...any), show func(context.Context, net.Conn) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Only this user may connect.
	mask := syscall.Umask(0o177)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	syscall.Umask(mask)
	if err != nil {
		return err
	}
	defer l.Close()
	defer context.AfterFunc(ctx, func() { _ = l.Close() })()
	for {
		h, err := l.AcceptUnix()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		go func() {
			defer h.Close()
			c, err := take(h)
			if err != nil {
				log("nothing was handed over: %v", err)
				return
			}
			defer c.Close()
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			// host closes its end to stop.
			go func() {
				defer cancel()
				_, _ = h.Read(make([]byte, 1))
			}()
			if err := show(ctx, c); err != nil {
				log("%s: %v", c.RemoteAddr(), err)
			}
		}()
	}
}

// give sends c itself over h.
func give(h *net.UnixConn, c net.Conn) error {
	s, ok := c.(syscall.Conn)
	if !ok {
		return errors.New("not a connection that can be handed over")
	}
	raw, err := s.SyscallConn()
	if err != nil {
		return err
	}
	err2 := raw.Control(func(fd uintptr) {
		_, _, err = h.WriteMsgUnix([]byte{1}, syscall.UnixRights(int(fd)), nil)
	})
	return errors.Join(err, err2)
}

// take receives a connection sent with give.
func take(h *net.UnixConn) (net.Conn, error) {
	_ = h.SetReadDeadline(time.Now().Add(writeTime))
	defer func() { _ = h.SetReadDeadline(time.Time{}) }()
	oob := make([]byte, syscall.CmsgSpace(4))
	_, n, _, _, err := h.ReadMsgUnix(make([]byte, 1), oob)
	if err != nil {
		return nil, err
	}
	ms, err := syscall.ParseSocketControlMessage(oob[:n])
	if err != nil {
		return nil, err
	}
	if len(ms) != 1 {
		return nil, errMalformed
	}
	fds, err := syscall.ParseUnixRights(&ms[0])
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fds[0]), "viewer")
	defer f.Close() // FileConn makes its own copy
	return net.FileConn(f)
}
