// Package gui is Charon's window: the machines in a sidebar that can be
// closed, and the one selected beside it.
package gui

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/charon/internal/term"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/ui"
)

// Store keeps the machines; [config.Store] is the real one.
type Store interface {
	Load() (config.Config, error)
	Put(old string, m config.Machine) error
	Remove(name string) error
}

// Backend is what the window needs from the world.
type Backend struct {
	Store Store
	// Tailnet lists the machines on the tailnet. It is called in the
	// background.
	Tailnet func(ctx context.Context) ([]tailnet.Machine, error)
	// Check reports whether charon host on a machine lets us in. It is called
	// in the background.
	Check func(ctx context.Context, m tailnet.Machine) error
	// Watch opens a machine's screen in the window, or this Mac's own if m is
	// nil. It calls ended, on any goroutine, if the screen stops by itself.
	Watch func(m *tailnet.Machine, ended func(error)) (Screen, error)
	// Terminal runs cmd in a terminal; see [term.Start].
	Terminal func(cmd *exec.Cmd, changed func(), ended func(error)) (*term.Session, error)
	// OpenSettings opens where macOS lets Charon see the screen.
	OpenSettings func()
	// After is Post after a while.
	After func(d time.Duration, fn func())
	// Go runs fn in the background.
	Go func(fn func())
	// Post runs fn on the main goroutine and then redraws.
	Post func(fn func())
}

type status uint8

const (
	unknown status = iota
	online
	offline
	missing // not on the tailnet
	thisMac
)

func (s status) String() string {
	return [...]string{"", "Online", "Offline", "Not on your tailnet", "This Mac"}[s]
}

// machine is one in the sidebar, with what the tailnet says about it.
type machine struct {
	config.Machine
	key    string
	kind   tailnet.Kind
	status status
	tail   *tailnet.Machine // nil when it is not on the tailnet
}

// check is what we know about charon host on a machine.
type check struct {
	running, done bool
	err           error
}

// App is the window's state. Use it only on the main goroutine.
type App struct {
	b      Backend
	root   *ui.Root
	closed bool // the sidebar

	conf     config.Config
	confErr  error
	tail     []tailnet.Machine
	tailErr  error
	tailRead bool
	loading  bool

	machines []machine
	selected string            // a name
	checks   map[string]*check // by tailnet ID
	watched  *watching         // or nil

	terminals     map[string]*terminal // by the machine's name
	terminalCount uint64
	focusTerminal bool // give it the keyboard when it is next drawn

	menu   string // the machine whose menu is open, or ""
	menuAt geom.Point
	form   *form
	remove string // the machine to confirm removing, or ""
	failed string // why the last removal did not work
}

// New returns the window's state, with the machines read from the store.
// Call Refresh to ask the tailnet about them.
func New(b Backend) *App {
	a := &App{b: b, checks: map[string]*check{}, terminals: map[string]*terminal{}}
	a.root = ui.NewRoot(a.view)
	a.conf, a.confErr = b.Store.Load()
	a.join()
	return a
}

// Root returns the interface to draw.
func (a *App) Root() *ui.Root { return a.root }

// ToggleSidebar closes the sidebar, or opens it again.
func (a *App) ToggleSidebar() { a.closed = !a.closed }

// Refresh reads the files and the tailnet again.
func (a *App) Refresh() {
	if a.loading {
		return
	}
	a.loading = true
	a.b.Go(func() {
		ms, err := a.b.Tailnet(context.Background())
		a.b.Post(func() {
			a.loading, a.tailErr = false, err
			if err == nil {
				a.tail, a.tailRead = ms, true
			}
			a.reload()
			a.check()
		})
	})
}

// choose selects the machine called name.
func (a *App) choose(name string) {
	a.selected = name
	if m := a.find(name); a.watched != nil && (m == nil || m.tail == nil || m.tail.ID != a.watched.id) {
		a.StopWatching()
	}
	a.focusTerminal = true
	a.check()
}

// check asks the selected machine whether it can be connected to.
func (a *App) check() {
	m := a.find(a.selected)
	if m == nil || m.status != online || m.Open != config.Screen || m.kind != tailnet.Mac {
		return
	}
	c := a.checks[m.tail.ID]
	if c == nil {
		c = &check{}
		a.checks[m.tail.ID] = c
	}
	if c.running {
		return
	}
	c.running = true
	target := *m.tail
	a.b.Go(func() {
		err := a.b.Check(context.Background(), target)
		a.b.Post(func() { c.running, c.done, c.err = false, true, err })
	})
}

func (a *App) reload() {
	a.conf, a.confErr = a.b.Store.Load()
	a.join()
}

// join puts what the store and the tailnet know side by side.
func (a *App) join() {
	a.machines = a.machines[:0]
	found := false
	for _, m := range a.conf.Machines {
		v := machine{Machine: m, key: "machine:" + m.Name}
		if m.Open == config.Terminal {
			v.kind = tailnet.Linux
		}
		switch t := tailnet.Find(a.tail, m.Host); {
		case t == nil:
			if a.tailRead && a.conf.Network == config.Tailscale {
				v.status = missing
			}
		default:
			v.kind, v.status, v.tail = t.Kind, offline, t
			if t.Self {
				v.status = thisMac
			} else if t.Online {
				v.status = online
			}
		}
		if a.tailErr != nil {
			v.status = unknown // what we knew may be out of date
		}
		a.machines = append(a.machines, v)
		found = found || m.Name == a.selected
	}
	if !found {
		a.selected = ""
		if len(a.machines) > 0 {
			a.selected = a.machines[0].Name
		}
	}
}

func (a *App) find(name string) *machine {
	for i := range a.machines {
		if a.machines[i].Name == name {
			return &a.machines[i]
		}
	}
	return nil
}

// form is the dialog that adds or changes a machine.
type form struct {
	old        string // the name of the machine to change, or "" to add one
	host, name ui.TextField
	named      bool // the user typed a name, so leave it alone
	terminal   bool
	err        string
}

// Add opens the dialog that adds a machine.
func (a *App) Add() {
	a.form = &form{}
	a.root.Focus("form-host")
}

func (a *App) edit(m *machine) {
	f := &form{old: m.Name, named: true, terminal: m.Open == config.Terminal}
	f.host.SetText(m.Host)
	f.name.SetText(m.Name)
	a.form = f
	a.root.Focus("form-host")
}

func (f *form) hostChanged(s string) {
	f.err = ""
	if !f.named {
		short, _, _ := strings.Cut(strings.TrimSpace(s), ".")
		f.name.SetText(short)
	}
}

func (f *form) choose(m tailnet.Machine) {
	f.host.SetText(m.Host)
	f.hostChanged(m.Host)
	f.terminal = m.Kind != tailnet.Mac
}

// suggestions are the machines on the tailnet that match what is typed and
// are not in the sidebar yet.
func (a *App) suggestions() []tailnet.Machine {
	const most = 5
	q := strings.ToLower(strings.TrimSpace(a.form.host.Text()))
	if a.form.old != "" || tailnet.Find(a.tail, q) != nil {
		return nil
	}
	var out []tailnet.Machine
next:
	for _, t := range a.tail {
		if t.Self || !strings.Contains(strings.ToLower(t.Name), q) {
			continue
		}
		for _, m := range a.conf.Machines {
			if tailnet.Find([]tailnet.Machine{t}, m.Host) != nil {
				continue next
			}
		}
		if out = append(out, t); len(out) == most {
			break
		}
	}
	return out
}

func (a *App) save() {
	f := a.form
	m := config.Machine{Name: strings.TrimSpace(f.name.Text()), Host: strings.TrimSpace(f.host.Text()), Open: config.Screen}
	if f.terminal {
		m.Open = config.Terminal
	}
	if a.conf.Network == config.Tailscale && a.tailRead && m.Host != "" && tailnet.Find(a.tail, m.Host) == nil {
		f.err = m.Host + " is not on your tailnet"
		return
	}
	if err := a.b.Store.Put(f.old, m); err != nil {
		f.err = err.Error()
		return
	}
	a.form, a.selected = nil, m.Name
	a.reload()
	a.check()
}

func (a *App) removeNow() {
	if err := a.b.Store.Remove(a.remove); err != nil {
		a.failed = err.Error()
		return
	}
	a.closeTerminal(a.remove)
	a.remove = ""
	a.reload()
}
