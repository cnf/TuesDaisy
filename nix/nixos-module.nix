self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.tuesdaisy;
  shared = import ./options.nix { inherit lib; };
in
{
  options.services.tuesdaisy = shared.options // {
    enable = lib.mkEnableOption "Tuesdaisy, a personal assistant";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "the flake's own build";
      description = "Package to run.";
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "/run/secrets/tuesdaisy.env";
      description = "File with secrets as NAME=value, outside the Nix store. Only root has to be able to read it.";
    };
  };

  config = lib.mkIf cfg.enable {
    systemd.services.tuesdaisy = {
      description = "Tuesdaisy, a personal assistant";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      environment = {
        TUESDAISY_DATA = "/var/lib/tuesdaisy";
        # Not with the data, so that a copy of that does not hold the key.
        TUESDAISY_KEY_FILE = "/var/lib/tuesdaisy-key/connections.key";
      }
      // shared.environment cfg;
      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        EnvironmentFile = lib.mkIf (cfg.environmentFile != null) [ cfg.environmentFile ];
        DynamicUser = true;
        StateDirectory = [
          "tuesdaisy"
          "tuesdaisy-key"
        ];
        StateDirectoryMode = "0700";
        Restart = "on-failure";
        RestartSec = 5;
      };
    };
  };
}
