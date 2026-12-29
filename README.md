# Tuesdaisy

Daisy for short. A personal assistant with one ongoing conversation. Phase 1: chat, web page, log,
search, backup and restore. Phase 2: memory and cleanup. Phase 3: calendars.
Phase 4: web lookup and a context gauge.
Phase 5: reminders, checks and notifications.

## How it remembers

- The model sees its **notes** (dated sentences: lasting facts and open matters)
  and the messages no cleanup has covered yet. It can search the whole log.
- **Night cleanup:** during your usual night, after an hour of quiet. The night is
  learned from the last 14 days (23:00-07:00 until then). Notes expire at 04:00.
- **Size cleanup:** when the uncovered log passes `TUESDAISY_CONTEXT_CHARS`.
- The system prompt holds the notes as of this morning and stays fixed for the
  day. Today's note changes and the calendar travel with your newest message
  (not stored in the log).
- Every model request carries `X-Session-Id: tuesdaisy-YYYY-MM-DD` (the day ends at
  04:00). Each reply shows the model the API says it came from.
- **Memory** on the page lists what is in view, what left it in the last two
  weeks, and what each cleanup added, changed and dropped, with its reason.
- A backup is made before each cleanup. Changed and dropped notes are kept.
- Say "that's wrong" to correct a note. Say "forget that" to erase for good: a
  note goes with the message it came from and the reply to it.

## Calendars

- **own**: the assistant's. It adds plans there unasked, tentative if unsure.
- **shared**: information for you, such as a concert, a deadline or a delivery. It adds
  what you have shown interest in, also unasked. Without a Google calendar to write to,
  what you ask for in your calendar goes here too. Subscribe to
  `http://HOST:8484/calendar.ics` with a client that fetches on the device
  (Google's servers cannot reach a tailnet address).
- **yours**: read-only, as many as you like, from the private `.ics` links in
  `TUESDAISY_CALENDAR_URL`, separated by commas. Put a name in front to let the
  assistant tell them apart: `TripIt=https://...,Work=https://...` (no spaces)
  (Google: calendar settings, "Secret address in iCal format"). The link is a
  password: keep it out of the repo. Read every 10 minutes, held in memory only.

- **google**: one Google calendar of yours that it can also write to, see below.

The assistant sees today and the coming week, and can look further.

Events in its own and the shared calendar can **repeat**, daily at most, and have a
**reminder** a number of minutes before the start. Ask to change or drop one date
and the rest stays.

- Reminders are sent without a model and are listed under **Timers**. If Tuesdaisy was
  not running, the latest missed one of each event comes at the next start.
- Your own calendars get no reminders from here; your calendar app does that.
- The feed lists each date of a repeating event, 400 days ahead.

### Writing to a Google calendar

Optional. Daisy gets a robot user of her own (a "service account") and sees only the
calendar you share with it. **Every change waits for your tap**, see Approvals.

1. In the [Google Cloud console](https://console.cloud.google.com/), make a project and
   enable the **Google Calendar API**.
2. Under **IAM & Admin**, **Service Accounts**, make an account without any roles, and
   under **Keys** a new JSON key for it.
3. In the settings of the calendar, share it with the account's address, with **Make
   changes to events**. Note the **Calendar ID** there.
4. Pass the ID as `TUESDAISY_GOOGLE_CALENDAR` and the contents of the key file as
   `TUESDAISY_GOOGLE_KEY`. The key is a password: keep it out of the repo and the chat.

- It is read every 10 minutes, from a month back to 400 days ahead, held in memory
  only. If its `.ics` link is also in `TUESDAISY_CALENDAR_URL`, its events show once;
  you can take the link out.
- She can add, change and remove single events. Of a repeating event only the date in
  question changes. She cannot make repeating events or reminders there.
- Events with guests are left to you, and Google is told to notify nobody.
- If you edited the event after she proposed something, nothing is done.
- Titles, places and times reach your model provider, as for the other calendars. The
  key and the calendar ID do not.
- Forgetting something here does not remove events from Google.
- To take it back, stop sharing the calendar with the account.

## Web

- Search goes to Brave (`TUESDAISY_BRAVE_API_KEY`), pages are read through Firecrawl
  (`TUESDAISY_FIRECRAWL_URL`). Either works without the other.
- It opens only addresses you wrote, search results, and pages it fetched before,
  so a web page cannot make it build a link that carries your data out.
- After reading the web, changes to its notes and to events need your tap, see
  Approvals. It can still add plain events to its own and the shared calendar. Erasing, cancelling
  timers and changing settings wait for your next message.
- **Links** lists every page fetched, with the message that led to it.

Replies are shown as Markdown. HTML in them stays text, images become links, and
a link whose text does not name its host gets the host added.

## Approvals

A web page could talk the assistant into something, and nobody watches a check. So a
change to notes or events that comes out of either is proposed first.

- It shows in the chat and under **Approvals** with **Approve** and **Reject**. Only that
  tap counts: saying yes in the chat does nothing.
- What you see is written by the program, not the model, and is exactly what is done.
- If the note or event changed in the meantime, nothing is done. After 24 hours it
  expires.
- **Approvals** keeps the record of what was asked and what became of it. Forgetting a
  message, note or event takes along what was proposed about it.
- What you ask for in the chat yourself is done at once, except in your Google
  calendar: every change there needs the tap.

## Timers

- **Reminder:** sends you a message at a time. **Check:** the assistant runs
  again then, looks things up, and tells you the outcome.
- Every timer shows in the chat where it was set and under **Timers**, where you
  can cancel it. A check may set one follow-up, at most three in a row.
- A check runs unattended, so it has the limits of a turn that read the web: it can
  propose changes to notes and events, and cannot erase or touch other timers.
- A timer missed while Tuesdaisy was not running fires at the next start.

## Cards

Appointments and timers of the next 24 hours, and what Daisy puts up herself, stay in view: in a column beside the
chat on a wide screen, in a strip above it on a phone (tap to open).

- At most five: soonest first, then those without a time, then all-day events.
  Up to three can be Daisy's; appointments and timers need no model.
- **Daisy's cards** hold an answer that stays useful, like the weather, with the time
  it was written and an end she picks (three days at most). They do not refresh.
  Text from the web names its source.
- Ask about an appointment further off and she can put that up too. The card follows
  her own and the shared calendar; an entry of yours that moves loses it.
- A card goes when the event ends or the timer fires. If the end is not known, it
  goes an hour after the start.
- Forgetting a message or event takes the cards made from it.
- × hides a card on every device. The event or timer itself stays, and an event that
  moves shows again.

## Morning brief

Every day at 10:00 Daisy looks at your calendar, open matters and the weather, sets
timers for entries like "every 3 hours", and tells you what matters.

- Say "do my brief at 11:30 from now on" to change the time, or turn it off.
- If you write in the four hours before it, after some sleep, the brief comes with that
  reply instead.
- Write in the six hours before it without having slept, and she asks whether you are
  still up or already up, once a night. "Already up" gets you the brief at once, "still
  up" leaves it for its time. Your answers are kept, to learn your sleep from later.
- If Tuesdaisy was not running, it comes up to six hours late, then not at all.

## Home Assistant

Optional. Tuesdaisy can read from Home Assistant whether you sleep and whether you are
at home. It reads the entities you name, once a minute, and never changes anything.

    TUESDAISY_HOME_ASSISTANT_URL=https://hass.example
    TUESDAISY_HOME_ASSISTANT_SLEEP=alarm_control_panel.home=armed_night
    TUESDAISY_HOME_ASSISTANT_PERSON=person.me

- **Sleep** takes `entity=state`, the state being the one that means asleep. Any other
  state means awake, except those in between (arming, pending, triggered, unavailable).
  Give several with commas, such as an alarm and a phone's sleep sensor.
- **Person** is optional. Only "home" or "away" is kept, not where you are.
- **Token:** make a long-lived access token under your profile, Security, and pass it as
  `TUESDAISY_HOME_ASSISTANT_TOKEN`, not through the chat. A token can do whatever its
  user can, so make a separate user that is no administrator.
- **The brief** comes 15 minutes after you get up, or with the reply if you write first.
  Its set time is then the latest it comes. Getting up counts after three hours of sleep
  and in the six hours before that time, once a day. Back to bed calls it off. Ask Daisy
  to change the minutes.
- **What is kept:** each change, with its time and source, in the database and backups.
  **Memory** on the page lists them; `DELETE /api/messages/ID` erases one, but the
  current state is noted again while it still holds.
- **What the model sees:** the latest state of each entity, so it reaches your model
  provider. The address and token do not.
- **To take it back,** remove the variables and delete the token in Home Assistant.

## Attitude

Daisy starts out optimistic, sometimes a bit sarcastic, with comebacks and some teasing.
Tell her what you would rather have ("less teasing", "drier") and she keeps it, or ask
for the default back. It is her tone only: it does not change facts or what she may do.

Settings, such as this and the time of the brief, are kept in the database and its
backups. **Memory** on the page lists them.

## Tailscale

Optional. Set `TUESDAISY_TAILSCALE=daisy` and Tuesdaisy joins your tailnet as a
machine with that name, at `https://daisy.YOUR-TAILNET.ts.net/`. Nothing else needs
to be installed.

- **Sign-in:** only the Tailscale account that added the machine gets in there.
  Tagged devices belong to nobody and are refused.
- The addresses in `TUESDAISY_LISTEN` keep working, **without sign-in**: keep them to
  `127.0.0.1`. They refuse what `tailscale serve` passes on from other devices.

- Enable MagicDNS and HTTPS certificates for the tailnet first. The machine name
  then appears in public certificate logs.
- The first start logs a link: open it to add the machine, with your own account and
  without tags. Or set `TS_AUTHKEY`.
- Logins expire after a while (180 days by default). Restart for a new link, or
  disable key expiry for this machine in the admin console.
- The login is kept in the `tailscale` folder next to the database, not in backups.
- Sending Tailscale's own logs to the company is turned off.

## Notifications

Browsers only allow them over HTTPS, which the address above has. If you leave
`TUESDAISY_TAILSCALE` off, Tailscale on the machine itself can provide it:

    tailscale serve --bg 8484

(enable HTTPS certificates for your tailnet first). Open the `https://...ts.net`
address it prints on each device, then **Timers** -> **Notify this device**. On an
iPhone, add the page to the home screen first.

If something else already uses that address, mount Tuesdaisy under a path (iPhones
did not accept another HTTPS port):

    tailscale serve --bg --set-path=/daisy 8484

Open it **with the trailing slash** (`https://.../daisy/`): without it the page
shows, but its buttons do nothing.

## Run

    devenv shell
    go build -o build/tuesdaisy .
    TUESDAISY_MODEL_URL=http://127.0.0.1:PORT/v1 TUESDAISY_MODEL=NAME \
    TUESDAISY_LISTEN=127.0.0.1:8484,TAILSCALE_IP:8484 ./build/tuesdaisy

There is no login on these addresses: anyone who can reach one can read and
delete the log. Keep them to localhost, or to a tailnet you trust.

| Variable | Default | |
|---|---|---|
| `TUESDAISY_MODEL_URL` | required | OpenAI-compatible API, ending in `/v1` |
| `TUESDAISY_MODEL` | required | model name; must support tool calls |
| `TUESDAISY_CLEANUP_MODEL` | `TUESDAISY_MODEL` | model that does the cleanup |
| `TUESDAISY_API_KEY` | none | if the API needs one |
| `TUESDAISY_LISTEN` | `127.0.0.1:8484` | comma separated |
| `TUESDAISY_TAILSCALE` | none | machine name on your tailnet; off if not set |
| `TUESDAISY_DATA` | `~/.local/share/tuesdaisy` | database and forget journal |
| `TUESDAISY_BACKUP_DIR` | `$TUESDAISY_DATA/backups` | ideally on another machine |
| `TUESDAISY_CALENDAR_URL` | none | your calendars' `.ics` links as `LINK` or `NAME=LINK`, comma separated |
| `TUESDAISY_GOOGLE_CALENDAR` | none | ID of the Google calendar to write to |
| `TUESDAISY_GOOGLE_KEY` | none | contents of the service account's JSON key |
| `TUESDAISY_BRAVE_API_KEY` | `BRAVE_API_KEY` | enables web search |
| `TUESDAISY_FIRECRAWL_URL` | none | enables reading pages |
| `TUESDAISY_HOME_ASSISTANT_URL` | none | see Home Assistant |
| `TUESDAISY_HOME_ASSISTANT_TOKEN` | none | access token |
| `TUESDAISY_HOME_ASSISTANT_SLEEP` | none | `entity=state` that means asleep, comma separated |
| `TUESDAISY_HOME_ASSISTANT_PERSON` | none | person entity, for home or away |
| `TUESDAISY_PUSH_CONTACT` | a placeholder | your address, for push services |
| `TUESDAISY_CONTEXT_CHARS` | `60000` | uncovered log that triggers a cleanup |

## Backups

Written before each cleanup, when the newest is a day old, and on `tuesdaisy backup`.
Kept: everything from the last two days, then the newest of 7 days, 4 weeks and
12 months.

    tuesdaisy restore FILE          # whole log, only into an empty one
    tuesdaisy restore -id ID FILE   # one message or note

## API

| | |
|---|---|
| `GET /api/messages?before=ID` | 50 newest, or 50 before ID |
| `POST /api/messages` `{"content": "..."}` | send, returns the reply |
| `DELETE /api/messages/ID` | forget for good (also on restores) |
| `GET /api/search?q=words` | messages with all words (prefixes match) |
| `POST /api/backup` | back up now |
| `POST /api/cleanup` | tidy now |
| `GET /api/memory` | the Memory view's data |
| `GET /api/notes` | all notes, retired ones included, with reasons |
| `GET /calendar.ics` | the shared calendar |
| `GET /api/events` | own and shared events, old versions included |
| `GET /api/timers` | all timers, and the next reminder of each event |
| `DELETE /api/timers/ID` | cancel a pending one |
| `GET /api/cards` | the cards to show now, in order |
| `DELETE /api/cards/ID` | hide a card |
| `GET /api/signals` | 50 newest signals, such as asleep and awake |
| `GET /api/proposals` | 100 newest proposals and what became of them |
| `POST /api/proposals/ID/approve` | carry it out |
| `POST /api/proposals/ID/reject` | close it |
| `GET /api/fetches` | pages fetched, newest first |
| `GET /api/cleanups` | what each cleanup added, changed and removed |
