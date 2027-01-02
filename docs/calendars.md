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
- **Link:** the private `.ics` link of a calendar. She can only read it. See [Links](#links).
- **Google:** to let her write. See [Write to a Google calendar](#write-to-a-google-calendar) for the key and the ID.

Then say what belongs in it, whether she may change it, and when that needs your tap. To start with she can only
read. What the choices mean is under [When a change needs your tap](#when-a-change-needs-your-tap).

- **It works at once,** and is only kept if the calendar could be read.
- **Passwords, links and keys** are kept [encrypted](configuration.md#the-key-file) and never shown again.
- **Removing one** calls off what waits for your tap there. The events themselves stay where they are.
- **Another calendar of the same account,** such as a second one in iCloud: tap **Add another from this account** at
  the first. It needs no password again. If that password changes later, change it at each of them.
- **Several calendars** each have a name and what belongs in them. Events cannot move from one to another. If one
  cannot be read, the rest still work.

They are read every 10 minutes and held in memory only.

## When a change needs your tap

For a calendar that she may change, you choose:

- **Every change waits for your tap.** Keep it at this for a calendar where others can add events: a title could
  try to talk her into something.
- **Not for what you ask in the chat.** A change is made at once in a reply to you, and listed under **☰ Logs**, **Approvals**.
  After reading the web, or in a check, it still waits for your tap. If the calendar cannot be reached, it is left
  there for you to approve.
- **Not if a check finds that you asked for exactly that.** This is in between. Before each change a second model
  call asks whether you did. If so it is made at once, with the same limits. If not, or if it is unsure or fails, it
  waits for your tap. Answering "yes" to Daisy waits too, as the check does not see what she wrote. It can be wrong.

**What the check sees:** your last few messages, the change, and other events you could have meant. It uses
`TUESDAISY_CLEANUP_MODEL`. If a router picks models by the opening words, these are "You check one calendar change
that a personal assistant wants to make."

A calendar that she may **only read** she never writes to, not even with your tap. That also works for one that your
account itself can only read.

## Links

- **Google Calendar** calls it "Secret address in iCal format", in the settings of the calendar.
- **TripIt** has one in its calendar feed settings. A flight in it is shown as a ticket, with the local time at each
  airport, and the terminal and gate if TripIt has them. For that, turn on "Display individual plans within a trip"
  there. The link does not tell about delays, seats or booking codes; for delays, see
  [Flights](connections.md#flights).

A link is a password: whoever has it can read the calendar. Keep it out of the chat.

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
[Approvals](using-daisy.md#approvals), unless you [set otherwise](#when-a-change-needs-your-tap).

1. In the [Google Cloud console](https://console.cloud.google.com/), make a project and
   enable the **Google Calendar API**.
2. Under **IAM & Admin**, **Service Accounts**, make an account without any roles, and
   under **Keys** a new JSON key for it.
3. In the settings of the calendar, share it with the account's address, with **Make
   changes to events**. Note the **Calendar ID** there.
4. Enter the ID and the whole text of the key file under **☰ Connections**. The key is a password: keep it out of
   the chat. Calendars can use the same key if each is shared with that account.

- For a calendar that she only reads, sharing it with **See all event details** is enough.
- She sees it from a month back to 400 days ahead. If its link is connected too, its events show once.
- She can add, change and remove single events. Of a repeating event only the date in
  question changes. She cannot make repeating events or reminders there.
- Events with guests are left to you, and Google is told to notify nobody.
- If you edited the event after she proposed something, nothing is done.
- Titles, places and times reach your model provider, as for the other calendars. The
  key and the calendar ID do not.
- Forgetting something here does not remove events from Google.
- To take it back, stop sharing the calendar with the account.

## An Apple calendar

Daisy can write to a calendar in iCloud.

1. Your Apple Account needs two-factor authentication. On
   [account.apple.com](https://account.apple.com/), under **Sign-In and Security**, make an
   **app-specific password**, and enter it under **☰ Connections**.
2. The email address is that of your **Apple Account**: the one you sign in to your iPhone or account.apple.com with.
   It need not end in `icloud.com`. On an iPhone it is under your name at the top of **Settings**.
3. Tap **Connect** and pick the calendar. If you rename it in the Calendar app, pick it here again.

- **The password opens more than this calendar:** Apple uses such passwords for mail and
  contacts too. That Daisy keeps to the one calendar is up to the program. Guard it like your
  own password. To take it back, revoke it on the same page. Changing your Apple password
  revokes it too.
- **Events that repeat or have guests** are shown, but only you can change them.
- **If you share the calendar,** the others see Daisy's changes, and Apple may notify them. Let
  every change wait for your tap there.
- If the event changed after Daisy proposed something, nothing is done.
- Daisy sees it from a month back to 400 days ahead.

Other CalDAV servers may work the same way, with their own address. It has to start with
`https://`.
