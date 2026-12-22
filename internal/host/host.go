// Package host is the part of Charon that runs on a Mac to be controlled,
// and the connection to it.
//
// There are no passwords. A host listens only on its Tailscale address,
// where every connection is encrypted and comes from a machine Tailscale
// has identified, and asks Tailscale who that is. It lets in the user the
// Mac itself belongs to, and anyone else it is told to.
//
// A connection starts with the client sending a greeting, a line of JSON,
// and the host answering with another.
package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/0xdsqr/charon/internal/tailnet"
)

const (
	// Port is where hosts listen.
	Port = 7447
	// Version is the protocol both ends must speak.
	Version = 1

	greetingLimit = 4 << 10
	greetingTime  = 5 * time.Second
	maxConns      = 16
)

// Errors a client can tell apart.
var (
	// ErrNotRunning means nothing answers on the port.
	ErrNotRunning = errors.New("charon host is not running there")
	// ErrRefused means the host does not let this user in.
	ErrRefused = errors.New("that Mac does not allow you to connect")
	// ErrVersion means the two ends need the same version of Charon.
	ErrVersion = errors.New("that Mac runs a different version of Charon")
)

type greeting struct {
	Charon int `json:"charon"` // the protocol version
}

type answer struct {
	Charon  int  `json:"charon"`
	Refused bool `json:"refused,omitempty"`
}

// Server lets clients in.
type Server struct {
	// Owner is the Tailscale user who may connect, or 0 for none.
	Owner int64
	// Allow lists the logins of others who may.
	Allow []string
	// WhoIs identifies a client by its address.
	WhoIs func(ctx context.Context, addr netip.Addr) (tailnet.Peer, error)
	// Log is called with what happens.
	Log func(format string, args ...any)
}

func (s *Server) allows(p tailnet.Peer) bool {
	if p.User == 0 {
		return false
	}
	return p.User == s.Owner || slices.ContainsFunc(s.Allow, func(l string) bool { return strings.EqualFold(l, p.Login) })
}

// Serve accepts connections until ctx is done or l fails.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	defer context.AfterFunc(ctx, func() { _ = l.Close() })()
	slots := make(chan struct{}, maxConns)
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { _ = c.Close(); <-slots }()
				if err := s.greet(ctx, c); err != nil {
					s.Log("%s: %v", c.RemoteAddr(), err)
				}
			}()
		default:
			_ = c.Close()
		}
	}
}

func (s *Server) greet(ctx context.Context, c net.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, greetingTime)
	defer cancel()
	_ = c.SetDeadline(time.Now().Add(greetingTime))
	from, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		return err
	}
	// Find out who it is before reading anything they send.
	peer, err := s.WhoIs(ctx, from.Addr().Unmap())
	if err != nil {
		return fmt.Errorf("refused, as it can't be identified: %w", err)
	}
	ok := s.allows(peer)
	var g greeting
	if err := readLine(c, &g); err != nil {
		return err
	}
	if err := writeLine(c, answer{Charon: Version, Refused: !ok}); err != nil {
		return err
	}
	who := peer.Login
	if who == "" {
		who = "no user"
	}
	if !ok {
		return fmt.Errorf("refused %s on %s", who, peer.Machine)
	}
	s.Log("%s on %s connected", who, peer.Machine)
	return nil
}

// Check connects to the host at addr and reports whether it lets us in.
func Check(ctx context.Context, addr netip.Addr) error {
	return check(ctx, netip.AddrPortFrom(addr, Port))
}

func check(ctx context.Context, addr netip.AddrPort) error {
	ctx, cancel := context.WithTimeout(ctx, greetingTime)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr.String())
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, context.DeadlineExceeded) {
		return ErrNotRunning
	}
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(greetingTime))
	if err := writeLine(c, greeting{Charon: Version}); err != nil {
		return err
	}
	var a answer
	if err := readLine(c, &a); err != nil {
		return fmt.Errorf("the host did not answer: %w", err)
	}
	switch {
	case a.Refused:
		return ErrRefused
	case a.Charon != Version:
		return ErrVersion
	}
	return nil
}

func writeLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func readLine(r io.Reader, v any) error {
	line, err := bufio.NewReader(io.LimitReader(r, greetingLimit)).ReadBytes('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes.TrimSpace(line), v)
}

// Run is charon host: it serves on this Mac's Tailscale address until ctx is
// done, waiting for Tailscale when it is not up and following the address if
// it changes.
func Run(ctx context.Context, allow []string, log func(format string, args ...any)) error {
	const every = 15 * time.Second
	var (
		at   netip.Addr
		user int64
		stop = func() {}
		last string
	)
	defer func() { stop() }()
	for {
		self, err := self(ctx)
		if err == nil && (self.Addr != at || self.User != user) {
			stop()
			at, stop = netip.Addr{}, func() {}
			var l net.Listener
			if l, err = net.Listen("tcp", netip.AddrPortFrom(self.Addr, Port).String()); err == nil {
				at, user = self.Addr, self.User
				serving, cancel := context.WithCancel(ctx)
				done := make(chan struct{})
				s := &Server{Owner: user, Allow: allow, WhoIs: tailnet.WhoIs, Log: log}
				go func() {
					defer close(done)
					if err := s.Serve(serving, l); err != nil {
						log("stopped: %v", err)
					}
				}()
				stop = func() { cancel(); <-done }
				log("listening on %s", l.Addr())
				last = ""
			}
		}
		// Say what is wrong once, not every time round.
		if err != nil && err.Error() != last && ctx.Err() == nil {
			last = err.Error()
			log("waiting: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

func self(ctx context.Context) (tailnet.Machine, error) {
	ms, err := tailnet.Load(ctx)
	if err != nil {
		return tailnet.Machine{}, err
	}
	for _, m := range ms {
		if m.Self && m.Addr.IsValid() {
			return m, nil
		}
	}
	return tailnet.Machine{}, errors.New("this Mac has no Tailscale address")
}
