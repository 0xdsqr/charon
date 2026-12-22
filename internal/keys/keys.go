// Package keys has everything the window does from the keyboard: what each
// action is called, the key it starts with, and how the configuration
// changes that.
package keys

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xdsqr/gesso/input"
)

// The names of the actions, as they are in the configuration.
const (
	NewSession      = "new-session"
	NewTerminal     = "new-terminal"
	NewTerminalLeft = "new-terminal-left"
	NewScreen       = "new-screen"
	NewScreenLeft   = "new-screen-left"
	NextBlock       = "next-block"
	PreviousBlock   = "previous-block"
	CloseBlock      = "close-block"
	RenameSession   = "rename-session"
	SettleSession   = "settle-session"
	CloseSession    = "close-session"
	AddHost         = "add-host"
	ToggleSidebar   = "toggle-sidebar"
	Refresh         = "refresh"
	ShowThisMac     = "show-this-mac"
)

// Action is something the window does.
type Action struct {
	Name  string
	Title string // in the menu
	Key   string // to start with, or "" for none
}

// Actions are all of them, in the order of the menu. To add one, list it here
// and say what it does in the window's actions.
var Actions = []Action{
	{NewSession, "New Session…", "cmd+n"},
	{NewTerminal, "New Terminal", "cmd+t"},
	{NewTerminalLeft, "New Terminal on the Left", "cmd+opt+t"},
	{NewScreen, "New Screen", "cmd+s"},
	{NewScreenLeft, "New Screen on the Left", "cmd+opt+s"},
	{NextBlock, "Next Block", "cmd+]"},
	{PreviousBlock, "Previous Block", "cmd+["},
	{CloseBlock, "Close Block", "cmd+shift+w"},
	{RenameSession, "Rename Session", "cmd+shift+r"},
	{SettleSession, "Settle Session", "cmd+shift+s"},
	{CloseSession, "Close Session", ""},
	{AddHost, "Add Host…", "cmd+shift+n"},
	{ToggleSidebar, "Toggle Sidebar", "cmd+b"},
	{Refresh, "Refresh", "cmd+r"},
	{ShowThisMac, "Show This Mac's Screen", ""},
}

// taken are the keys that macOS and text need.
const taken = "qhmwcvxaz"

// Key is a key with its modifiers. The zero Key is none.
type Key struct {
	Key  input.Key
	Mods input.Modifiers
}

type modifier struct {
	mod    input.Modifiers
	symbol string
	names  []string // the first is the one we write
}

var mods = []modifier{
	{input.Control, "⌃", []string{"ctrl", "control"}},
	{input.Option, "⌥", []string{"opt", "option", "alt"}},
	{input.Shift, "⇧", []string{"shift"}},
	{input.Command, "⌘", []string{"cmd", "command", "super"}},
}

// Parse reads a key such as "cmd+shift+r". An empty one is no key.
func Parse(s string) (Key, error) {
	if s == "" {
		return Key{}, nil
	}
	var k Key
	before, last := "", s
	// The key itself may be a plus.
	if i := strings.LastIndex(s[:len(s)-1], "+"); i >= 0 {
		before, last = s[:i], s[i+1:]
	}
	for name := range strings.SplitSeq(before, "+") {
		if before == "" {
			break
		}
		i := slices.IndexFunc(mods, func(m modifier) bool {
			return slices.Contains(m.names, strings.ToLower(strings.TrimSpace(name)))
		})
		if i < 0 {
			return Key{}, fmt.Errorf("%q: %q is not cmd, shift, opt or ctrl", s, name)
		}
		k.Mods |= mods[i].mod
	}
	last = strings.ToLower(strings.TrimSpace(last))
	r, n := utf8.DecodeRuneInString(last)
	switch {
	case n == 0 || n != len(last) || !unicode.IsGraphic(r):
		return Key{}, fmt.Errorf("%q must end in one letter, digit or sign", s)
	case k.Mods&^input.Shift == 0:
		return Key{}, fmt.Errorf("%q needs cmd, opt or ctrl, or it could not be typed", s)
	case k.Mods == input.Command && strings.ContainsRune(taken, r):
		return Key{}, fmt.Errorf("%q already does something else on a Mac", s)
	}
	k.Key = input.Key(r)
	return k, nil
}

// String is the key as [Parse] reads it.
func (k Key) String() string {
	if k.Key == 0 {
		return ""
	}
	var b strings.Builder
	for _, m := range slices.Backward(mods) {
		if k.Mods&m.mod != 0 {
			b.WriteString(m.names[0] + "+")
		}
	}
	return b.String() + string(rune(k.Key))
}

// Symbols is the key as the Mac shows it, such as "⇧⌘R".
func (k Key) Symbols() string {
	if k.Key == 0 {
		return ""
	}
	var b strings.Builder
	for _, m := range mods {
		if k.Mods&m.mod != 0 {
			b.WriteString(m.symbol)
		}
	}
	return b.String() + strings.ToUpper(string(rune(k.Key)))
}

// Resolve returns the key of every action that has one, by the action's name.
// changes are the configuration's: a key for each action, or "" for none.
// A key that is given to an action is taken from the one that starts with it.
// With an error, what is wrong is as it would be without it.
func Resolve(changes map[string]string) (map[string]Key, error) {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		if !slices.ContainsFunc(Actions, func(a Action) bool { return a.Name == name }) {
			errs = append(errs, fmt.Errorf("keys: there is no %q; charon keys lists them", name))
		}
	}
	out := map[string]Key{}
	by := map[Key]string{}
	give := func(name string, k Key) bool {
		if k == (Key{}) {
			return true
		}
		if by[k] != "" {
			return false
		}
		out[name], by[k] = k, name
		return true
	}
	settled := map[string]bool{}
	for _, a := range Actions {
		s, ok := changes[a.Name]
		if !ok {
			continue
		}
		k, err := Parse(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("keys: %s: %w", a.Name, err))
			continue
		}
		settled[a.Name] = true
		if !give(a.Name, k) {
			errs = append(errs, fmt.Errorf("keys: %s and %s are both %q", by[k], a.Name, s))
		}
	}
	for _, a := range Actions {
		if !settled[a.Name] {
			k, _ := Parse(a.Key)
			give(a.Name, k)
		}
	}
	return out, errors.Join(errs...)
}
