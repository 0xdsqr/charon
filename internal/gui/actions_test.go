package gui

import (
	"os"
	"testing"

	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/gesso/input"
)

func TestEveryActionDoesSomething(t *testing.T) {
	d := start(t, `{"keys":{"rename-session":"cmd+e","refresh":"r"}}`)
	do := d.actions()
	for _, act := range keys.Actions {
		if do[act.Name] == nil {
			t.Errorf("%s does nothing", act.Name)
		}
		delete(do, act.Name)
	}
	if len(do) != 0 {
		t.Errorf("not in keys.Actions: %v", do)
	}
	for _, c := range d.commands(func() {}) {
		if c.Title == "Rename Session" && (c.Key != 'e' || c.Mods != input.Command) {
			t.Errorf("renaming is on %v %q", c.Mods, rune(c.Key))
		}
	}
	if d.keyErr == nil {
		t.Error("says nothing about a key that can't be used")
	}
}

func TestKeysFollowTheConfiguration(t *testing.T) {
	d := start(t, `{}`)
	write := func(conf, want string, rekeyed int) {
		t.Helper()
		if err := os.WriteFile(d.store.Config, []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		d.Refresh()
		if got := d.App.keys[keys.Refresh].String(); got != want || d.rekeyed != rekeyed {
			t.Errorf("%s: refresh is %q after %d changes, want %q after %d", conf, got, d.rekeyed, want, rekeyed)
		}
	}
	write(`{}`, "cmd+r", 0)
	write(`{"keys":{"refresh":"cmd+e"}}`, "cmd+e", 1)
	write(`{"keys":`, "cmd+e", 1)
	write(`{}`, "cmd+r", 2)
}

func TestActions(t *testing.T) {
	d := start(t, `{"machines":{"gateway":{},"studio":{}}}`)
	d.broken()
	do := func(name string) { d.Do(name); d.root.Draw(d.c); d.root.Draw(d.c) }
	key := func(k input.Key) { d.send(input.Event{Kind: input.KeyDown, Key: k}) }

	do(keys.RenameSession) // there is none
	d.click("machine:studio")
	do(keys.NewSession)
	key(input.KeyEnter)
	if len(d.sessions) != 1 || d.sessions[0].host != "studio" || d.sessions[0].focus.kind != terminalKind {
		t.Fatalf("opened %+v", d.sessions)
	}

	// The name is typed in the sidebar, even if that was closed.
	d.closed = true
	for d.root.Find("sidebar") != nil {
		d.root.Draw(d.c)
	}
	do(keys.RenameSession)
	for d.root.FocusedKey() != renameKey {
		d.root.Draw(d.c)
		if d.rename == nil {
			t.Fatal("stopped renaming before it began")
		}
	}
	d.typed("logs")
	key(input.KeyEnter)
	if d.sessions[0].name != "logs" {
		t.Errorf("called %q", d.sessions[0].name)
	}

	do(keys.AddHost)
	do(keys.NewTerminal)
	if d.form == nil || len(d.current.blocks) != 1 {
		t.Error("opened a terminal behind a dialog")
	}
	d.form = nil
	do(keys.NewTerminal)
	if len(d.sessions) != 1 || len(d.current.blocks) != 2 {
		t.Error("no terminal beside the first")
	}

	// It scrolls to a session that is out of sight.
	for range 40 {
		do(keys.NewSession)
		key(input.KeyEnter)
	}
	if n := d.root.Find(d.current.key()); n == nil || n.Frame().Y > 680-rowHeight {
		t.Error("the new session is out of sight")
	}
	d.show(d.sessions[0])
	d.root.Draw(d.c)
	d.current = d.sessions[len(d.sessions)-1]
	do(keys.RenameSession)
	if d.root.FocusedKey() != renameKey {
		t.Error("can't type the name of a session that is out of sight")
	}

	d = start(t, `{}`)
	d.Do(keys.NewSession)
	if d.form == nil {
		t.Error("does not ask for a host first")
	}
}
