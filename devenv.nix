{ pkgs, ... }:

{
  env = {
    FUNES_MODEL_URL="http://arbiter.localhost/v1";
    FUNES_MODEL="arbiter";
    FUNES_FIRECRAWL_URL="http://firecrawl.localhost";
    FUNES_LISTEN="127.0.0.1:8484,100.91.100.100:8484";
  };
  languages.go.enable = true;
  packages = [ pkgs.golangci-lint ];
  env.CGO_ENABLED = "0";


  processes.funes = {
    exec = "secretspec run -- ./build/funes";
  };

  tasks = {
    "funes:build" = {
      exec = "go build -o build/funes .";
      before = ["devenv:processes:funes"];
    };
  };

}
