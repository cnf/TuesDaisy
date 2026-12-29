# Web and Home Assistant

Both are optional.

## Web

- **Searching** uses Brave: set `TUESDAISY_BRAVE_API_KEY`.
- **Reading pages** uses Firecrawl: set `TUESDAISY_FIRECRAWL_URL`.

Either works without the other. **Links** lists every page she opened, with the message
that led to it.

She opens only addresses that you wrote, search results, and pages she opened before. That
way a web page cannot make her build a link that carries your data out. What else changes
after she reads the web is in [Safety and privacy](safety.md).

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
