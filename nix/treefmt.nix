_: {
  projectRootFile = "flake.nix";

  programs = {
    gofumpt.enable = true;
    nixfmt.enable = true;
    deadnix.enable = true;
    statix.enable = true;
    actionlint.enable = true;
    yamlfmt.enable = true;
  };
  settings.global.excludes = [ "flake.lock" ];
}
