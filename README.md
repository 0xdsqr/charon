# Charon

A Mac app for getting to your other machines, named after the ferryman who carries you to the other side. Built with [gesso](https://github.com/0xdsqr/gesso).

So far it lists the machines on your [Tailscale](https://tailscale.com) network in a sidebar, which ⌘B closes and opens.

```sh
nix build                                    # result/Applications/Charon.app
nix develop -c go run ./cmd/charon           # run it
nix develop -c go test ./...
nix fmt
nix flake check                              # everything CI runs
GESSO_PNG=shot.png nix develop -c go run ./cmd/charon    # draw a frame to a file
```

To move to a newer gesso, run `go get github.com/0xdsqr/gesso@master`, then update `vendorHash` in `nix/packages/charon.nix`.
