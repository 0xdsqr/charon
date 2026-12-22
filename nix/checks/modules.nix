# Evaluates both modules with everything on, against stand-ins for the options
# of nix-darwin and home-manager that they set.
{
  self,
  lib,
  pkgs,
}:
let
  any = lib.mkOption {
    type = lib.types.anything;
    default = { };
  };
  eval =
    module: options:
    (lib.evalModules {
      specialArgs = { inherit pkgs; };
      modules = [
        module
        {
          inherit options;
          config.programs.charon = {
            enable = true;
            launchAtLogin = true;
          };
        }
      ];
    }).config;
  darwin = eval self.darwinModules.default {
    environment.systemPackages = any;
    launchd.user.agents = any;
  };
  home = eval self.homeModules.default {
    home.packages = any;
    launchd.agents = any;
  };
  app = lib.last darwin.launchd.user.agents.charon.serviceConfig.ProgramArguments;
in
assert darwin.environment.systemPackages == home.home.packages;
assert app == lib.last home.launchd.agents.charon.config.ProgramArguments;
pkgs.runCommand "charon-modules" { } ''
  test -x "${app}/Contents/MacOS/Charon"
  test -s "${app}/Contents/Resources/AppIcon.icns"
  touch "$out"
''
