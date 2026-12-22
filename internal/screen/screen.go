package screen

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xdsqr/charon/internal/video"
)

// writeTime is how long the network may refuse to take anything before the
// other end is taken to be gone.
const writeTime = 10 * time.Second

// Source is a screen being shared; [video.Share] is the real one.
type Source interface {
	Next(ctx context.Context) (video.Packet, error)
	Ack(time int64)
	Key()
}

// Serve sends the screen from src, which is of the given size, until ctx is
// done, src ends or the viewer leaves. It closes c.
func Serve(ctx context.Context, c net.Conn, r io.Reader, size video.Size, src Source) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	defer c.Close()
	if err := writeSize(c, size); err != nil {
		return err
	}
	var delay atomic.Uint32
	go func() {
		defer cancel()
		for {
			kind, body, err := read(r, 64)
			if err != nil {
				return
			}
			switch {
			case kind == msgAck && len(body) == 8:
				t := int64(binary.BigEndian.Uint64(body))
				if d := video.Now() - time.Duration(t); d > 0 {
					delay.Store(uint32(min(d.Microseconds(), 1<<31)))
				}
				src.Ack(t)
			case kind == msgKey:
				src.Key()
			}
		}
	}()
	for {
		p, err := src.Next(ctx)
		if ctx.Err() != nil {
			return nil
		}
		_ = c.SetWriteDeadline(time.Now().Add(writeTime))
		if err != nil {
			_ = writeError(c, err)
			return err
		}
		if err := writeFrame(c, p, delay.Load()); err != nil {
			return err
		}
	}
}

// Refuse tells the viewer why there is nothing to see, and closes c.
func Refuse(c net.Conn, why error) {
	_ = c.SetWriteDeadline(time.Now().Add(writeTime))
	_ = writeError(c, why)
	_ = c.Close()
}

// Stats describe the last second or so.
type Stats struct {
	Frames int           // shown a second
	Bits   int           // received a second
	Delay  time.Duration // from being captured to us having shown it, and saying so
}

// Remote is why the other end stopped.
type Remote string

func (r Remote) Error() string { return string(r) }

// Viewer is the end that watches.
type Viewer struct {
	c     net.Conn
	r     io.Reader
	mu    sync.Mutex // held while writing
	shown atomic.Int64
	bytes atomic.Int64
	delay atomic.Uint32
	at    time.Time // of the last Stats
}

// NewViewer returns a viewer of the screen sent over c, read through r.
func NewViewer(c net.Conn, r io.Reader) *Viewer {
	return &Viewer{c: c, r: r, at: time.Now()}
}

// Run calls size and then frame for each frame, until ctx is done or the
// connection ends. An error from frame asks for a fresh start.
func (v *Viewer) Run(ctx context.Context, size func(video.Size), frame func(video.Packet) error) error {
	defer context.AfterFunc(ctx, func() { _ = v.c.Close() })()
	defer v.c.Close()
	for {
		kind, body, err := read(v.r, maxFrame)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return errors.New("the connection was closed")
		}
		if err != nil {
			return err
		}
		v.bytes.Add(int64(headLen + len(body)))
		switch kind {
		case msgSize:
			var s video.Size
			if json.Unmarshal(body, &s) != nil || !s.Valid() {
				return errMalformed
			}
			size(s)
		case msgFrame:
			p, delay, err := parseFrame(body)
			if err != nil {
				return err
			}
			v.delay.Store(delay)
			if frame(p) != nil {
				if err := v.Lost(p.Time); err != nil {
					return err
				}
			}
		case msgError:
			return Remote(body[:min(len(body), maxText)])
		}
	}
}

func (v *Viewer) write(fn func() error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	_ = v.c.SetWriteDeadline(time.Now().Add(writeTime))
	return fn()
}

// Shown acknowledges the frame captured at time.
func (v *Viewer) Shown(time int64) {
	v.shown.Add(1)
	_ = v.write(func() error { return writeAck(v.c, time) })
}

// Lost says that the frame captured at time can't be shown, and asks for a
// fresh start.
func (v *Viewer) Lost(time int64) error {
	return v.write(func() error { return errors.Join(writeKey(v.c), writeAck(v.c, time)) })
}

// Stats returns what has happened since it was last called.
func (v *Viewer) Stats() Stats {
	past := time.Since(v.at).Seconds()
	v.at = time.Now()
	per := func(n int64) int { return int(float64(n)/max(past, .001) + .5) }
	return Stats{Frames: per(v.shown.Swap(0)), Bits: per(v.bytes.Swap(0) * 8), Delay: time.Duration(v.delay.Load()) * time.Microsecond}
}
