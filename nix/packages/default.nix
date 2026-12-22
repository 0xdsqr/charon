{ pkgs, gesso }:
rec {
  charon = pkgs.callPackage ./charon.nix { };
  app = gesso.lib.macApp pkgs {
    name = "Charon";
    id = "dev.dsqr.charon";
    icon = ../../assets/icon.svg;
    programs = [ "${charon}/bin/charon" ];
  };
  default = app;
}
