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
    # Its terminal, libghostty-vt.
    ghostty = {
      url = "github:ghostty-org/ghostty/vt-1.1.0";
      flake = false;
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      treefmt-nix,
      gesso,
      ghostty,
    }:
    let
      # gesso opens windows on Apple silicon Macs only for now.
      system = "aarch64-darwin";
      pkgs = nixpkgs.legacyPackages.${system};
      treefmt = (treefmt-nix.lib.evalModule pkgs ./nix/treefmt.nix).config.build;
      packages = import ./nix/packages { inherit pkgs gesso ghostty; };
    in
    {
      packages.${system} = packages;
      checks.${system} = import ./nix/checks {
        inherit
          self
          pkgs
          packages
          treefmt
          ;
      };
      apps.${system}.default = {
        type = "app";
        # The program inside the app, so that it has its name and icon.
        program = "${packages.app}/Applications/Charon.app/Contents/MacOS/Charon";
        meta.description = "Open Charon";
      };

      darwinModules.default = import ./nix/modules/darwin.nix self;
      homeModules.default = import ./nix/modules/home.nix self;

      devShells.${system}.default = pkgs.callPackage ./nix/devshell.nix {
        inherit (packages) libghostty-vt;
        treefmt = treefmt.wrapper;
      };
      formatter.${system} = treefmt.wrapper;
    };
}
