<p><img src="docs/logo/a2-bluebar.svg" alt="" width="96"></p>

# Tuesdaisy

Daisy for short. A personal assistant that lives in one ongoing conversation, runs on
your own computer and is used from a browser, also on your phone.

You never start a new chat or manage what is in it. Daisy keeps what matters, lets the
rest fade, and can search everything that was ever said.

## What she does

- **Remembers.** Lasting facts and open matters stay in view. A nightly cleanup decides
  what goes, and shows what it did and why.
- **Forgets when told.** "Forget that" erases it for good, also from restored backups.
- **Keeps track of time.** Reminders, checks she carries out later, repeating events, and
  a morning brief.
- **Works with your calendars.** She reads yours, keeps her own, and can write to a Google
  calendar once you approve.
- **Reads your mail,** and sorts it and writes drafts, if you let her. She never sends or deletes any.
- **Looks things up** on the web, and lists every page she opened.
- **Asks first** where it counts. Changes that a web page could have talked her into wait
  for your tap.
- **Has an attitude,** which you can change by telling her.

## What it is not

- **Not for strangers.** The owner can [let others in](docs/getting-started.md#let-someone-else-in), each with a Daisy
  of their own, but whoever runs the machine can read everything on it.
- **Not a model.** It needs an OpenAI-compatible API that supports tool calls. What Daisy
  sees goes to that model's provider, see [Safety and privacy](docs/safety.md).
- **Not a hosted service.** Your data stays in one folder on your machine.

## Where to start

- [Getting started](docs/getting-started.md): run it, and put it on your phone
- [Using Daisy](docs/using-daisy.md): memory, timers, the brief, cards, approvals
- [Calendars](docs/calendars.md): yours, hers, and Google
- [Mail](docs/mail.md)
- [Web, flights, parcels, trains and Home Assistant](docs/connections.md)
- [Safety and privacy](docs/safety.md): what she may do, and what the model sees
- [Configuration](docs/configuration.md): all variables, and backups
- [Nix](nix/README.md): home-manager and NixOS modules
- [API](docs/api.md)

## Working on it

Written in Go, with SQLite and a little plain JavaScript. The tools come from
[devenv](https://devenv.sh):

    devenv shell
    go build -o build/tuesdaisy .
    go test ./...
    golangci-lint run
    code-check

`code-check` holds functions to a complexity limit and checks the import rules, see
[AGENTS.md](AGENTS.md).

`devenv up` runs a Daisy to try things on, at <http://127.0.0.1:8484>. She has her own data and key in
`build/test-daisy`, no Tailscale and no accounts, and of the secrets in `secretspec.toml` only those in its scope
`test`. Stop her and run `daisy-reset` to start with a new one. Put settings of your own in `devenv.local.nix`.

## License

[GNU General Public License, version 3](LICENSE).

## Names and logos

Product names and logos belong to their owners. Daisy is not affiliated with, sponsored by or endorsed by any of
them. They are shown only to identify external services and sources. Owners who want a logo removed can open an
issue at https://github.com/cnf/TuesDaisy/issues, and we will remove it.

Logos are not in this repository. `logos.json` lists where each comes from; `go run ./scripts/logos` fetches them
before a build.
