# The launchd jobs: open is the window at login, and host is charon host.
# nix-darwin runs host as a daemon instead, which home-manager cannot do.
package:
let
  # Both need the logged-in user's screen.
  session = {
    RunAtLoad = true;
    ProcessType = "Interactive";
    LimitLoadToSessionType = "Aqua";
  };
in
{
  open = session // {
    ProgramArguments = [
      "/usr/bin/open"
      "-a"
      "${package}/Applications/Charon.app"
    ];
  };
  host = session // {
    ProgramArguments = [
      "${package}/Applications/Charon.app/Contents/MacOS/Charon"
      "host"
    ];
    KeepAlive = true;
  };
}
