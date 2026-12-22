package gui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/screen"
	"github.com/0xdsqr/charon/internal/tailnet"
	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/gfx"
	"github.com/0xdsqr/gesso/input"
	"github.com/0xdsqr/gesso/theme"
	"github.com/0xdsqr/gesso/ui"
)

type fakeScreen struct {
	m      *tailnet.Machine
	at     geom.Rect
	closed int
}

func (s *fakeScreen) Place(r geom.Rect)   { s.at = r }
func (s *fakeScreen) Stats() screen.Stats { return screen.Stats{} }
func (s *fakeScreen) Close()              { s.closed++ }

type driver struct {
	*App
	t       *testing.T
	c       *gfx.Canvas
	store   config.Store
	tailErr error
	hostErr error
	checked []string
	screens []*fakeScreen
	ended   func(error)
	clip    string
	rekeyed int
}

// start opens a window on a real store in a temporary folder, with conf as
// its configuration file.
func start(t *testing.T, conf string) *driver {
	t.Helper()
	dir := t.TempDir()
	d := &driver{t: t, c: gfx.NewCanvas(1040, 680, 1), store: config.Store{Config: filepath.Join(dir, "config.json"), State: filepath.Join(dir, "machines.json")}}
	if err := os.WriteFile(d.store.Config, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	now := func(fn func()) { fn() }
	d.App = New(Backend{Store: d.store, Go: now, Post: now, Tailnet: func(context.Context) ([]tailnet.Machine, error) {
		return []tailnet.Machine{
			{ID: "1", Name: "laptop", Host: "laptop", Self: true, Online: true},
			{ID: "2", Name: "studio", Host: "studio", Online: true},
			{ID: "3", Name: "attic", Host: "attic"},
			{ID: "4", Name: "gateway", Host: "gateway", Kind: tailnet.Linux, Online: true},
		}, d.tailErr
	}, After: func(time.Duration, func()) {}, KeysChanged: func() { d.rekeyed++ }, Watch: func(m *tailnet.Machine, ended func(error)) (Screen, error) {
		s := &fakeScreen{m: m}
		d.screens, d.ended = append(d.screens, s), ended
		return s, nil
	}, Check: func(_ context.Context, m tailnet.Machine) error {
		d.checked = append(d.checked, m.Name)
		return d.hostErr
	}})
	d.root.SetTheme(theme.For(true, theme.Fallback()))
	d.root.SetClipboard(ui.Clipboard{Get: func() string { return d.clip }, Set: func(s string) { d.clip = s }})
	d.Refresh()
	d.root.Draw(d.c)
	return d
}

func (d *driver) send(evs ...input.Event) {
	for _, ev := range evs {
		d.root.Handle(ev)
		d.root.Draw(d.c)
	}
}

func (d *driver) press(b input.Button, key string) {
	d.t.Helper()
	n := d.root.Find(key)
	if n == nil {
		d.t.Fatalf("no node %q", key)
	}
	f := n.Frame()
	p := geom.Point{X: f.X + f.W/2, Y: f.Y + f.H/2}
	d.send(input.Event{Kind: input.MouseMove, Pos: p}, input.Event{Kind: input.MouseDown, Pos: p, Button: b, Clicks: 1}, input.Event{Kind: input.MouseUp, Pos: p, Button: b, Clicks: 1})
}

// hover puts the pointer on a node: some buttons only show then.
func (d *driver) hover(key string) {
	d.t.Helper()
	n := d.root.Find(key)
	if n == nil {
		d.t.Fatalf("no node %q", key)
	}
	f := n.Frame()
	d.send(input.Event{Kind: input.MouseMove, Pos: geom.Point{X: f.X + f.W/2, Y: f.Y + f.H/2}})
}

func (d *driver) click(key string) { d.t.Helper(); d.press(input.ButtonLeft, key) }

func (d *driver) typed(s string) {
	for _, r := range s {
		d.send(input.Event{Kind: input.KeyDown, Key: input.Key(r), Text: string(r)})
	}
}

func (d *driver) want(names ...string) {
	d.t.Helper()
	var got []string
	for _, m := range d.machines {
		got = append(got, m.Name)
	}
	if len(got) != len(names) {
		d.t.Fatalf("machines %q, want %q", got, names)
	}
	for i := range got {
		if got[i] != names[i] {
			d.t.Fatalf("machines %q, want %q", got, names)
		}
	}
}

func TestToggleSidebar(t *testing.T) {
	d := start(t, `{}`)
	button := d.root.Find("sidebar-toggle").Frame()
	settle := func(open bool) {
		t.Helper()
		for start := time.Now(); d.root.Animating() || (d.root.Find("sidebar") != nil) != open; d.root.Draw(d.c) {
			if time.Since(start) > 5*time.Second {
				t.Fatalf("the sidebar never settled, want open = %v", open)
			}
		}
	}
	settle(true)
	d.click("sidebar-toggle")
	settle(false)
	if got := d.root.Find("sidebar-toggle").Frame(); got != button {
		t.Errorf("the button moved from %v to %v", button, got)
	}
	if !d.root.WindowDragAt(geom.Point{X: 500, Y: 20}) {
		t.Error("the title bar does not drag the window")
	}
	d.click("sidebar-toggle")
	settle(true)
}

func TestAddFromSuggestion(t *testing.T) {
	d := start(t, `{}`)
	d.click("add-first")
	d.typed("stu")
	d.click("suggest:2")
	d.click("form-ok")
	d.want("studio")
	if m := d.machines[0]; m.Open != config.Screen || m.status != online || d.selected != "studio" || d.form != nil {
		t.Errorf("%+v, selected %q", m, d.selected)
	}
	d.click("add")
	if d.root.Find("suggest:2") != nil || d.root.Find("suggest:1") != nil {
		t.Error("suggests a machine that is there already, or this one")
	}
	d.click("suggest:4")
	d.click("form-ok")
	d.want("gateway", "studio")
	if m := d.find("gateway"); m.Open != config.Terminal {
		t.Errorf("a Linux machine opens as %q", m.Open)
	}
}

func TestAddByTyping(t *testing.T) {
	d := start(t, `{}`)
	d.Add()
	d.root.Draw(d.c)
	d.typed("nas")
	d.send(input.Event{Kind: input.KeyDown, Key: input.KeyEnter})
	if d.form == nil || d.form.err == "" {
		t.Fatal("added a host outside the tailnet")
	}
	d.want()

	d = start(t, `{"network":"any"}`)
	d.Add()
	d.root.Draw(d.c)
	d.typed("nas.lan")
	d.send(input.Event{Kind: input.KeyDown, Key: input.KeyEnter})
	d.want("nas")
	if m := d.machines[0]; m.Host != "nas.lan" || m.status != unknown {
		t.Errorf("%+v", m)
	}
}

func TestEditAndRemove(t *testing.T) {
	d := start(t, `{}`)
	if err := d.store.Put("", config.Machine{Name: "attic", Host: "attic", Open: config.Screen}); err != nil {
		t.Fatal(err)
	}
	d.Refresh()
	d.root.Draw(d.c)
	d.press(input.ButtonRight, "machine:attic")
	d.click("machine-menu:4")
	d.click("form-name")
	d.typed("2")
	d.click("form-ok")
	d.want("attic2")
	d.press(input.ButtonRight, "machine:attic2")
	d.click("machine-menu:5")
	if d.clip != `"attic2" = { host = "attic"; open = "screen"; };` {
		t.Errorf("copied %s", d.clip)
	}
	d.press(input.ButtonRight, "machine:attic2")
	d.click("machine-menu:7")
	d.click("remove-ok")
	d.want()
}

func TestConfiguredMachinesAreLocked(t *testing.T) {
	d := start(t, `{"machines":{"studio":{},"old":{"host":"gone"}}}`)
	d.want("old", "studio")
	if d.find("old").status != missing {
		t.Errorf("old is %v", d.find("old").status)
	}
	d.press(input.ButtonRight, "machine:studio")
	d.click("machine-menu:5") // Edit
	d.click("machine-menu:8") // Remove
	if d.form != nil || d.remove != "" {
		t.Error("a configured machine can be changed")
	}
}

func TestTailscaleGoesAway(t *testing.T) {
	d := start(t, `{"machines":{"studio":{}}}`)
	d.tailErr = errors.New("Tailscale is turned off")
	d.Refresh()
	d.root.Draw(d.c)
	d.want("studio")
	if d.machines[0].status != unknown {
		t.Errorf("studio is still %v", d.machines[0].status)
	}
}

func TestChecksTheHostOfAMacThatIsOn(t *testing.T) {
	d := start(t, `{"machines":{"attic":{},"gateway":{"open":"terminal"},"laptop":{},"studio":{}}}`)
	for _, name := range []string{"gateway", "laptop", "studio"} {
		d.click("machine:" + name)
	}
	if len(d.checked) != 1 || d.checked[0] != "studio" {
		t.Errorf("checked %q", d.checked)
	}
	d.hostErr = errors.New("not running")
	d.Refresh()
	if k := d.checks["2"]; k == nil || !k.done || k.err == nil {
		t.Errorf("studio's host is %+v after a refresh", k)
	}
}

func TestWatch(t *testing.T) {
	d := start(t, `{"machines": {"studio": {"host": "studio"}, "attic": {"host": "attic"}}}`)
	d.click("machine:studio")
	d.click("open:Screen")
	if len(d.screens) != 1 || d.screens[0].m.Name != "studio" {
		t.Fatalf("connecting opened %+v", d.screens)
	}
	s := d.screens[0]
	if s.at.X < sidebarWidth || s.at.Y != titleBar || s.at.W < 700 {
		t.Errorf("the screen is at %+v", s.at)
	}
	d.Add()
	d.root.Draw(d.c)
	if s.at.W != 0 {
		t.Errorf("the screen covers the dialog, at %+v", s.at)
	}
	d.form = nil
	d.root.Draw(d.c)
	if s.at.W == 0 {
		t.Error("the screen did not come back")
	}
	d.click("machine:attic")
	if s.closed != 1 || d.current != nil {
		t.Error("choosing another machine left the screen open")
	}
	d.click("session:1")
	if len(d.screens) != 2 || d.selected != "studio" {
		t.Error("the screen did not come back")
	}
	d.press(input.ButtonRight, "machine:studio")
	d.click("machine-menu:1")
	if len(d.sessions) != 2 || len(d.screens) != 3 || d.screens[1].closed != 1 {
		t.Error("the screen did not make way for the new one")
	}
	d.NewBlock(screenKind, false)
	if len(d.current.blocks) != 1 || len(d.screens) != 3 {
		t.Error("the same screen is there twice")
	}
	d.hover("session:1")
	d.click("session:1:close")
	d.hover("session:2")
	d.click("session:2:close")
	if len(d.sessions) != 0 || d.screens[2].closed != 1 || d.selected != "studio" {
		t.Error("the screen did not close")
	}

	d.WatchThisMac()
	d.root.Draw(d.c)
	if d.screens[3].m != nil {
		t.Error("this Mac was looked for on the tailnet")
	}
	d.ended(errors.New("gone"))
	d.root.Draw(d.c)
	if d.screens[3].closed != 1 {
		t.Error("a screen that ended was not closed")
	}
	d.click("block:3:close")
	if d.current != nil || len(d.sessions) != 0 {
		t.Error("still there")
	}
}
