# API

The page uses this, and other programs can too. On `127.0.0.1` it needs no sign-in. With
Tailscale that address is only there if you set `TUESDAISY_LISTEN`.
The other addresses are in [Getting started](getting-started.md).

| | |
|---|---|
| `GET /api/messages?before=ID` | 50 newest, or 50 before ID; `list` has the results shown with a reply, which `content` has as text |
| `POST /api/messages` `{"content": "..."}` | send, returns the reply. With a `key` of your own it is safe to send again: it is not logged twice |
| `POST /api/messages/ID/retry` | answer the last message if it got no reply; `waiting` in the list of messages has its ID |
| `DELETE /api/messages/ID` | forget for good (also on restores) |
| `PUT /api/messages/ID/reaction` `{"emoji": "👍"}` | puts ❤️ 👍 👎 😂 or 👌 on a reply, `""` takes it off; no model is asked |
| `POST /api/files?name=...` | hold a file for the chat; the body is the file, up to 20 MB; returns its `id` |
| `POST /api/seen` `{"at": "..."}` | the user has seen everything up to that time; `seen` in the list of messages has it for other devices |
| `GET /api/search?q=words` | messages with all words (prefixes match) |
| `POST /api/backup` | back up now |
| `POST /api/cleanup` | tidy now |
| `GET /api/memory` | the Memory view's data |
| `GET /api/notes` | all notes, retired ones included, with reasons |
| `GET /calendar.ics` | the shared calendar |
| `GET /api/events` | own and shared events, old versions included |
| `GET /api/timers` | all timers, and the next reminder of each event |
| `DELETE /api/timers/ID` | cancel a pending one |
| `GET /api/todos` | what is on the lists, and what was done or removed in the last 30 days; `shared` has the shared lists |
| `POST /api/todos` `{"text": "..."}` | put something on a list; `list` is `todo` if left out, `due` is a day |
| `PATCH /api/todos/ID` | change its `text`, `list`, `due` or `status`: `open`, `done` or `removed` |
| `POST /api/lists` `{"name": "..."}` | share a list with the household, or start a shared one |
| `DELETE /api/lists/ID` | take a shared list away, by its name, if nothing is open on it |
| `POST /api/places/guide` `{"link": "https://maps.apple.com/guides?user=..."}` | the name of an Apple Maps guide and its `items`, or one item and `single` for a link to a place; keeps nothing |
| `POST /api/places/import` `{"guide": "...", "item": {...}}` | keep one of those items; `added` is false if it was there already |
| `POST /api/here` `{"lat": 57.48, "lon": -4.23}` | where the user is, kept in memory for 4 hours; answers with their places within 25 km |
| `DELETE /api/here` | forget it |
| `GET /api/here/spots` | what the map has right there; sends the exact position to Photon |
| `POST /api/zone` `{"zone": "Europe/London"}` | the time zone the user is in; `POST /api/messages` takes a `zone` too |
| `GET /api/places` | the places to see, and those seen |
| `GET /api/places/find?q=WORDS` | look a place up on the map; asks Photon |
| `POST /api/places` `{"name": "..."}` | keep a place; can have `kind`, `address`, `area`, `country`, `lat`, `lon`, `tags`, `notes`, `link` and `visited`, a day |
| `PUT /api/places/ID` | replace all of that |
| `DELETE /api/places/ID` | erase it for good |
| `GET /api/cards` | the cards to show now, in order |
| `DELETE /api/cards/ID` | hide a card |
| `GET /api/music` | the speakers with music on, and what it is; none if the music server cannot be reached |
| `GET /api/music/cover/ID` | the picture with what is playing, by its `cover` |
| `POST /api/music` `{"id": "...", "action": "pause"}` | press a button for one of those: `play`, `pause`, `stop`, `next`, `previous`, `volume` with a `volume` of 0 to 100, `hide` until the music there stops, or `show` to undo that |
| `GET /api/choice` | what is in the panel: trains to pick from, a list, comparison or menu, or null |
| `POST /api/choice/pick/ID` | pick an option, by its ID; it becomes a card |
| `POST /api/choice/earlier/ID` | look up earlier options, by the choice's ID |
| `POST /api/choice/later/ID` | look up later ones |
| `DELETE /api/choice/ID` | dismiss it |
| `GET /api/connections` | the connected accounts, without passwords, and whether the file with them is locked |
| `POST /api/connections/folders` | sign in with a `server`, `user` and `password`, and list the folders there |
| `POST /api/connections/mail` | connect a mail account, if signing in works |
| `PUT /api/connections/mail/ID` | change one, by its name; without a `password` it keeps the old one, for the same server and user only |
| `DELETE /api/connections/mail/ID` | disconnect it and forget its password |
| `POST /api/connections/calendars/find` | sign in to a CalDAV server with a `url`, `user` and `secret`, and list the calendars there |
| `POST /api/connections/calendars` | connect a calendar, if it can be read; `secret` is the password, link or key |
| `PUT /api/connections/calendars/ID` | change one, by its name; without a `secret` it keeps the old one, for the same server and user only |
| `DELETE /api/connections/calendars/ID` | disconnect it and forget its secret |
| `POST /api/connections/documents` | connect a folder with a `url`, `user` and `password`, if it can be listed over WebDAV |
| `PUT /api/connections/documents/ID` | change one, by its name; without a `password` it keeps the old one, for the same address and user only |
| `DELETE /api/connections/documents/ID` | disconnect it and forget its password |
| `PUT /api/connections/music` | connect Music Assistant with a `url` and `token`, if its speakers can be listed; without a `token` it keeps the old one, for the same address only |
| `DELETE /api/connections/music` | disconnect it and forget its token |
| `POST /api/connections/plex/signin` | begin a sign-in for the Plex server at `url`; returns the `page` of Plex on which to finish it |
| `PUT /api/connections/plex` | connect Plex with a `url`, if its players can be listed; without a `token` it uses the finished sign-in, or the old token for the same address |
| `DELETE /api/connections/plex` | disconnect it and forget its token |
| `POST /api/connections/reset` | set a file that cannot be opened aside, and start with none |
| `GET /api/me` | whether this is the `owner` |
| `GET /api/people` | who else has a Daisy here, those removed too; this and the next three are for the owner only |
| `POST /api/people` `{"login": "...", "name": "..."}` | let someone in, by their Tailscale login |
| `DELETE /api/people/ID` | shut them out, and keep their data |
| `DELETE /api/people/ID/data` | erase the data of someone who was removed |
| `GET /api/signals` | 50 newest signals, such as asleep and awake |
| `GET /api/proposals` | 100 newest proposals and what became of them |
| `POST /api/proposals/ID/approve` | carry it out |
| `POST /api/proposals/ID/reject` | close it |
| `GET /api/push` | public key for notifications |
| `POST /api/push` | subscribe a browser, with its `PushSubscription` |
| `GET /api/services` | services, whether they work, and requests sent to each |
| `GET /api/fetches` | pages fetched, newest first |
| `GET /api/cleanups` | what each cleanup added, changed and removed |
