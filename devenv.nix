{ pkgs, config, ... }:

let
  # A Daisy to try things on. daisy-reset forgets her.
  test = "${config.devenv.root}/build/test-daisy";
in

{
  env = {
    TUESDAISY_MODEL_URL="http://arbiter.localhost/v1";
    TUESDAISY_MODEL="arbiter";
    TUESDAISY_FIRECRAWL_URL="http://firecrawl.localhost";
    TUESDAISY_LISTEN="127.0.0.1:8484";
    TUESDAISY_DATA="${test}/data";
    TUESDAISY_KEY_FILE="${test}/key/connections.key";
    TUESDAISY_TRAINS="transitous";
    CODE_CHECK_DOCS="1"; # code-check checks the docs too
  };
  languages.go.enable = true;
  packages = [ pkgs.golangci-lint ];
  env.CGO_ENABLED = "0";


  scripts.code-check.exec = ''exec "$DEVENV_ROOT/scripts/code-check.sh"'';
  scripts.daisy-reset.exec = ''exec "$DEVENV_ROOT/scripts/daisy-reset.sh"'';

  processes.tuesdaisy = {
    exec = "secretspec run --scope test -- ./build/tuesdaisy";
  };

  tasks = {
    "tuesdaisy:build" = {
      exec = "go run ./scripts/logos && go build -o build/tuesdaisy .";
      before = ["devenv:processes:tuesdaisy"];
    };
  };

}
