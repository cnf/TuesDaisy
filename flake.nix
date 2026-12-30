{
  description = "Tuesdaisy, a personal assistant with one ongoing conversation";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      eachSystem = lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
      ];
      date =
        lib.optionalString (self ? lastModifiedDate)
          "-${builtins.substring 0 8 self.lastModifiedDate}";
      version = "git-${self.shortRev or self.dirtyShortRev or "unknown"}${date}";
      build = pkgs: pkgs.callPackage ./nix/package.nix { inherit version; };
    in
    {
      packages = eachSystem (system: rec {
        tuesdaisy = build nixpkgs.legacyPackages.${system};
        default = tuesdaisy;
      });

      overlays.default = final: _: { tuesdaisy = build final; };

      homeManagerModules.default = import ./nix/hm-module.nix self;
      homeModules.default = self.homeManagerModules.default;
      nixosModules.default = import ./nix/nixos-module.nix self;

      formatter = eachSystem (system: nixpkgs.legacyPackages.${system}.nixfmt);
    };
}
