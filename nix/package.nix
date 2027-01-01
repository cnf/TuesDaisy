{
  lib,
  buildGoModule,
  fetchurl,
  unzip,
  version ? "dev",
}:

let
  # Logos are not in git. They are fetched from their owners, see logos.json.
  logo =
    l:
    let
      file = fetchurl {
        inherit (l) url sha256;
        name = "${l.name}-logo";
      };
      to = "internal/server/static/logos/${l.name}${lib.optionalString (!lib.hasInfix "." l.name) ".svg"}";
    in
    if l ? member then
      "unzip -p ${file} ${lib.escapeShellArg l.member} > ${to}"
    else
      "cp ${file} ${to}";
in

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
      ../logos.json
      ../NOTICE
      ../scripts/logos
      ../docs
      ../internal
      ../secretspec.toml
    ];
  };

  # Changes with go.mod: empty it, run nix build, and paste the hash that is reported.
  vendorHash = "sha256-RKPUG5rHPapbb77E67KAMIvReq69w8cLGznzQ+zXpAQ=";

  # Not in preBuild, which the fetching of the Go modules runs too.
  nativeBuildInputs = [ unzip ];
  postConfigure = ''
    mkdir -p internal/server/static/logos
    ${lib.concatMapStringsSep "\n" logo (lib.importJSON ../logos.json)}
  '';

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
    install -Dm644 NOTICE $out/share/tuesdaisy/NOTICE
  '';

  meta = {
    description = "Personal assistant with one ongoing conversation";
    homepage = "https://github.com/cnf/TuesDaisy";
    license = lib.licenses.gpl3Only;
    platforms = lib.platforms.linux;
    mainProgram = "tuesdaisy";
  };
}
