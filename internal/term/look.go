package term

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/0xdsqr/charon/internal/vt"
)

// Look is how terminals look and behave.
type Look struct {
	vt.Look
	// Font is a font family, or "" for the system's.
	Font string
	// Size is in points.
	Size float32
	// CursorText is what is under a block cursor, or nil for the background.
	CursorText *vt.RGB
	// Selection is the colour behind selected text, and SelectionText that of
	// the text, or nil to leave it.
	Selection     vt.RGB
	SelectionText *vt.RGB
	// OptionAsAlt makes Option the Alt key.
	OptionAsAlt bool
}

// DefaultLook is what a terminal looks like when the user has not said.
func DefaultLook() Look {
	return Look{
		Look: vt.Look{Foreground: vt.RGB{R: 0xe6, G: 0xe4, B: 0xec}, Background: vt.RGB{R: 0x14, G: 0x13, B: 0x18}},
		Size: 13, Selection: vt.RGB{R: 0x45, G: 0x3a, B: 0x66},
	}
}

// UserLook is the look of the user's Ghostty, so that terminals are the same
// everywhere, or the default without one.
func UserLook() Look {
	l := DefaultLook()
	home, err := os.UserHomeDir()
	if err != nil {
		return l
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".config")
	}
	for _, path := range []string{
		filepath.Join(dir, "ghostty", "config"),
		filepath.Join(home, "Library", "Application Support", "com.mitchellh.ghostty", "config"),
	} {
		if f, err := os.Open(path); err == nil {
			l.read(f)
			_ = f.Close()
		}
	}
	return l
}

// read takes what it knows from a Ghostty configuration and skips the rest.
func (l *Look) read(r io.Reader) {
	colour := func(to **vt.RGB, v string) {
		if c, ok := parseColour(v); ok {
			*to = &c
		}
	}
	font := false
	for sc := bufio.NewScanner(r); sc.Scan(); {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(k), "#") {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.TrimSpace(k) {
		case "font-family":
			if !font && v != "" { // the rest are for what the first lacks
				l.Font, font = v, true
			}
		case "font-size":
			if n, err := strconv.ParseFloat(v, 32); err == nil && n >= 4 && n <= 200 {
				l.Size = float32(n)
			}
		case "foreground":
			if c, ok := parseColour(v); ok {
				l.Foreground = c
			}
		case "background":
			if c, ok := parseColour(v); ok {
				l.Background = c
			}
		case "cursor-color":
			colour(&l.Cursor, v)
		case "cursor-text":
			colour(&l.CursorText, v)
		case "selection-background":
			if c, ok := parseColour(v); ok {
				l.Selection = c
			}
		case "selection-foreground":
			colour(&l.SelectionText, v)
		case "palette":
			n, c, _ := strings.Cut(v, "=")
			i, err := strconv.Atoi(strings.TrimSpace(n))
			rgb, ok := parseColour(c)
			if err != nil || !ok || i < 0 || i > 15 {
				continue
			}
			if l.Palette == nil {
				l.Palette = ansi()
			}
			l.Palette[i] = rgb
		case "macos-option-as-alt":
			l.OptionAsAlt = v != "" && v != "false"
		}
	}
}

func parseColour(s string) (vt.RGB, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	n, err := strconv.ParseUint(s, 16, 24)
	if err != nil || len(s) != 6 {
		return vt.RGB{}, false
	}
	return vt.RGB{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n)}, true
}

// ansi is Ghostty's own 16 colours, for a configuration that sets only some.
func ansi() []vt.RGB {
	var out []vt.RGB
	for _, s := range strings.Fields("1d1f21 cc6666 b5bd68 f0c674 81a2be b294bb 8abeb7 c5c8c6 666666 d54e53 b9ca4a e7c547 7aa6da c397d8 70c0b1 eaeaea") {
		c, _ := parseColour(s)
		out = append(out, c)
	}
	return out
}
