package gui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/0xdsqr/charon/internal/host"
	"github.com/0xdsqr/charon/internal/screen"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/charon/internal/video"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
	"github.com/0xdsqr/gesso/widget"
)

// Screen is a Mac's screen being watched in the window. Its methods are
// called on the main goroutine.
type Screen interface {
	// Place shows it inside r, in points from the window's top left, or
	// hides it if r is empty.
	Place(r geom.Rect)
	Stats() screen.Stats
	Close()
}

// watching is a screen in the window.
type watching struct {
	screen Screen // nil once it has ended
	stats  screen.Stats
	err    error // why it ended
}

// startWatching shows the screen of b's host, or this Mac's own.
func (a *App) startWatching(b *block) {
	b.stopWatching()
	w := &watching{}
	b.watch = w
	var target *tailnet.Machine
	if host := b.session.host; host != "" {
		m := a.find(host)
		if why := noScreen(m); why != "" {
			w.err = errors.New(why)
			return
		}
		target = m.tail
	}
	sc, err := a.b.Watch(target, func(err error) {
		a.b.Post(func() {
			if w.screen != nil {
				w.screen.Close()
				w.screen = nil
			}
			w.err = err
			if err == nil && b.watch == w {
				a.closeBlock(b)
			}
		})
	})
	if err != nil {
		w.err = err
		return
	}
	w.screen = sc
	a.tick(w)
}

// WatchThisMac shows this Mac's own screen, to try things out.
func (a *App) WatchThisMac() { a.show(a.add("", screenKind)) }

func (b *block) stopWatching() {
	if w := b.watch; w != nil && w.screen != nil {
		w.screen.Close()
		w.screen = nil
	}
	b.watch = nil
}

// tick keeps the numbers beside the name up to date.
func (a *App) tick(w *watching) {
	a.b.After(time.Second, func() {
		if w.screen != nil {
			w.stats = w.screen.Stats()
			a.tick(w)
		}
	})
}

func describe(s screen.Stats) string {
	if s.Frames == 0 {
		return "still"
	}
	return fmt.Sprintf("%d fps, %.0f ms, %.1f Mbit/s", s.Frames, float64(s.Delay.Microseconds())/1000, float64(s.Bits)/1e6)
}

// screenBody is the screen, or why there is none.
func (a *App) screenBody(cx *ui.Ctx, t *theme.Theme, b *block) *ui.Node {
	w := b.watch
	if w.screen == nil {
		button := widget.Button{Label: "Try again"}.Node(cx, b.key()+":again", func() { a.startWatching(b) })
		if b.session.host == "" && (errors.Is(w.err, video.ErrNotAllowed) || w.err == screen.Remote(video.ErrNotAllowed.Error())) {
			button = widget.Button{Label: "Open System Settings", Kind: widget.Primary}.Node(cx, b.key()+":settings", a.b.OpenSettings)
		}
		return trouble(t, "Can't show the screen", w.err.Error(), button)
	}
	sc := w.screen
	// The picture is not part of what is drawn here but lies over it, so it
	// would cover menus and dialogs: step aside for those.
	covered := a.menu != nil || a.form != nil || a.remove != ""
	return ui.Draw(func(_ *gfx.Canvas, r geom.Rect) {
		if covered {
			r = geom.Rect{}
		}
		sc.Place(r)
	}).Key(fmt.Sprintf("%s:%t", b.key(), covered)).Grow(1).OnPointer(func(ev input.Event, _ geom.Rect) {
		if ev.Kind == input.MouseDown {
			a.focusBlock(b)
		}
	})
}

// remoteScreen is the real [Screen].
type remoteScreen struct {
	player *video.Player
	viewer *screen.Viewer
	cancel context.CancelFunc
	at     geom.Rect
	sized  bool
}

// openScreen connects to a machine's screen, or this Mac's if m is nil. It
// calls ended on another goroutine if it stops other than by Close, and post
// to run something on the main one.
func openScreen(m *tailnet.Machine, post func(func()), ended func(error)) (Screen, error) {
	if m == nil && !video.Allowed() {
		video.AskAllowed()
		return nil, video.ErrNotAllowed
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &remoteScreen{cancel: cancel}
	var viewer *screen.Viewer // set before the first packet
	s.player = video.NewPlayer(
		func(t int64) { viewer.Shown(t) },
		func(t int64) { _ = viewer.Lost(t) },
	)
	go func() {
		defer cancel()
		var (
			c   net.Conn
			r   io.Reader
			err error
		)
		if m == nil {
			c, err = screen.Local(ctx)
			r = c
		} else {
			c, r, err = host.Watch(ctx, m.Addr)
		}
		if err == nil {
			viewer = screen.NewViewer(c, r)
			post(func() { s.viewer = viewer })
			err = viewer.Run(ctx, func(size video.Size) {
				s.player.SetSize(size)
				post(func() { s.sized = true; s.player.Place(s.at) })
			}, s.player.Push)
		}
		if ctx.Err() == nil {
			ended(err)
		}
	}()
	return s, nil
}

func (s *remoteScreen) Place(r geom.Rect) {
	s.at = r
	if s.sized {
		s.player.Place(r)
	}
}

func (s *remoteScreen) Stats() screen.Stats {
	if s.viewer == nil {
		return screen.Stats{}
	}
	return s.viewer.Stats()
}

func (s *remoteScreen) Close() {
	s.cancel()
	s.player.Close()
}
