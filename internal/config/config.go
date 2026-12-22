// Package config keeps the machines Charon shows.
//
// They come from two files of the same shape. The configuration,
// ~/.config/charon/config.json, is written by the user or by Nix and never
// by Charon. Machines added in the window go in
// ~/.local/state/charon/machines.json. Where both name a machine, the
// configuration wins.
package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// How a machine opens.
const (
	Screen   = "screen"
	Terminal = "terminal"
)

// Which machines Charon will connect to.
const (
	// Tailscale is only those on the tailnet.
	Tailscale = "tailscale"
	// Any is any host that can be reached.
	Any = "any"
)

// Machine is one that Charon shows.
type Machine struct {
	// Name is what the sidebar calls it, and is unique.
	Name string
	// Host is its Tailscale name or address, or any host when the network
	// is Any.
	Host string
	// Open is how it opens: Screen or Terminal.
	Open string
	// Locked marks a machine from the configuration, which the window can't
	// change.
	Locked bool
}

// Config is the two files together.
type Config struct {
	Network string
	// Allow lists the Tailscale logins, besides this Mac's own user, that may
	// connect to charon host here.
	Allow []string
	// Keys are the keys of the window's actions that the user changed; see
	// package keys.
	Keys map[string]string
	// Machines are sorted by name.
	Machines []Machine
}

// Store is where the files are.
type Store struct {
	Config, State string
}

type file struct {
	Network  string            `json:"network,omitempty"`
	Host     *hostEntry        `json:"host,omitempty"`
	Keys     map[string]string `json:"keys,omitempty"`
	Machines map[string]entry  `json:"machines"`
}

type hostEntry struct {
	Allow []string `json:"allow,omitempty"`
}

type entry struct {
	Host string `json:"host,omitempty"`
	Open string `json:"open,omitempty"`
}

// Default returns the usual places, following the XDG variables.
func Default() (Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, err
	}
	dir := func(env, fallback string) string {
		// The XDG specification says to ignore relative paths.
		if d := os.Getenv(env); filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(home, fallback)
	}
	return Store{
		Config: filepath.Join(dir("XDG_CONFIG_HOME", ".config"), "charon", "config.json"),
		State:  filepath.Join(dir("XDG_STATE_HOME", ".local/state"), "charon", "machines.json"),
	}, nil
}

// Load reads both files, either of which may be missing. With an error it
// still returns what it could read.
func (s Store) Load() (Config, error) {
	conf, err1 := read(s.Config)
	state, err2 := read(s.State)
	c := Config{Network: cmp.Or(conf.Network, Tailscale), Keys: conf.Keys}
	if conf.Host != nil {
		c.Allow = conf.Host.Allow
	}
	errs := []error{err1, err2}
	if c.Network != Tailscale && c.Network != Any {
		errs = append(errs, fmt.Errorf("%s: network must be %q or %q, not %q", s.Config, Tailscale, Any, c.Network))
		c.Network = Tailscale
	}
	add := func(path string, f file, locked bool) {
		for name, e := range f.Machines {
			m := Machine{Name: name, Host: cmp.Or(e.Host, name), Open: cmp.Or(e.Open, Screen), Locked: locked}
			if err := m.check(); err != nil {
				errs = append(errs, fmt.Errorf("%s: %q: %w", path, name, err))
				continue
			}
			if _, taken := conf.Machines[name]; taken && !locked {
				continue
			}
			c.Machines = append(c.Machines, m)
		}
	}
	add(s.Config, conf, true)
	add(s.State, state, false)
	slices.SortFunc(c.Machines, func(a, b Machine) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	return c, errors.Join(errs...)
}

func read(path string) (file, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return file{}, nil
	}
	if err != nil {
		return file{}, err
	}
	var f file
	d := json.NewDecoder(bytes.NewReader(data))
	// Catch misspelled settings instead of ignoring them.
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return file{}, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

func (m Machine) check() error {
	switch {
	case m.Name == "":
		return errors.New("a machine needs a name")
	case m.Host == "":
		return errors.New("a machine needs a host")
	case strings.HasPrefix(m.Host, "-") || strings.ContainsFunc(m.Host, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("/@?#", r)
	}):
		return fmt.Errorf("%q is not a host name or address", m.Host)
	case m.Open != Screen && m.Open != Terminal:
		return fmt.Errorf("open must be %q or %q, not %q", Screen, Terminal, m.Open)
	}
	return nil
}

// Put saves m in place of the machine called old, or as a new one when old
// is empty.
func (s Store) Put(old string, m Machine) error {
	if err := m.check(); err != nil {
		return err
	}
	return s.change(func(conf, state file) error {
		_, locked := conf.Machines[m.Name]
		_, taken := state.Machines[m.Name]
		if locked || taken && m.Name != old {
			return fmt.Errorf("there is already a machine called %q", m.Name)
		}
		delete(state.Machines, old)
		state.Machines[m.Name] = entry{Host: m.Host, Open: m.Open}
		return nil
	})
}

// Remove forgets the machine called name.
func (s Store) Remove(name string) error {
	return s.change(func(_, state file) error {
		delete(state.Machines, name)
		return nil
	})
}

// change reads the files afresh, so as not to undo a change made by another
// window, and replaces the state in one step.
func (s Store) change(edit func(conf, state file) error) error {
	conf, err := read(s.Config)
	if err != nil {
		return err
	}
	state, err := read(s.State)
	if err != nil {
		return err // rather than overwrite what we can't read
	}
	if state.Machines == nil {
		state.Machines = map[string]entry{}
	}
	if err := edit(conf, state); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.State)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".machines-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(data, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.State)
}

// Nix returns m as a line for programs.charon.settings.machines.
func (m Machine) Nix() string {
	return fmt.Sprintf("%s = { host = %s; open = %s; };", nixString(m.Name), nixString(m.Host), nixString(m.Open))
}

func nixString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `${`, `\${`, "\n", `\n`).Replace(s) + `"`
}
