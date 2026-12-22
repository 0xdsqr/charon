// Package gui is Charon's window: a sidebar that can be closed, and the main
// area beside it.
package gui

import "github.com/0xdsqr/gesso/ui"

// App is the window's state. Use it only on the main goroutine.
type App struct {
	root   *ui.Root
	closed bool // the sidebar
}

// New returns the window's state.
func New() *App {
	a := &App{}
	a.root = ui.NewRoot(a.view)
	return a
}

// Root returns the interface to draw.
func (a *App) Root() *ui.Root { return a.root }

// ToggleSidebar closes the sidebar, or opens it again.
func (a *App) ToggleSidebar() { a.closed = !a.closed }
