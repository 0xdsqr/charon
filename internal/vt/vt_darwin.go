// Package vt is a terminal without a window or a program: it is written what
// a program prints and says what the screen then looks like. It is Ghostty's
// own terminal, libghostty-vt, called without cgo.
//
// Nix builds the library and tells the linker where it is. For a plain go
// build, CHARON_GHOSTTY_VT names it instead, as the development shell does.
package vt

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
)

// Library names the environment variable that says where libghostty-vt is.
const Library = "CHARON_GHOSTTY_VT"

// library is where it was at build time, set with -ldflags -X.
var library string

// Results the library returns.
const (
	success = 0
	noValue = -4
)

type api struct {
	newTerminal, freeTerminal, resize, set, get, write, scroll, gridRef,
	newState, freeState, update, clean, stateGet,
	newRows, freeRows, nextRow, rowGet,
	newCells, freeCells, nextCell, cellGet,
	newKeys, freeKeys, keysFrom, keysSet, encodeKey,
	newKey, freeKey, keyAction, keyKey, keyMods, keyConsumed, keyText, keyPlain,
	newMouse, freeMouse, mouseFrom, mouseSet, encodeMouse,
	newMouseEvent, freeMouseEvent, mouseAction, mouseButton, mouseNoButton, mouseMods, mouseAt,
	paste,
	newGesture, freeGesture, gesture, newGestureEvent, freeGestureEvent, gestureSet,
	newFormatter, freeFormatter, formatterSet, format objc.Func
}

var load = sync.OnceValues(func() (*api, error) {
	path := cmp.Or(os.Getenv(Library), library)
	if path == "" {
		return nil, errors.New("this build of Charon has no terminal")
	}
	lib, err := objc.Load(path)
	if err != nil {
		return nil, fmt.Errorf("could not load the terminal: %w", err)
	}
	a := &api{}
	for _, f := range []struct {
		to   *objc.Func
		name string
	}{
		{&a.newTerminal, "terminal_new"},
		{&a.freeTerminal, "terminal_free"},
		{&a.resize, "terminal_resize"},
		{&a.set, "terminal_set"},
		{&a.get, "terminal_get"},
		{&a.write, "terminal_vt_write"},
		{&a.scroll, "terminal_scroll_viewport"},
		{&a.gridRef, "terminal_grid_ref"},
		{&a.newState, "render_state_new"},
		{&a.freeState, "render_state_free"},
		{&a.update, "render_state_update"},
		{&a.clean, "render_state_clean"},
		{&a.stateGet, "render_state_get"},
		{&a.newRows, "render_state_row_iterator_new"},
		{&a.freeRows, "render_state_row_iterator_free"},
		{&a.nextRow, "render_state_row_iterator_next"},
		{&a.rowGet, "render_state_row_get"},
		{&a.newCells, "render_state_row_cells_new"},
		{&a.freeCells, "render_state_row_cells_free"},
		{&a.nextCell, "render_state_row_cells_next"},
		{&a.cellGet, "render_state_row_cells_get_multi"},
		{&a.newKeys, "key_encoder_new"},
		{&a.freeKeys, "key_encoder_free"},
		{&a.keysFrom, "key_encoder_set_from_terminal"},
		{&a.keysSet, "key_encoder_set"},
		{&a.encodeKey, "key_encoder_encode"},
		{&a.newKey, "key_event_new"},
		{&a.freeKey, "key_event_free"},
		{&a.keyAction, "key_event_set_action"},
		{&a.keyKey, "key_event_set_key"},
		{&a.keyMods, "key_event_set_mods"},
		{&a.keyConsumed, "key_event_set_consumed_mods"},
		{&a.keyText, "key_event_set_utf8"},
		{&a.keyPlain, "key_event_set_unshifted_codepoint"},
		{&a.newMouse, "mouse_encoder_new"},
		{&a.freeMouse, "mouse_encoder_free"},
		{&a.mouseFrom, "mouse_encoder_set_from_terminal"},
		{&a.mouseSet, "mouse_encoder_set"},
		{&a.encodeMouse, "mouse_encoder_encode"},
		{&a.newMouseEvent, "mouse_event_new"},
		{&a.freeMouseEvent, "mouse_event_free"},
		{&a.mouseAction, "mouse_event_set_action"},
		{&a.mouseButton, "mouse_event_set_button"},
		{&a.mouseNoButton, "mouse_event_clear_button"},
		{&a.mouseMods, "mouse_event_set_mods"},
		{&a.mouseAt, "mouse_event_set_position"},
		{&a.paste, "paste_encode"},
		{&a.newGesture, "selection_gesture_new"},
		{&a.freeGesture, "selection_gesture_free"},
		{&a.gesture, "selection_gesture_event"},
		{&a.newGestureEvent, "selection_gesture_event_new"},
		{&a.freeGestureEvent, "selection_gesture_event_free"},
		{&a.gestureSet, "selection_gesture_event_set"},
		{&a.newFormatter, "formatter_terminal_new"},
		{&a.freeFormatter, "formatter_free"},
		{&a.formatterSet, "formatter_set"},
		{&a.format, "formatter_format_buf"},
	} {
		if *f.to, err = lib.Symbol("ghostty_" + f.name); err != nil {
			return nil, err
		}
	}
	return a, nil
})

// call calls a function that returns a GhosttyResult.
func call(f objc.Func, args ...any) int32 { return int32(f.Call(args...)) }

func ptr[T any](p *T) objc.Ref { return objc.ToC(unsafe.Pointer(p)) }

// RGB is a colour.
type RGB struct{ R, G, B uint8 }

// Look is how a terminal looks where the program does not say.
type Look struct {
	Foreground, Background RGB
	// Cursor is nil to use the foreground.
	Cursor *RGB
	// Palette is the 16 named colours, or nil for Ghostty's.
	Palette []RGB
}

// Flags are how a cell is drawn.
type Flags uint16

// The flags, as the library numbers them.
const (
	Bold Flags = 1 << iota
	Italic
	Faint
	Blink
	Inverse
	Invisible
	Strikethrough
	Overline
	underline
)

const underlines = 7 * underline

// Underlined reports whether there is any kind of line under the cell.
func (f Flags) Underlined() bool { return f&underlines != 0 }

// Cell is one place on the screen.
type Cell struct {
	// Text is the character there, with whatever combines with it, or "".
	// A wide one has an empty cell after it.
	Text string
	// Foreground and Background are what to draw, with inverse and faint
	// already seen to.
	Foreground, Background RGB
	Flags                  Flags
}

// Row is a line of the screen.
type Row struct {
	Cells []Cell
	// Version changes when the row does.
	Version uint64
	// From and To bound the selected cells, if To > From.
	From, To int
}

// CursorShape is how the cursor looks.
type CursorShape int32

// The shapes, as the library numbers them.
const (
	Bar CursorShape = iota
	Block
	Underline
	HollowBlock
)

// Cursor is where the next character goes.
type Cursor struct {
	X, Y    int
	Visible bool
	Shape   CursorShape
	Color   RGB
}

// Structs the library fills in or reads.
type (
	cString struct {
		ptr uintptr
		len uint
	}
	buffer struct {
		ptr      uintptr
		cap, len uint
	}
	styleColor struct{ tag, a, b, c uint8 }
	style      struct {
		fg    styleColor
		_     [2]styleColor // background, which is read resolved, and underline
		flags Flags
		_     uint16
	}
	colors struct {
		size                           uint
		background, foreground, cursor RGB
		hasCursor                      bool
		palette                        [256]RGB
	}
	cursorState struct {
		size     uint
		inView   bool
		x, y     uint16
		wideTail bool
		visible  bool
		_        [2]bool // blinking, and typing a password
		visual   CursorShape
	}
	rowSelection struct {
		size     uint
		from, to uint16
	}
	// Places in the terminal that only the library looks into.
	gridRef   [2]uint64
	selection [5]uint64
	point     struct {
		tag int32
		_   int32
		x   uint16
		_   uint16
		y   uint32
		_   uint64
	}
	viewport struct {
		tag   int32
		_     int32
		delta int64
		_     uint64
	}
	mode struct {
		mode uint16
		on   bool
	}
)

// Terminal is a terminal. Its methods must not be called at the same time.
type Terminal struct {
	a *api
	// The library's objects.
	term, state, rows, cells, keys, key, mouse, mouseEvent, gesture uintptr
	press, drag, release                                            uintptr

	id         uintptr
	reply      func([]byte)
	held       bool
	heldSince  time.Time
	cols, lrow int

	screen  []Row
	cursor  Cursor
	version uint64

	// What cellGet writes to and reads.
	cell struct {
		style style
		text  buffer
		bg    RGB
		raw   [128]byte
		keys  [3]int32
		out   [3]uintptr
		n     uint
	}
	col colors
	cur cursorState
	sel rowSelection
	str cString
	in  []byte // text the library is looking at
	out [256]byte
}

// terminals are those alive, by the number the library knows them by.
var (
	terminals sync.Map
	lastID    atomic.Uintptr
)

func fromC(m *objc.Msg) *Terminal {
	m.Uintptr() // the terminal, as the library knows it
	t, _ := terminals.Load(m.Uintptr())
	return t.(*Terminal)
}

var (
	onReply = sync.OnceValue(func() objc.Func {
		return objc.NewFunc(func(m *objc.Msg) {
			t := fromC(m)
			p, n := m.Uintptr(), m.Uint()
			t.reply(append([]byte(nil), unsafe.Slice((*byte)(pointer(p)), n)...))
		})
	})
	onHold = sync.OnceValue(func() objc.Func {
		return objc.NewFunc(func(m *objc.Msg) {
			t := fromC(m)
			t.held, t.heldSince = m.Bool(), time.Now()
		})
	})
)

// pointer turns an address from C into a pointer. It never points into Go's
// memory, so the rule that go vet applies does not matter.
func pointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// Scrollback is how much of what has scrolled off the top is kept.
const scrollback = 64 << 20

// New returns a terminal of the given size. It calls reply, from within
// Write, with what the terminal answers the program.
func New(cols, rows int, look Look, reply func([]byte)) (*Terminal, error) {
	a, err := load()
	if err != nil {
		return nil, err
	}
	t := &Terminal{a: a, reply: reply, id: lastID.Add(1)}
	if r := call(a.newTerminal, uintptr(0), ptr(&t.term), uint16(cols), uint16(rows)); r != success {
		return nil, fmt.Errorf("could not make a terminal (%d)", r)
	}
	terminals.Store(t.id, t)
	const press, release, drag = 0, 1, 2
	for _, f := range []struct {
		f    objc.Func
		to   *uintptr
		args []any
	}{
		{a.newState, &t.state, nil},
		{a.newRows, &t.rows, nil},
		{a.newCells, &t.cells, nil},
		{a.newKeys, &t.keys, nil},
		{a.newKey, &t.key, nil},
		{a.newMouse, &t.mouse, nil},
		{a.newMouseEvent, &t.mouseEvent, nil},
		{a.newGesture, &t.gesture, nil},
		{a.newGestureEvent, &t.press, []any{int32(press)}},
		{a.newGestureEvent, &t.release, []any{int32(release)}},
		{a.newGestureEvent, &t.drag, []any{int32(drag)}},
	} {
		if r := call(f.f, append([]any{uintptr(0), ptr(f.to)}, f.args...)...); r != success {
			t.Close()
			return nil, fmt.Errorf("could not make a terminal (%d)", r)
		}
	}
	const optUser, optReply, optForeground, optBackground, optCursor, optPalette, optScrollback, optHold = 1, 2, 12, 13, 14, 15, 28, 42
	call(a.set, t.term, int32(optUser), t.id)
	call(a.set, t.term, int32(optReply), uintptr(onReply()))
	call(a.set, t.term, int32(optHold), uintptr(onHold()))
	most := new(uint)
	*most = scrollback
	call(a.set, t.term, int32(optScrollback), ptr(most))
	call(a.set, t.term, int32(optForeground), ptr(&look.Foreground))
	call(a.set, t.term, int32(optBackground), ptr(&look.Background))
	if look.Cursor != nil {
		call(a.set, t.term, int32(optCursor), ptr(look.Cursor))
	}
	if len(look.Palette) > 0 {
		const palette = 25 // the default one
		p := new([256]RGB)
		call(a.get, t.term, int32(palette), ptr(p))
		copy(p[:16], look.Palette)
		call(a.set, t.term, int32(optPalette), ptr(p))
	}
	const cellStyle, cellBackground, cellText = 2, 5, 9
	c := &t.cell
	c.keys = [3]int32{cellStyle, cellText, cellBackground} // the last may have no value
	c.out = [3]uintptr{addr(&c.style), addr(&c.text), addr(&c.bg)}
	c.text.ptr, c.text.cap = addr(&c.raw), uint(len(c.raw))
	t.col.size, t.cur.size, t.sel.size = uint(unsafe.Sizeof(t.col)), uint(unsafe.Sizeof(t.cur)), uint(unsafe.Sizeof(t.sel))
	t.cols, t.lrow = cols, rows
	return t, nil
}

// addr is where p is, for C to find in a struct. p must be on the heap and
// kept alive by the terminal.
func addr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

// Close frees the terminal, which must not be used again.
func (t *Terminal) Close() {
	a := t.a
	for _, e := range []uintptr{t.press, t.release, t.drag} {
		a.freeGestureEvent.Call(e)
	}
	if t.gesture != 0 {
		a.freeGesture.Call(t.gesture, t.term)
	}
	a.freeMouseEvent.Call(t.mouseEvent)
	a.freeMouse.Call(t.mouse)
	a.freeKey.Call(t.key)
	a.freeKeys.Call(t.keys)
	a.freeCells.Call(t.cells)
	a.freeRows.Call(t.rows)
	a.freeState.Call(t.state)
	a.freeTerminal.Call(t.term)
	terminals.Delete(t.id)
	*t = Terminal{}
}

// Write is what the program prints.
func (t *Terminal) Write(p []byte) (int, error) {
	if len(p) > 0 {
		t.a.write.Call(t.term, ptr(&p[0]), uint(len(p)))
	}
	return len(p), nil
}

// Resize changes the size, and says how many pixels a cell is.
func (t *Terminal) Resize(cols, rows, cellWidth, cellHeight int) {
	if call(t.a.resize, t.term, uint16(cols), uint16(rows), uint32(cellWidth), uint32(cellHeight)) == success {
		t.cols, t.lrow = cols, rows
	}
}

// Size is the size in cells.
func (t *Terminal) Size() (cols, rows int) { return t.cols, t.lrow }

// Scroll moves the view by some lines: back if they are negative.
func (t *Terminal) Scroll(lines int) {
	const delta = 2
	t.a.scroll.Call(t.term, viewport{tag: delta, delta: int64(lines)})
}

// ScrollToEnd goes back to where the program is printing.
func (t *Terminal) ScrollToEnd() {
	const bottom = 1
	t.a.scroll.Call(t.term, viewport{tag: bottom})
}

// Title is what the program calls itself, or "".
func (t *Terminal) Title() string {
	const title = 12
	if call(t.a.get, t.term, int32(title), ptr(&t.str)) != success || t.str.len == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(pointer(t.str.ptr)), t.str.len))
}

// AlternateScreen reports whether the program has the whole screen to itself,
// as an editor does, so that there is nothing to scroll back to.
func (t *Terminal) AlternateScreen() bool {
	const active, alternate = 6, 1
	s := new(int32)
	return call(t.a.get, t.term, int32(active), ptr(s)) == success && *s == alternate
}

// WantsMouse reports whether the program asked to be told of the mouse.
func (t *Terminal) WantsMouse() bool {
	const tracking = 11
	b := new(bool)
	return call(t.a.get, t.term, int32(tracking), ptr(b)) == success && *b
}

func (t *Terminal) mode(n uint16) bool {
	const key = 37
	m := &mode{mode: n}
	return call(t.a.get, t.term, int32(key), ptr(m)) == success && m.on
}

// Update brings Rows and Cursor up to date, and reports whether anything
// changed.
func (t *Terminal) Update() bool {
	// A program that draws in one go says when it is done, but may forget.
	const patience = time.Second
	if t.held && time.Since(t.heldSince) < patience {
		return false
	}
	a := t.a
	if call(a.update, t.state, t.term) != success {
		return false
	}
	const (
		dirtyKey, rowsKey, cursorKey, colorsKey = 3, 4, 18, 19
		full                                    = 2
	)
	dirty := new(int32)
	call(a.stateGet, t.state, int32(dirtyKey), ptr(dirty))
	moved := t.updateCursor(cursorKey, colorsKey)
	if *dirty == 0 {
		return moved
	}
	if len(t.screen) != t.lrow {
		t.screen = make([]Row, t.lrow)
		*dirty = full
	}
	call(a.stateGet, t.state, int32(rowsKey), ptr(&t.rows))
	const rowDirty, rowCells, rowSelected = 1, 3, 4
	changed := new(bool)
	for y := 0; y < len(t.screen) && a.nextRow.Call(t.rows)&1 != 0; y++ {
		if *dirty != full {
			if call(a.rowGet, t.rows, int32(rowDirty), ptr(changed)); !*changed {
				continue
			}
		}
		row := &t.screen[y]
		row.From, row.To = 0, 0
		if call(a.rowGet, t.rows, int32(rowSelected), ptr(&t.sel)) == success {
			row.From, row.To = int(t.sel.from), int(t.sel.to)+1
		}
		if call(a.rowGet, t.rows, int32(rowCells), ptr(&t.cells)) == success {
			t.readRow(row)
		}
		t.version++
		row.Version = t.version
	}
	call(a.clean, t.state)
	return true
}

func (t *Terminal) updateCursor(cursorKey, colorsKey int32) bool {
	call(t.a.stateGet, t.state, colorsKey, ptr(&t.col))
	call(t.a.stateGet, t.state, cursorKey, ptr(&t.cur))
	c := Cursor{X: int(t.cur.x), Y: int(t.cur.y), Visible: t.cur.visible && t.cur.inView, Shape: t.cur.visual, Color: t.col.foreground}
	if t.cur.wideTail && c.X > 0 {
		c.X--
	}
	if t.col.hasCursor {
		c.Color = t.col.cursor
	}
	moved := c != t.cursor
	t.cursor = c
	return moved
}

func (t *Terminal) readRow(row *Row) {
	if len(row.Cells) != t.cols {
		row.Cells = make([]Cell, t.cols)
	}
	c := &t.cell
	keys, out, n := ptr(&c.keys), ptr(&c.out), ptr(&c.n)
	for x := range row.Cells {
		if t.a.nextCell.Call(t.cells)&1 == 0 {
			clear(row.Cells[x:])
			break
		}
		c.text.len, c.n = 0, 0
		r := call(t.a.cellGet, t.cells, uint(len(c.keys)), keys, out, n)
		cell := Cell{Foreground: t.color(c.style.fg, t.col.foreground), Background: t.col.background, Flags: c.style.flags}
		if r == success {
			cell.Background = c.bg
		}
		if c.n >= 2 {
			cell.Text = t.text(row.Cells[x].Text)
		}
		if cell.Flags&Inverse != 0 {
			cell.Foreground, cell.Background = cell.Background, cell.Foreground
		}
		if cell.Flags&Faint != 0 {
			cell.Foreground = mix(cell.Foreground, cell.Background)
		}
		row.Cells[x] = cell
	}
}

const ascii = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"

// text is what the cell just read says. old is what was there, which it often
// still is.
func (t *Terminal) text(old string) string {
	b := t.cell.raw[:t.cell.text.len]
	if len(b) == 1 && b[0] >= ' ' && b[0] <= '~' {
		return ascii[b[0]-' ' : b[0]-' '+1]
	}
	if string(b) == old {
		return old
	}
	return string(b)
}

func (t *Terminal) color(c styleColor, none RGB) RGB {
	const palette, rgb = 1, 2
	switch c.tag {
	case palette:
		return t.col.palette[c.a]
	case rgb:
		return RGB{c.a, c.b, c.c}
	}
	return none
}

func mix(a, b RGB) RGB {
	half := func(a, b uint8) uint8 { return uint8((int(a) + int(b)) / 2) }
	return RGB{half(a.R, b.R), half(a.G, b.G), half(a.B, b.B)}
}

// Rows are the lines in view, as of the last Update. They are the terminal's.
func (t *Terminal) Rows() []Row { return t.screen }

// Cursor is as of the last Update.
func (t *Terminal) Cursor() Cursor { return t.cursor }

// Background is the colour behind everything, as of the last Update.
func (t *Terminal) Background() RGB { return t.col.background }

// Paste returns what to send the program for pasted text.
func (t *Terminal) Paste(s string) []byte {
	const bracketed = 2004
	if s == "" {
		return nil
	}
	in, out, n := []byte(s), make([]byte, len(s)+16), new(uint)
	if call(t.a.paste, ptr(&in[0]), uint(len(in)), t.mode(bracketed), ptr(&out[0]), uint(len(out)), ptr(n)) != success {
		return nil
	}
	return out[:*n]
}

var errNoSelection = errors.New("nothing is selected")

// Selected returns the selected text.
func (t *Terminal) Selected() (string, error) {
	const selected, optUnwrap, optTrim, optSelection = 31, 2, 3, 4
	s := new(selection)
	if call(t.a.get, t.term, int32(selected), ptr(s)) != success {
		return "", errNoSelection
	}
	f, yes, n := new(uintptr), new(bool), new(uint)
	*yes = true
	if r := call(t.a.newFormatter, uintptr(0), ptr(f), t.term); r != success {
		return "", fmt.Errorf("could not copy (%d)", r)
	}
	defer t.a.freeFormatter.Call(*f)
	call(t.a.formatterSet, *f, int32(optUnwrap), ptr(yes))
	call(t.a.formatterSet, *f, int32(optTrim), ptr(yes))
	call(t.a.formatterSet, *f, int32(optSelection), ptr(s))
	call(t.a.format, *f, uintptr(0), uint(0), ptr(n)) // how much there is
	if *n == 0 {
		return "", errNoSelection
	}
	out := make([]byte, *n)
	if r := call(t.a.format, *f, ptr(&out[0]), uint(len(out)), ptr(n)); r != success {
		return "", fmt.Errorf("could not copy (%d)", r)
	}
	return string(out[:*n]), nil
}

// Unselect selects nothing.
func (t *Terminal) Unselect() {
	const optSelection = 22
	call(t.a.set, t.term, int32(optSelection), uintptr(0))
}

// Phase is a stage of selecting with the mouse.
type Phase uint8

// The stages.
const (
	Press Phase = iota
	Drag
	Release
)

// cellUnits is how finely Select measures: a cell is this wide and high.
const cellUnits = 100

// Select selects text as the mouse, at x and y cells from the top left of the
// view, does what p says. Two and three presses in a row take words and
// lines.
func (t *Terminal) Select(p Phase, x, y float64) {
	const (
		optRef, optAt, optDistance, optTime, optInterval, optGeometry = 1, 2, 3, 4, 5, 9
		view, optSelection                                            = 1, 22
	)
	cx, cy := min(max(int(x), 0), t.cols-1), min(max(int(y), 0), t.lrow-1)
	ref := new(gridRef)
	if call(t.a.gridRef, t.term, point{tag: view, x: uint16(cx), y: uint32(cy)}, ptr(ref)) != success {
		return
	}
	ev := [...]uintptr{t.press, t.drag, t.release}[p]
	call(t.a.gestureSet, ev, int32(optRef), ptr(ref))
	at := &[2]float64{x * cellUnits, y * cellUnits}
	switch p {
	case Press:
		now, interval, distance := new(uint64), new(uint64), new(float64)
		*now, *interval, *distance = uint64(time.Since(started)), uint64(500*time.Millisecond), cellUnits
		call(t.a.gestureSet, ev, int32(optTime), ptr(now))
		call(t.a.gestureSet, ev, int32(optInterval), ptr(interval))
		call(t.a.gestureSet, ev, int32(optDistance), ptr(distance))
		call(t.a.gestureSet, ev, int32(optAt), ptr(at))
	case Drag:
		g := &[4]uint32{uint32(t.cols), cellUnits, 0, uint32(t.lrow * cellUnits)}
		call(t.a.gestureSet, ev, int32(optGeometry), ptr(g))
		call(t.a.gestureSet, ev, int32(optAt), ptr(at))
	}
	s := new(selection)
	switch r := call(t.a.gesture, t.gesture, t.term, ev, ptr(s)); {
	case r == success:
		call(t.a.set, t.term, int32(optSelection), ptr(s))
	case r == noValue && p != Release:
		t.Unselect()
	}
	runtime.KeepAlive(t)
}

var started = time.Now()
