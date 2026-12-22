# home-manager module: `programs.charon.enable = true;` installs Charon.app,
# which home-manager puts in ~/Applications/Home Manager Apps, and can open it
# at login.
self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.programs.charon;
in
{
  options.programs.charon = import ./options.nix { inherit self lib pkgs; };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];
    launchd.agents.charon = lib.mkIf cfg.launchAtLogin {
      enable = true;
      config = import ./agent.nix cfg.package;
    };
  };
}
