{
  lib,
  buildGoModule,
  version ? "dev",
}:

buildGoModule {
  pname = "tuesdaisy";
  inherit version;

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      ../household.go
      ../household_test.go
      ../main.go
      ../main_test.go
      ../services.go
      ../services_test.go
      ../docs
      ../internal
      ../secretspec.toml
    ];
  };

  # Changes with go.mod: empty it, run nix build, and paste the hash that is reported.
  vendorHash = "sha256-W5p9lZrfOUBIJZo2Lke3r5ELIi0rXXy+OvQlOOUrUqY=";

  subPackages = [ "." ];
  env.CGO_ENABLED = 0;
  ldflags = [
    "-s"
    "-w"
  ];

  # subPackages limits the tests to the main package as well.
  preCheck = "unset subPackages";

  postInstall = ''
    install -Dm644 secretspec.toml $out/share/tuesdaisy/secretspec.toml
  '';

  meta = {
    description = "Personal assistant with one ongoing conversation";
    homepage = "https://github.com/cnf/TuesDaisy";
    license = lib.licenses.gpl3Only;
    platforms = lib.platforms.linux;
    mainProgram = "tuesdaisy";
  };
}
