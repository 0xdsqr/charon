package gui

import (
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/platform"
	"github.com/0xdsqr/gesso/svg"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
	"github.com/0xdsqr/gesso/widget"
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
	icAdd     = icon(`<path d="M12 5v14M5 12h14"/>`)
	icLock    = icon(`<rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>`)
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
		page.Add(
			ui.Row(a.sidebar(cx, t).W(sidebarWidth).Offset(w-sidebarWidth, 0)).Key("sidebar").W(w).Clip().Bg(t.Color.Surface),
			ui.Row().W(1).Bg(t.Color.Divider),
		)
	}
	m := a.find(a.selected)
	switch {
	case a.watched != nil:
		page.Add(a.watchView(cx, t))
	case m != nil && a.terminals[m.Name] != nil:
		page.Add(a.terminalView(cx, t, m, a.terminals[m.Name]))
	default:
		page.Add(a.content(cx, t))
	}
	a.overlays(cx, t)

	tip := "Close sidebar (⌘B)"
	if a.closed {
		tip = "Open sidebar (⌘B)"
	}
	// The button stays put beside the window controls, open or closed.
	toggle := iconButton(cx, t, "sidebar-toggle", icSidebar, a.ToggleSidebar).Tooltip(tip).
		Offset(platform.TallTitleBarControlsEnd+t.Space.M, platform.TallTitleBarCentre-14)
	return ui.Stack(page, toggle).Align(ui.Start)
}

func iconButton(cx *ui.Ctx, t *theme.Theme, key string, ic *svg.Icon, click func()) *ui.Node {
	fg, bg := t.Color.TextMuted, gfx.Color{}
	if cx.Hovered(key) {
		fg, bg = t.Color.Text, t.Color.Hover
	}
	return ui.Row(ui.Spacer(), ui.Icon(ic, 16, fg), ui.Spacer()).
		Key(key).W(28).H(28).Align(ui.Center).Radius(t.Radius.M).Bg(bg).OnClick(click)
}

func (a *App) sidebar(cx *ui.Ctx, t *theme.Theme) *ui.Node {
	c := t.Color
	var body *ui.Node
	if len(a.machines) > 0 {
		body = ui.List(len(a.machines), rowHeight, func(i int) *ui.Node { return a.row(cx, t, &a.machines[i]) }).
			Key("machines").Pad(geom.Sym(0, t.Space.S))
	} else {
		body = ui.Col(
			ui.Text("Add a machine and it shows up here.", t.Type.Body, c.TextMuted),
			ui.Row(widget.Button{Label: "Add machine"}.Node(cx, "add-first", a.Add)),
		).Gap(t.Space.M).Pad(geom.Sym(t.Space.S, t.Space.L))
	}
	col := ui.Col(
		ui.Row().H(titleBar).DragWindow(),
		ui.Row(
			ui.Label("Machines", t.Type.SmallStrong, c.TextSubtle).Grow(1),
			iconButton(cx, t, "add", icAdd, a.Add).Tooltip("Add machine (⌘N)"),
		).H(rowHeight).Align(ui.Center).Pad(geom.Insets{Left: t.Space.L, Right: t.Space.S}),
		body.Grow(1),
	)
	for _, err := range []error{a.confErr, a.tailErr} {
		if err != nil {
			col.Add(ui.Col(ui.Text(err.Error(), t.Type.Small, c.Warning)).Pad(geom.Sym(t.Space.M, t.Space.L)))
		}
	}
	return col
}

func (a *App) row(cx *ui.Ctx, t *theme.Theme, m *machine) *ui.Node {
	c := t.Color
	bg, fg, ic, dot := gfx.Color{}, c.Text, c.TextMuted, gfx.Color{}
	switch m.status {
	case online, thisMac:
		dot = c.Success
	case offline, missing:
		fg, ic, dot = c.TextSubtle, c.TextSubtle, c.Border
	}
	switch {
	case m.Name == a.selected && (a.watched == nil || a.watched.id != thisMacID):
		bg = c.Selected
	case cx.Hovered(m.key), m.Name == a.menu:
		bg = c.Hover
	}
	name := m.Name
	return ui.Row(
		ui.Icon(kindIcons[m.kind], 15, ic),
		ui.Label(m.Name, t.Type.Body, fg).Grow(1),
		ui.Row().W(7).H(7).Radius(3.5).Bg(dot),
	).Key(m.key).Gap(t.Space.S).Align(ui.Center).Pad(geom.Sym(0, t.Space.S)).Radius(t.Radius.M).Bg(bg).
		OnClick(func() { a.choose(name) }).
		OnContextMenu(func(p geom.Point) { a.menu, a.menuAt = name, p })
}

// content is the selected machine, before it is opened.
func (a *App) content(cx *ui.Ctx, t *theme.Theme) *ui.Node {
	c := t.Color
	col := ui.Col(ui.Row().H(titleBar).DragWindow()).Grow(1)
	m := a.find(a.selected)
	if m == nil {
		return col
	}
	centre := func(n *ui.Node) *ui.Node { return ui.Row(ui.Spacer(), n, ui.Spacer()) }
	about := m.Host
	if s := m.status.String(); s != "" {
		about += ", " + s
	}
	words := ui.Col(centre(ui.Label(m.Name, t.Type.Title, c.Text)), centre(ui.Label(about, t.Type.Body, c.TextMuted))).Gap(t.Space.XS)
	buttons := ui.Row().Gap(t.Space.S)
	if m.status == online && m.tail != nil {
		if k := a.checks[m.tail.ID]; k != nil && k.done {
			s, col := "Ready to connect", c.Success
			if k.err != nil {
				s, col = k.err.Error(), c.TextSubtle
			}
			words.Add(centre(ui.Label(s, t.Type.Body, col)))
			if k.err == nil {
				buttons.Add(widget.Button{Label: "Connect", Kind: widget.Primary}.Node(cx, "connect", func() { a.watch(m) }))
			}
		}
	}
	if canTerminal(m) {
		b := widget.Button{Label: "Terminal"}
		if m.Open == config.Terminal {
			b = widget.Button{Label: "Connect", Kind: widget.Primary}
		}
		buttons.Add(b.Node(cx, "terminal-open", func() { a.openTerminal(m) }))
	}
	words.Add(centre(buttons).Pad(geom.Insets{Top: t.Space.M}))
	return col.Add(
		ui.Spacer(),
		words,
		ui.Spacer(),
		ui.Row().H(titleBar),
	)
}

func (a *App) overlays(cx *ui.Ctx, t *theme.Theme) {
	if m := a.find(a.menu); m != nil {
		a.showMenu(cx, m)
	}
	if a.form != nil {
		a.showForm(cx, t)
	}
	if a.remove != "" {
		cancel := func() { a.remove, a.failed = "", "" }
		var why *ui.Node
		if a.failed != "" {
			why = ui.Text(a.failed, t.Type.Small, t.Color.Danger)
		}
		widget.Dialog{
			Title: "Remove " + a.remove + "?", Message: "It only leaves this list. Nothing changes on the machine.", Body: why,
			Actions: []*ui.Node{
				widget.Button{Label: "Cancel"}.Node(cx, "remove-cancel", cancel),
				widget.Button{Label: "Remove", Kind: widget.Danger}.Node(cx, "remove-ok", a.removeNow),
			},
		}.Show(cx, "remove", cancel)
	}
}

func (a *App) showMenu(cx *ui.Ctx, m *machine) {
	target := *m
	done := func() { a.menu = "" }
	items := []widget.MenuItem{
		{Label: "Edit…", Disabled: m.Locked, Run: func() { a.edit(&target) }},
		{Label: "Copy as Nix", Run: func() {
			if set := cx.Clipboard().Set; set != nil {
				set(target.Nix())
			}
		}},
		{Separator: true},
		{Label: "Remove", Danger: true, Disabled: m.Locked, Run: func() { a.remove = target.Name }},
	}
	if m.Locked {
		items = append([]widget.MenuItem{{Label: "Set in your config file", Icon: lockIcon, Disabled: true}, {Separator: true}}, items...)
	}
	cx.Overlay(ui.Overlay{At: geom.Rect{X: a.menuAt.X, Y: a.menuAt.Y}, Place: ui.Below, OnDismiss: done}, func() *ui.Node {
		return widget.Menu{Width: 210, Items: items}.Node(cx, "machine-menu", done)
	})
}

func lockIcon(c *gfx.Canvas, r geom.Rect, col gfx.Color) { icLock.Draw(c, r, col) }

func (a *App) showForm(cx *ui.Ctx, t *theme.Theme) {
	c, f := t.Color, a.form
	cancel := func() { a.form = nil }
	submit := func(string) { a.save() }
	field := func(label string, n *ui.Node) *ui.Node {
		return ui.Col(ui.Label(label, t.Type.SmallStrong, c.TextMuted), n).Gap(6)
	}
	hostHint := "Name or address on your tailnet"
	if a.conf.Network == config.Any {
		hostHint = "Host name or address"
	}
	body := ui.Col(field("Host", widget.TextInput{Field: &f.host, Placeholder: hostHint, OnChange: f.hostChanged, OnSubmit: submit}.Node(cx, "form-host"))).Gap(t.Space.M)
	if found := a.suggestions(); len(found) > 0 {
		list := ui.Col()
		for _, m := range found {
			key := "suggest:" + m.ID
			bg, fg := gfx.Color{}, c.Text
			if cx.Hovered(key) {
				bg = c.Hover
			}
			if !m.Online {
				fg = c.TextSubtle
			}
			list.Add(ui.Row(ui.Icon(kindIcons[m.Kind], 14, c.TextMuted), ui.Label(m.Name, t.Type.Body, fg).Grow(1)).
				Key(key).H(28).Gap(t.Space.S).Align(ui.Center).Pad(geom.Sym(0, t.Space.S)).Radius(t.Radius.M).Bg(bg).
				OnClick(func() { f.choose(m); a.root.Focus("form-host") }))
		}
		body.Add(list)
	}
	way := 0
	if f.terminal {
		way = 1
	}
	body.Add(
		field("Name", widget.TextInput{Field: &f.name, Placeholder: "What to call it", OnChange: func(s string) { f.named, f.err = s != "", "" }, OnSubmit: submit}.Node(cx, "form-name")),
		field("Opens as", ui.Row(widget.Segmented{Options: []string{"Screen", "Terminal"}, Selected: way}.Node(cx, "form-open", func(i int) { f.terminal = i == 1 }))),
	)
	if f.err != "" {
		body.Add(ui.Text(f.err, t.Type.Small, c.Danger))
	}
	title, ok := "Add machine", "Add"
	if f.old != "" {
		title, ok = "Edit "+f.old, "Save"
	}
	widget.Dialog{Title: title, Body: body, Actions: []*ui.Node{
		widget.Button{Label: "Cancel"}.Node(cx, "form-cancel", cancel),
		widget.Button{Label: ok, Kind: widget.Primary}.Node(cx, "form-ok", a.save),
	}}.Show(cx, "form", cancel)
}
