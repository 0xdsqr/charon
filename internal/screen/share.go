package screen

import (
	"context"
	"io"
	"net"

	"github.com/0xdsqr/charon/internal/video"
)

// Share sends this Mac's screen over c until the viewer leaves or ctx is
// done.
func Share(ctx context.Context, c net.Conn, r io.Reader) error { return share(ctx, c, r, false) }

func share(ctx context.Context, c net.Conn, r io.Reader, hide bool) error {
	s, err := video.NewShare(ctx, hide)
	if err != nil {
		Refuse(c, err)
		return err
	}
	defer s.Close()
	return Serve(ctx, c, r, s.Size, s)
}

// Local returns a connection to this Mac's own screen, without this
// program's windows. It goes through the network like any other, though never
// off this Mac, so it shows what the rest of the way costs.
func Local(ctx context.Context) (net.Conn, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer l.Close()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", l.Addr().String())
	if err != nil {
		return nil, err
	}
	for {
		o, err := l.Accept()
		if err != nil {
			_ = c.Close()
			return nil, err
		}
		// Anyone on this Mac could have got here first.
		if o.RemoteAddr().String() != c.LocalAddr().String() {
			_ = o.Close()
			continue
		}
		go func() { _ = share(ctx, o, o, true) }()
		return c, nil
	}
}
