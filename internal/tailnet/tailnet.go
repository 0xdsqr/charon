// Package tailnet lists the machines on the user's Tailscale network by
// asking the tailscale command.
package tailnet

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Kind groups machines by what can be done with them.
type Kind uint8

const (
	// Mac is a macOS machine, whose screen can be controlled.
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
	// DNS is the full name, without a trailing dot.
	DNS string
	// OS is the system Tailscale reports, such as "macOS".
	OS   string
	Kind Kind
	// Addr is the address to dial, IPv4 when there is one.
	Addr netip.Addr
	// Self marks the machine Charon runs on.
	Self   bool
	Online bool
	// User is the Tailscale user the machine belongs to, or 0 for none, as
	// for a machine with tags.
	User int64
	// Host is the name to give ssh: the short name, so that the user's ssh
	// configuration matches, or the full one for a machine shared from
	// another tailnet.
	Host string
}

// ErrNotInstalled reports that there is no tailscale command.
var ErrNotInstalled = errors.New("Tailscale is not installed")

type node struct {
	ID           string
	HostName     string
	DNSName      string
	OS           string
	TailscaleIPs []netip.Addr
	Online       bool
	UserID       int64
	Tags         []string
}

// Load asks Tailscale for the machines it knows.
func Load(ctx context.Context) ([]Machine, error) {
	out, err := run(ctx, "status", "--json")
	if err != nil {
		return nil, err
	}
	return Parse(out)
}

func run(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := command()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("tailscale: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("tailscale: %w", err)
	}
	return out, nil
}

// command finds tailscale. An app started from the Finder has a minimal
// PATH, so the usual places are tried too. Nix goes first: the Tailscale app
// leaves its /usr/local/bin/tailscale behind, broken, when it is removed.
func command() (string, error) {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p, nil
	}
	for _, p := range []string{
		"/run/current-system/sw/bin/tailscale",
		"/usr/local/bin/tailscale",
		"/opt/homebrew/bin/tailscale",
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
		BackendState   string
		MagicDNSSuffix string
		Self           *node
		Peer           map[string]*node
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
		m := raw.Self.machine(raw.MagicDNSSuffix)
		m.Self = true
		ms = append(ms, m)
	}
	for _, p := range raw.Peer {
		if p != nil {
			ms = append(ms, p.machine(raw.MagicDNSSuffix))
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

func (n *node) machine(suffix string) Machine {
	m := Machine{ID: n.ID, Name: n.HostName, DNS: strings.TrimSuffix(n.DNSName, "."), OS: n.OS, Online: n.Online}
	if len(n.Tags) == 0 {
		m.User = n.UserID
	}
	// The DNS label is unique, and the host name need not be: phones all
	// report "localhost".
	short, rest, _ := strings.Cut(m.DNS, ".")
	if short != "" {
		m.Name = short
	}
	m.Host = m.Name
	if rest != suffix && m.DNS != "" {
		m.Host = m.DNS
	}
	switch strings.ToLower(n.OS) {
	case "macos":
		m.Kind = Mac
	case "linux":
		m.Kind = Linux
	default:
		m.Kind = Other
	}
	for _, a := range n.TailscaleIPs {
		if !m.Addr.IsValid() || a.Is4() && !m.Addr.Is4() {
			m.Addr = a
		}
	}
	return m
}

// Find returns the machine called host, which may be its short name, its
// full name or its address, or nil.
func Find(ms []Machine, host string) *Machine {
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return nil
	}
	for i := range ms {
		m := &ms[i]
		if strings.EqualFold(host, m.Host) || strings.EqualFold(host, m.DNS) || m.Addr.IsValid() && host == m.Addr.String() {
			return m
		}
	}
	return nil
}

// Peer is who is at the other end of a connection.
type Peer struct {
	// User is their Tailscale user, or 0 when it is not a person's machine.
	User int64
	// Login is the user's name, such as "me@example.com".
	Login string
	// Machine is the full name of the machine they are on.
	Machine string
}

// WhoIs asks Tailscale who has the address addr.
func WhoIs(ctx context.Context, addr netip.Addr) (Peer, error) {
	out, err := run(ctx, "whois", "--json", addr.String())
	if err != nil {
		return Peer{}, err
	}
	return parseWhoIs(out)
}

func parseWhoIs(data []byte) (Peer, error) {
	var raw struct {
		Node struct {
			Name string
			User int64
			Tags []string
		}
		UserProfile struct{ LoginName string }
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Peer{}, fmt.Errorf("tailscale: read whois: %w", err)
	}
	p := Peer{Machine: strings.TrimSuffix(raw.Node.Name, ".")}
	// A machine with tags belongs to no one, whoever set it up.
	if len(raw.Node.Tags) == 0 {
		p.User, p.Login = raw.Node.User, raw.UserProfile.LoginName
	}
	return p, nil
}
