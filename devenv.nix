{ pkgs, ... }:

{
  env = {
    TUESDAISY_MODEL_URL="http://arbiter.localhost/v1";
    TUESDAISY_MODEL="arbiter";
    TUESDAISY_FIRECRAWL_URL="http://firecrawl.localhost";
    TUESDAISY_LISTEN="127.0.0.1:8484";
    TUESDAISY_TAILSCALE="daisy";
    TUESDAISY_TRAINS="transitous";
    TUESDAISY_CONFIG="~/.config/tuesdaisy/config.toml";
    CODE_CHECK_DOCS="1"; # code-check checks the docs too
  };
  languages.go.enable = true;
  packages = [ pkgs.golangci-lint ];
  env.CGO_ENABLED = "0";


  scripts.code-check.exec = ''exec "$DEVENV_ROOT/scripts/code-check.sh"'';

  processes.tuesdaisy = {
    exec = "secretspec run -- ./build/tuesdaisy";
  };

  tasks = {
    "tuesdaisy:build" = {
      exec = "go build -o build/tuesdaisy .";
      before = ["devenv:processes:tuesdaisy"];
    };
  };

}
