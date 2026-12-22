// Command charon is a window onto the machines on your Tailscale network.
//
// With GESSO_PNG=out.png it draws one frame to a file instead of opening a
// window.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/0xdsqr/charon/internal/gui"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/app"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/perf"
	"github.com/0xdsqr/gesso/platform"
	"github.com/0xdsqr/gesso/theme"
)

const (
	width, height       = 1040, 680
	minWidth, minHeight = 640, 400
	// pollEvery is how often the machines are listed again.
	pollEvery = 15 * time.Second
)

func main() {
	perf.Record("main")
	probe := perf.ProbeFlags()
	flag.Parse()
	if err := run(probe); err != nil {
		fmt.Fprintln(os.Stderr, "charon:", err)
		os.Exit(1)
	}
}

func run(probe *perf.Probe) error {
	fonts := theme.System()
	look := func(dark bool) *theme.Theme {
		accent := gfx.Hex(0x16807a)
		if dark {
			accent = gfx.Hex(0x1f9890)
		}
		return theme.For(dark, fonts).WithAccent(accent)
	}

	if path := os.Getenv("GESSO_PNG"); path != "" {
		// There is no event loop here, so do everything in order.
		now := func(fn func()) { fn() }
		a := gui.New(gui.Backend{Load: tailnet.Load, Go: now, Post: now})
		a.Root().SetTheme(look(os.Getenv("GESSO_APPEARANCE") != "light"))
		a.Refresh()
		return app.SavePNG(path, app.Render(a.Root(), width, height, 2))
	}

	var win *platform.Window
	a := gui.New(gui.Backend{
		Load: tailnet.Load,
		Go:   func(fn func()) { go fn() },
		Post: func(fn func()) {
			platform.Post(func() {
				fn()
				if win != nil {
					win.Invalidate()
				}
			})
		},
	})
	root := a.Root()
	root.SetTheme(look(platform.SystemDark()))
	// Ask for the machines while the window opens, so that they are usually
	// there for the first frame.
	a.Refresh()

	return platform.Run(platform.Options{
		Name: "Charon",
		Commands: []platform.Command{
			{Menu: platform.MenuView, Title: "Toggle Sidebar", Key: 'b', Mods: input.Command, Run: func() { a.ToggleSidebar(); win.Invalidate() }},
			{Menu: platform.MenuView, Title: "Refresh", Key: 'r', Mods: input.Command, Run: a.Refresh},
		},
		AppearanceChanged: func() {
			t := look(platform.SystemDark())
			root.SetTheme(t)
			win.SetAppearance(t.Dark, t.Color.Window)
			win.Invalidate()
		},
		Ready: func() {
			t := root.Theme()
			win = platform.OpenWindow(platform.WindowOptions{
				Title: "Charon", Width: width, Height: height, MinWidth: minWidth, MinHeight: minHeight,
				TallTitleBar: true, Background: t.Color.Window, Light: !t.Dark,
				Draw:  func(c *gfx.Canvas) { root.Draw(c); probe.Draw() },
				Event: func(ev input.Event) bool { return root.Dispatch(ev, win) },
				FirstFrame: func() {
					probe.FirstFrame(os.Stdout, nil, func() { platform.Post(platform.Quit) })
				},
				Closed: platform.Quit,
			})
			go func() {
				for range time.Tick(pollEvery) {
					platform.Post(a.Refresh)
				}
			}()
		},
	})
}
