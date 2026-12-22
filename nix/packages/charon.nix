{
  lib,
  buildGoModule,
  go-tools,
}:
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
  vendorHash = "sha256-TSNuzcO6MpcP35AX5B2O6SeX7uE4soKIbhELHtMW0eY=";
  subPackages = [ "cmd/charon" ];
  ldflags = [
    "-s"
    "-w"
  ];
  env = {
    CGO_ENABLED = "0";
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
