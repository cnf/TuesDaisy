# Calendars

| Calendar | For | Who writes |
|---|---|---|
| **own** | Daisy's own planning, not shown on your screen | Daisy, unasked; tentative if she is unsure |
| **shared** | information for you: a concert, a deadline, a delivery | Daisy, also unasked, about things you showed interest in |
| **yours** | your existing calendars | only you; she reads them |
| **writable** | your calendars that you let her write to, such as `google` | you, and Daisy, after your approval unless you set otherwise |

She sees today and the coming week, and can look further.

"Put it in my calendar" means the writable one that fits, and the shared one for information.
Without a writable calendar, it always means the shared one.

## Subscribe to the shared calendar

Add this address as a calendar subscription, with your own in place of the first part:

    https://daisy.YOUR-TAILNET.ts.net/calendar.ics

The device has to fetch it itself, with Tailscale on. Google Calendar, and iCloud
subscriptions, fetch from the company's servers, which cannot reach your tailnet. It is
read-only there; ask Daisy to change something.

## Connect your calendars

Open **☰ Connections** and tap **Add a calendar**. Pick the kind:

- **Apple (iCloud):** see [An Apple calendar](#an-apple-calendar) for the password. Tap **Connect** and choose the
  calendar.
- **Other CalDAV server:** the same, with the address of the server.
- **Link:** the private `.ics` link of a calendar, such as Google's "Secret address in iCal format" or TripIt's. She
  can only read it.
- **Google:** to let her write. See [Write to a Google calendar](#write-to-a-google-calendar) for the key and the ID.

Then say what belongs in it, whether she may change it, and when that needs your tap. To start with she can only
read. What the choices mean is under [Several calendars](#several-calendars).

- **It works at once,** and is only kept if the calendar could be read.
- **Passwords, links and keys** are kept [encrypted](configuration.md#the-key-file) and never shown again.
- **Move here** takes over a calendar that was set up in the old way, described below, and says what you can delete
  after that. A link gets a name in small letters, so `TripIt` becomes `tripit`.
- **Removing one** calls off what waits for your tap there. The events themselves stay where they are.

The settings in the configuration file and variables below still work, and will go away.

## Let her read yours

Set `TUESDAISY_CALENDAR_URL` to the private `.ics` links of your calendars, as many as you
like, separated by commas. A name in front lets her tell them apart:

    TripIt=https://...,Work=https://...

Use no spaces. In Google Calendar the link is called "Secret address in iCal format", in
the settings of the calendar. A link is a password: keep it out of the repository and the
chat. They are read every 10 minutes and held in memory only.

The links can also go in the [configuration file](#calendars-she-only-reads), where you can say
what each is for.

A flight in a TripIt link is shown as a ticket, with the local time at each airport, and
the terminal and gate if TripIt has them. For that, turn on "Display individual plans
within a trip" in TripIt's calendar feed settings. The link does not tell about delays,
seats or booking codes; for delays, see [Flights](connections.md#flights).

## Repeating events and reminders

Events in her own and the shared calendar can **repeat**, daily at most, and have a
**reminder** a number of minutes before the start. Ask to change or drop one date
and the rest stays.

- Reminders are sent without a model and are listed under **Timers**. If Tuesdaisy was
  not running, the latest missed one of each event comes at the next start.
- Your own calendars get no reminders from here; your calendar app does that.
- The feed lists each date of a repeating event, 400 days ahead.

## Write to a Google calendar

Daisy gets a robot user of her own (a "service account") and sees only the calendar you
share with it. **Every change waits for your tap**, see
[Approvals](using-daisy.md#approvals), unless you [set otherwise](#several-calendars).

1. In the [Google Cloud console](https://console.cloud.google.com/), make a project and
   enable the **Google Calendar API**.
2. Under **IAM & Admin**, **Service Accounts**, make an account without any roles, and
   under **Keys** a new JSON key for it.
3. In the settings of the calendar, share it with the account's address, with **Make
   changes to events**. Note the **Calendar ID** there.
4. Enter the ID and the whole text of the key file under **☰ Connections**. In the old way, pass them as
   `TUESDAISY_GOOGLE_CALENDAR` and `TUESDAISY_GOOGLE_KEY`. The key is a password: keep it out of the repo and the chat.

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

## Several calendars

Put them in a [configuration file](configuration.md#configuration-file), each with a name:

    [calendars.personal]
    type = "google"
    id = "abc@group.calendar.google.com"
    key_env = "TUESDAISY_GOOGLE_KEY"
    for = "my own appointments"

    [calendars.family]
    type = "google"
    id = "def@group.calendar.google.com"
    key_env = "TUESDAISY_GOOGLE_KEY"
    for = "things my partner needs to know"
    ask = "never"

- **`for`** tells Daisy, in your words, what belongs in it.
- **`key_env`** names the variable that holds the key, never the key itself. Calendars can
  use the same key if each is shared with that account.
- **`ask`** is `always` if you leave it out. With `never`, a change is made at once in a
  reply to you, and listed under **Approvals**. After reading the web, or in a check, it
  still waits for your tap. If the calendar cannot be reached, it is left there for you to approve.
- **`ask = "smart"`** is in between. Before each change a second model call asks whether you
  asked for exactly that. If so it is made at once, with the same limits as `never`. If not,
  or if it is unsure or fails, it waits for your tap. Answering "yes" to Daisy waits too, as
  the check does not see what she wrote. It can be wrong, so it is no replacement for `always`.
- **What the check sees:** your last few messages, the change, and other events you could have
  meant. It uses `TUESDAISY_CLEANUP_MODEL`. If a router picks models by the opening words, these
  are "You check one calendar change that a personal assistant wants to make."
- Keep `always` for a calendar where others can add events: a title could try to talk her
  into something.
- A calendar set with `TUESDAISY_GOOGLE_CALENDAR` keeps working beside these, as `google`.
- Events cannot move from one calendar to another. If one cannot be read, the rest still work.

## Calendars she only reads

These go in the same file. A link is a secret, so the file names the variable that holds it:

    [calendars.tripit]
    type = "ics"
    url_env = "TUESDAISY_TRIPIT_URL"
    for = "my flights and hotels"

A Google or CalDAV calendar becomes read-only with `access`:

    [calendars.holidays]
    type = "caldav"
    url = "https://caldav.icloud.com"
    user = "me@example.com"
    password_env = "TUESDAISY_ICLOUD_PASSWORD"
    calendar = "Holidays"
    access = "read"

- **`access = "read"`** means Daisy never writes there, not even with your tap. It also lets
  her read a calendar that your account itself can only read. For Google, sharing it with
  **See all event details** is then enough.
- **`for`** is optional here. `ask` has no meaning and is refused.
- Links in `TUESDAISY_CALENDAR_URL` keep working beside these. The same link in both places is
  refused.

## An Apple calendar

Daisy can write to a calendar in iCloud. Connect it on the page. In the old way it goes in the same file as
[the others](#several-calendars), with the type `caldav`:

    [calendars.family]
    type = "caldav"
    url = "https://caldav.icloud.com"
    user = "me@example.com"
    password_env = "TUESDAISY_ICLOUD_PASSWORD"
    calendar = "Family"
    for = "things my partner needs to know"

1. Your Apple Account needs two-factor authentication. On
   [account.apple.com](https://account.apple.com/), under **Sign-In and Security**, make an
   **app-specific password**, and enter it on the page. In the old way, pass it as `TUESDAISY_ICLOUD_PASSWORD`.
2. **`user`** is the address you sign in to Apple with.
3. **`calendar`** is its name in the Calendar app, exactly. If it is not found, the log lists
   the names there are.

- **The password opens more than this calendar:** Apple uses such passwords for mail and
  contacts too. That Daisy keeps to the one calendar is up to the program. Guard it like your
  own password. To take it back, revoke it on the same page. Changing your Apple password
  revokes it too.
- **Events that repeat or have guests** are shown, but only you can change them.
- **If you share the calendar,** the others see her changes, and Apple may notify them. Leave
  `ask` at `always` there.
- If the event changed after she proposed something, nothing is done.
- It is read every 10 minutes, from a month back to 400 days ahead, held in memory only.

Other CalDAV servers may work the same way, with their own `url`. It has to start with
`https://`.
