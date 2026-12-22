# nix-darwin module: `programs.charon.enable = true;` installs Charon.app,
# which nix-darwin puts in /Applications/Nix Apps, and can open it at login.
# With host.enable, charon host runs from boot, whether or not anyone is
# logged in.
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
  name = config.system.primaryUser;
  inherit (config.users.users.${name}) home;
  user = lib.escapeShellArg name;
in
{
  options.programs.charon = import ./options.nix { inherit self lib pkgs; };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];

    launchd.user.agents.charon = lib.mkIf cfg.launchAtLogin { serviceConfig = agents.open; };

    # As the user, not root: it reads their config and needs nothing more.
    launchd.daemons.charon-host = lib.mkIf cfg.host.enable {
      command = lib.escapeShellArgs agents.host.ProgramArguments;
      serviceConfig = {
        inherit (agents.host) KeepAlive ProcessType RunAtLoad;
        UserName = name;
        GroupName = "staff";
        EnvironmentVariables.HOME = home;
        WorkingDirectory = home;
        StandardOutPath = "${home}/Library/Logs/charon-host.log";
        StandardErrorPath = "${home}/Library/Logs/charon-host.log";
      };
    };

    # nix-darwin loads a changed agent straight away. With nobody logged in to
    # the desktop that fails and stops the whole activation, so put the file in
    # place first: nix-darwin then sees no change, and launchd loads it at the
    # next login.
    system.activationScripts.userLaunchd.text = lib.mkIf cfg.launchAtLogin (
      lib.mkBefore ''
        if ! launchctl print "gui/$(id -u -- ${user})" &> /dev/null; then
          echo "nobody is logged in to the desktop, so charon starts at the next login" >&2
          sudo --user=${user} -- mkdir -p ~${user}/Library/LaunchAgents
          for f in ${config.system.build.launchd}/user/Library/LaunchAgents/*.charon.plist; do
            sudo --user=${user} -- cp -f "$f" ~${user}/Library/LaunchAgents/"$(basename "$f")"
          done
        fi
      ''
    );
  };
}
