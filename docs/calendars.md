# Calendars

| Calendar | For | Who writes |
|---|---|---|
| **own** | Daisy's own planning, not shown on your screen | Daisy, unasked; tentative if she is unsure |
| **shared** | information for you: a concert, a deadline, a delivery | Daisy, also unasked, about things you showed interest in |
| **yours** | your existing calendars | only you; she reads them |
| **google** | your actual appointments | you, and Daisy after your approval |

She sees today and the coming week, and can look further.

"Put it in my calendar" means Google for an appointment and the shared one for information.
Without a Google calendar to write to, it always means the shared one.

## Subscribe to the shared calendar

Add this address as a calendar subscription, with your own in place of the first part:

    https://daisy.YOUR-TAILNET.ts.net/calendar.ics

The device has to fetch it itself, with Tailscale on. Google Calendar, and iCloud
subscriptions, fetch from the company's servers, which cannot reach your tailnet. It is
read-only there; ask Daisy to change something.

## Let her read yours

Set `TUESDAISY_CALENDAR_URL` to the private `.ics` links of your calendars, as many as you
like, separated by commas. A name in front lets her tell them apart:

    TripIt=https://...,Work=https://...

Use no spaces. In Google Calendar the link is called "Secret address in iCal format", in
the settings of the calendar. A link is a password: keep it out of the repository and the
chat. They are read every 10 minutes and held in memory only.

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
[Approvals](using-daisy.md#approvals).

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
