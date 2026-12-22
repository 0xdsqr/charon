{
  lib,
  mkShell,
  go,
  gopls,
  go-tools,
  treefmt,
  libghostty-vt,
}:
mkShell {
  packages = [
    go
    gopls
    go-tools
    treefmt
  ];

  env = {
    CGO_ENABLED = "0";
    CHARON_GHOSTTY_VT = "${lib.getLib libghostty-vt}/lib/libghostty-vt.dylib";
    GOTOOLCHAIN = "local";
  };
}
