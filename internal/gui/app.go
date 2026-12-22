// Package gui is Charon's window: the hosts in a sidebar that can be closed,
// each with the sessions open on it, and the one selected beside it.
package gui

import (
	"context"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/charon/internal/term"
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
	// KeysChanged puts the actions' new keys in the menus.
	KeysChanged func()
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
	keys     map[string]keys.Key // by the action's name
	keyErr   error
	tail     []tailnet.Machine
	tailErr  error
	tailRead bool
	loading  bool

	machines []machine
	selected string            // a name
	checks   map[string]*check // by tailnet ID

	sessions      []*session // in the order they were opened
	sessionCount  uint64
	blockCount    uint64
	gridCount     uint64
	current       *session // in the window; nil shows the selected host
	focusTerminal bool     // give it the keyboard when it is next drawn
	settledOpen   bool     // the list of settled sessions

	menu   *menu
	rename *renaming // or nil
	form   *form
	remove string // the machine to confirm removing, or ""
	failed string // why the last removal did not work
}

// New returns the window's state, with the machines read from the store.
// Call Refresh to ask the tailnet about them.
func New(b Backend) *App {
	a := &App{b: b, checks: map[string]*check{}}
	a.root = ui.NewRoot(a.view)
	a.conf, a.confErr = b.Store.Load()
	a.keys, a.keyErr = keys.Resolve(a.conf.Keys)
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
			a.check(a.selected)
		})
	})
}

// choose shows the machine called name.
func (a *App) choose(name string) {
	a.leave()
	a.selected = name
	a.check(name)
}

// check asks a machine whether its screen can be seen.
func (a *App) check(name string) {
	m := a.find(name)
	if m == nil || m.status != online || m.kind != tailnet.Mac {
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
	if a.confErr == nil { // or keep the keys while the file is being mended
		old := a.keys
		if a.keys, a.keyErr = keys.Resolve(a.conf.Keys); !maps.Equal(a.keys, old) {
			a.b.KeysChanged()
		}
	}
	a.join()
}

// join puts what the store and the tailnet know side by side.
func (a *App) join() {
	known := a.conf.Machines
	// One that has gone from the files stays while something is open on it.
	for _, m := range a.machines {
		gone := !slices.ContainsFunc(known, func(k config.Machine) bool { return k.Name == m.Name })
		if gone && len(a.sessionsOn(m.Name)) > 0 {
			known = append(slices.Clip(known), m.Machine)
		}
	}
	a.machines = nil
	found := false
	for _, m := range known {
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
	named      bool   // the user typed a name, so leave it alone
	open       string // as in [config.Machine], or "" to go by what it is
	err        string
}

// Add opens the dialog that adds a machine.
func (a *App) Add() {
	a.form = &form{}
	a.root.Focus("form-host")
}

func (a *App) edit(m *machine) {
	f := &form{old: m.Name, named: true, open: m.Open}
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
	m := config.Machine{Name: strings.TrimSpace(f.name.Text()), Host: strings.TrimSpace(f.host.Text()), Open: f.open}
	if m.Open == "" {
		m.Open = config.Terminal
		if t := tailnet.Find(a.tail, m.Host); t != nil && t.Kind == tailnet.Mac {
			m.Open = config.Screen
		}
	}
	if a.conf.Network == config.Tailscale && a.tailRead && m.Host != "" && tailnet.Find(a.tail, m.Host) == nil {
		f.err = m.Host + " is not on your tailnet"
		return
	}
	if err := a.b.Store.Put(f.old, m); err != nil {
		f.err = err.Error()
		return
	}
	for _, s := range a.sessionsOn(f.old) {
		s.host = m.Name
	}
	a.form = nil
	a.reload()
	if a.current == nil || f.old == "" {
		a.choose(m.Name)
	} else {
		a.selected = a.current.host
	}
}

func (a *App) removeNow() {
	if err := a.b.Store.Remove(a.remove); err != nil {
		a.failed = err.Error()
		return
	}
	if a.current != nil && a.current.host == a.remove {
		a.leave()
	}
	for _, s := range a.sessionsOn(a.remove) {
		a.close(s)
	}
	a.remove = ""
	a.reload()
}
