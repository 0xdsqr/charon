package gui

import (
	"strconv"
	"strings"
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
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
	icClose   = icon(`<path d="M7 7l10 10M17 7L7 17"/>`)
	icBlocks  = icon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M12 5v14"/>`)
	icSettle  = icon(`<path d="M5 12.5l4.5 4.5L19 7.5"/>`)
	icRight   = icon(`<path d="M9 6l6 6-6 6"/>`)
	icDown    = icon(`<path d="M6 9l6 6 6-6"/>`)
	icLock    = icon(`<rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>`)
	kindIcons = [...]*svg.Icon{
		tailnet.Mac:   icon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`),
		tailnet.Linux: icon(`<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>`),
		tailnet.Other: icon(`<rect x="7" y="3" width="10" height="18" rx="2"/><path d="M11 18h2"/>`),
	}
)

func (a *App) view(cx *ui.Ctx) *ui.Node {
	t := cx.Theme()
	if a.rename != nil && a.rename.begun && !cx.Focused(renameKey) {
		a.stopRenaming(true) // the user went on to something else
	}
	open := float32(1)
	if a.closed {
		open = 0
	}
	page := ui.Row().Grow(1)
	left := float32(0) // where the rest starts
	if w := cx.Animate("sidebar", open, slide) * sidebarWidth; w > 0 {
		// The sidebar keeps its width and slides out to the left.
		page.Add(
			ui.Row(a.sidebar(cx, t).W(sidebarWidth).Offset(w-sidebarWidth, 0)).Key("sidebar").W(w).Clip().Bg(t.Color.Surface),
			ui.Row().W(1).Bg(t.Color.Divider),
		)
		left = w + 1
	}
	if a.current != nil {
		page.Add(a.sessionView(cx, t, a.current, left))
	} else {
		page.Add(a.content(cx, t))
	}
	a.overlays(cx, t)

	tip := "Close sidebar"
	if a.closed {
		tip = "Open sidebar"
	}
	// The button stays put beside the window controls, open or closed.
	toggle := iconButton(cx, t, "sidebar-toggle", icSidebar, a.ToggleSidebar).Tooltip(a.tip(tip, keys.ToggleSidebar)).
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
	var rows []func() *ui.Node
	for i := range a.machines {
		m := &a.machines[i]
		rows = append(rows, func() *ui.Node { return a.row(cx, t, m) })
		for _, s := range a.activeOn(m.Name) {
			rows = append(rows, func() *ui.Node { return a.sessionRow(cx, t, s) })
		}
	}
	if done := a.settled(); len(done) > 0 {
		rows = append(rows, func() *ui.Node { return a.settledHead(cx, t, len(done)) })
		for _, s := range done {
			if a.settledOpen {
				rows = append(rows, func() *ui.Node { return a.sessionRow(cx, t, s) })
			}
		}
	}
	var body *ui.Node
	if len(rows) > 0 {
		body = ui.List(len(rows), rowHeight, func(i int) *ui.Node { return rows[i]() }).
			Key("machines").Pad(geom.Sym(0, t.Space.S))
	} else {
		body = ui.Col(
			ui.Text("Add a host, then open terminals and screens on it.", t.Type.Body, c.TextMuted),
			ui.Row(widget.Button{Label: "Add host"}.Node(cx, "add-first", a.Add)),
		).Gap(t.Space.M).Pad(geom.Sym(t.Space.S, t.Space.L))
	}
	col := ui.Col(
		ui.Row().H(titleBar).DragWindow(),
		ui.Row(
			ui.Label("Hosts", t.Type.SmallStrong, c.TextSubtle).Grow(1),
			iconButton(cx, t, "add", icAdd, a.Add).Tooltip(a.tip("Add host", keys.AddHost)),
		).H(rowHeight).Align(ui.Center).Pad(geom.Insets{Left: t.Space.L, Right: t.Space.S + 2}),
		body.Grow(1),
	)
	for _, err := range []error{a.confErr, a.keyErr, a.tailErr} {
		if err != nil {
			col.Add(ui.Col(ui.Text(err.Error(), t.Type.Small, c.Warning)).Pad(geom.Sym(t.Space.M, t.Space.L)))
		}
	}
	return col
}

// row is a host in the sidebar.
func (a *App) row(cx *ui.Ctx, t *theme.Theme, m *machine) *ui.Node {
	c, name, newKey := t.Color, m.Name, "new:"+m.Name
	bg, fg, ic, dot := gfx.Color{}, c.Text, c.TextMuted, gfx.Color{}
	switch m.status {
	case online, thisMac:
		dot = c.Success
	case offline, missing:
		fg, ic, dot = c.TextSubtle, c.TextSubtle, c.Border
	}
	switch {
	case name == a.selected && a.current == nil:
		bg = c.Selected
	case cx.Hovered(m.key), cx.Hovered(newKey), a.menu != nil && a.menu.host == name && a.menu.session == nil:
		bg = c.Hover
	}
	newTip := "New session"
	if name == a.selected { // the key is for the selected host
		newTip = a.tip(newTip, keys.NewSession)
	}
	return ui.Row(
		ui.Icon(kindIcons[m.kind], 15, ic),
		ui.Label(name, t.Type.Body, fg).Grow(1),
		ui.Row().W(7).H(7).Radius(3.5).Bg(dot),
		iconButton(cx, t, newKey, icAdd, func() {
			f := a.root.Find(newKey).Frame()
			a.check(name)
			a.menu = &menu{host: name, onlyNew: true, at: geom.Point{X: f.X, Y: f.Y + f.H}}
		}).Tooltip(newTip),
	).Key(m.key).Gap(t.Space.S).Align(ui.Center).Pad(geom.Insets{Left: t.Space.S, Right: 2}).Radius(t.Radius.M).Bg(bg).
		OnClick(func() { a.choose(name) }).
		OnContextMenu(func(p geom.Point) { a.check(name); a.menu = &menu{host: name, at: p} })
}

// sessionRow is a session in the sidebar, set in under its host.
func (a *App) sessionRow(cx *ui.Ctx, t *theme.Theme, s *session) *ui.Node {
	c, key := t.Color, s.key()
	closeKey, settleKey := key+":close", key+":settle"
	bg, fg := gfx.Color{}, c.TextMuted
	hovered := cx.Hovered(key) || cx.Hovered(closeKey) || cx.Hovered(settleKey)
	switch {
	case s == a.current:
		bg, fg = c.Selected, c.Text
	case s.settled:
		fg = c.TextSubtle
	}
	if s != a.current && (hovered || a.menu != nil && a.menu.session == s) {
		bg = c.Hover
	}
	ic := fg
	if s.failed() {
		ic = c.Warning
	}
	pad := geom.Insets{Left: t.Space.S + 15 + t.Space.S, Right: 2}
	if s.settled {
		pad.Left = t.Space.S
	}
	row := ui.Row(ui.Icon(s.icon(), 14, ic)).Key(key).Align(ui.Center).Pad(pad).Radius(t.Radius.M).Bg(bg)
	gap := func() *ui.Node { return ui.Row().W(t.Space.S) }
	row.Add(gap())
	if a.rename != nil && a.rename.session == s {
		finish := func(keep bool) { a.stopRenaming(keep); a.focusTerminal = true }
		name := widget.TextInput{Field: &a.rename.field, Placeholder: s.focus.title(), OnSubmit: func(string) { finish(true) }}
		if !a.rename.begun {
			a.rename.begun = true
			cx.Focus(renameKey)
		}
		return row.Add(name.Node(cx, renameKey).Grow(1)).OnKey(func(ev input.Event) bool {
			if ev.Key != input.KeyEscape {
				return false
			}
			finish(false)
			return true
		})
	}
	row.Add(ui.Label(s.title(), t.Type.Body, fg).Grow(1))
	switch {
	case s.settled:
		row.Add(ui.Label(s.host, t.Type.Small, c.TextSubtle), gap())
	case hovered:
		row.Add(iconButton(cx, t, settleKey, icSettle, func() { a.settle(s) }).Tooltip("Settle"))
	}
	row.Add(iconButton(cx, t, closeKey, icClose, func() { a.close(s) }).Tooltip("Close"))
	return row.
		OnClick(func() { a.show(s) }).
		OnDoubleClick(func() { a.startRenaming(s) }).
		OnContextMenu(func(p geom.Point) { a.menu = &menu{host: s.host, session: s, at: p} })
}

// settledHead opens and closes the list of settled sessions.
func (a *App) settledHead(cx *ui.Ctx, t *theme.Theme, count int) *ui.Node {
	const key = "settled"
	c, chevron := t.Color, icRight
	if a.settledOpen {
		chevron = icDown
	}
	fg := c.TextSubtle
	if cx.Hovered(key) {
		fg = c.Text
	}
	return ui.Row(
		ui.Label("Settled", t.Type.SmallStrong, fg),
		ui.Label(strconv.Itoa(count), t.Type.Small, c.TextSubtle).Grow(1),
		ui.Icon(chevron, 14, fg),
	).Key(key).Gap(t.Space.S).Align(ui.Center).Pad(geom.Insets{Left: t.Space.S, Right: t.Space.S + 1}).
		OnClick(func() { a.settledOpen = !a.settledOpen })
}

// content is the selected host, with what can be opened on it.
func (a *App) content(cx *ui.Ctx, t *theme.Theme) *ui.Node {
	const width = 340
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
	list := ui.Col().W(width).Gap(t.Space.S)
	for k := range kinds {
		list.Add(a.choice(cx, t, m, kind(k)))
	}
	return col.Add(
		ui.Spacer(),
		ui.Col(
			centre(ui.Label(m.Name, t.Type.Title, c.Text)),
			centre(ui.Label(about, t.Type.Body, c.TextMuted)),
			centre(list).Pad(geom.Insets{Top: t.Space.L}),
		).Gap(t.Space.XS),
		ui.Spacer(),
		ui.Row().H(titleBar),
	)
}

// choice is a kind of session to open on a host.
func (a *App) choice(cx *ui.Ctx, t *theme.Theme, m *machine, k kind) *ui.Node {
	c, key := t.Color, "open:"+kinds[k].name
	about, ok := a.can(m, k)
	fg, ic, bg := c.Text, c.Accent, c.Surface
	switch {
	case !ok:
		fg, ic, bg = c.TextSubtle, c.TextSubtle, gfx.Color{}
	case cx.Hovered(key):
		bg = c.Raised
	}
	n := ui.Row(
		ui.Icon(kinds[k].icon, 20, ic),
		ui.Col(
			ui.Label(kinds[k].name, t.Type.Strong, fg),
			ui.Label(about, t.Type.Small, c.TextSubtle),
		).Gap(2).Grow(1),
	).Key(key).H(60).Gap(t.Space.M).Align(ui.Center).Pad(geom.Sym(0, t.Space.L)).Radius(t.Radius.L).Bg(bg).Border(1, c.Divider)
	if ok {
		name := m.Name
		n.OnClick(func() {
			if m := a.find(name); m != nil {
				a.open(m, k)
			}
		})
	}
	return n
}

func (a *App) overlays(cx *ui.Ctx, t *theme.Theme) {
	if a.menu != nil {
		a.showMenu(cx, a.menu)
	}
	if a.form != nil {
		a.showForm(cx, t)
	}
	if a.remove != "" {
		cancel := func() { a.remove, a.failed = "", "" }
		message := "It only leaves this list. Nothing changes on the machine."
		if len(a.sessionsOn(a.remove)) > 0 {
			message = "What is open on it closes. Nothing else changes on the machine."
		}
		var why *ui.Node
		if a.failed != "" {
			why = ui.Text(a.failed, t.Type.Small, t.Color.Danger)
		}
		widget.Dialog{
			Title: "Remove " + a.remove + "?", Message: message, Body: why,
			Actions: []*ui.Node{
				widget.Button{Label: "Cancel"}.Node(cx, "remove-cancel", cancel),
				widget.Button{Label: "Remove", Kind: widget.Danger}.Node(cx, "remove-ok", a.removeNow),
			},
		}.Show(cx, "remove", cancel)
	}
}

// menu is one that is open in the sidebar.
type menu struct {
	host     string
	session  *session // or nil for the host's own
	onlyNew  bool     // only what can be opened
	beside   bool     // the same, but in the session in the window
	fromKeys bool     // opened from the keyboard, so Return takes the first item
	at       geom.Point
}

func (a *App) showMenu(cx *ui.Ctx, open *menu) {
	done := func() { a.menu = nil }
	dismiss := func() { a.menu, a.focusTerminal = nil, true }
	var items []widget.MenuItem
	if s := open.session; s != nil {
		rename, settle := "", "" // the keys are for the session in the window
		if s == a.current {
			rename = a.keys[keys.RenameSession].Symbols()
			settle = a.keys[keys.SettleSession].Symbols()
		}
		items = []widget.MenuItem{
			{Label: "Rename…", Shortcut: rename, Run: func() { a.startRenaming(s) }},
			{Label: "Settle", Shortcut: settle, Run: func() { a.settle(s) }},
			{Label: "Close", Run: func() { a.close(s) }},
		}
		if s.settled {
			items[1] = widget.MenuItem{Label: "Take back", Run: func() { a.show(s) }}
		}
	} else if m := a.find(open.host); m != nil {
		items = a.hostItems(cx, *m, open)
	}
	cx.Overlay(ui.Overlay{At: geom.Rect{X: open.at.X, Y: open.at.Y}, Place: ui.Below, OnDismiss: dismiss}, func() *ui.Node {
		return widget.Menu{Width: 210, Items: items, StartFirst: open.fromKeys}.Node(cx, "machine-menu", done)
	})
}

func (a *App) hostItems(cx *ui.Ctx, m machine, open *menu) []widget.MenuItem {
	var items []widget.MenuItem
	for i := range kinds {
		k := kind(i)
		_, ok := a.can(&m, k)
		it := widget.MenuItem{Label: "New " + strings.ToLower(kinds[k].name), Disabled: !ok, Icon: menuIcon(kinds[k].icon), Run: func() { a.open(&m, k) }}
		if open.beside {
			it.Label = kinds[k].name
			it.Run = func() { a.NewBlock(k, false) }
		}
		switch {
		case k == chatKind:
			it.Shortcut = "Later"
		case k == terminalKind && open.beside:
			it.Shortcut = a.keys[keys.NewTerminal].Symbols()
		case k == screenKind && open.beside:
			it.Shortcut = a.keys[keys.NewScreen].Symbols()
		}
		items = append(items, it)
	}
	if open.onlyNew || open.beside {
		return items
	}
	items = append(items, widget.MenuItem{Separator: true})
	if m.Locked {
		items = append(items, widget.MenuItem{Label: "Set in your config file", Icon: menuIcon(icLock), Disabled: true})
	}
	return append(items,
		widget.MenuItem{Label: "Edit…", Disabled: m.Locked, Run: func() { a.edit(&m) }},
		widget.MenuItem{Label: "Copy as Nix", Run: func() {
			if set := cx.Clipboard().Set; set != nil {
				set(m.Nix())
			}
		}},
		widget.MenuItem{Separator: true},
		widget.MenuItem{Label: "Remove", Danger: true, Disabled: m.Locked, Run: func() { a.remove = m.Name }},
	)
}

func menuIcon(ic *svg.Icon) func(*gfx.Canvas, geom.Rect, gfx.Color) {
	return func(c *gfx.Canvas, r geom.Rect, col gfx.Color) { ic.Draw(c, r, col) }
}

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
	body.Add(
		field("Name", widget.TextInput{Field: &f.name, Placeholder: "What to call it", OnChange: func(s string) { f.named, f.err = s != "", "" }, OnSubmit: submit}.Node(cx, "form-name")),
	)
	if f.err != "" {
		body.Add(ui.Text(f.err, t.Type.Small, c.Danger))
	}
	title, ok := "Add host", "Add"
	if f.old != "" {
		title, ok = "Edit "+f.old, "Save"
	}
	widget.Dialog{Title: title, Body: body, Actions: []*ui.Node{
		widget.Button{Label: "Cancel"}.Node(cx, "form-cancel", cancel),
		widget.Button{Label: ok, Kind: widget.Primary}.Node(cx, "form-ok", a.save),
	}}.Show(cx, "form", cancel)
}
