{
  description = "Charon: a window onto the machines on your tailnet";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    treefmt-nix = {
      url = "github:numtide/treefmt-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # Packages the app. The library itself is pinned in go.mod.
    gesso = {
      url = "github:0xdsqr/gesso";
      inputs.nixpkgs.follows = "nixpkgs";
      inputs.treefmt-nix.follows = "treefmt-nix";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      treefmt-nix,
      gesso,
    }:
    let
      # gesso opens windows on Apple silicon Macs only for now.
      system = "aarch64-darwin";
      pkgs = nixpkgs.legacyPackages.${system};
      treefmt = (treefmt-nix.lib.evalModule pkgs ./nix/treefmt.nix).config.build;
      packages = import ./nix/packages { inherit pkgs gesso; };
    in
    {
      packages.${system} = packages;
      checks.${system} = import ./nix/checks { inherit self packages treefmt; };
      devShells.${system}.default = pkgs.callPackage ./nix/devshell.nix { treefmt = treefmt.wrapper; };
      formatter.${system} = treefmt.wrapper;
    };
}
