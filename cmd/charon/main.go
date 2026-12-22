// Command charon is a window onto your other machines, and the commands
// that go with it; see charon help.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/0xdsqr/charon/internal/cli"
	"github.com/0xdsqr/charon/internal/config"
	"github.com/0xdsqr/charon/internal/gui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "charon:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	store, err := config.Default()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return gui.Run(store)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.New(store).Run(ctx, args)
}
