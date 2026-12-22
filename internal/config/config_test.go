package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func store(t *testing.T, conf, state string) Store {
	t.Helper()
	dir := t.TempDir()
	s := Store{Config: filepath.Join(dir, "config.json"), State: filepath.Join(dir, "state", "machines.json")}
	if conf != "" {
		if err := os.WriteFile(s.Config, []byte(conf), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	if state != "" {
		if err := os.MkdirAll(filepath.Dir(s.State), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.State, []byte(state), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestLoadMerges(t *testing.T) {
	s := store(t,
		`{"network":"any","host":{"allow":["you@example.com"]},"keys":{"refresh":"cmd+e"},"machines":{"atlas":{},"vault":{"host":"srv-vault","open":"terminal"}}}`,
		`{"machines":{"atlas":{"host":"other"},"Nas":{"host":"nas.lan"}}}`)
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Network: Any, Allow: []string{"you@example.com"}, Keys: map[string]string{"refresh": "cmd+e"}, Machines: []Machine{
		{Name: "atlas", Host: "atlas", Open: Screen, Locked: true},
		{Name: "Nas", Host: "nas.lan", Open: Screen},
		{Name: "vault", Host: "srv-vault", Open: Terminal, Locked: true},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadNothing(t *testing.T) {
	c, err := store(t, "", "").Load()
	if err != nil || c.Network != Tailscale || len(c.Machines) != 0 {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestLoadKeepsWhatItCan(t *testing.T) {
	for _, conf := range []string{
		`nope`,
		`{"machine":{}}`,
		`{"network":"wifi"}`,
		`{"machines":{"x":{"host":"-oProxyCommand=boo"}}}`,
		`{"machines":{"x":{"host":"a b"}}}`,
		`{"machines":{"x":{"open":"door"}}}`,
	} {
		c, err := store(t, conf, `{"machines":{"nas":{}}}`).Load()
		if err == nil || len(c.Machines) != 1 || c.Network != Tailscale {
			t.Errorf("%s: %+v, error %v", conf, c, err)
		}
	}
}

func TestPutAndRemove(t *testing.T) {
	s := store(t, `{"machines":{"atlas":{}}}`, "")
	names := func() string {
		c, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range c.Machines {
			out = append(out, m.Name+"@"+m.Host)
		}
		return strings.Join(out, " ")
	}
	put := func(old, name, host string) error {
		return s.Put(old, Machine{Name: name, Host: host, Open: Screen})
	}
	if err := put("", "nas", "nas"); err != nil {
		t.Fatal(err)
	}
	if err := put("", "nas", "x"); err == nil {
		t.Error("added a second nas")
	}
	if err := put("", "atlas", "x"); err == nil {
		t.Error("replaced a machine from the configuration")
	}
	if err := put("nas", "box", "nas2"); err != nil {
		t.Error(err)
	}
	if got := names(); got != "atlas@atlas box@nas2" {
		t.Errorf("after a rename: %s", got)
	}
	if err := s.Remove("box"); err != nil {
		t.Error(err)
	}
	if got := names(); got != "atlas@atlas" {
		t.Errorf("after removing: %s", got)
	}
}

func TestPutDoesNotOverwriteABrokenFile(t *testing.T) {
	s := store(t, "", "{ half")
	if err := s.Put("", Machine{Name: "a", Host: "a", Open: Screen}); err == nil {
		t.Error("no error")
	}
	if b, _ := os.ReadFile(s.State); string(b) != "{ half" {
		t.Errorf("the file is now %q", b)
	}
}

func TestDefault(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	t.Setenv("XDG_CONFIG_HOME", "relative")
	t.Setenv("XDG_STATE_HOME", "/state")
	s, err := Default()
	if err != nil || s.Config != "/home/me/.config/charon/config.json" || s.State != "/state/charon/machines.json" {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestNix(t *testing.T) {
	m := Machine{Name: `a "b"`, Host: "${x}", Open: Screen}
	if got, want := m.Nix(), `"a \"b\"" = { host = "\${x}"; open = "screen"; };`; got != want {
		t.Errorf("got %s", got)
	}
}
