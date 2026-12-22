// Package cli is Charon's commands, for a terminal or launchd. Without one,
// charon opens the window.
package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"text/tabwriter"

	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/host"
	"github.com/0xdsqr/charon/internal/keys"
	"github.com/0xdsqr/charon/internal/screen"
	"github.com/0xdsqr/charon/internal/tailnet"
)

// CLI runs the commands.
type CLI struct {
	Store          config.Store
	Stdout, Stderr io.Writer

	// Tailnet lists the machines on the tailnet.
	Tailnet func(ctx context.Context) ([]tailnet.Machine, error)
	// Check reports whether charon host on a machine lets us in.
	Check func(ctx context.Context, m tailnet.Machine) error
	// Host serves this Mac until ctx is done.
	Host func(ctx context.Context, allow []string, log func(format string, args ...any)) error
	// Screen shows this Mac's screen for Host until ctx is done.
	Screen func(ctx context.Context, log func(format string, args ...any)) error
}

// command is one of the commands; add one to the list in commands.
type command struct {
	name, summary string
	run           func(ctx context.Context) error
}

func (c *CLI) commands() []command {
	return []command{
		{"ls", "list your machines and whether you can connect to them", c.list},
		{"keys", "list what the window does from the keyboard, and with which keys", c.keys},
		{"host", "let your other machines control this Mac", c.serve},
		{"screen", "show this desktop for a host that was started at boot", c.screen},
	}
}

// New returns the commands working on store and the real tailnet.
func New(store config.Store) *CLI {
	socket := filepath.Join(filepath.Dir(store.State), "screen.sock")
	return &CLI{
		Store: store, Stdout: os.Stdout, Stderr: os.Stderr,
		Tailnet: tailnet.Load,
		Host: func(ctx context.Context, allow []string, log func(format string, args ...any)) error {
			return host.Run(ctx, allow, func(ctx context.Context, c net.Conn, r io.Reader) error {
				return screen.Hand(ctx, socket, c, r)
			}, log)
		},
		Screen: func(ctx context.Context, log func(format string, args ...any)) error {
			return screen.Offer(ctx, socket, log)
		},
		Check: func(ctx context.Context, m tailnet.Machine) error { return host.Check(ctx, m.Addr) },
	}
}

// Run runs the command that args name.
func (c *CLI) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return c.help()
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		return c.help()
	}
	for _, cmd := range c.commands() {
		if cmd.name != args[0] {
			continue
		}
		if len(args) > 1 {
			return fmt.Errorf("%s: unexpected argument %q", cmd.name, args[1])
		}
		return cmd.run(ctx)
	}
	return fmt.Errorf("no command %q; charon help lists them", args[0])
}

func (c *CLI) help() error {
	w := tabwriter.NewWriter(c.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "Usage: charon [command]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Without a command, charon opens the window.")
	fmt.Fprintln(w)
	for _, cmd := range c.commands() {
		fmt.Fprintf(w, "  %s\t%s\n", cmd.name, cmd.summary)
	}
	return w.Flush()
}

func (c *CLI) serve(ctx context.Context) error {
	// Don't guess who is allowed from a file that does not read well.
	conf, err := c.Store.Load()
	if err != nil {
		return err
	}
	return c.Host(ctx, conf.Allow, log.New(c.Stderr, "", log.LstdFlags).Printf)
}

func (c *CLI) screen(ctx context.Context) error {
	return c.Screen(ctx, log.New(c.Stderr, "", log.LstdFlags).Printf)
}

func (c *CLI) list(ctx context.Context) error {
	conf, err := c.Store.Load()
	if err != nil {
		return err
	}
	tail, err := c.Tailnet(ctx)
	if err != nil {
		return err
	}
	state := make([]string, len(conf.Machines))
	var wg sync.WaitGroup
	for i, m := range conf.Machines {
		wg.Go(func() { state[i] = c.state(ctx, m, tailnet.Find(tail, m.Host)) })
	}
	wg.Wait()
	w := tabwriter.NewWriter(c.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NAME\tHOST\tOPENS AS\tSTATE")
	for i, m := range conf.Machines {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", m.Name, m.Host, m.Open, state[i])
	}
	return w.Flush()
}

func (c *CLI) keys(context.Context) error {
	conf, err := c.Store.Load()
	if err != nil {
		return err
	}
	bound, err := keys.Resolve(conf.Keys)
	w := tabwriter.NewWriter(c.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "ACTION\tKEY\tWHAT IT DOES")
	for _, a := range keys.Actions {
		fmt.Fprintf(w, "%s\t%s\t%s\n", a.Name, cmp.Or(bound[a.Name].String(), "none"), a.Title)
	}
	return errors.Join(w.Flush(), err)
}

func (c *CLI) state(ctx context.Context, m config.Machine, t *tailnet.Machine) string {
	switch {
	case t == nil:
		return "not on your tailnet"
	case t.Self:
		return "this Mac"
	case !t.Online:
		return "offline"
	case m.Open != config.Screen || t.Kind != tailnet.Mac:
		return "online"
	}
	if err := c.Check(ctx, *t); err != nil {
		return "online, but " + err.Error()
	}
	return "ready"
}
