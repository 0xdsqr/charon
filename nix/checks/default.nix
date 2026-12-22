# What `nix flake check` runs, here and in CI. Building charon also runs vet,
# staticcheck and the tests; the formatting check also lints Nix and the
# workflows.
{
  self,
  pkgs,
  packages,
  treefmt,
}:
{
  inherit (packages) charon app;
  modules = pkgs.callPackage ./modules.nix { inherit self; };
  formatting = treefmt.check self;
}
