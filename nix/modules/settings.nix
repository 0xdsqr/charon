# The shape of config.json; internal/config reads it.
{ lib }:
lib.mkOption {
  description = "Charon's configuration, or null to write no file.";
  default = null;
  type = lib.types.nullOr (
    lib.types.submodule {
      options = {
        network = lib.mkOption {
          type = lib.types.enum [
            "tailscale"
            "any"
          ];
          default = "tailscale";
          description = "Whether to connect only to machines on the tailnet, or to any host.";
        };
        machines = lib.mkOption {
          default = { };
          description = "The machines in the sidebar, by name.";
          type = lib.types.attrsOf (
            lib.types.submodule (
              { name, ... }:
              {
                options = {
                  host = lib.mkOption {
                    type = lib.types.str;
                    default = name;
                    description = "The machine's Tailscale name or address.";
                  };
                  open = lib.mkOption {
                    type = lib.types.enum [
                      "screen"
                      "terminal"
                    ];
                    default = "screen";
                    description = "How the machine opens.";
                  };
                };
              }
            )
          );
        };
      };
    }
  );
}
