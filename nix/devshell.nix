{
  mkShell,
  go,
  gopls,
  go-tools,
  treefmt,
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
    GOTOOLCHAIN = "local";
  };
}
