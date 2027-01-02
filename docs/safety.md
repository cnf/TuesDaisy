# Safety and privacy

## What Daisy may do

| Action | When you ask in the chat | After reading the web or mail, or on her own |
|---|---|---|
| Add a plain event to her own or the shared calendar | done | done; after mail, needs your tap |
| Change or cancel events, add ones that repeat or remind | done | needs your tap |
| Save, change or drop a note | done | needs your tap |
| Add, tick off, change or remove something on a [list](using-daisy.md#lists) | done | needs your tap |
| [Share a list](using-daisy.md#lists) with the household | done | needs your tap |
| Add or change a [place](using-daisy.md#places) | done | needs your tap |
| Anything in a calendar of yours | needs your tap, unless you [set otherwise](calendars.md#when-a-change-needs-your-tap) | needs your tap |
| Search the web, open a page | done | done; after mail, not possible |
| Get data from [Alexandria](connections.md#alexandria) | done, up to your limits | after the web, the same; after mail or on her own, not possible |
| Sort mail | needs your tap; adding a label, unless you [set otherwise](mail.md#let-her-sort-it) | the same |
| Save a [draft of a mail](mail.md#let-her-write-drafts) | needs your tap | the same |
| Set a reminder or check | done | after mail, only reminders; a check: one, three in a row at most; the brief: several |
| Put up a card | done | done, naming its source if it came from the web |
| Erase, cancel timers, change settings | done | not possible |

"On her own" means a check or the morning brief. The reason for the last column: text on a
web page or in a mail could try to give her orders, and nobody is watching when she works alone. The
program enforces this, not the model.

Where a tap is needed, only **Approve** counts. The text you approve is written by the
program and is exactly what will be done.

## Who can get in

- Over Tailscale, only the account that added the machine, and [who it lets in](getting-started.md#let-someone-else-in), each to a Daisy of their own.
- Once Tailscale has worked there is no other way in, also when it is down, unless you set
  `TUESDAISY_LISTEN`.
- The addresses in `TUESDAISY_LISTEN` have **no sign-in**. Keep them to `127.0.0.1`. With
  `TUESDAISY_TAILSCALE` set, they refuse what a proxy on this machine passes on from other
  devices.

## What leaves your machine

- **To your model's provider:** the recent conversation, notes, the calendars, timers and
  cards in view, what she looks up in the log, on the web and in your mail, and the latest state of the
  Home Assistant entities you chose. If your model runs at home, none of this leaves it.
- **To Brave:** search queries. She is told to keep private details out of them. Also the tracking number of a parcel that
  neither Ship24 nor Packy follows.
- **To the sites she reads:** a request from your own internet address, unless you use
  Firecrawl.
- **To Firecrawl,** if set up: the addresses of the pages to read.
- **To Firecrawl Alexandria,** if set up: what data to find, and what she fills in for it.
- **To FlightByte:** the numbers, dates and airports of flights to look up.
- **To Ship24 or Packy:** the tracking numbers of parcels to follow. Ship24 also gets the postcode and country they go to, if given.
- **To Transitous:** the stations and times of trains to look up.
- **To Photon,** the map: names of places and towns to find, towns of coming events if you set a home town, and where you
  are to about a kilometre if you tapped **I'm here**; the exact position only with **Keep this spot**.
- **To Apple Maps:** which places you import, by themselves or in a guide.
- **To Music Assistant,** if connected: what to search for and play. It passes searches on to your music services.
- **To Plex,** if connected: your server gets what to search for and play, and plex.tv is asked which players you have.
  If it says that a cover is elsewhere on the internet, Daisy gets it there.
- **To Google, Apple or another calendar server:** the changes to your calendars there.
- **To your phone's push service** (Apple, Google or Mozilla): notifications, encrypted.

Daisy's own keys, passwords and calendar links are not shown to the model.

**Secrets in text** are taken out before anything goes to a model: in your messages, mail, web pages and
whatever else she reads. In their place comes a mark, such as `<github token censored>`. In your own
messages that happens before they are saved, so they are not in the log or backups either.

- **It knows** the usual forms of keys and tokens, private keys, what follows "password:" and the like, and
  the secrets Daisy herself was given.
- **It cannot know** a password in plain words, such as "use bluehorse for the wifi". Don't type those.
- **Messages from before this was added** stay in the log as they were, but are censored when sent.
- **A link with a secret in it** cannot be opened by her.

## What is kept

One folder holds the database with the whole conversation, the backups, the list of what
was forgotten (without its content), the notification keys, the Tailscale login and the accounts you connected on
the page. Only those accounts are [encrypted](configuration.md#the-key-file) by Tuesdaisy, and they are not in her
backups. The number of requests to each service is kept per day for 400
days, without what was asked, and is not in backups.

What you have [forgotten](using-daisy.md#forgetting) is erased from the database, but stays in backups made before. Nothing can be taken out of those.

**Other people** whom the owner lets in have a folder each under `people`, with a database, accounts and keys of their own.
Daisy never shows one person's things to another, but for the lists they share. Those are in a folder `household`. Whoever runs the machine can still read all of it, and
the accounts of everyone open with the same key file.
