{
  self,
  lib,
  pkgs,
}:
{
  enable = lib.mkEnableOption "Charon";

  package = lib.mkOption {
    type = lib.types.package;
    default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
    defaultText = lib.literalExpression "charon.packages.\${system}.default";
    description = "The Charon package to install.";
  };

  launchAtLogin = lib.mkEnableOption "opening Charon when you log in";

  host.enable = lib.mkEnableOption "letting your other machines control this Mac";
}
