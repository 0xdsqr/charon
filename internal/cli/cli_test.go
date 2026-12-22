package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/host"
	"github.com/0xdsqr/charon/internal/tailnet"
)

func setup(t *testing.T, conf string) (*CLI, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	s := config.Store{Config: filepath.Join(dir, "config.json"), State: filepath.Join(dir, "machines.json")}
	if err := os.WriteFile(s.Config, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	c := New(s)
	c.Stdout, c.Stderr = out, out
	c.Tailnet = func(context.Context) ([]tailnet.Machine, error) {
		return []tailnet.Machine{
			{Name: "studio", Host: "studio", Online: true},
			{Name: "attic", Host: "attic", Online: true},
			{Name: "nas", Host: "nas", Online: true, Kind: tailnet.Linux},
		}, nil
	}
	c.Check = func(_ context.Context, m tailnet.Machine) error {
		if m.Name == "attic" {
			return host.ErrNotRunning
		}
		return nil
	}
	return c, out
}

func TestList(t *testing.T) {
	c, out := setup(t, `{"machines":{"studio":{},"attic":{},"nas":{"open":"terminal"},"old":{}}}`)
	if err := c.Run(t.Context(), []string{"ls"}); err != nil {
		t.Fatal(err)
	}
	want := `NAME     HOST     OPENS AS   STATE
attic    attic    screen     online, but charon host is not running there
nas      nas      terminal   online
old      old      screen     not on your tailnet
studio   studio   screen     ready
`
	if out.String() != want {
		t.Errorf("got\n%s", out)
	}
}

func TestKeys(t *testing.T) {
	c, out := setup(t, `{"keys":{"refresh":"","rename-session":"cmd+e"}}`)
	if err := c.Run(t.Context(), []string{"keys"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{"new-session cmd+n New", "rename-session cmd+e Rename", "refresh none Refresh"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	c, _ = setup(t, `{"keys":{"refresh":"r"}}`)
	if err := c.Run(t.Context(), []string{"keys"}); err == nil {
		t.Error("no error for a key that can't be used")
	}
}

func TestHost(t *testing.T) {
	c, _ := setup(t, `{"host":{"allow":["you@example.com"]}}`)
	var allowed []string
	c.Host = func(_ context.Context, allow []string, _ func(string, ...any)) error {
		allowed = allow
		return nil
	}
	if err := c.Run(t.Context(), []string{"host"}); err != nil || strings.Join(allowed, " ") != "you@example.com" {
		t.Errorf("allowed %q, %v", allowed, err)
	}

	c, _ = setup(t, `{"host":{"alow":[]}}`)
	c.Host = func(context.Context, []string, func(string, ...any)) error { t.Error("started"); return nil }
	if err := c.Run(t.Context(), []string{"host"}); err == nil {
		t.Error("no error for a configuration that does not read well")
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	c, out := setup(t, `{}`)
	if err := c.Run(t.Context(), []string{"help"}); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range c.commands() {
		if !strings.Contains(out.String(), "  "+cmd.name+" ") {
			t.Errorf("no %s in\n%s", cmd.name, out)
		}
	}
}

func TestBadCommands(t *testing.T) {
	c, _ := setup(t, `{}`)
	for _, args := range [][]string{{"nope"}, {"ls", "extra"}} {
		if err := c.Run(t.Context(), args); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
}
