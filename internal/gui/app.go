// Package gui is Charon's window: the machines in a sidebar that can be
// closed, and the one selected beside it.
package gui

import (
	"context"

	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/ui"
)

// Backend is what the window needs from the world.
type Backend struct {
	// Load lists the machines. It is called in the background.
	Load func(ctx context.Context) ([]tailnet.Machine, error)
	// Go runs fn in the background.
	Go func(fn func())
	// Post runs fn on the main goroutine and then redraws.
	Post func(fn func())
}

// row is a line of the sidebar: a section heading, or a machine.
type row struct {
	key     string
	heading string
	machine int
}

// App is the window's state. Use it only on the main goroutine.
type App struct {
	b    Backend
	root *ui.Root

	machines []tailnet.Machine
	rows     []row
	selected string
	closed   bool // the sidebar

	err     error
	loaded  bool
	loading bool
}

// New returns the window's state. Call Refresh to load the machines.
func New(b Backend) *App {
	a := &App{b: b}
	a.root = ui.NewRoot(a.view)
	return a
}

// Root returns the interface to draw.
func (a *App) Root() *ui.Root { return a.root }

// ToggleSidebar closes the sidebar, or opens it again.
func (a *App) ToggleSidebar() { a.closed = !a.closed }

// Refresh loads the machines again.
func (a *App) Refresh() {
	if a.loading {
		return
	}
	a.loading = true
	a.b.Go(func() {
		ms, err := a.b.Load(context.Background())
		a.b.Post(func() { a.set(ms, err) })
	})
}

var headings = [...]string{tailnet.Mac: "Macs", tailnet.Linux: "Linux", tailnet.Other: "Other"}

func (a *App) set(ms []tailnet.Machine, err error) {
	a.loading, a.loaded, a.err = false, true, err
	if err != nil {
		return // keep showing the machines from before
	}
	a.machines, a.rows = ms, a.rows[:0]
	last := -1
	for i, m := range ms {
		if int(m.Kind) != last {
			last = int(m.Kind)
			a.rows = append(a.rows, row{heading: headings[m.Kind], machine: -1})
		}
		a.rows = append(a.rows, row{key: "machine:" + m.ID, machine: i})
	}
	if a.current() == nil {
		a.selected = ""
		if len(ms) > 0 {
			a.selected = ms[0].ID
		}
	}
}

func (a *App) current() *tailnet.Machine {
	for i := range a.machines {
		if a.machines[i].ID == a.selected {
			return &a.machines[i]
		}
	}
	return nil
}
