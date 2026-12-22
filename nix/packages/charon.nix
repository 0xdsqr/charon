{
  lib,
  buildGoModule,
  go-tools,
  libghostty-vt,
}:
let
  terminal = "${lib.getLib libghostty-vt}/lib/libghostty-vt.dylib";
in
buildGoModule {
  pname = "charon";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [
      ../../go.mod
      ../../go.sum
      ../../cmd
      ../../internal
    ];
  };

  # Hash the modules in go.mod whole, not just the packages imported, so that
  # this changes only with go.mod.
  proxyVendor = true;
  vendorHash = "sha256-XnpNG4sH55BFmjI9L5i3JDOckrMrcoVbQw64MKQSa/A=";
  subPackages = [ "cmd/charon" ];
  ldflags = [
    "-s"
    "-w"
    "-X github.com/0xdsqr/charon/internal/vt.library=${terminal}"
  ];
  env = {
    CGO_ENABLED = "0";
    CHARON_GHOSTTY_VT = terminal; # for the tests
    GOTOOLCHAIN = "local";
  };

  nativeCheckInputs = [ go-tools ];
  checkPhase = ''
    runHook preCheck
    export STATICCHECK_CACHE="$TMPDIR/staticcheck"
    go vet ./...
    staticcheck -checks all,-ST1000,-ST1005 ./...
    go test -count=1 -shuffle=on ./...
    runHook postCheck
  '';

  meta.mainProgram = "charon";
}
