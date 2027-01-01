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
  usual = "/var/lib/tuesdaisy";
  elsewhere = cfg.dataDir != usual;
in
{
  imports = [
    (lib.mkRemovedOptionModule [
      "services"
      "tuesdaisy"
      "googleCalendar"
    ] "Connect the calendar on Daisy's page instead, under Connections.")
  ];

  options.services.tuesdaisy = shared.options // {
    enable = lib.mkEnableOption "Tuesdaisy, a personal assistant";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "the flake's own build";
      description = "Package to run.";
    };

    dataDir = lib.mkOption {
      type = lib.types.strMatching "/.*[^/]";
      default = usual;
      example = "/pool/apps/tuesdaisy";
      description = "Folder for the data and backups. Any other than the default has to exist and belong to the user tuesdaisy.";
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "/run/secrets/tuesdaisy.env";
      description = "File with secrets as NAME=value, outside the Nix store. Only root has to be able to read it.";
    };
  };

  config = lib.mkIf cfg.enable {
    users.users.tuesdaisy = {
      isSystemUser = true;
      group = "tuesdaisy";
      description = "Tuesdaisy";
    };
    users.groups.tuesdaisy = { };

    systemd.services.tuesdaisy = {
      description = "Tuesdaisy, a personal assistant";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      unitConfig = lib.mkIf elsewhere { RequiresMountsFor = [ cfg.dataDir ]; };
      environment = {
        TUESDAISY_DATA = cfg.dataDir;
        # Not with the data, so that a copy of that does not hold the key.
        TUESDAISY_KEY_FILE = "/var/lib/tuesdaisy-key/connections.key";
      }
      // shared.environment cfg;
      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        EnvironmentFile = lib.mkIf (cfg.environmentFile != null) [ cfg.environmentFile ];
        User = "tuesdaisy";
        Group = "tuesdaisy";
        StateDirectory = lib.optional (!elsewhere) "tuesdaisy" ++ [ "tuesdaisy-key" ];
        StateDirectoryMode = "0700";
        # The start fails if it is not there, rather than beginning with no data.
        ReadWritePaths = lib.mkIf elsewhere [ cfg.dataDir ];
        UMask = "0077";
        ProtectSystem = "strict";
        ProtectHome = "read-only";
        PrivateTmp = true;
        NoNewPrivileges = true;
        RestrictSUIDSGID = true;
        RemoveIPC = true;
        Restart = "on-failure";
        RestartSec = 5;
      };
    };
  };
}
