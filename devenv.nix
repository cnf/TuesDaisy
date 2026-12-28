{ pkgs, ... }:

{
  languages.go.enable = true;
  packages = [ pkgs.golangci-lint ];
  env.CGO_ENABLED = "0";
}
