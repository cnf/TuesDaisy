# What both modules share: the options that become environment variables.
{ lib }:
let
  inherit (lib) mkOption types;
  optional =
    description:
    mkOption {
      type = types.nullOr types.str;
      default = null;
      inherit description;
    };
in
{
  options = {
    modelUrl = mkOption {
      type = types.strMatching "https?://[^[:space:]]+";
      example = "http://127.0.0.1:8080/v1";
      description = "OpenAI-compatible API, ending in /v1.";
    };
    model = mkOption {
      type = types.str;
      description = "Model name. It must support tool calls.";
    };
    cleanupModel = optional "Model for the nightly cleanup. Default: the same model.";
    listen = mkOption {
      type = types.listOf types.str;
      default = [ ];
      example = [ "127.0.0.1:8484" ];
      description = "Addresses to listen on. They have no sign-in, so keep them to localhost. If empty that is 127.0.0.1:8484, or none once Tailscale has worked.";
    };
    tailscale = optional "Name of the machine to join your tailnet as, with sign-in. Off if null.";
    firecrawlUrl = optional "Address of Firecrawl, to read web pages instead of the built-in reader.";
    trains = optional "Service that finds trains: transitous. Off if null.";
    googleCalendar = optional "ID of the Google calendar to write to. Needs the secret TUESDAISY_GOOGLE_KEY.";
    configFile = mkOption {
      type = types.nullOr (types.either types.path types.str);
      default = null;
      description = "Configuration file, for several calendars. A path is copied to the world-readable Nix store; the file holds no secrets.";
    };
    homeAssistant = {
      url = optional "Address of Home Assistant. Needs the secret TUESDAISY_HOME_ASSISTANT_TOKEN.";
      sleep = optional "Entities that tell whether you sleep, as entity=state, comma separated.";
      person = optional "Person entity, for home or away.";
    };
    environment = mkOption {
      type = types.attrsOf types.str;
      default = { };
      example = {
        TUESDAISY_CONTEXT_CHARS = "80000";
      };
      description = "Other variables. These are world-readable in the Nix store, so no secrets.";
    };
  };

  # systemd would expand a % itself.
  environment =
    cfg:
    lib.mapAttrs (_: lib.replaceStrings [ "%" ] [ "%%" ]) (
      lib.filterAttrs (_: value: value != null) {
        TUESDAISY_MODEL_URL = cfg.modelUrl;
        TUESDAISY_MODEL = cfg.model;
        TUESDAISY_CLEANUP_MODEL = cfg.cleanupModel;
        TUESDAISY_LISTEN = if cfg.listen == [ ] then null else lib.concatStringsSep "," cfg.listen;
        TUESDAISY_TAILSCALE = cfg.tailscale;
        TUESDAISY_FIRECRAWL_URL = cfg.firecrawlUrl;
        TUESDAISY_TRAINS = cfg.trains;
        TUESDAISY_GOOGLE_CALENDAR = cfg.googleCalendar;
        TUESDAISY_CONFIG = if cfg.configFile == null then null else "${cfg.configFile}";
        TUESDAISY_HOME_ASSISTANT_URL = cfg.homeAssistant.url;
        TUESDAISY_HOME_ASSISTANT_SLEEP = cfg.homeAssistant.sleep;
        TUESDAISY_HOME_ASSISTANT_PERSON = cfg.homeAssistant.person;
      }
      // cfg.environment
    );
}
