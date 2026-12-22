// Command charon is a window onto your other machines.
//
// With GESSO_PNG=out.png it draws one frame to a file instead of opening a
// window.
package main

import (
	"fmt"
	"os"

	"github.com/0xdsqr/charon/internal/gui"
	"github.com/0xdsqr/gesso/app"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/platform"
)

func main() {
	a := gui.New()
	var win *platform.Window
	err := app.Run(a.Root(), app.Options{
		Title: "Charon", Width: 1040, Height: 680, MinWidth: 640, MinHeight: 400, TallTitleBar: true,
		Commands: []platform.Command{
			{Menu: platform.MenuView, Title: "Toggle Sidebar", Key: 'b', Mods: input.Command, Run: func() { a.ToggleSidebar(); win.Invalidate() }},
		},
		Ready: func(w *platform.Window) { win = w },
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "charon:", err)
		os.Exit(1)
	}
}
