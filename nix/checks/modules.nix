# Evaluates both modules with everything on, against stand-ins for the options
# of nix-darwin and home-manager that they set.
{
  self,
  lib,
  pkgs,
  jq,
}:
let
  any = lib.mkOption {
    type = lib.types.anything;
    default = { };
  };
  eval =
    module: options: set: extra:
    (lib.evalModules {
      specialArgs = { inherit pkgs; };
      modules = [
        module
        set
        {
          inherit options;
          config.programs.charon = {
            enable = true;
            launchAtLogin = true;
            host.enable = true;
          }
          // extra;
        }
      ];
    }).config;
  darwin =
    eval self.darwinModules.default
      {
        environment.systemPackages = any;
        launchd = {
          daemons = any;
          user.agents = any;
        };
        system = any;
        users = any;
      }
      {
        config = {
          system.primaryUser = "me";
          users.users.me.home = "/Users/me";
        };
      }
      { };
  home =
    eval self.homeModules.default
      {
        home.packages = any;
        launchd.agents = any;
        xdg.configFile = any;
      }
      { }
      {
        settings = {
          machines.studio.host = "mac-studio";
          keys.refresh = "";
        };
      };
  settings = home.xdg.configFile."charon/config.json".source;
  daemon = darwin.launchd.daemons.charon-host;
  screen = darwin.launchd.user.agents.charon-screen.serviceConfig;
  app = lib.last darwin.launchd.user.agents.charon.serviceConfig.ProgramArguments;
in
assert darwin.environment.systemPackages == home.home.packages;
assert
  daemon.command == lib.escapeShellArgs home.launchd.agents.charon-host.config.ProgramArguments;
assert daemon.serviceConfig.UserName == "me";
assert lib.last screen.ProgramArguments == "screen";
assert app == lib.last home.launchd.agents.charon.config.ProgramArguments;
pkgs.runCommand "charon-modules" { } ''
  test -x "${app}/Contents/MacOS/Charon"
  test -x "${lib.head home.home.packages}/bin/charon"
  test -s "${app}/Contents/Resources/AppIcon.icns"
  ${lib.getExe jq} -e '. == {network: "tailscale", host: {allow: []}, keys: {refresh: ""}, machines: {studio: {host: "mac-studio", open: "screen"}}}' ${settings}
  touch "$out"
''
