package keys

import (
	"strings"
	"testing"

	"github.com/0xdsqr/gesso/input"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]struct {
		k             Key
		text, symbols string
	}{
		"":                {},
		"cmd+n":           {Key{'n', input.Command}, "cmd+n", "⌘N"},
		"Shift+Command+R": {Key{'r', input.Command | input.Shift}, "cmd+shift+r", "⇧⌘R"},
		"ctrl+alt+1":      {Key{'1', input.Control | input.Option}, "opt+ctrl+1", "⌃⌥1"},
		"cmd++":           {Key{'+', input.Command}, "cmd++", "⌘+"},
		"cmd+shift+w":     {Key{'w', input.Command | input.Shift}, "cmd+shift+w", "⇧⌘W"},
	} {
		k, err := Parse(in)
		if err != nil || k != want.k || k.String() != want.text || k.Symbols() != want.symbols {
			t.Errorf("%q is %+v, %q, %q, %v", in, k, k, k.Symbols(), err)
		}
	}
	for _, in := range []string{"n", "shift+n", "+", "cmd", "cmd+", "cmd+f1", "hyper+n", "cmd+q", "cmd+c", "cmd+ ", "+n", "cmd+\n"} {
		if k, err := Parse(in); err == nil {
			t.Errorf("%q is %+v", in, k)
		}
	}
}

func TestDefaults(t *testing.T) {
	got, err := Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range Actions {
		if k := got[a.Name].String(); k != a.Key {
			t.Errorf("%s is %q, want %q", a.Name, k, a.Key)
		}
	}
}

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		name    string
		changes map[string]string
		want    map[string]string
		wrong   string
	}{
		{"change", map[string]string{RenameSession: "cmd+e"}, map[string]string{RenameSession: "cmd+e", NewSession: "cmd+n"}, ""},
		{"none", map[string]string{Refresh: ""}, map[string]string{Refresh: ""}, ""},
		{"take", map[string]string{AddHost: "cmd+n"}, map[string]string{AddHost: "cmd+n", NewSession: ""}, ""},
		{"swap", map[string]string{AddHost: "cmd+n", NewSession: "cmd+shift+n"}, map[string]string{AddHost: "cmd+n", NewSession: "cmd+shift+n"}, ""},
		{"twice", map[string]string{NewSession: "cmd+e", Refresh: "cmd+e"}, map[string]string{NewSession: "cmd+e", Refresh: ""}, "new-session and refresh"},
		{"bad", map[string]string{Refresh: "r"}, map[string]string{Refresh: "cmd+r"}, "refresh"},
		{"unknown", map[string]string{"dance": "cmd+d"}, map[string]string{Refresh: "cmd+r"}, "dance"},
	} {
		got, err := Resolve(c.changes)
		for name, want := range c.want {
			if got[name].String() != want {
				t.Errorf("%s: %s is %q, want %q", c.name, name, got[name], want)
			}
		}
		if (err != nil) != (c.wrong != "") || err != nil && !strings.Contains(err.Error(), c.wrong) {
			t.Errorf("%s: error %v", c.name, err)
		}
	}
}
