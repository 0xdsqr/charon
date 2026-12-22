{
  pkgs,
  gesso,
  ghostty,
}:
rec {
  # Ghostty's own recipe, from the source that flake.nix pins.
  libghostty-vt = pkgs.callPackage "${ghostty}/nix/libghostty-vt.nix" {
    revision = ghostty.shortRev;
    optimize = "ReleaseFast";
  };
  charon = pkgs.callPackage ./charon.nix { inherit libghostty-vt; };
  # The app, and the program inside it as the charon command.
  app =
    (gesso.lib.macApp pkgs {
      name = "Charon";
      id = "dev.dsqr.charon";
      icon = ../../assets/icon.svg;
      programs = [ "${charon}/bin/charon" ];
    }).overrideAttrs
      (old: {
        buildCommand = old.buildCommand + ''
          mkdir "$out/bin"
          ln -s ../Applications/Charon.app/Contents/MacOS/Charon "$out/bin/charon"
        '';
      });
  default = app;
}
