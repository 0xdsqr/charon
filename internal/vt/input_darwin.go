package vt

import "github.com/0xdsqr/gesso/input"

// Modifier keys, as the library numbers them.
const (
	modShift uint16 = 1 << iota
	modControl
	modOption
	modCommand
)

func mods(m input.Modifiers) uint16 {
	var out uint16
	for _, p := range [...]struct {
		in  input.Modifiers
		out uint16
	}{{input.Shift, modShift}, {input.Control, modControl}, {input.Option, modOption}, {input.Command, modCommand}} {
		if m&p.in != 0 {
			out |= p.out
		}
	}
	return out
}

// Key returns what to send the program for a key, or nothing. With
// optionAsAlt, Option is the Alt key instead of typing other characters.
func (t *Terminal) Key(ev input.Event, optionAsAlt bool) []byte {
	const (
		release, press, repeat = 0, 1, 2
		optOption              = 7
	)
	action := int32(press)
	switch {
	case ev.Kind == input.KeyUp:
		action = release
	case ev.Kind != input.KeyDown:
		return nil
	case ev.Repeat:
		action = repeat
	}
	text, plain := ev.Text, uint32(0)
	if ev.Key < input.KeyEnter {
		plain = uint32(ev.Key)
	}
	if ev.Mods&input.Option != 0 && optionAsAlt && plain != 0 {
		text = string(ev.Key)
	}
	// Control characters are for the library to work out.
	for _, r := range text {
		if r < ' ' || r == 0x7f || r >= 0xf700 && r <= 0xf8ff {
			text = ""
			break
		}
	}
	if text == "" && ev.Mods&input.Control != 0 && plain != 0 {
		text = string(ev.Key)
	}
	var consumed uint16
	if text != "" && text != string(ev.Key) {
		consumed = mods(ev.Mods & input.Shift)
		if !optionAsAlt {
			consumed |= mods(ev.Mods & input.Option)
		}
	}
	a := t.a
	call(a.keyAction, t.key, action)
	call(a.keyKey, t.key, keyOf(ev.Code))
	call(a.keyMods, t.key, mods(ev.Mods))
	call(a.keyConsumed, t.key, consumed)
	call(a.keyPlain, t.key, plain)
	t.in = append(t.in[:0], text...)
	var s cString
	if len(t.in) > 0 {
		s = cString{addr(&t.in[0]), uint(len(t.in))}
	}
	call(a.keyText, t.key, s)
	call(a.keysFrom, t.keys, t.term)
	if optionAsAlt {
		alt := new(int32)
		*alt = 1
		call(a.keysSet, t.keys, int32(optOption), ptr(alt))
	}
	n := new(uint)
	if call(a.encodeKey, t.keys, t.key, ptr(&t.out), uint(len(t.out)), ptr(n)) != success || *n == 0 {
		return nil
	}
	return append([]byte(nil), t.out[:*n]...)
}

// Button is a mouse button, or the wheel, which counts as buttons.
type Button int32

// The buttons, as the library numbers them.
const (
	NoButton   Button = 0
	Left       Button = 1
	Right      Button = 2
	Middle     Button = 3
	ScrollUp   Button = 4
	ScrollDown Button = 5
)

// Mouse returns what to send a program that asked for the mouse, which is at
// x and y cells from the top left. held is whether any button is down.
func (t *Terminal) Mouse(p Phase, b Button, held bool, x, y float64, m input.Modifiers) []byte {
	const optSize, optHeld, optOnce = 3, 4, 5
	a := t.a
	call(a.mouseFrom, t.mouse, t.term)
	size := &struct {
		size                  uint
		w, h, cellW, cellH    uint32
		top, bottom, rgt, lft uint32
	}{w: uint32(t.cols * cellUnits), h: uint32(t.lrow * cellUnits), cellW: cellUnits, cellH: cellUnits}
	size.size = 40
	yes, down := new(bool), new(bool)
	*yes, *down = true, held
	call(a.mouseSet, t.mouse, int32(optSize), ptr(size))
	call(a.mouseSet, t.mouse, int32(optHeld), ptr(down))
	call(a.mouseSet, t.mouse, int32(optOnce), ptr(yes))
	call(a.mouseAction, t.mouseEvent, [...]int32{Press: 0, Drag: 2, Release: 1}[p])
	if b == NoButton {
		call(a.mouseNoButton, t.mouseEvent)
	} else {
		call(a.mouseButton, t.mouseEvent, int32(b))
	}
	call(a.mouseMods, t.mouseEvent, mods(m))
	call(a.mouseAt, t.mouseEvent, struct{ X, Y float32 }{float32(x * cellUnits), float32(y * cellUnits)})
	n := new(uint)
	if call(a.encodeMouse, t.mouse, t.mouseEvent, ptr(&t.out), uint(len(t.out)), ptr(n)) != success || *n == 0 {
		return nil
	}
	return append([]byte(nil), t.out[:*n]...)
}

// keyOf is the library's number for a key.
func keyOf(c input.Code) int32 {
	const (
		a, digit0, f1, f13, keypad0 = 20, 6, 121, 133, 80
	)
	switch {
	case c >= input.CodeA && c <= input.CodeZ:
		return a + int32(c-input.CodeA)
	case c >= input.Code1 && c <= input.Code9:
		return digit0 + 1 + int32(c-input.Code1)
	case c >= input.CodeF1 && c <= input.CodeF12:
		return f1 + int32(c-input.CodeF1)
	case c >= input.CodeF13 && c <= input.CodeF20:
		return f13 + int32(c-input.CodeF13)
	case c >= input.CodeKeypad1 && c <= input.CodeKeypad9:
		return keypad0 + 1 + int32(c-input.CodeKeypad1)
	}
	return keys[c]
}

var keys = map[input.Code]int32{
	input.CodeBackquote: 1, input.CodeBackslash: 2, input.CodeLeftBracket: 3, input.CodeRightBracket: 4,
	input.CodeComma: 5, input.Code0: 6, input.CodeEqual: 16, input.CodeNonUSBackslash: 17, input.CodeRo: 18, input.CodeYen: 19,
	input.CodeMinus: 46, input.CodePeriod: 47, input.CodeQuote: 48, input.CodeSemicolon: 49, input.CodeSlash: 50,
	input.CodeBackspace: 53, input.CodeMenu: 55, input.CodeEnter: 58, input.CodeSpace: 63, input.CodeTab: 64,
	input.CodeDelete: 68, input.CodeEnd: 69, input.CodeHome: 71, input.CodeInsert: 72, input.CodePageDown: 73, input.CodePageUp: 74,
	input.CodeArrowDown: 75, input.CodeArrowLeft: 76, input.CodeArrowRight: 77, input.CodeArrowUp: 78,
	input.CodeNumLock: 79, input.CodeKeypad0: 80, input.CodeKeypadPlus: 90, input.CodeKeypadComma: 94, input.CodeKeypadPeriod: 95,
	input.CodeKeypadDivide: 96, input.CodeKeypadEnter: 97, input.CodeKeypadEqual: 98, input.CodeKeypadMultiply: 104, input.CodeKeypadMinus: 107,
	input.CodeEscape: 120, input.CodePrintScreen: 148, input.CodeScrollLock: 149, input.CodePause: 150,
}
