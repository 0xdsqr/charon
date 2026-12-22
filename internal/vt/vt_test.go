package vt

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/0xdsqr/gesso/input"
)

var (
	white = RGB{250, 250, 250}
	black = RGB{10, 10, 10}
)

func open(t testing.TB, cols, rows int) (*Terminal, *[]byte) {
	t.Helper()
	if os.Getenv(Library) == "" {
		t.Skip(Library + " does not say where libghostty-vt is")
	}
	sent := &[]byte{}
	v, err := New(cols, rows, Look{Foreground: white, Background: black, Palette: []RGB{1: {200, 1, 2}}}, func(b []byte) { *sent = append(*sent, b...) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v, sent
}

func line(r Row) string {
	var b strings.Builder
	for _, c := range r.Cells {
		if c.Text == "" {
			c.Text = "·"
		}
		b.WriteString(c.Text)
	}
	return strings.TrimRight(b.String(), "·")
}

func TestScreen(t *testing.T) {
	v, _ := open(t, 20, 4)
	fmt.Fprint(v, "hi \x1b[1;31mred\x1b[0m \x1b[7minv\x1b[0m\r\n\x1b[48;2;1;2;3m \x1b[0m日e\u0301👩‍🚀")
	if !v.Update() {
		t.Fatal("nothing changed")
	}
	rows := v.Rows()
	if got := line(rows[0]); got != "hi red inv" {
		t.Errorf("first line %q", got)
	}
	if got := line(rows[1]); !strings.HasPrefix(got, " 日·e\u0301👩") {
		t.Errorf("second line %q", got)
	}
	if c := rows[0].Cells[3]; c.Foreground != (RGB{200, 1, 2}) || c.Flags&Bold == 0 || c.Background != black {
		t.Errorf("red is %+v", c)
	}
	if c := rows[0].Cells[7]; c.Foreground != black || c.Background != white {
		t.Errorf("inverse is %+v", c)
	}
	if c := rows[1].Cells[0]; c.Background != (RGB{1, 2, 3}) {
		t.Errorf("background is %+v", c)
	}
	if c := v.Cursor(); !c.Visible || c.Y != 1 || c.Color != white {
		t.Errorf("cursor %+v", c)
	}
}

func TestOnlyChangedRowsChange(t *testing.T) {
	v, _ := open(t, 20, 4)
	fmt.Fprint(v, "one\r\ntwo\r\nthree")
	v.Update()
	if v.Update() {
		t.Error("changed with nothing written")
	}
	before := []uint64{v.Rows()[0].Version, v.Rows()[2].Version}
	fmt.Fprint(v, "!")
	if !v.Update() || v.Rows()[0].Version != before[0] || v.Rows()[2].Version == before[1] {
		t.Error("the wrong rows changed")
	}
}

func TestReplies(t *testing.T) {
	v, sent := open(t, 20, 4)
	fmt.Fprint(v, "ab\x1b[6n")
	if string(*sent) != "\x1b[1;3R" {
		t.Errorf("sent %q", *sent)
	}
}

func TestHold(t *testing.T) {
	v, _ := open(t, 20, 4)
	fmt.Fprint(v, "\x1b[?2026hhalf")
	if v.Update() {
		t.Error("showed half a drawing")
	}
	fmt.Fprint(v, "\x1b[?2026l")
	if !v.Update() || line(v.Rows()[0]) != "half" {
		t.Error("did not show it when done")
	}
}

func TestScrollAndTitle(t *testing.T) {
	v, _ := open(t, 20, 3)
	for i := range 30 {
		fmt.Fprintf(v, "line %d\r\n", i)
	}
	fmt.Fprint(v, "\x1b]0;a title\x07")
	v.Scroll(-10)
	v.Update()
	if got := line(v.Rows()[0]); got != "line 18" {
		t.Errorf("scrolled to %q", got)
	}
	v.ScrollToEnd()
	v.Update()
	if got := line(v.Rows()[0]); got != "line 28" {
		t.Errorf("back at %q", got)
	}
	if v.Title() != "a title" {
		t.Errorf("title %q", v.Title())
	}
	if v.AlternateScreen() {
		t.Error("on the alternate screen")
	}
	if fmt.Fprint(v, "\x1b[?1049h"); !v.AlternateScreen() {
		t.Error("not on the alternate screen")
	}
}

func TestResize(t *testing.T) {
	v, _ := open(t, 10, 3)
	fmt.Fprint(v, "0123456789abc")
	v.Resize(20, 5, 8, 16)
	v.Update()
	if len(v.Rows()) != 5 || line(v.Rows()[0]) != "0123456789abc" {
		t.Errorf("%d rows, the first %q", len(v.Rows()), line(v.Rows()[0]))
	}
}

func TestSelect(t *testing.T) {
	v, _ := open(t, 20, 3)
	fmt.Fprint(v, "some words here\r\nand more")
	if _, err := v.Selected(); err == nil {
		t.Error("something is selected")
	}
	v.Select(Press, 5.1, 0.5)
	v.Select(Drag, 9.9, 0.5)
	v.Select(Release, 9.9, 0.5)
	if s, err := v.Selected(); s != "words" || err != nil {
		t.Errorf("selected %q, %v", s, err)
	}
	v.Update()
	if r := v.Rows()[0]; r.From != 5 || r.To != 10 {
		t.Errorf("selection from %d to %d", r.From, r.To)
	}
	v.Unselect()
	v.Update()
	if r := v.Rows()[0]; r.To != 0 {
		t.Error("still selected")
	}
	for range 2 {
		v.Select(Press, 12.5, 0.5)
		v.Select(Release, 12.5, 0.5)
	}
	if s, _ := v.Selected(); s != "here" {
		t.Errorf("two presses selected %q", s)
	}
}

func TestKeys(t *testing.T) {
	v, _ := open(t, 20, 3)
	key := func(k input.Key, c input.Code, m input.Modifiers, text string) input.Event {
		return input.Event{Kind: input.KeyDown, Key: k, Code: c, Mods: m, Text: text}
	}
	for _, c := range []struct {
		name string
		ev   input.Event
		alt  bool
		want string
	}{
		{"a", key('a', input.CodeA, 0, "a"), false, "a"},
		{"A", key('a', input.CodeA, input.Shift, "A"), false, "A"},
		{"control c", key('c', input.CodeC, input.Control, "\x03"), false, "\x03"},
		{"control c, no text", key('c', input.CodeC, input.Control, ""), false, "\x03"},
		{"enter", key(input.KeyEnter, input.CodeEnter, 0, "\r"), false, "\r"},
		{"tab", key(input.KeyTab, input.CodeTab, 0, "\t"), false, "\t"},
		{"escape", key(input.KeyEscape, input.CodeEscape, 0, "\x1b"), false, "\x1b"},
		{"backspace", key(input.KeyBackspace, input.CodeBackspace, 0, "\x7f"), false, "\x7f"},
		{"up", key(input.KeyArrowUp, input.CodeArrowUp, 0, ""), false, "\x1b[A"},
		{"option s", key('s', input.CodeS, input.Option, "ß"), false, "ß"},
		{"alt b", key('b', input.CodeB, input.Option, "∫"), true, "\x1bb"},
		{"space", key(input.KeySpace, input.CodeSpace, 0, " "), false, " "},
		{"let go", input.Event{Kind: input.KeyUp, Key: 'a', Code: input.CodeA}, false, ""},
	} {
		if got := string(v.Key(c.ev, c.alt)); got != c.want {
			t.Errorf("%s sends %q, want %q", c.name, got, c.want)
		}
	}
	fmt.Fprint(v, "\x1b[?1h") // as an editor asks for
	if got := string(v.Key(key(input.KeyArrowUp, input.CodeArrowUp, 0, ""), false)); got != "\x1bOA" {
		t.Errorf("up in an application sends %q", got)
	}
}

func TestPaste(t *testing.T) {
	v, _ := open(t, 20, 3)
	if got := string(v.Paste("a\nb")); got != "a\rb" {
		t.Errorf("pasted %q", got)
	}
	fmt.Fprint(v, "\x1b[?2004h")
	if got := string(v.Paste("a\nb")); got != "\x1b[200~a\nb\x1b[201~" {
		t.Errorf("pasted %q in brackets", got)
	}
}

func TestMouse(t *testing.T) {
	v, _ := open(t, 20, 5)
	if v.WantsMouse() || v.Mouse(Press, Left, true, 2.5, 1.5, 0) != nil {
		t.Error("the mouse is wanted")
	}
	fmt.Fprint(v, "\x1b[?1002h\x1b[?1006h")
	if !v.WantsMouse() {
		t.Error("the mouse is not wanted")
	}
	if got := string(v.Mouse(Press, Left, true, 2.5, 1.5, 0)); got != "\x1b[<0;3;2M" {
		t.Errorf("a press sends %q", got)
	}
	if got := string(v.Mouse(Release, Left, false, 2.5, 1.5, 0)); got != "\x1b[<0;3;2m" {
		t.Errorf("a release sends %q", got)
	}
	if got := string(v.Mouse(Press, ScrollUp, false, 2.5, 1.5, 0)); got != "\x1b[<64;3;2M" {
		t.Errorf("the wheel sends %q", got)
	}
}

// BenchmarkFull is a full screen changing, as when scrolling.
func BenchmarkFull(b *testing.B) {
	v, _ := open(b, 200, 60)
	text := []byte("\x1b[H")
	for i := range 60 {
		text = fmt.Appendf(text, "\x1b[3%dm%-100d\x1b[0m%-90d\r\n", i%8, i, i)
	}
	for b.Loop() {
		_, _ = v.Write(text)
		v.Update()
	}
}

func BenchmarkWrite(b *testing.B) {
	v, _ := open(b, 200, 60)
	text := []byte(strings.Repeat("the quick brown fox jumps over the lazy dog\r\n", 1500))
	b.SetBytes(int64(len(text)))
	for b.Loop() {
		_, _ = v.Write(text)
	}
}
