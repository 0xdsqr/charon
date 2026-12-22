package gui

import (
	"math"
	"os/exec"
	"strings"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/term"
	"github.com/0xdsqr/charon/internal/vt"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
	"github.com/0xdsqr/gesso/widget"
)

const (
	terminalKey = "terminal"
	terminalPad = 8
)

// terminal is a shell on a machine. It goes on while others are looked at.
type terminal struct {
	id      uint64
	session *term.Session // nil if it did not start
	grid    *grid
	ended   bool
	err     string // why it ended, or could not start
	scroll  float32
}

// openTerminal shows a shell on a machine, starting one if there is none.
func (a *App) openTerminal(m *machine) {
	a.StopWatching()
	a.selected = m.Name
	if t := a.terminals[m.Name]; t == nil || t.ended {
		a.closeTerminal(m.Name)
		a.terminals[m.Name] = a.startTerminal(m)
	}
	a.focusTerminal = true
}

func (a *App) startTerminal(m *machine) *terminal {
	a.terminalCount++
	t := &terminal{id: a.terminalCount}
	cmd := term.SSH(m.Host)
	if m.status == thisMac {
		cmd = term.Shell()
	}
	name := m.Name
	s, err := a.b.Terminal(cmd, func() { a.b.Post(func() {}) }, func(err error) {
		a.b.Post(func() {
			t.ended, t.err = true, term.Failure(err)
			if t.err == "" && a.terminals[name] == t {
				a.closeTerminal(name)
			}
		})
	})
	if err != nil {
		t.ended, t.err = true, err.Error()
		return t
	}
	t.session, t.grid = s, newGrid(t.id, s.Look())
	return t
}

func (a *App) closeTerminal(name string) {
	if t := a.terminals[name]; t != nil && t.session != nil {
		t.session.Close()
	}
	delete(a.terminals, name)
}

// terminalView is a machine's shell, filling the window beside the sidebar.
func (a *App) terminalView(cx *ui.Ctx, th *theme.Theme, m *machine, t *terminal) *ui.Node {
	c, name := th.Color, m.Name
	bar := a.bar(th, name)
	if t.session == nil {
		centre := func(n *ui.Node) *ui.Node { return ui.Row(ui.Spacer(), n, ui.Spacer()) }
		return ui.Col(bar, ui.Spacer(), ui.Col(
			centre(ui.Label("Can't open a terminal", th.Type.Title, c.Text)),
			centre(ui.Label(t.err, th.Type.Body, c.TextMuted)),
			centre(widget.Button{Label: "Close"}.Node(cx, "terminal-close", func() { a.closeTerminal(name) })),
		).Gap(th.Space.M), ui.Spacer(), ui.Row().H(titleBar)).Grow(1)
	}
	about := t.session.Title()
	if t.ended {
		about = "Ended"
	}
	bar.Add(ui.Label(about, th.Type.Small, c.TextMuted).Grow(1))
	if t.ended {
		bar.Add(widget.Button{Label: "Reconnect"}.Node(cx, "terminal-again", func() { a.openTerminal(m) }))
	}
	bar.Add(widget.Button{Label: "Close"}.Node(cx, "terminal-close", func() { a.closeTerminal(name) }))

	// The size the terminal will have once the sidebar has finished moving,
	// so that the program is told once.
	size := cx.Size()
	if !a.closed {
		size.W -= sidebarWidth + 1
	}
	g := t.grid
	cols, rows := g.fit(size.W-2*terminalPad, size.H-titleBar-2*terminalPad)
	if !t.ended {
		t.session.Resize(cols, rows, int(g.w*2+.5), int(g.h*2+.5))
	}
	t.session.Read(func(rows []vt.Row, cur vt.Cursor) { g.rows, g.cursor = rows, cur })
	if a.focusTerminal {
		cx.Focus(terminalKey)
		a.focusTerminal = false
	}
	g.focused = cx.Focused(terminalKey) && !t.ended

	body := ui.Col().Key(terminalKey).Grow(1).Clip().Pad(geom.All(terminalPad)).Bg(colour(g.look.Background)).
		Focusable().Cursor(input.CursorText).AccessLabel("Terminal on " + name)
	for y := range g.rows {
		body.Add(ui.Draw(func(c *gfx.Canvas, r geom.Rect) { g.draw(c, r, y) }).H(g.h).Version(g.version(y)))
	}
	clip := cx.Clipboard()
	body.OnRawKey(func(ev input.Event) bool { return t.key(ev, clip) })
	body.OnPointer(func(ev input.Event, r geom.Rect) {
		p := vt.Drag
		switch ev.Kind {
		case input.MouseDown:
			p = vt.Press
		case input.MouseUp:
			p = vt.Release
		}
		x, y := g.at(ev.Pos, r)
		t.session.Mouse(p, x, y, ev.Mods)
	})
	body.OnScroll(func(ev input.Event, r geom.Rect) bool {
		t.scroll -= ev.Delta.Y / g.h
		n := int(t.scroll)
		if t.scroll -= float32(n); n != 0 {
			x, y := g.at(ev.Pos, r)
			t.session.Scroll(n, x, y, ev.Mods)
		}
		return true
	})
	return ui.Col(bar, body).Grow(1)
}

// key passes a key on to the program. Those with Command are the window's.
func (t *terminal) key(ev input.Event, clip ui.Clipboard) bool {
	if ev.Kind != input.KeyDown && ev.Kind != input.KeyUp {
		return false
	}
	if ev.Mods&input.Command != 0 {
		if ev.Kind != input.KeyDown {
			return false
		}
		switch ev.Key {
		case 'c':
			if s := t.session.Selected(); s != "" && clip.Set != nil {
				clip.Set(s)
			}
			return true
		case 'v':
			if clip.Get != nil {
				t.session.Paste(clip.Get())
			}
			return true
		}
		return false
	}
	t.session.Key(ev)
	return true
}

// grid draws a terminal's screen.
type grid struct {
	id         uint64
	look       term.Look
	faces      term.Faces
	w, h, base float32 // a cell, and where its text stands
	rows       []vt.Row
	cursor     vt.Cursor
	focused    bool
}

func newGrid(id uint64, l term.Look) *grid {
	g := &grid{id: id, look: l, faces: term.LoadFaces(l.Font, l.Size)}
	const many = 64
	m := g.faces.Regular.Metrics()
	g.w = g.faces.Regular.Measure(strings.Repeat("0", many)) / many
	g.h = float32(math.Ceil(float64(m.LineHeight)))
	g.base = (g.h-m.Ascent-m.Descent)/2 + m.Ascent
	return g
}

// fit is how many cells go in a space.
func (g *grid) fit(w, h float32) (cols, rows int) {
	const most = 1000
	return min(max(int(w/g.w), 2), most), min(max(int(h/g.h), 1), most)
}

// at is where p is in cells, in a terminal that takes up r.
func (g *grid) at(p geom.Point, r geom.Rect) (x, y float64) {
	return float64((p.X - r.X - terminalPad) / g.w), float64((p.Y - r.Y - terminalPad) / g.h)
}

func (g *grid) version(y int) uint64 {
	v := ui.Mix(ui.Mix(g.id, g.rows[y].Version), uint64(y))
	if c := g.cursor; c.Visible && c.Y == y {
		v = ui.Mix(v, uint64(c.X)<<8|uint64(c.Shape)<<1|1)
		v = ui.MixColor(v, colour(c.Color))
		if g.focused {
			v = ui.Mix(v, 1)
		}
	}
	return v
}

func colour(c vt.RGB) gfx.Color { return gfx.Hex(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)) }

// cellColours are what to draw a cell with, selected or not.
func (g *grid) cellColours(row *vt.Row, x int) (fg, bg vt.RGB) {
	c := &row.Cells[x]
	fg, bg = c.Foreground, c.Background
	if c.Foreground == c.Background && c.Text == "" {
		fg = g.look.Foreground
	}
	if x >= row.From && x < row.To {
		bg = g.look.Selection
		if t := g.look.SelectionText; t != nil {
			fg = *t
		}
	}
	return fg, bg
}

func (g *grid) draw(c *gfx.Canvas, r geom.Rect, y int) {
	row := &g.rows[y]
	// Cells need not be a whole number of pixels wide, but colours beside each
	// other must meet.
	edge := func(x int) float32 {
		return float32(math.Round(float64((r.X+float32(x)*g.w)*c.Scale))) / c.Scale
	}
	fill := func(from, to int, col vt.RGB) {
		x := edge(from)
		c.FillRect(geom.Rect{X: x, Y: r.Y, W: edge(to) - x, H: r.H}, colour(col))
	}
	for x := 0; x < len(row.Cells); {
		_, bg := g.cellColours(row, x)
		from := x
		for x++; x < len(row.Cells); x++ {
			if _, b := g.cellColours(row, x); b != bg {
				break
			}
		}
		if bg != g.look.Background {
			fill(from, x, bg)
		}
	}
	var run strings.Builder
	for x := 0; x < len(row.Cells); {
		cell := &row.Cells[x]
		if cell.Text == "" || cell.Text == " " && !cell.Flags.Underlined() || cell.Flags&vt.Invisible != 0 {
			x++
			continue
		}
		fg, _ := g.cellColours(row, x)
		from, flags := x, cell.Flags
		// Plain text goes together. Anything else might not be as wide as its
		// cell, and would push along what follows.
		run.Reset()
		run.WriteString(cell.Text)
		for x++; plain(cell.Text) && x < len(row.Cells); x++ {
			next := &row.Cells[x]
			if f, _ := g.cellColours(row, x); f != fg || next.Flags != flags || !plain(next.Text) {
				break
			}
			run.WriteString(next.Text)
		}
		g.text(c, r, from, x, run.String(), flags, fg)
	}
	if g.cursor.Visible && g.cursor.Y == y && g.cursor.X < len(row.Cells) {
		g.drawCursor(c, r, row, edge)
	}
}

func plain(s string) bool { return len(s) == 1 }

func (g *grid) text(c *gfx.Canvas, r geom.Rect, from, to int, s string, f vt.Flags, col vt.RGB) {
	face := g.faces.Regular
	switch {
	case f&vt.Bold != 0 && f&vt.Italic != 0:
		face = g.faces.BoldItalic
	case f&vt.Bold != 0:
		face = g.faces.Bold
	case f&vt.Italic != 0:
		face = g.faces.Italic
	}
	x, fg := r.X+float32(from)*g.w, colour(col)
	face.Draw(c, s, geom.Point{X: x, Y: r.Y + g.base}, fg)
	line := func(y float32) {
		c.FillRect(geom.Rect{X: x, Y: r.Y + y, W: float32(to-from) * g.w, H: 1}, fg)
	}
	if f.Underlined() {
		line(min(g.base+2, g.h-1))
	}
	if f&vt.Strikethrough != 0 {
		line(g.base - g.look.Size*.3)
	}
}

func (g *grid) drawCursor(c *gfx.Canvas, r geom.Rect, row *vt.Row, edge func(int) float32) {
	x, cell := g.cursor.X, &row.Cells[g.cursor.X]
	wide := 1
	if x+1 < len(row.Cells) && cell.Text != "" && !plain(cell.Text) && row.Cells[x+1].Text == "" && g.faces.Regular.Measure(cell.Text) > g.w*1.5 {
		wide = 2
	}
	box := geom.Rect{X: edge(x), Y: r.Y, W: edge(x+wide) - edge(x), H: r.H}
	col, shape := colour(g.cursor.Color), g.cursor.Shape
	if !g.focused {
		shape = vt.HollowBlock
	}
	switch shape {
	case vt.Bar:
		box.W = 2
		c.FillRect(box, col)
	case vt.Underline:
		box.Y, box.H = box.Y+box.H-2, 2
		c.FillRect(box, col)
	case vt.HollowBlock:
		c.StrokeRoundRect(box, 0, 1, col)
	default:
		c.FillRect(box, col)
		under := cell.Background
		if t := g.look.CursorText; t != nil {
			under = *t
		}
		if cell.Text != "" && cell.Text != " " && cell.Flags&vt.Invisible == 0 {
			g.text(c, r, x, x+wide, cell.Text, cell.Flags, under)
		}
	}
}

// startSession is the real [Backend.Terminal].
func startSession(cmd *exec.Cmd, changed func(), ended func(error)) (*term.Session, error) {
	return term.Start(cmd, 80, 24, term.UserLook(), changed, ended)
}

// canTerminal reports whether a shell can be had on m.
func canTerminal(m *machine) bool {
	return m.status == online || m.status == thisMac || m.status == unknown && m.Open == config.Terminal
}
