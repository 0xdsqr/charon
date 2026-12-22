# nix-darwin module: `programs.charon.enable = true;` installs Charon.app,
# which nix-darwin puts in /Applications/Nix Apps, and can open it at login.
self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.programs.charon;
  agents = import ./agent.nix cfg.package;
in
{
  options.programs.charon = import ./options.nix { inherit self lib pkgs; };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];
    launchd.user.agents = {
      charon = lib.mkIf cfg.launchAtLogin { serviceConfig = agents.open; };
      charon-host = lib.mkIf cfg.host.enable { serviceConfig = agents.host; };
    };
  };
}
