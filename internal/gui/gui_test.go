package gui

import (
	"testing"
	"time"

	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/theme"
)

func TestToggleSidebar(t *testing.T) {
	a := New()
	a.root.SetTheme(theme.For(true, theme.Fallback()))
	c := gfx.NewCanvas(1040, 680, 1)
	a.root.Draw(c)
	button := a.root.Find("sidebar-toggle").Frame()
	click := func() {
		p := geom.Point{X: button.X + button.W/2, Y: button.Y + button.H/2}
		for _, k := range []input.Kind{input.MouseMove, input.MouseDown, input.MouseUp} {
			a.root.Handle(input.Event{Kind: k, Pos: p, Clicks: 1})
			a.root.Draw(c)
		}
	}
	settle := func(open bool) {
		t.Helper()
		for start := time.Now(); a.root.Animating() || (a.root.Find("sidebar") != nil) != open; a.root.Draw(c) {
			if time.Since(start) > 5*time.Second {
				t.Fatalf("the sidebar never settled, want open = %v", open)
			}
		}
	}

	settle(true)
	click()
	settle(false)
	if got := a.root.Find("sidebar-toggle").Frame(); got != button {
		t.Errorf("the button moved from %v to %v", button, got)
	}
	if !a.root.WindowDragAt(geom.Point{X: 500, Y: 20}) {
		t.Error("the title bar does not drag the window")
	}
	click()
	settle(true)
}
