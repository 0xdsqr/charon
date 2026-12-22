package video

import (
	"context"
	"sync"
	"time"

	"github.com/0xdsqr/gesso/objc"
)

// Share is this Mac's screen, captured and compressed.
//
// What keeps it quick on a slow network is that frames are skipped before
// they are compressed, never after: only so many may be on their way at once,
// and while they are, a newer picture replaces the one waiting. So what is
// sent is always the newest, and the last picture always gets there.
type Share struct {
	Size Size

	packets chan Packet
	acks    chan int64
	keys    chan struct{}
	wake    chan struct{}
	failed  chan error

	mu      sync.Mutex
	waiting picture // the newest, not yet compressed

	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

type picture struct {
	buffer objc.ID
	time   int64
}

const (
	// Once the screen has been still this long, it is sent again a few times:
	// with nothing moving, the encoder spends its bits on sharpening it.
	stillFor    = 60 * time.Millisecond
	sharpenings = 3
)

// NewShare starts sharing the main screen, until ctx is done or Close. With
// hide, this program's own windows are left out.
func NewShare(ctx context.Context, hide bool) (*Share, error) {
	s := &Share{
		packets: make(chan Packet, 2*maxWindow), acks: make(chan int64, 2*maxWindow), keys: make(chan struct{}, 1),
		wake: make(chan struct{}, 1), failed: make(chan error, 1), done: make(chan struct{}),
	}
	fail := func(err error) {
		select {
		case s.failed <- err:
		default:
		}
	}
	a := load1()
	c, err := startCapture(ctx, hide, func(b objc.ID, t int64) {
		a.retain.Call(b)
		s.mu.Lock()
		old := s.waiting
		s.waiting = picture{b, t}
		s.mu.Unlock()
		a.drop(old)
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}, fail)
	if err != nil {
		a.drop(s.take())
		return nil, err
	}
	s.Size = c.size
	pixels := c.size.PictureWidth * c.size.PictureHeight
	enc, err := newEncoder(encoderOptions{
		Width: c.size.PictureWidth, Height: c.size.PictureHeight, Rate: c.rate, Bits: bits(pixels),
	}, func(p Packet, err error) {
		if err == errDropped {
			s.Ack(p.Time) // it is no longer on its way
			return
		}
		if err != nil {
			fail(err)
			return
		}
		// There is always room, as no more than the window are on their way.
		s.packets <- p
	})
	if err != nil {
		c.stop()
		a.drop(s.take())
		return nil, err
	}
	ctx, s.cancel = context.WithCancel(ctx)
	go s.run(ctx, c, enc)
	return s, nil
}

// bits returns how many bits a second to spend on a screen of so many
// pixels: enough for sharp text at 60 frames a second while all of it scrolls.
func bits(pixels int) int { return min(max(pixels*7, 12e6), 80e6) }

func (a *api) drop(p picture) {
	if p.buffer != 0 {
		a.release.Call(p.buffer)
	}
}

func (s *Share) has() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiting.buffer != 0
}

func (s *Share) take() picture {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.waiting
	s.waiting = picture{}
	return p
}

// Next returns the next frame to send, waiting for one. Each must be
// acknowledged with Ack.
func (s *Share) Next(ctx context.Context) (Packet, error) {
	select {
	case p := <-s.packets:
		return p, nil
	case <-ctx.Done():
		return Packet{}, ctx.Err()
	case <-s.done:
		if s.err != nil {
			return Packet{}, s.err
		}
		return Packet{}, errClosed
	}
}

// Ack says that the frame captured at time has been shown.
func (s *Share) Ack(time int64) {
	select {
	case s.acks <- time:
	case <-s.done:
	}
}

// Key asks for a frame that stands alone, for a viewer that lost its place.
func (s *Share) Key() {
	select {
	case s.keys <- struct{}{}:
	default:
	}
}

// Close stops capturing.
func (s *Share) Close() { s.cancel(); <-s.done }

func (s *Share) run(ctx context.Context, c *capture, enc *encoder) {
	a := load1()
	var last picture // on hand to sharpen
	defer close(s.done)
	defer func() {
		c.stop()
		enc.close()
		a.drop(last)
		a.drop(s.take())
	}()
	var (
		w     = window{size: minWindow + 1, sent: map[int64]time.Time{}}
		key   bool
		left  int
		still = time.NewTimer(time.Hour)
	)
	defer still.Stop()
	send := func(p picture) error {
		err := enc.encode(p.buffer, p.time, key)
		if err == nil {
			key = false
			w.add(p.time)
		}
		return err
	}
	for {
		if !w.room() {
			w.short = w.short || s.has()
		} else {
			if p := s.take(); p.buffer != 0 {
				a.drop(last)
				last = p
				if s.err = send(p); s.err != nil {
					return
				}
				left = sharpenings
				still.Reset(stillFor)
			}
		}
		select {
		case <-ctx.Done():
			return
		case s.err = <-s.failed:
			return
		case <-s.wake:
		case <-s.keys:
			key = true
			if last.buffer != 0 {
				still.Reset(0)
				left = max(left, 1)
			}
		case t := <-s.acks:
			w.ack(t)
		case <-still.C:
			if left == 0 || last.buffer == 0 {
				continue
			}
			if w.room() {
				left--
				last.time = now()()
				if s.err = send(last); s.err != nil {
					return
				}
			}
			if left > 0 {
				still.Reset(stillFor)
			}
		}
	}
}
