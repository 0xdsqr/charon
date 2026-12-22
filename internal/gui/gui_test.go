package gui

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/theme"
)

var machines = []tailnet.Machine{
	{ID: "a", Name: "laptop", Online: true, Self: true},
	{ID: "b", Name: "studio", Online: true},
	{ID: "c", Name: "gateway", Kind: tailnet.Linux},
}

func open(load func(context.Context) ([]tailnet.Machine, error)) (*App, *gfx.Canvas) {
	now := func(fn func()) { fn() }
	a := New(Backend{Load: load, Go: now, Post: now})
	a.root.SetTheme(theme.For(true, theme.Fallback()))
	a.Refresh()
	c := gfx.NewCanvas(1040, 680, 1)
	a.root.Draw(c)
	return a, c
}

func some(context.Context) ([]tailnet.Machine, error) { return machines, nil }

func click(t *testing.T, a *App, c *gfx.Canvas, key string) {
	t.Helper()
	n := a.root.Find(key)
	if n == nil {
		t.Fatalf("no node %q", key)
	}
	f := n.Frame()
	p := geom.Point{X: f.X + f.W/2, Y: f.Y + f.H/2}
	for _, k := range []input.Kind{input.MouseMove, input.MouseDown, input.MouseUp} {
		a.root.Handle(input.Event{Kind: k, Pos: p, Clicks: 1})
		a.root.Draw(c)
	}
}

func TestSelect(t *testing.T) {
	a, c := open(some)
	if a.selected != "a" {
		t.Errorf("starts on %q", a.selected)
	}
	click(t, a, c, "machine:c")
	if a.selected != "c" {
		t.Errorf("selected %q after a click", a.selected)
	}
}

func TestToggleSidebar(t *testing.T) {
	a, c := open(some)
	button := a.root.Find("sidebar-toggle").Frame()
	click(t, a, c, "sidebar-toggle")
	for start := time.Now(); a.root.Find("machine:b") != nil; a.root.Draw(c) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the sidebar never closed")
		}
	}
	if got := a.root.Find("sidebar-toggle").Frame(); got != button {
		t.Errorf("the button moved from %v to %v", button, got)
	}
	if !a.root.WindowDragAt(geom.Point{X: 500, Y: 20}) {
		t.Error("the title bar does not drag the window")
	}
	click(t, a, c, "sidebar-toggle")
	time.Sleep(2 * slide)
	a.root.Draw(c)
	if a.root.Find("machine:b") == nil {
		t.Error("the sidebar did not open again")
	}
}

func TestFailedRefreshKeepsMachines(t *testing.T) {
	var err error
	a, c := open(func(context.Context) ([]tailnet.Machine, error) { return machines, err })
	err = errors.New("Tailscale is turned off")
	a.Refresh()
	a.root.Draw(c)
	if a.root.Find("machine:b") == nil || a.err == nil {
		t.Errorf("machines gone, or no error: %v", a.err)
	}
}

func BenchmarkFrame(b *testing.B) {
	a, _ := open(some)
	c := gfx.NewCanvas(2080, 1360, 2)
	a.root.Draw(c)
	b.ReportAllocs()
	for b.Loop() {
		a.root.RepaintAll()
		a.root.Draw(c)
	}
}
