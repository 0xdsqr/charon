package gui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xdsqr/gesso/svg"
	"github.com/0xdsqr/gesso/ui"
)

// session is one or more blocks on a host, listed under it in the sidebar.
// Only one is in the window, but terminals in the others go on.
type session struct {
	id     uint64
	host   string   // its name, or "" for this Mac's own screen, which is not listed
	name   string   // made up until the user changes it, or "" to go by what it shows
	blocks []*block // from the left; there is always one
	focus  *block   // the one that has the keyboard
}

func (s *session) key() string { return "session:" + strconv.FormatUint(s.id, 10) }

func (s *session) title() string { return cmp.Or(s.name, s.focus.title()) }

func (s *session) icon() *svg.Icon {
	if len(s.blocks) > 1 {
		return icBlocks
	}
	return kinds[s.focus.kind].icon
}

func (s *session) failed() bool { return slices.ContainsFunc(s.blocks, (*block).failed) }

// renaming is a session's name being typed in the sidebar.
type renaming struct {
	session *session
	field   ui.TextField
	begun   bool // the field is there, and was given the keyboard
}

const renameKey = "session-name"

func (a *App) startRenaming(s *session) {
	a.rename = &renaming{session: s}
	a.rename.field.SetText(s.title())
	a.rename.field.SelectAll()
	a.focusTerminal = false
	a.reveal(s)
}

// stopRenaming keeps what was typed, or not. Nothing typed makes the session
// go by what it shows.
func (a *App) stopRenaming(keep bool) {
	s, name := a.rename.session, strings.TrimSpace(a.rename.field.Text())
	if a.rename = nil; !keep {
		return
	}
	if s.name == "" && name == s.focus.title() {
		return // left alone, so it goes on changing by itself
	}
	s.name = name
}

// can reports whether a block of kind k can be opened on m, and says why not
// or what it is.
func (a *App) can(m *machine, k kind) (about string, ok bool) {
	switch k {
	case terminalKind:
		if m.status == offline || m.status == missing {
			return m.status.String(), false
		}
		return "A shell on " + m.Name, true
	case screenKind:
		if why := noScreen(m); why != "" {
			return why, false
		}
		if c := a.checks[m.tail.ID]; c == nil || !c.done {
			return "Checking…", true
		} else if c.err != nil {
			return c.err.Error(), false
		}
		return "See what is on " + m.Name, true
	}
	return "A coding agent, coming later", false
}

// open starts a session on m, with one block, and shows it.
func (a *App) open(m *machine, k kind) { a.show(a.add(m.Name, k)) }

func (a *App) add(host string, k kind) *session {
	a.sessionCount++
	s := &session{id: a.sessionCount, host: host}
	if host != "" {
		s.name = a.newName()
	}
	a.sessions = append(a.sessions, s)
	a.addBlock(s, k, false)
	return s
}

// show puts a session in the window.
func (a *App) show(s *session) {
	if a.current != s {
		a.leave()
	}
	a.current = s
	if s.host != "" {
		a.selected = s.host
		a.reveal(s)
	}
	for _, b := range s.blocks {
		if b.kind == screenKind && b.watch == nil {
			a.startWatching(b)
		}
	}
	a.focusTerminal = true
}

// reveal scrolls the sidebar to a session.
func (a *App) reveal(s *session) {
	row := 0
	for _, m := range a.machines {
		mine := a.sessionsOn(m.Name)
		if i := slices.Index(mine, s); i >= 0 {
			a.root.RevealRow("machines", row+1+i)
			return
		}
		row += 1 + len(mine)
	}
}

// leave takes the session in the window out of it. Terminals go on.
func (a *App) leave() {
	s := a.current
	if a.current = nil; s == nil {
		return
	}
	for _, b := range s.blocks {
		b.stopWatching()
	}
	if s.host == "" {
		a.drop(s)
	}
}

func (a *App) drop(s *session) {
	a.sessions = slices.DeleteFunc(a.sessions, func(o *session) bool { return o == s })
}

// close ends a session. If it was in the window, the one beside it on the
// same host takes its place, or the host itself.
func (a *App) close(s *session) {
	mine := a.sessionsOn(s.host)
	at := slices.Index(mine, s)
	if at < 0 {
		return // closed already
	}
	for _, b := range s.blocks {
		b.stop()
	}
	a.drop(s)
	if a.current != s {
		return
	}
	a.current = nil
	if mine = slices.Delete(mine, at, at+1); len(mine) > 0 && s.host != "" {
		a.show(mine[min(at, len(mine)-1)])
	}
}

func (a *App) sessionsOn(host string) []*session {
	var out []*session
	for _, s := range a.sessions {
		if s.host == host {
			out = append(out, s)
		}
	}
	return out
}
