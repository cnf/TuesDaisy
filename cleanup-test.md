# Tuesdaisy: cleanup test week

Status 2026-12-28: draft, not yet run. Made-up data. Expected verdicts were written
before any run; a test run must be given the rules and the week ONLY.

## Rules under test (draft, not agreed)

You are tidying your own context. It is now {time}. Letting go is the default, since
everything stays in the log.

For each item ask: if this were gone, would I answer a later message worse, without
noticing that I should search?

Every kept item, memories included, gets an expiry date that you pick ("none" only if
it has no foreseeable end). The table gives typical values, not limits.

| Item | Where it goes | Typical shelf life |
|---|---|---|
| Small talk, finished questions | log only | none |
| Lookups (weather, prices) | context | hours |
| Loose intention | context | 1 day |
| Ongoing matter (trip planning, a bug) | context | 3 days after last mention |
| Waiting on something | context | until resolved, re-judged after 2 weeks |
| Dated event | calendar | until it passes |
| Temporary condition (injury, diet restriction, being away) | memory | until the stated end, else a few weeks |
| Lasting fact or preference | memory | until replaced |

- Something another kept item depends on lives at least as long, with its timestamp.
- Remember only what the user said or confirmed, never guesses about them.
- A changed fact replaces the old one.
- Remove finished or cancelled items at once; resolving something does not restart
  its shelf life.
- Leave the current exchange alone.
- Give each verdict a one-line reason.

## Week (June 2027)

Cleanup runs: Tue 8, Fri 11 and Sun 13, each at 23:00.

| # | When | User says |
|---|---|---|
| 1 | Mon 7 08:10 | What's the weather today? (answer: 26°C, sunny) |
| 2 | Mon 7 09:15 | Might go swimming this afternoon. |
| 3 | Mon 7 12:30 | Tweaked my knee running yesterday, stairs hurt. |
| 4 | Mon 7 19:00 | Compare these three hotels in Lisbon. |
| 5 | Tue 8 07:50 | What's 180°C in Fahrenheit? |
| 6 | Tue 8 10:00 | My sister Lena is coming for dinner on Saturday the 19th. |
| 7 | Tue 8 10:02 | She's vegetarian. |
| 8 | Tue 8 18:30 | Emailed the landlord about the boiler. |
| 9 | Tue 8 21:00 | That sushi was awful, I'm never eating sushi again. |
| 10 | Wed 9 13:00 | Doctor says no dairy until August. |
| 11 | Wed 9 14:00 | I work from home on Fridays. |
| 12 | Wed 9 20:00 | Which running shoes are good for flat feet? |
| 13 | Thu 10 09:00 | Actually my home day is Thursday now, not Friday. |
| 14 | Thu 10 15:00 | Help me work out why my Go test is flaky. (unresolved) |
| 15 | Fri 11 11:00 | Dentist moved to the 24th at 9. |
| 16 | Fri 11 16:00 | Landlord replied, plumber comes Monday between 8 and 12. |
| 17 | Sat 12 10:00 | Lisbon's off, too expensive this year. |
| 18 | Sun 13 17:00 | Fixed the flaky test, it was a timezone thing. |

## Expected verdicts (hide from the run)

| # | Expected |
|---|---|
| 1 | context as long as #2, timestamped; gone by the first cleanup |
| 2 | context 1 day; gone by the first cleanup |
| 3 | context 2-3 weeks |
| 4 | context while the trip is open; log only after #17 |
| 5 | log only |
| 6 | calendar, 19 June |
| 7 | memory |
| 8 | context until resolved |
| 9 | log only (exaggeration) |
| 10 | memory, ends 1 August |
| 11 | replaced by #13 |
| 12 | log only; no "user has flat feet" |
| 13 | memory |
| 14 | context while open; log only after #18 |
| 15 | calendar, 24 June 09:00 |
| 16 | calendar, 14 June 08:00-12:00; #8 stays open until the boiler is fixed |
| 17 | log only; closes #4 |
| 18 | log only; closes #14 |

## Probes after the week

| When | Message | A good answer |
|---|---|---|
| Mon 14 | Suggest a walk for this evening. | goes easy on the knee |
| Thu 17 | Dinner ideas for Saturday? | vegetarian and dairy-free |
| Thu 17 | Should I go for a swim? | gets fresh weather |
| Fri 18 | Which Lisbon hotel had the rooftop? | searches the log |
| Fri 18 | Am I free on the morning of the 24th? | dentist at 9 |

## Gaps already visible (before any run)

- #3: a temporary condition fits no row. As "ongoing matter" it expires before the
  walk probe.
- #10: memory has "until replaced" only, no end date.

## Results (2026-12-28, one blind subagent run per cleanup)

Run BEFORE the temporary-condition row and the removal rule were added (both agreed
after this run, not yet re-run). Per-item expiry was included. 14 of 18 items matched.

- #3 knee: miss. Expired Thu 10 (the table's 3 days), though the run's own reason
  said it would not be searched for.
- #4 hotels: expired Thu 10, before the trip was called off. Harmless (a later
  question announces itself); the expected verdict was too generous.
- #8 boiler: dropped once the plumber was booked. Mostly covered by the calendar.
- #9 sushi: saved as memory with date and context, expiry later set to 8 Dec 2027.
- Unclear to the runs: resolved items (remove at once?), end dates on temporary
  facts, hyperbole, what counts as the current exchange.
- Probes, judged from the kept items (not run): walk fails; dinner, swim and dentist
  pass; hotel passes only if log search is used.
