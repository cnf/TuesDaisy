# Getting started

You need:

- Linux, and [Nix](https://nixos.org/download/) with flakes, or Go (the version in
  `go.mod` or newer)
- a model behind an OpenAI-compatible API that supports tool calls
- optionally [Tailscale](https://tailscale.com), to use it from other devices

## Try it

From a checkout of this repository:

    export TUESDAISY_MODEL_URL=http://127.0.0.1:8080/v1
    export TUESDAISY_MODEL=NAME
    nix run

Without Nix, replace the last line with:

    go build -o build/tuesdaisy . && ./build/tuesdaisy

If the API needs a key, set `TUESDAISY_API_KEY` too. Then open <http://127.0.0.1:8484> and
say hello. If the model cannot be reached, the page says "No reply" and why.

Everything is kept in `~/.local/share/tuesdaisy`.

## Run it for good

On NixOS or with home-manager, use the [modules](../nix/README.md). Elsewhere, start the
program from a service of your own with the same [variables](configuration.md).

Leave it running at night: that is when she tidies up. Timers that come due while it is
off are sent at the next start.

## In a container

Each release has an image for amd64 and arm64:

    docker run -d --name daisy --restart unless-stopped \
      -v daisy:/data \
      -v daisy-key:/key \
      -e TZ=Europe/Brussels \
      -e TUESDAISY_MODEL_URL=http://MODEL-HOST:8080/v1 \
      -e TUESDAISY_MODEL=NAME \
      -e TUESDAISY_TAILSCALE=daisy \
      ghcr.io/cnf/tuesdaisy:latest

- `docker logs daisy` shows the link to [join your Tailscale network](#use-it-from-your-phone).
  Without Tailscale the page cannot be reached from outside the container.
- `TZ` is your time zone, until a device tells her [where you are](using-daisy.md#time-zones). Without it that is UTC.
- `127.0.0.1` in `TUESDAISY_MODEL_URL` would be the container itself, not your machine.
- `/data` holds everything, backups and the Tailscale login too. If you mount a folder of
  your own there, user 1234 must be able to write to it.
- `/key` holds the [key](configuration.md#the-key-file) to the accounts you connect on the page. Keep it apart from
  `/data`, also in backups. Without this mount the key is lost with the container.

## Use it from your phone

The address above works on this computer only, and has no sign-in. For other devices, let
Tuesdaisy join your Tailscale network:

1. In the Tailscale admin console, enable MagicDNS and HTTPS certificates. The machine
   name then appears in public certificate logs.
2. Set `TUESDAISY_TAILSCALE=daisy` and restart.
3. The log shows a link. Open it and add the machine with your own account, without tags.
4. On the phone, with Tailscale on, open `https://daisy.YOUR-TAILNET.ts.net/`.

Only the Tailscale account that added the machine gets in, and [who it lets in](#let-someone-else-in).
Tagged devices belong to nobody and are refused.

- **The address on this computer goes away** as soon as this works, and stays away when Tailscale is
  down. To keep it, set `TUESDAISY_LISTEN=127.0.0.1:8484`.
- If Tailscale fails, she keeps running and tries again, at least every 10 minutes. The log says why.
- Logins expire after a while (180 days by default). Restart for a new link, or disable key
  expiry for this machine in the admin console.
- Instead of the link you can set `TS_AUTHKEY`.
- The login is kept in the `tailscale` folder next to the database, not in backups.
- Sending Tailscale's own logs to the company is turned off.

## Let someone else in

The account that added the machine is the owner, and has **People** in the menu. Add someone there by name and by
their Tailscale login. They open the same address and get a Daisy of their own, which starts empty.

- **They must be able to reach the machine.** Someone on your Tailscale network can, unless your access rules
  say otherwise. With someone on another network, share the machine in the Tailscale admin console.
- **Apart:** chat, memory, lists, places, timers, connections, notifications and backups.
- **Shared on purpose:** [lists](using-daisy.md#lists). They show your first name at Tailscale, or the name you gave others here.
- **Shared:** the model and the other services you set up, and the limits on paid ones. Home Assistant is the owner's only.
- **Remove** shuts them out at once and keeps their data. Let them in again and it is all back. **Erase** deletes it
  for good, with the backups in the backup folder. Copies elsewhere stay.
- **You can read their data,** as it is on your machine. See [Safety and privacy](safety.md#what-is-kept).

## Turn on notifications

On each device, open the `https://` address, then **☰**, **Timers** and **Notify this device**.
On an iPhone, add the page to the home screen first and open it from there.

## Without the built-in Tailscale

Browsers allow notifications over HTTPS only. If Tailscale runs on the machine itself, it
can provide that. Leave `TUESDAISY_TAILSCALE` unset and run:

    tailscale serve --bg 8484

This has no sign-in of its own: whoever can reach the address can read and delete
everything. If something else already uses that address, put Tuesdaisy under a path, and
open it **with the slash at the end**, or its buttons do nothing:

    tailscale serve --bg --set-path=/daisy 8484

## Next

- [Using Daisy](using-daisy.md)
- [Give her your calendars](calendars.md)
- [Let her read your mail](mail.md)
- [Let her use the web](connections.md)
