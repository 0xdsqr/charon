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

// thisMacID stands for this Mac where a machine's tailnet ID would go.
const thisMacID = "this Mac"

// watching is the screen in the window.
type watching struct {
	id, name string
	screen   Screen // nil once it has ended
	stats    screen.Stats
	err      error // why it ended
}

// Watch shows a machine's screen, or this Mac's own if m is nil.
func (a *App) watch(m *machine) {
	a.StopWatching()
	w := &watching{id: thisMacID, name: "This Mac"}
	var target *tailnet.Machine
	if m != nil {
		w.id, w.name, target = m.tail.ID, m.Name, m.tail
	}
	a.watched = w
	s, err := a.b.Watch(target, func(err error) {
		a.b.Post(func() {
			if w.screen != nil {
				w.screen.Close()
				w.screen = nil
			}
			w.err = err
			if a.watched == w && err == nil {
				a.watched = nil
			}
		})
	})
	if err != nil {
		w.err = err
		return
	}
	w.screen = s
	a.tick(w)
}

// WatchThisMac shows this Mac's own screen, to try things out.
func (a *App) WatchThisMac() { a.watch(nil) }

// StopWatching closes the screen in the window.
func (a *App) StopWatching() {
	if w := a.watched; w != nil && w.screen != nil {
		w.screen.Close()
		w.screen = nil
	}
	a.watched = nil
}

// tick keeps the numbers beside the name up to date.
func (a *App) tick(w *watching) {
	a.b.After(time.Second, func() {
		if a.watched == w && w.screen != nil {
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
func (a *App) watchView(cx *ui.Ctx, t *theme.Theme) *ui.Node {
	c, w := t.Color, a.watched
	bar := a.bar(t, w.name)
	if w.screen == nil {
		centre := func(n *ui.Node) *ui.Node { return ui.Row(ui.Spacer(), n, ui.Spacer()) }
		buttons := ui.Row(widget.Button{Label: "Close"}.Node(cx, "watch-close", a.StopWatching)).Gap(t.Space.S)
		if w.id == thisMacID && errors.Is(w.err, video.ErrNotAllowed) || w.err == screen.Remote(video.ErrNotAllowed.Error()) && w.id == thisMacID {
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
		widget.Button{Label: "Disconnect"}.Node(cx, "watch-stop", a.StopWatching),
	)
	s := w.screen
	// The picture is not part of what is drawn here but lies over it, so it
	// would cover menus and dialogs: step aside for those.
	covered := a.menu != "" || a.form != nil || a.remove != ""
	return ui.Col(bar, ui.Draw(func(_ *gfx.Canvas, r geom.Rect) {
		if covered {
			r = geom.Rect{}
		}
		s.Place(r)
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
