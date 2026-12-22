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
  user = lib.escapeShellArg config.system.primaryUser;
in
{
  options.programs.charon = import ./options.nix { inherit self lib pkgs; };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];
    launchd.user.agents = {
      charon = lib.mkIf cfg.launchAtLogin { serviceConfig = agents.open; };
      charon-host = lib.mkIf cfg.host.enable { serviceConfig = agents.host; };
    };

    # nix-darwin loads a changed agent straight away. With nobody logged in to
    # the desktop that fails and stops the whole activation, so put the files
    # in place first: nix-darwin then sees no change, and launchd loads them at
    # the next login.
    system.activationScripts.userLaunchd.text = lib.mkIf (cfg.launchAtLogin || cfg.host.enable) (
      lib.mkBefore ''
        if ! launchctl print "gui/$(id -u -- ${user})" &> /dev/null; then
          echo "nobody is logged in to the desktop, so charon starts at the next login" >&2
          sudo --user=${user} -- mkdir -p ~${user}/Library/LaunchAgents
          for f in ${config.system.build.launchd}/user/Library/LaunchAgents/*.charon*.plist; do
            sudo --user=${user} -- cp -f "$f" ~${user}/Library/LaunchAgents/"$(basename "$f")"
          done
        fi
      ''
    );
  };
}
