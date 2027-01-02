# Web, data, flights, parcels, trains and Home Assistant

All are optional.

## Web

- **Searching** uses Brave: set `TUESDAISY_BRAVE_API_KEY`.
- **Reading pages** works without setup. The built-in reader runs no JavaScript, so some
  pages come out empty, and it reads no PDFs. It opens only addresses on the public
  internet, not private ones or your tailnet. In a container it cannot recognise devices at
  home that have a public IPv6 address.
- **Firecrawl** reads more pages. Set `TUESDAISY_FIRECRAWL_URL` and it is used instead. What
  it can reach on your network is then up to Firecrawl.

**Links**, under **☰ Logs**, lists every page she opened, with the message
that led to it.

She opens only addresses that you wrote, search results, and pages she opened before. That
way a web page cannot make her build a link that carries your data out. What else changes
after she reads the web is in [Safety and privacy](safety.md).

## Alexandria

[Alexandria](https://docs.firecrawl.dev/features/alexandria) is a library of data providers at
Firecrawl: company registers, events, shops and reviews, prices, places to stay, research papers and
more. It needs an account and key there, and is separate from reading pages through Firecrawl. In the
[configuration file](configuration.md#configuration-file):

    [alexandria]
    key_env = "TUESDAISY_FIRECRAWL_KEY"
    block = []
    ask_above = 25
    daily_credits = 200
    monthly_credits = 1000

Only `key_env` is required; the rest shows what you get without it.

- **Only for your questions** in the chat, never in a check, in the brief or for following flights. She
  searches the web first, unless you clearly ask for such data.
- **`block`** names providers she may not use, such as `["airbnb-com"]`.
- **`ask_above`:** a request that costs more credits needs your tap, and so does one with a price per
  result. After the tap she answers by herself.
- **`daily_credits` and `monthly_credits`:** past these, each request that costs something needs your
  tap. She counts only what she uses herself, per calendar month. Firecrawl's own month may start on
  another day.
- **Terms:** some providers have terms that you must accept on Firecrawl's site. She cannot do that.
- **What it sees:** the question and what she fills in go to Firecrawl, and may go on to the provider.
  After she has looked at mail it is closed, like the web.

**Results** such as restaurants, shops or events can come as a list in the
[panel](using-daisy.md#what-things-are-called):

- **Tap one** for all that is known: rating, price, address, opening hours, links. On a wide screen that
  is beside the list.
- **The program copies the facts** from the source. Only the choice and the short note are Daisy's. If a
  source has little more than a rating, there is no list.
- **Ask which of a few is best** and you get a **comparison**, side by side, with the best of each row
  marked. The program works that out, and marks nothing if the values cannot be compared.
- **Places to eat** come as a **menu**. Those known to be closed on the day you ask about are at the bottom.
- **Rows with a \*** are filled in by Daisy, from the web or what she knows, so check what matters.
- **Hours** may not count holidays.
- **Map** opens Google Maps, and nothing loads from there before you tap.
- **It stays** while you talk about it. Tap **×** to put it back in the chat. Daisy can do so when you are
  done, and a new list or a new day does too.

**Links**, under **☰ Logs**, lists each request and its credits.

## Flights

With a key from [FlightByte](https://flightbyte.dev) in `TUESDAISY_FLIGHTBYTE_KEY`, Daisy
knows about delays and gates. The free plan is enough and needs no card.

- **Your flights** in a [TripIt link](calendars.md#links) are followed from a
  day ahead, more often as they get closer. The ticket shows the new times, the gate, the
  baggage belt and when that was last checked.
- **You get a message** for a cancellation, a diversion, a delay that changes by 15 minutes
  or more, and a new gate.
- **Any other flight:** ask how it is doing, by number and date. Details come about two
  days ahead.
- **Limits:** the free plan has 120 lookups a month, and a flight takes about 25. Following
  stops at 100, so that some are left for questions.
- **What it sees:** the flight numbers, dates and airports looked up. No model is involved
  in following a flight.

The airport's screens are right when they differ.

## Parcels

Daisy follows parcels of many couriers with a key from one of these, or both. Each has a free plan with 10
parcels a month.

- **[Ship24](https://www.ship24.com/tracking-api)** in `TUESDAISY_SHIP24_KEY`. Take the **Tracking API, per-shipment**
  plan. There is also a free *All-in-One* plan, which gives no key. If you are on that one, unsubscribe first, or the
  dashboard does not show the others.
- **[Packy](https://packyapp.com/tracking-api)** in `TUESDAISY_PACKY_KEY`. Its dashboard is at
  [lk.parceltracking.app](https://lk.parceltracking.app/). It takes no postcode and gives no expected day.

With both, Ship24 goes first. Packy gets a parcel if Ship24's month is used up or it does not take the number. Each
parcel stays with the service that took it.

**[Brave](#web)** is the last one, if its key is set for searching the web. It does not follow parcels: it finds the
courier, and the card gets a button to the courier's page. She sends one message to say so and none after that, so tell
her when it has arrived. It takes two requests per parcel, and a Brave plan with rich results. Every six hours she
sees whether Ship24 or Packy takes the parcel after all.

**How many are used** is under ☰ Services, and you can ask her. Ship24 tells it itself. Packy does not, so that is
Daisy's own count, per calendar month. Packy also charges for a number whose courier it does not recognise, so she
first asks it whether it does, which is free.

- **Ask her:** "follow my keyboard, the number is ...". Or point her at the mail from the shop. What comes out
  of a mail needs [your tap](using-daisy.md#approvals), as the number then goes to one or more of them.
- **Postcode:** some couriers tell nothing without the postcode the parcel goes to, so give that too if nothing
  turns up.
- **You get a message** when it is out for delivery, ready to be picked up or delivered, and when a delivery
  failed or there is a problem. Not for each stop on the way.
- **A card** shows how far it is, the day it is expected if the courier says so, and the courier's last words.
  It goes six hours after delivery. At most three parcels are in view.
- **How often:** once an hour, and every 15 minutes on the day it is out for delivery. The service itself asks the
  couriers, at its own pace.
- **When all plans are used up** she tells you, and tries again every few hours. In a household, all
  share the plans.
- **After 60 days** without delivery she stops. You can also ask her to stop following one.
- **What they see:** the tracking number. Ship24 also gets the postcode and country, if given. Forgetting a parcel does not
  erase it at the service. No model is involved in following.

## Trains

Set `TUESDAISY_TRAINS=transitous` to have Daisy find trains, in many countries. It needs no
key.

- **Ask** for trains between two stations, to leave or arrive at a time. They open in the [panel](using-daisy.md#what-things-are-called)
  above the message box, with platforms, stops and time to change. An orange label means less
  than 5 minutes to change.
- **Pick one** with **Use this one** and it becomes a ticket with your day, until an hour after
  it arrives. It is not a booking. **Earlier** and **Later** look up more. The panel stays until
  you pick, dismiss it with ×, search again, or the last train has left.
- **Daisy's pick** marks the one she would take. The program fills in all times, not the model.
- **Times** are as they were when she looked. Some railways give live times, others only the
  timetable, and the ticket says which. It is not followed, so check before you leave.
- **What it sees:** the stations and times you ask about.
- **Its rules:** [Transitous](https://transitous.org/api/) is run by volunteers, for open source
  and non-commercial use only. They want to be asked before a program sends requests on its
  own, so Daisy searches only when you ask in the chat or tap a button.
- **Its data** comes from [these sources](https://transitous.org/sources/), OpenStreetMap among
  them.

## Home Assistant

Tuesdaisy can read from Home Assistant whether you sleep and whether you are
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
  user can, so make a separate user that is no administrator. That it only reads, and only
  these entities, is up to Tuesdaisy; the token itself is not limited to that. Guard it
  like a password.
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

## Music

Daisy can play music on your speakers through [Music Assistant](https://www.music-assistant.io/), which has your music
services behind it, or from your own [Plex](#plex) server. You can connect both.

For Music Assistant:

1. In Music Assistant make a long-lived access token, under **Settings**, **Profile**, **Security**.
2. Under **☰ Connections** tap **Add Music Assistant**, and enter its address, such as `http://192.168.1.10:8095`, and the token.
   The machine that Daisy runs on has to reach that address. If Music Assistant runs as an app in Home Assistant, its
   port may have to be opened first. Outside your own network the address has to start with `https://`.

Then ask: "what is playing?", "put on some jazz in the kitchen", "play this album next", "a bit softer", "pause".

- **What you ask for in the chat** is done at once. After reading the web or mail, or in a check, it waits for
  [your tap](using-daisy.md#approvals). She is told never to start music on her own idea.
- **She only plays what a search found,** not any address on the web.
- **Now playing:** while music is on or paused there is a slim card for it, with the cover and a button to pause. Tap it
  for the whole cover, and to go back, skip and set the volume; tap the cover again to
  make it small. It shows all speakers that the user of the token may use, whoever started the music there. The buttons go
  straight to the music server, and the card to no model. **Hide** leaves only a line, **Show music**,
  to bring it back. It also comes back with the next music, once that speaker has stopped.
- **Which speaker:** name it, or she takes the one that is playing. A browser or app counts as one while it has Music
  Assistant open as a player.
- **If a speaker is missing:** she does not list those that are disabled or hidden in Music Assistant, or that the user of
  the token may not use there. Those that are offline she lists as such.
- **The token** can do all that its user can in Music Assistant. A user of its own there, with few rights, is safest. To
  take it back, revoke it there.
- **What the model sees:** the names of your speakers, what is playing, and what a search finds.
- **Spotify:** its [developer policy](https://developer.spotify.com/policy) forbids making an AI assistant with its
  platform, and feeding its content to an AI model. Daisy does not use Spotify's platform herself, but titles from it
  reach the model this way. Whether you want that is up to you.

An older Tuesdaisy cannot open your connections while music is among them.

### Plex

Daisy can play the music on your own Plex server on your Plex players, such as Plexamp.

1. Under **☰ Connections** tap **Add Plex**, and enter the address of the server, such as `http://192.168.1.10:32400`.
2. Tap **Sign in with Plex**, open the link, and sign in as the owner of the server. Then come back and tap **Save**.

- **It works as above:** the same questions, the same card and the same approvals.
- **To control a player,** the machine that Daisy runs on has to reach it on your own network. The player has to be open,
  and may have a setting to allow remote control. If she cannot reach it, she still shows what is playing there, without
  the volume.
- **How she finds players:** through your Plex account, by asking on the network that her machine is on (GDM), and from
  the server, which does the same. Plexamp on an iPhone only shows up through the account. A firewall on her machine
  can keep the answers to GDM out; the other two ways still work then.
- **A player that is not in your account** gets no token from her, so it has to be able to play from the server by itself.
- **Next, or at the end of the queue,** only works while that player has music on.
- **She finds** tracks, albums, artists and playlists of music. Films and series are left out.
- **With Music Assistant as well,** each plays what it found itself on its own speakers.
- **The token** is that of your Plex account, and is kept encrypted. Players get one that does not last. To take it back,
  remove Tuesdaisy from the authorized devices in your Plex account.

## Documents

Daisy can find files by name in a folder you connect over WebDAV (Synology, Nextcloud and others). She only reads what is in them where you tick that. The names, sizes and dates of what she finds go to the model.

1. Turn on WebDAV on the server, over HTTPS. On a Synology: the WebDAV Server package, port 5006.
2. Best make a user for Daisy that only reaches the folder; read-only if she should not save there.
3. Under ☰ Connections, "Add a folder": the address of the folder (such as `https://nas.example:5006/documents`),
   the user and the password.

Say per folder what she may do: find only; also save new files; also move, rename and delete; or full access. Deleted
and replaced files go to a folder `Trash` in the connected folder, which Daisy never empties. With full access, changes
are made at once, except after she read mail or the web in that message, and in checks: those wait for your tap.

With saving, she can propose to save a mail attachment or a file you added there ("save that invoice in papers"). Nothing
is written until you approve the full path. She saves only into folders that exist, never overwrites, and forgetting
does not remove a saved file.

She can also put a file from a folder, or one you added, into a mail draft ("attach the lease to that reply"), for a
mail account where she may write drafts. You approve the draft and send it yourself. About 11 MB fits.

She can download a file, such as a PDF, from an address you gave or that a search found ("download that and save it
in papers"), up to 20 MB. Not after reading mail in the same message, and not from a link she only saw inside a mail or
page: paste it yourself.

She can read the text of PDF and plain text files that you added, that she downloaded or that are attached to mail
("what does page 6 say?"). The reading happens on the machine Daisy runs on; the pages she looks at go to the model.
Tables may lose their columns, and scans and drawings are not read.

For images, scans and other files she cannot read herself, you can say "send files you can't read to the model" (off
unless you do). The whole file then goes to the model, with any secrets in it. Not every model takes every kind. For files in a folder, tick "she may read
what is in the files" on that folder (off unless you do).

To share a folder in a household, each person connects it with their own login.

A search looks into at most 200 folders, and says when it did not look into all.

### Files you add in the chat

The + beside the message box takes a file, up to 20 MB, and puts a line naming it in your message. Ask her to save it
in a folder; she cannot read it yet.

Tick "for her own use" on one folder and added or downloaded files are held there, without a tap. Once saved, only
the saved file is left (what was held goes to `Trash` if it was saved to another folder). Without
such a folder they are kept by Daisy for a day, and are not in backups. Forgetting the message does not remove a file.

## LiteParse

The built-in readers do PDF and plain text. A [LiteParse server](https://github.com/run-llama/liteparse-server) that
you run can also read office files, scans and pictures, depending on what is installed with it. Set
`TUESDAISY_LITEPARSE_URL` to its address. Every PDF, office file or picture she reads then goes to it whole, so use a
server you trust. If it fails, the built-in reader is tried.
