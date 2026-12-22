package gui

import (
	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/platform"
)

// actions is what each of [keys.Actions] does.
func (a *App) actions() map[string]func() {
	return map[string]func(){
		keys.NewSession:      a.NewSession,
		keys.NewTerminal:     func() { a.NewBlock(terminalKind, false) },
		keys.NewTerminalLeft: func() { a.NewBlock(terminalKind, true) },
		keys.NewScreen:       func() { a.NewBlock(screenKind, false) },
		keys.NewScreenLeft:   func() { a.NewBlock(screenKind, true) },
		keys.NextBlock:       func() { a.stepBlock(1) },
		keys.PreviousBlock:   func() { a.stepBlock(-1) },
		keys.CloseBlock:      a.CloseBlock,
		keys.RenameSession:   a.RenameSession,
		keys.SettleSession:   a.SettleSession,
		keys.CloseSession:    a.CloseSession,
		keys.AddHost:         a.Add,
		keys.ToggleSidebar:   a.ToggleSidebar,
		keys.Refresh:         a.Refresh,
		keys.ShowThisMac:     a.WatchThisMac,
	}
}

// Do runs an action by its name. A dialog has to be answered first.
func (a *App) Do(name string) {
	if a.form != nil || a.remove != "" {
		return
	}
	a.menu = nil
	a.actions()[name]()
}

// commands are the actions as menu items, which is also what makes their keys
// work.
func (a *App) commands(redraw func()) []platform.Command {
	var out []platform.Command
	for _, act := range keys.Actions {
		k := a.keys[act.Name]
		out = append(out, platform.Command{Menu: platform.MenuView, Title: act.Title, Key: k.Key, Mods: k.Mods, Run: func() {
			a.Do(act.Name)
			redraw()
		}})
	}
	return out
}

// tip is a tooltip for something an action also does.
func (a *App) tip(text, action string) string {
	if s := a.keys[action].Symbols(); s != "" {
		return text + " (" + s + ")"
	}
	return text
}

// NewSession asks what to open on the selected host.
func (a *App) NewSession() {
	if a.find(a.selected) == nil {
		a.Add()
		return
	}
	a.check(a.selected)
	at := geom.Point{X: platform.TallTitleBarControlsEnd, Y: titleBar} // without a sidebar
	if n := a.root.Find("new:" + a.selected); n != nil && !a.closed {
		f := n.Frame()
		at = geom.Point{X: f.X, Y: f.Y + f.H}
	}
	a.menu = &menu{host: a.selected, onlyNew: true, fromKeys: true, at: at}
}

// RenameSession lets the user type a name for the session in the window.
func (a *App) RenameSession() {
	if s := a.current; s != nil && s.host != "" {
		a.closed = false // it is typed in the sidebar
		a.startRenaming(s)
	}
}

// SettleSession puts away the session in the window.
func (a *App) SettleSession() {
	if s := a.current; s != nil && s.host != "" {
		a.settle(s)
	}
}

// CloseSession ends the session in the window.
func (a *App) CloseSession() {
	if a.current != nil {
		a.close(a.current)
	}
}
