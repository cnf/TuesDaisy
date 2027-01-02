# Configuration

Tuesdaisy is configured with environment variables. To run it at all, see
[Getting started](getting-started.md); for other programs there is an [API](api.md). With Nix, the [modules](../nix/README.md)
have options for them. The time of the brief and Daisy's attitude are not here: you change
those by telling her.

## Variables

| Variable | Default | |
|---|---|---|
| `TUESDAISY_MODEL_URL` | required | OpenAI-compatible API, ending in `/v1` |
| `TUESDAISY_MODEL` | required | model name; must support tool calls |
| `TUESDAISY_CLEANUP_MODEL` | `TUESDAISY_MODEL` | model that does the cleanup, the check of [calendar changes](calendars.md#when-a-change-needs-your-tap), and judging [new mail](mail.md#let-her-watch-for-new-mail) |
| `TUESDAISY_EFFORT` | `medium` | how hard the model thinks in the chat, checks and the brief: `none`, `minimal`, `low`, `medium`, `high`, `xhigh` or `max`, as far as it knows them. `off` leaves it to the API |
| `TUESDAISY_CLEANUP_EFFORT` | `medium`, `low` for new mail | the same for what `TUESDAISY_CLEANUP_MODEL` does |
| `TUESDAISY_API_KEY` | none | if the API needs one |
| `TUESDAISY_LISTEN` | `127.0.0.1:8484`, or none once [Tailscale](getting-started.md#use-it-from-your-phone) has worked | addresses without sign-in, comma separated |
| `TUESDAISY_TAILSCALE` | none | machine name on your tailnet; off if not set |
| `TUESDAISY_DATA` | `~/.local/share/tuesdaisy` | database and forget journal |
| `TUESDAISY_KEY_FILE` | `~/.config/tuesdaisy/connections.key` | [the key](#the-key-file) to the accounts connected on the page; never in the data folder |
| `TUESDAISY_BACKUP_DIR` | `$TUESDAISY_DATA/backups` | ideally on another machine |
| `TUESDAISY_CONFIG` | none | path of the [configuration file](#configuration-file) |
| `TUESDAISY_BRAVE_API_KEY` | `BRAVE_API_KEY` | enables web search, and [links to couriers](connections.md#parcels) |
| `TUESDAISY_FIRECRAWL_URL` | none | reads pages through [Firecrawl](connections.md#web) instead of the built-in reader |
| `TUESDAISY_LITEPARSE_URL` | none | reads documents and pictures through a [LiteParse](connections.md#liteparse) server |
| `TUESDAISY_FLIGHTBYTE_KEY` | none | enables [flight tracking](connections.md#flights) |
| `TUESDAISY_SHIP24_KEY` | none | enables [following parcels](connections.md#parcels) |
| `TUESDAISY_PACKY_KEY` | none | the same, as another or second service |
| `TUESDAISY_TRAINS` | none | `transitous` enables [finding trains](connections.md#trains) |
| `TUESDAISY_HOME_ASSISTANT_URL` | none | see [Home Assistant](connections.md#home-assistant) |
| `TUESDAISY_HOME_ASSISTANT_TOKEN` | none | access token |
| `TUESDAISY_HOME_ASSISTANT_SLEEP` | none | `entity=state` that means asleep, comma separated |
| `TUESDAISY_HOME_ASSISTANT_PERSON` | none | person entity, for home or away |
| `TUESDAISY_PUSH_CONTACT` | a placeholder | your address, for push services |
| `TUESDAISY_TIDY_AT` | `200000` | when to [tidy up](using-daisy.md#memory) during the day: tokens in a request, or a share of what the model can take, such as `0.5`. Never above 0.8 of that. The model's size comes from the API; if that does not say, 128,000 is assumed |

If the API or model does not take an effort, she leaves it out until the next start, and the log says so.

## Configuration file

Optional, in [TOML](https://toml.io), and for now only for [Alexandria](connections.md#alexandria).
[Mail](mail.md) and [calendars](calendars.md) are connected on the page. Set `TUESDAISY_CONFIG` to its
path, which may start with `~/`. It is read at the start, and a mistake in it stops the start. It holds no secrets, only
the names of the variables that do. In a container, mount it as well.

## Secrets

These hold secrets: `TUESDAISY_API_KEY`, `TUESDAISY_BRAVE_API_KEY` (or `BRAVE_API_KEY`), the variables you name in the configuration file, `TUESDAISY_FLIGHTBYTE_KEY`, `TUESDAISY_SHIP24_KEY`, `TUESDAISY_PACKY_KEY` and `TUESDAISY_HOME_ASSISTANT_TOKEN`.
[secretspec](https://secretspec.dev) can keep them in your keyring:

    secretspec set BRAVE_API_KEY
    secretspec run -- ./build/tuesdaisy

`set` replaces the old value. A variable of your own has to be added to
`secretspec.toml` first.

## The key file

What you connect under **☰ Connections** is kept encrypted, in `connections.json.age` in the data folder. The key
to it is a file of its own, made when you connect the first account:

| Daisy runs as | Key file |
|---|---|
| your own user | `~/.config/tuesdaisy/connections.key` |
| a service with the [NixOS module](../nix/README.md#nixos) | `/var/lib/tuesdaisy-key/connections.key` |
| a container | `/key/connections.key` |

- **Leave the key out of your computer's own backups.** If one holds both the data folder and the key,
  whoever has it can read your passwords.
- **Daisy's own backups** have neither the accounts nor the key. After a restore you connect them again.
- **To move to another machine,** copy the key as well as the data folder, or connect the accounts again.
- **If the key is lost,** the page says that the connections are locked. Put the key back and restart, or start
  over there.
- **It does not protect** against someone who controls the running machine, as Daisy has to open the file by
  herself.

## Backups

Written before each cleanup, when the newest is a day old, and on `tuesdaisy backup`.
Kept: everything from the last two days, then the newest of 7 days, 4 weeks and
12 months.

    tuesdaisy restore FILE          # whole log, only into an empty one
    tuesdaisy restore -id ID FILE   # one message or note
    tuesdaisy restore -for LOGIN FILE   # into the log of someone you let in

Backups of [other people](getting-started.md#let-someone-else-in) are in `people` in the backup folder, one folder each.
What is shared is in `household` there; `tuesdaisy restore -shared FILE` restores it.
Who is let in is kept in `people.json` in the data folder, which is not in backups.

Stop Tuesdaisy before restoring a whole log. Newer versions read older backups, not the
other way round. What was forgotten is not restored.
