package gui

import (
	"time"

	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/platform"
	"github.com/0xdsqr/gesso/svg"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
)

const (
	sidebarWidth = 264
	titleBar     = 2 * platform.TallTitleBarCentre
	slide        = 160 * time.Millisecond
)

var icSidebar = svg.MustParse(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/></svg>`)

func (a *App) view(cx *ui.Ctx) *ui.Node {
	t := cx.Theme()
	open := float32(1)
	if a.closed {
		open = 0
	}
	page := ui.Row().Grow(1)
	if w := cx.Animate("sidebar", open, slide) * sidebarWidth; w > 0 {
		// The sidebar keeps its width and slides out to the left.
		page.Add(
			ui.Row(sidebar().W(sidebarWidth).Offset(w-sidebarWidth, 0)).Key("sidebar").W(w).Clip().Bg(t.Color.Surface),
			ui.Row().W(1).Bg(t.Color.Divider),
		)
	}
	page.Add(content())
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

func sidebar() *ui.Node { return ui.Col(ui.Row().H(titleBar).DragWindow()) }

func content() *ui.Node { return ui.Col(ui.Row().H(titleBar).DragWindow()).Grow(1) }
