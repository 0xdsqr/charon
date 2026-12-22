// Command charon is a window onto your other machines.
//
//	charon         open the window
//	charon host    let your other machines control this Mac
//
// With GESSO_PNG=out.png it draws one frame to a file instead of opening a
// window.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/gui"
	"github.com/0xdsqr/charon/internal/host"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/app"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/platform"
)

// pollEvery is how often the files and the tailnet are read again.
const pollEvery = 15 * time.Second

func main() {
	run := window
	switch args := os.Args[1:]; {
	case len(args) == 1 && args[0] == "host":
		run = serve
	case len(args) > 0:
		fmt.Fprintln(os.Stderr, "usage: charon [host]")
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "charon:", err)
		os.Exit(1)
	}
}

// serve is charon host.
func serve() error {
	store, err := config.Default()
	if err != nil {
		return err
	}
	// Don't guess who is allowed from a file that does not read well.
	conf, err := store.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return host.Run(ctx, conf.Allow, log.New(os.Stderr, "", log.LstdFlags).Printf)
}

func window() error {
	store, err := config.Default()
	if err != nil {
		return err
	}
	var win *platform.Window
	redraw := func() {
		if win != nil {
			win.Invalidate()
		}
	}
	b := gui.Backend{
		Store: store, Tailnet: tailnet.Load,
		Check: func(ctx context.Context, m tailnet.Machine) error { return host.Check(ctx, m.Addr) },
		Go:    func(fn func()) { go fn() },
		Post:  func(fn func()) { platform.Post(func() { fn(); redraw() }) },
	}
	if os.Getenv("GESSO_PNG") != "" {
		// There is no event loop then, so do everything in order.
		now := func(fn func()) { fn() }
		b.Go, b.Post = now, now
	}
	a := gui.New(b)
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
			view("Add Machine…", 'n', a.Add),
			view("Refresh", 'r', a.Refresh),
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
