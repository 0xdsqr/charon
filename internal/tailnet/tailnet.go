// Package tailnet lists the machines on the user's Tailscale network by
// asking the tailscale command.
package tailnet

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Kind groups machines by the system they run.
type Kind uint8

const (
	// Mac is a macOS machine.
	Mac Kind = iota
	// Linux is a Linux machine.
	Linux
	// Other is anything else, such as a phone or a router.
	Other
)

// Machine is one device on the tailnet.
type Machine struct {
	// ID is Tailscale's stable identifier.
	ID string
	// Name is the short name, unique in the tailnet.
	Name string
	Kind Kind
	// Self marks the machine Charon runs on.
	Self   bool
	Online bool
}

// ErrNotInstalled reports that there is no tailscale command.
var ErrNotInstalled = errors.New("Tailscale is not installed")

type node struct {
	ID       string
	HostName string
	DNSName  string
	OS       string
	Online   bool
}

// Load asks Tailscale for the machines it knows.
func Load(ctx context.Context) ([]Machine, error) {
	bin, err := command()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "status", "--json").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("tailscale: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("tailscale: %w", err)
	}
	return Parse(out)
}

// command finds tailscale. An app started from the Finder has a minimal
// PATH, so the usual places are tried too.
func command() (string, error) {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p, nil
	}
	for _, p := range []string{
		"/usr/local/bin/tailscale",
		"/opt/homebrew/bin/tailscale",
		"/run/current-system/sw/bin/tailscale",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNotInstalled
}

// Parse reads the output of tailscale status --json. Machines are sorted by
// kind, then online first, then name.
func Parse(data []byte) ([]Machine, error) {
	var raw struct {
		BackendState string
		Self         *node
		Peer         map[string]*node
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("tailscale: read status: %w", err)
	}
	switch raw.BackendState {
	case "Running", "":
	case "NeedsLogin":
		return nil, errors.New("Tailscale is signed out")
	case "Stopped":
		return nil, errors.New("Tailscale is turned off")
	default:
		return nil, fmt.Errorf("Tailscale is not ready (%s)", raw.BackendState)
	}
	ms := make([]Machine, 0, len(raw.Peer)+1)
	if raw.Self != nil {
		m := raw.Self.machine()
		m.Self = true
		ms = append(ms, m)
	}
	for _, p := range raw.Peer {
		if p != nil {
			ms = append(ms, p.machine())
		}
	}
	slices.SortFunc(ms, func(a, b Machine) int {
		if c := cmp.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return ms, nil
}

func (n *node) machine() Machine {
	m := Machine{ID: n.ID, Name: n.HostName, Online: n.Online}
	// The first label of the DNS name is unique, and the host name need not
	// be: phones all report "localhost".
	if short, _, _ := strings.Cut(n.DNSName, "."); short != "" {
		m.Name = short
	}
	switch strings.ToLower(n.OS) {
	case "macos":
		m.Kind = Mac
	case "linux":
		m.Kind = Linux
	default:
		m.Kind = Other
	}
	return m
}
