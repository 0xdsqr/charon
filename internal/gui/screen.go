package gui

import (
	"cmp"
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

// startWatching shows the screen of s's host, or this Mac's own.
func (a *App) startWatching(s *session) {
	s.stopWatching()
	w := &watching{}
	s.watch = w
	var target *tailnet.Machine
	if s.host != "" {
		m := a.find(s.host)
		if m == nil || m.tail == nil {
			w.err = errNotOnTailnet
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
			if err == nil && s.watch == w {
				a.close(s)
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

var errNotOnTailnet = errors.New("it is not on your tailnet")

// WatchThisMac shows this Mac's own screen, to try things out.
func (a *App) WatchThisMac() { a.show(a.add("", screenKind)) }

func (s *session) stopWatching() {
	if w := s.watch; w != nil && w.screen != nil {
		w.screen.Close()
		w.screen = nil
	}
	s.watch = nil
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

// bar is the top of the window beside the sidebar, with room for more after
// the name.
func (a *App) bar(t *theme.Theme, name string) *ui.Node {
	left := t.Space.L
	if a.closed {
		left = 73 + 28 + 2*t.Space.L // past the window controls and the sidebar's
	}
	return ui.Row(ui.Label(name, t.Type.Strong, t.Color.Text)).H(titleBar).Gap(t.Space.M).Align(ui.Center).
		Pad(geom.Insets{Left: left, Right: t.Space.L}).DragWindow()
}

// watchView is the screen in the window, or why there is none.
func (a *App) watchView(cx *ui.Ctx, t *theme.Theme, s *session) *ui.Node {
	c, w := t.Color, s.watch
	bar := a.bar(t, cmp.Or(s.host, "This Mac"))
	if s.name != "" {
		bar.Add(ui.Label(s.name, t.Type.Body, c.Text))
	}
	done := func() { a.close(s) }
	if w.screen == nil {
		centre := func(n *ui.Node) *ui.Node { return ui.Row(ui.Spacer(), n, ui.Spacer()) }
		buttons := ui.Row(widget.Button{Label: "Close"}.Node(cx, "watch-close", done)).Gap(t.Space.S)
		if s.host != "" {
			buttons.Add(widget.Button{Label: "Try again"}.Node(cx, "watch-again", func() { a.startWatching(s) }))
		} else if errors.Is(w.err, video.ErrNotAllowed) || w.err == screen.Remote(video.ErrNotAllowed.Error()) {
			buttons.Add(widget.Button{Label: "Open System Settings", Kind: widget.Primary}.Node(cx, "watch-settings", a.b.OpenSettings))
		}
		return ui.Col(bar, ui.Spacer(), ui.Col(
			centre(ui.Label("Can't show the screen", t.Type.Title, c.Text)),
			centre(ui.Label(w.err.Error(), t.Type.Body, c.TextMuted)),
			centre(buttons),
		).Gap(t.Space.M), ui.Spacer(), ui.Row().H(titleBar)).Grow(1)
	}
	bar.Add(
		ui.Label(describe(w.stats), t.Type.Small, c.TextMuted).Grow(1),
		widget.Button{Label: "Disconnect"}.Node(cx, "watch-stop", done),
	)
	sc := w.screen
	// The picture is not part of what is drawn here but lies over it, so it
	// would cover menus and dialogs: step aside for those.
	covered := a.menu != nil || a.form != nil || a.remove != ""
	return ui.Col(bar, ui.Draw(func(_ *gfx.Canvas, r geom.Rect) {
		if covered {
			r = geom.Rect{}
		}
		sc.Place(r)
	}).Key(fmt.Sprintf("screen:%t", covered)).Grow(1)).Grow(1)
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
