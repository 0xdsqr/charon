package gui

import (
	"context"
	"os"
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/host"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/app"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/platform"
)

// pollEvery is how often the files and the tailnet are read again.
const pollEvery = 15 * time.Second

// Run opens the window and blocks until it closes. With GESSO_PNG=out.png in
// the environment it draws one frame to that file instead.
func Run(store config.Store) error {
	var win *platform.Window
	redraw := func() {
		if win != nil {
			win.Invalidate()
		}
	}
	b := Backend{
		Store: store, Tailnet: tailnet.Load,
		Check:    func(ctx context.Context, m tailnet.Machine) error { return host.Check(ctx, m.Addr) },
		Go:       func(fn func()) { go fn() },
		Post:     func(fn func()) { platform.Post(func() { fn(); redraw() }) },
		Terminal: startSession,
		OpenSettings: func() {
			platform.OpenURL("x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture")
		},
	}
	b.After = func(d time.Duration, fn func()) { time.AfterFunc(d, func() { b.Post(fn) }) }
	b.Watch = func(m *tailnet.Machine, ended func(error)) (Screen, error) {
		return openScreen(m, platform.Post, ended)
	}
	if os.Getenv("GESSO_PNG") != "" {
		// There is no event loop then, so do everything in order.
		now := func(fn func()) { fn() }
		b.Go, b.Post = now, now
	}
	a := New(b)
	// Ask while the window opens, so that the answer is usually there for the
	// first frame.
	a.Refresh()

	view := func(title string, key input.Key, fn func()) platform.Command {
		return platform.Command{Menu: platform.MenuView, Title: title, Key: key, Mods: input.Command, Run: func() { fn(); redraw() }}
	}
	return app.Run(a.Root(), app.Options{
		Title: "Charon", Width: 1040, Height: 680, MinWidth: 640, MinHeight: 400, TallTitleBar: true,
		Commands: []platform.Command{
			view("Toggle Sidebar", 'b', a.ToggleSidebar),
			view("New Terminal", 't', a.OpenTerminal),
			view("Add Host…", 'n', a.Add),
			view("Refresh", 'r', a.Refresh),
			{Menu: platform.MenuView, Title: "Show This Mac's Screen", Run: func() { a.WatchThisMac(); redraw() }},
		},
		Ready: func(w *platform.Window) {
			win = w
			go func() {
				for range time.Tick(pollEvery) {
					platform.Post(a.Refresh)
				}
			}()
		},
	})
}
