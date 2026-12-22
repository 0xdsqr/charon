package gui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/svg"
	"github.com/0xdsqr/gesso/ui"
)

// kind is what a session is of.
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

// session is something open on a host, listed under it in the sidebar.
type session struct {
	id   uint64
	host string // its name, or "" for this Mac's own screen, which is not listed
	kind kind
	name string // made up until the user changes it, or "" to go by what it runs
	term *terminal
	// watch is nil while the screen is not looked at: nothing is sent then.
	watch *watching
}

func (s *session) key() string { return "session:" + strconv.FormatUint(s.id, 10) }

func (s *session) title() string { return cmp.Or(s.name, s.ownTitle()) }

// ownTitle is what the session is called without a name.
func (s *session) ownTitle() string {
	if s.kind == terminalKind && s.term.session != nil {
		return cmp.Or(s.term.session.Title(), kinds[s.kind].name)
	}
	return kinds[s.kind].name
}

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

// stopRenaming keeps what was typed, or not. Nothing typed gives the session
// its own title back.
func (a *App) stopRenaming(keep bool) {
	s, name := a.rename.session, strings.TrimSpace(a.rename.field.Text())
	if a.rename = nil; !keep {
		return
	}
	if s.name == "" && name == s.ownTitle() {
		return // left alone, so it goes on changing by itself
	}
	s.name = name
}

// failed reports whether the session has ended and is only there to say why.
func (s *session) failed() bool {
	return s.term != nil && s.term.ended || s.watch != nil && s.watch.err != nil
}

// can reports whether a session of kind k can be opened on m, and says why
// not or what it is.
func (a *App) can(m *machine, k kind) (about string, ok bool) {
	switch k {
	case terminalKind:
		if m.status == offline || m.status == missing {
			return m.status.String(), false
		}
		return "A shell on " + m.Name, true
	case screenKind:
		switch {
		case m.status == thisMac:
			return "You are looking at it", false
		case m.tail != nil && m.kind != tailnet.Mac:
			return "Only for Macs", false
		case m.tail == nil || m.status != online:
			return cmp.Or(m.status.String(), "Only over Tailscale"), false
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

// open starts a session on m and shows it. There is one screen for each host,
// but there can be many terminals.
func (a *App) open(m *machine, k kind) {
	if k == screenKind {
		for _, s := range a.sessions {
			if s.host == m.Name && s.kind == k {
				a.show(s)
				return
			}
		}
	}
	s := a.add(m.Name, k)
	if k == terminalKind {
		a.startTerminal(s, m)
	}
	a.show(s)
}

func (a *App) add(host string, k kind) *session {
	a.sessionCount++
	s := &session{id: a.sessionCount, host: host, kind: k}
	if host != "" {
		s.name = a.newName()
	}
	a.sessions = append(a.sessions, s)
	return s
}

// OpenTerminal opens a terminal on the selected host.
func (a *App) OpenTerminal() {
	if m := a.find(a.selected); m != nil {
		if _, ok := a.can(m, terminalKind); ok {
			a.open(m, terminalKind)
		}
	}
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
	if s.kind == screenKind && s.watch == nil {
		a.startWatching(s)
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
	a.current = nil
	if s == nil || s.kind != screenKind {
		return
	}
	s.stopWatching()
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
	if s.term != nil && s.term.session != nil {
		s.term.session.Close()
	}
	s.stopWatching()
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
