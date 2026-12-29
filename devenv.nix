{ pkgs, ... }:

{
  env = {
    TUESDAISY_MODEL_URL="http://arbiter.localhost/v1";
    TUESDAISY_MODEL="arbiter";
    TUESDAISY_FIRECRAWL_URL="http://firecrawl.localhost";
    TUESDAISY_LISTEN="127.0.0.1:8484,100.91.100.100:8484";
    TUESDAISY_TAILSCALE="daisy";
  };
  languages.go.enable = true;
  packages = [ pkgs.golangci-lint ];
  env.CGO_ENABLED = "0";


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
