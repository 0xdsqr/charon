# The launchd job that opens the app at login.
package: {
  ProgramArguments = [
    "/usr/bin/open"
    "-a"
    "${package}/Applications/Charon.app"
  ];
  RunAtLoad = true;
  ProcessType = "Interactive";
  LimitLoadToSessionType = "Aqua";
}
