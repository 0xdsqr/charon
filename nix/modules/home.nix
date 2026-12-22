# home-manager module: `programs.charon.enable = true;` installs Charon.app,
# which home-manager puts in ~/Applications/Home Manager Apps, and can open it
# at login. `programs.charon.settings` becomes ~/.config/charon/config.json:
#
#   programs.charon = {
#     enable = true;
#     settings = {
#       machines = {
#         studio.host = "mac-studio";
#         nas = {
#           host = "srv-nas";
#           open = "terminal";
#         };
#       };
#       keys.rename-session = "cmd+e";
#     };
#   };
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
  json = pkgs.formats.json { };
in
{
  options.programs.charon = import ./options.nix { inherit self lib pkgs; } // {
    settings = import ./settings.nix { inherit lib; };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];
    xdg.configFile."charon/config.json" = lib.mkIf (cfg.settings != null) {
      source = json.generate "charon-config.json" cfg.settings;
    };
    launchd.agents = {
      charon = lib.mkIf cfg.launchAtLogin {
        enable = true;
        config = agents.open;
      };
      charon-host = lib.mkIf cfg.host.enable {
        enable = true;
        config = agents.host;
      };
    };
  };
}
