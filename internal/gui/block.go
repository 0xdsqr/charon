package gui

import (
	"slices"
	"strconv"

	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/svg"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
	"github.com/0xdsqr/gesso/widget"
)

// kind is what a block is.
type kind uint8

const (
	terminalKind kind = iota
	screenKind
	chatKind // a coding agent; can't be opened yet
)

var kinds = [...]struct {
	name string
	icon *svg.Icon
}{
	terminalKind: {"Terminal", icon(`<path d="M5 7l5 5-5 5M13 17h6"/>`)},
	screenKind:   {"Screen", icon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`)},
	chatKind:     {"Chat", icon(`<path d="M20 12a8 8 0 0 1-8 8H4l2-3a8 8 0 1 1 14-5z"/>`)},
}

const (
	headHeight = 32 // the top of a block that has others beside it
	dividerW   = 5
	narrowest  = 120 // that a block can be dragged to
)

// block is one of the things side by side in a session.
type block struct {
	id      uint64
	kind    kind
	session *session
	share   float32 // of the width, as against the others'
	term    *terminal
	// watch is nil while the screen is not looked at: nothing is sent then.
	watch *watching
}

func (b *block) key() string { return "block:" + strconv.FormatUint(b.id, 10) }

// title is what the block is showing, and state how that goes.
func (b *block) title() string {
	if b.term != nil && b.term.session != nil {
		if t := b.term.session.Title(); t != "" {
			return t
		}
	}
	return kinds[b.kind].name
}

func (b *block) state() string {
	switch {
	case b.failed():
		return "Ended"
	case b.watch != nil && b.watch.screen != nil:
		return describe(b.watch.stats)
	}
	return ""
}

// failed reports whether the block has ended and is only there to say why.
func (b *block) failed() bool {
	return b.term != nil && b.term.ended || b.watch != nil && b.watch.err != nil
}

// addBlock puts a block in s, beside the one with the keyboard.
func (a *App) addBlock(s *session, k kind, left bool) *block {
	a.blockCount++
	b := &block{id: a.blockCount, kind: k, session: s, share: 1}
	if n := len(s.blocks); n > 0 {
		// As wide as the others are on average.
		b.share = 0
		for _, o := range s.blocks {
			b.share += o.share / float32(n)
		}
	}
	at := slices.Index(s.blocks, s.focus) + 1
	if left && at > 0 {
		at--
	}
	s.blocks = slices.Insert(s.blocks, at, b)
	s.focus = b
	if k == terminalKind {
		a.startTerminal(b)
	}
	return b
}

// NewBlock opens something beside what is in the window, or a session with it
// on the selected host if there is none.
func (a *App) NewBlock(k kind, left bool) {
	s := a.current
	if s == nil || s.host == "" {
		if m := a.find(a.selected); m != nil {
			a.open(m, k)
		}
		return
	}
	// Two of the same screen would be no use.
	if i := slices.IndexFunc(s.blocks, func(b *block) bool { return b.kind == k }); i >= 0 && k == screenKind {
		a.focusBlock(s.blocks[i])
		return
	}
	a.addBlock(s, k, left)
	a.show(s)
}

func (a *App) focusBlock(b *block) {
	b.session.focus = b
	a.focusTerminal = true
}

// stepBlock goes to the block that is by places to the right.
func (a *App) stepBlock(by int) {
	if s := a.current; s != nil {
		n := len(s.blocks)
		a.focusBlock(s.blocks[(slices.Index(s.blocks, s.focus)+by+n)%n])
	}
}

// CloseBlock closes the block with the keyboard.
func (a *App) CloseBlock() {
	if a.current != nil {
		a.closeBlock(a.current.focus)
	}
}

// closeBlock ends a block, and its session with the last of them.
func (a *App) closeBlock(b *block) {
	s := b.session
	at := slices.Index(s.blocks, b)
	if at < 0 {
		return // closed already
	}
	if len(s.blocks) == 1 {
		a.close(s)
		return
	}
	b.stop()
	s.blocks = slices.Delete(s.blocks, at, at+1)
	if s.focus == b {
		s.focus = s.blocks[min(at, len(s.blocks)-1)]
		if s == a.current {
			a.focusTerminal = true
		}
	}
}

// stop ends what is in the block.
func (b *block) stop() {
	if b.term != nil && b.term.session != nil {
		b.term.session.Close()
	}
	b.stopWatching()
}

// noScreen says why m can't show its screen, whatever charon host says there.
func noScreen(m *machine) string {
	switch {
	case m == nil:
		return missing.String()
	case m.status == thisMac:
		return "You are looking at it"
	case m.tail != nil && m.kind != tailnet.Mac:
		return "Only for Macs"
	case m.tail == nil && m.status == unknown:
		return "Only over Tailscale"
	case m.tail == nil || m.status != online:
		return m.status.String()
	}
	return ""
}

// widths shares out width among the blocks.
func (s *session) widths(width float32) []float32 {
	all := float32(0)
	for _, b := range s.blocks {
		all += b.share
	}
	width = max(width-dividerW*float32(len(s.blocks)-1), 0)
	out := make([]float32, len(s.blocks))
	for i, b := range s.blocks {
		out[i] = width * b.share / all
	}
	return out
}

// drag moves the divider after block i to x, from the left of that block,
// when the two beside it are widths a and b.
func (s *session) drag(i int, x, a, b float32) {
	if a+b <= 2*narrowest {
		return
	}
	l, r := s.blocks[i], s.blocks[i+1]
	both := l.share + r.share
	l.share = both * min(max(x, narrowest), a+b-narrowest) / (a + b)
	r.share = both - l.share
}

// sessionView is a session's blocks, filling the window beside the sidebar.
// left is where it starts.
func (a *App) sessionView(cx *ui.Ctx, t *theme.Theme, s *session, left float32) *ui.Node {
	size := cx.Size()
	// The width there will be once the sidebar has finished moving, so that
	// programs are told their size once.
	settled := size.W
	if !a.closed {
		settled -= sidebarWidth + 1
	}
	one := len(s.blocks) == 1
	bar := a.bar(t, s)
	if one {
		a.blockBar(cx, t, bar, s.focus)
	} else {
		bar.Add(ui.Spacer())
	}
	if s.host != "" {
		key := "add-block"
		bar.Add(iconButton(cx, t, key, icAdd, func() {
			f := a.root.Find(key).Frame()
			a.check(s.host)
			a.menu = &menu{host: s.host, beside: true, at: geom.Point{X: f.X, Y: f.Y + f.H}}
		}).Tooltip("Add a block"))
	}

	if a.focusTerminal && (s.focus.term == nil || s.focus.term.session == nil) {
		cx.Focus("") // nothing there takes keys
		a.focusTerminal = false
	}
	now, then := s.widths(size.W-left), s.widths(settled)
	row := ui.Row().Grow(1)
	x := left
	for i, b := range s.blocks {
		h := size.H - titleBar
		col := ui.Col().W(now[i]).Clip()
		if !one {
			h -= headHeight
			col.Add(a.blockHead(cx, t, b))
		}
		row.Add(col.Add(a.blockBody(cx, t, b, geom.Size{W: then[i], H: h})))
		if i == len(s.blocks)-1 {
			break
		}
		key, start := b.key()+":divider", x
		line := t.Color.Window
		if cx.Hovered(key) || cx.Pressed(key) {
			line = t.Color.Accent
		}
		row.Add(ui.Row().Key(key).W(dividerW).Bg(line).OnDrag(func(p geom.Point, _ geom.Rect) {
			s.drag(i, p.X-start-dividerW/2, now[i], now[i+1])
			a.focusTerminal = true
		}))
		x += now[i] + dividerW
	}
	return ui.Col(bar, row).Grow(1)
}

// bar is the top of the window beside the sidebar, with room for more after
// the session's name.
func (a *App) bar(t *theme.Theme, s *session) *ui.Node {
	left := t.Space.L
	if a.closed {
		left = 73 + 28 + 2*t.Space.L // past the window controls and the sidebar's
	}
	host := s.host
	if host == "" {
		host = "This Mac"
	}
	bar := ui.Row(ui.Label(host, t.Type.Strong, t.Color.Text)).H(titleBar).Gap(t.Space.M).Align(ui.Center).
		Pad(geom.Insets{Left: left, Right: t.Space.L}).DragWindow()
	if s.name != "" {
		bar.Add(ui.Label(s.name, t.Type.Body, t.Color.Text))
	}
	return bar
}

// blockBar adds what there is to say and do about a block that is alone.
func (a *App) blockBar(cx *ui.Ctx, t *theme.Theme, bar *ui.Node, b *block) {
	about := b.state()
	if about == "" {
		about = b.title()
	}
	bar.Add(
		ui.Label(about, t.Type.Small, t.Color.TextMuted).Grow(1),
		widget.Button{Label: "Close"}.Node(cx, b.key()+":close", func() { a.closeBlock(b) }),
	)
}

// blockHead is the top of a block that has others beside it.
func (a *App) blockHead(cx *ui.Ctx, t *theme.Theme, b *block) *ui.Node {
	c := t.Color
	bg, fg, ic := c.Window, c.TextSubtle, c.TextSubtle
	if b == b.session.focus {
		bg, fg, ic = c.Surface, c.Text, c.Accent
	}
	if b.failed() {
		ic = c.Warning
	}
	return ui.Row(
		ui.Icon(kinds[b.kind].icon, 14, ic),
		ui.Label(b.title(), t.Type.Small, fg).Grow(1),
		ui.Label(b.state(), t.Type.Small, c.TextSubtle),
		iconButton(cx, t, b.key()+":close", icClose, func() { a.closeBlock(b) }).Tooltip("Close"),
	).Key(b.key() + ":head").H(headHeight).Gap(t.Space.S).Align(ui.Center).Pad(geom.Insets{Left: t.Space.M, Right: 2}).Bg(bg).
		OnClick(func() { a.focusBlock(b) })
}

// blockBody is what the block shows, in a space that will be size.
func (a *App) blockBody(cx *ui.Ctx, t *theme.Theme, b *block, size geom.Size) *ui.Node {
	if b.kind == screenKind {
		return a.screenBody(cx, t, b)
	}
	return a.terminalBody(cx, t, b, size)
}

// trouble says in a block why there is nothing to see, and what to do.
func trouble(t *theme.Theme, title, why string, buttons ...*ui.Node) *ui.Node {
	centre := func(n *ui.Node) *ui.Node { return ui.Row(ui.Spacer(), n, ui.Spacer()) }
	col := ui.Col(ui.Label(title, t.Type.Title, t.Color.Text)).Gap(t.Space.M).Align(ui.Center)
	col.Add(ui.Label(why, t.Type.Body, t.Color.TextMuted), centre(ui.Row(buttons...).Gap(t.Space.S)))
	return ui.Col(ui.Spacer(), col, ui.Spacer(), ui.Row().H(titleBar)).Grow(1)
}
