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
  secrets = cfg.secretspec;
  backup = lib.optionalAttrs (cfg.backupDir != null) { TUESDAISY_BACKUP_DIR = cfg.backupDir; };
  command =
    lib.optionals secrets.enable ([
      (lib.getExe secrets.package)
      "run"
      "--file"
      (toString secrets.file)
      "--provider"
      secrets.provider
      "--profile"
      secrets.profile
      "--"
    ])
    ++ [ (lib.getExe cfg.package) ];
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

    backupDir = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Where backups go. Default: a folder next to the database.";
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "File with secrets as NAME=value, outside the Nix store. An alternative to secretspec.";
    };

    secretspec = {
      enable = lib.mkEnableOption "reading the secrets through secretspec";
      package = lib.mkPackageOption pkgs "secretspec" { };
      file = lib.mkOption {
        type = lib.types.either lib.types.path lib.types.str;
        default = "${cfg.package}/share/tuesdaisy/secretspec.toml";
        defaultText = lib.literalExpression "the one in the package";
        description = "The secretspec.toml that lists the secrets.";
      };
      provider = lib.mkOption {
        type = lib.types.str;
        default = "keyring";
        description = "Where secretspec looks. The keyring needs you to be logged in to a desktop session.";
      };
      profile = lib.mkOption {
        type = lib.types.str;
        default = "default";
        description = "Secretspec profile.";
      };
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    systemd.user.services.tuesdaisy = {
      Unit = {
        Description = "Tuesdaisy, a personal assistant";
        Wants = [ "network-online.target" ];
        After = [ "network-online.target" ];
      };
      Service = {
        ExecStart = lib.escapeShellArgs command;
        Environment = lib.mapAttrsToList (name: value: lib.escapeShellArg "${name}=${value}") (
          shared.environment (cfg // { environment = backup // cfg.environment; })
        );
        EnvironmentFile = lib.mkIf (cfg.environmentFile != null) [ cfg.environmentFile ];
        Restart = "on-failure";
        RestartSec = 5;
      };
      Install.WantedBy = [ "default.target" ];
    };
  };
}
