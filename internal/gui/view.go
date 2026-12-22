package gui

import (
	"time"

	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/platform"
	"github.com/0xdsqr/gesso/svg"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
)

const (
	sidebarWidth = 264
	titleBar     = 2 * platform.TallTitleBarCentre
	rowHeight    = 32
	slide        = 160 * time.Millisecond
)

func icon(d string) *svg.Icon {
	return svg.MustParse(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + d + `</svg>`)
}

var (
	icSidebar = icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>`)
	kindIcons = [...]*svg.Icon{
		tailnet.Mac:   icon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`),
		tailnet.Linux: icon(`<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>`),
		tailnet.Other: icon(`<rect x="7" y="3" width="10" height="18" rx="2"/><path d="M11 18h2"/>`),
	}
)

func (a *App) view(cx *ui.Ctx) *ui.Node {
	t := cx.Theme()
	open := float32(1)
	if a.closed {
		open = 0
	}
	page := ui.Row().Grow(1)
	if w := cx.Animate("sidebar", open, slide) * sidebarWidth; w > 0 {
		// The sidebar keeps its width and slides out to the left.
		page.Add(ui.Row(a.sidebar(cx, t).W(sidebarWidth).Offset(w-sidebarWidth, 0)).W(w).Clip().Bg(t.Color.Surface), ui.Row().W(1).Bg(t.Color.Divider))
	}
	page.Add(a.main(t))
	// The button stays put beside the window controls, open or closed.
	return ui.Stack(page, a.toggle(cx, t).Offset(platform.TallTitleBarControlsEnd+t.Space.M, platform.TallTitleBarCentre-14)).Align(ui.Start)
}

func (a *App) toggle(cx *ui.Ctx, t *theme.Theme) *ui.Node {
	fg, bg, tip := t.Color.TextMuted, gfx.Color{}, "Close sidebar (⌘B)"
	if cx.Hovered("sidebar-toggle") {
		fg, bg = t.Color.Text, t.Color.Hover
	}
	if a.closed {
		tip = "Open sidebar (⌘B)"
	}
	return ui.Row(ui.Spacer(), ui.Icon(icSidebar, 16, fg), ui.Spacer()).
		Key("sidebar-toggle").W(28).H(28).Align(ui.Center).Radius(t.Radius.M).Bg(bg).OnClick(a.ToggleSidebar).Tooltip(tip)
}

func (a *App) sidebar(cx *ui.Ctx, t *theme.Theme) *ui.Node {
	var body *ui.Node
	switch {
	case len(a.rows) > 0:
		body = ui.List(len(a.rows), rowHeight, func(i int) *ui.Node { return a.row(cx, t, a.rows[i]) }).
			Key("machines").Pad(geom.Sym(0, t.Space.S))
	case a.err != nil:
		body = ui.Col(ui.Text(a.err.Error(), t.Type.Body, t.Color.TextMuted)).Pad(geom.Sym(0, t.Space.L))
	case a.loaded:
		body = ui.Col(ui.Text("No machines yet", t.Type.Body, t.Color.TextMuted)).Pad(geom.Sym(0, t.Space.L))
	default:
		body = ui.Col()
	}
	return ui.Col(ui.Row().H(titleBar).DragWindow(), body.Grow(1))
}

func (a *App) row(cx *ui.Ctx, t *theme.Theme, r row) *ui.Node {
	c := t.Color
	if r.machine < 0 {
		return ui.Row(ui.Label(r.heading, t.Type.SmallStrong, c.TextSubtle)).Align(ui.End).Pad(geom.Insets{Left: t.Space.S, Bottom: 6})
	}
	m := &a.machines[r.machine]
	bg, fg, ic, status := gfx.Color{}, c.Text, c.TextMuted, c.Success
	if !m.Online {
		fg, ic, status = c.TextSubtle, c.TextSubtle, c.Border
	}
	switch {
	case m.ID == a.selected:
		bg = c.Selected
	case cx.Hovered(r.key):
		bg = c.Hover
	}
	id := m.ID
	return ui.Row(
		ui.Icon(kindIcons[m.Kind], 15, ic),
		ui.Label(m.Name, t.Type.Body, fg).Grow(1),
		ui.Row().W(7).H(7).Radius(3.5).Bg(status),
	).Key(r.key).Gap(t.Space.S).Align(ui.Center).Pad(geom.Sym(0, t.Space.S)).Radius(t.Radius.M).Bg(bg).
		OnClick(func() { a.selected = id })
}

// main is the selected machine. Only its name, until its design is settled.
func (a *App) main(t *theme.Theme) *ui.Node {
	name := ""
	if m := a.current(); m != nil {
		name = m.Name
	}
	return ui.Col(
		ui.Row().H(titleBar).DragWindow(),
		ui.Spacer(),
		ui.Row(ui.Spacer(), ui.Label(name, t.Type.Title, t.Color.TextSubtle), ui.Spacer()),
		ui.Spacer(),
		ui.Row().H(titleBar),
	).Grow(1)
}
