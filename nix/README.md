# Tuesdaisy with Nix

| Output | |
|---|---|
| `packages.<system>.default` | the program (x86_64 and aarch64 Linux) |
| `homeManagerModules.default` | a service for one user |
| `nixosModules.default` | a system service |
| `overlays.default` | adds `pkgs.tuesdaisy` |

Use the home-manager module on your own computer. The system module is for a server: it
keeps its own data and cannot read your keyring.

## Add the input

```nix
inputs.tuesdaisy.url = "github:cnf/TuesDaisy/develop";
```

To build it with your own nixpkgs, add `inputs.tuesdaisy.inputs.nixpkgs.follows = "nixpkgs";`.
That needs a Go at least as new as the `go` line in `go.mod`.

## Home-manager

```nix
{ inputs, ... }:
{
  imports = [ inputs.tuesdaisy.homeManagerModules.default ];

  services.tuesdaisy = {
    enable = true;
    modelUrl = "http://127.0.0.1:8080/v1";
    model = "NAME";
    tailscale = "daisy"; # optional
    secretspec.enable = true;
  };
}
```

`inputs` has to reach the module, through `extraSpecialArgs`.

- **Data** is in `~/.local/share/tuesdaisy`, the same place as without Nix, so an existing
  conversation carries over.
- **Only one can run at a time.** Stop a copy started with `devenv up` first.
- **It starts when you log in** and stops when you log out. To keep it running, use
  `loginctl enable-linger`, but the keyring is not open then, so take the secrets from
  `environmentFile`.
- Look at it with `systemctl --user status tuesdaisy` and
  `journalctl --user -u tuesdaisy -f`. With `tailscale` set, the first start logs the link
  to sign in with, unless this data folder was signed in before.

### Secrets

With `secretspec.enable`, they come from your keyring. Set them from a checkout of this
repository, with the same provider the service uses:

```
secretspec set --provider keyring BRAVE_API_KEY
```

[secretspec.toml](../secretspec.toml) lists the names. All are optional. Instead of
secretspec, `environmentFile` takes a file with `NAME=value` lines. Never put a secret in
the Nix options: those end up in the world-readable store.

## NixOS

```nix
{ inputs, ... }:
{
  imports = [ inputs.tuesdaisy.nixosModules.default ];

  services.tuesdaisy = {
    enable = true;
    modelUrl = "http://127.0.0.1:8080/v1";
    model = "NAME";
    tailscale = "daisy";
    environmentFile = "/run/secrets/tuesdaisy.env";
  };
}
```

`inputs` has to reach the module, through `specialArgs`. The service runs as the user
`tuesdaisy`, with its data and backups in `/var/lib/tuesdaisy`, and the
[key](../docs/configuration.md#the-key-file) to the accounts you connect on the page in `/var/lib/tuesdaisy-key`.

To keep the data somewhere else, such as on a ZFS dataset, set `dataDir`. Create that folder yourself and give it to
her, once the user exists:

```
chown -R tuesdaisy:tuesdaisy /pool/apps/tuesdaisy
chmod 700 /pool/apps/tuesdaisy
```

If the folder is missing or not hers, the service does not start. Backups go in it too, so have the dataset
backed up elsewhere. The key stays in `/var/lib/tuesdaisy-key`.

## Options

Under `services.tuesdaisy`:

| Option | Default | |
|---|---|---|
| `enable` | `false` | |
| `package` | this flake's | |
| `modelUrl` | required | OpenAI-compatible API, ending in `/v1` |
| `model` | required | model name |
| `cleanupModel` | the same model | does the nightly cleanup |
| `listen` | `[ ]` | addresses without sign-in; keep them local. If empty, `127.0.0.1:8484` until Tailscale has worked |
| `tailscale` | `null` | machine name on your tailnet |
| `firecrawlUrl` | `null` | reads pages instead of the built-in reader |
| `googleCalendar` | `null` | ID of the calendar to write to |
| `configFile` | `null` | for [several calendars](../docs/calendars.md#several-calendars) |
| `homeAssistant.url`, `.sleep`, `.person` | `null` | |
| `environment` | `{ }` | any other variable |
| `environmentFile` | `null` | file with secrets |
| `dataDir` | `/var/lib/tuesdaisy` | NixOS only |
| `backupDir` | next to the database | home-manager only |
| `secretspec.enable` | `false` | home-manager only |
| `secretspec.file`, `.provider`, `.profile`, `.package` | package's, `keyring`, `default` | home-manager only |

## Maintaining

When `go.mod` changes, so does `vendorHash` in [package.nix](package.nix): empty it, run
`nix build`, and paste the hash it reports. Format with `nix fmt flake.nix nix/*.nix`.
