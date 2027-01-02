"use strict";

const $ = (id) => document.getElementById(id);
const scroller = $("scroll"), input = $("input"), sendButton = $("send"), statusLine = $("status");

let messages = [];
let noted = []; // facts the assistant holds
let timers = [];
let proposals = []; // changes that need the user's tap, newest first
let pending = null; // what is on its way: a message as in unsent, or the ID of one to answer again
let waiting = { received: [] }; // how things stand with what was sent, by the server
let dropped = false; // the connection went while she was answering

// Messages that may not have arrived. They stay on this device until they have.
let unsent = [];
try {
  unsent = JSON.parse(localStorage.getItem("unsent")) || [];
} catch {
  // Without storage they last as long as the page.
}

function keepUnsent(list) {
  unsent = list;
  try {
    localStorage.setItem("unsent", JSON.stringify(unsent));
  } catch {
    // As above.
  }
}
let hasMore = false;
let drawn = "";

const pad = (n) => String(n).padStart(2, "0");
const day = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const clock = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

async function api(path, options) {
  const response = await fetch(path, options);
  const body = await response.json().catch(() => null);
  if (!response.ok || !body) {
    throw Object.assign(new Error(body?.error || `HTTP ${response.status}`), { body });
  }
  return body;
}

const label = (time, m) => (m.model ? `${time} · ${m.model}` : time);

// The only HTML put in the page is what the server rendered from a reply;
// everything else goes in through textContent.
function bubble(m, stamp) {
  const li = document.createElement("li");
  li.className = `message ${m.role}`;
  li.dataset.id = m.id;
  const text = document.createElement("div");
  if (m.html) {
    text.className = "text md";
    text.innerHTML = m.html;
  } else {
    text.className = "text";
    text.textContent = m.content;
  }
  const time = document.createElement("span");
  time.className = "time";
  time.textContent = stamp;
  li.append(text, time);
  if (m.role === "assistant" && m.id) li.append(reactions(m));
  return li;
}

const emoji = ["❤️", "👍", "👎", "😂", "👌"];

// reactions is the emoji on a reply. The others show when asked for.
function reactions(m) {
  const row = make("div", "reactions");
  const button = (text, label, act) => {
    const b = make("button", "", text);
    b.type = "button";
    b.setAttribute("aria-label", label);
    b.addEventListener("click", act);
    return b;
  };
  const set = async (choice) => {
    try {
      await api(`api/messages/${encodeURIComponent(m.id)}/reaction`, { method: "PUT", body: JSON.stringify({ emoji: choice }) });
      m.reaction = choice; // older pages are not fetched again
    } catch (err) {
      statusLine.textContent = err.message;
    }
    keepBottom(draw);
  };
  const closed = () => row.replaceChildren(m.reaction
    ? button(m.reaction, `Your reaction ${m.reaction}, change it`, open)
    : button("☺", "React", open));
  const open = () => row.replaceChildren(...emoji.map((e) => {
    const b = button(e, e === m.reaction ? `Remove ${e}` : `React ${e}`, () => set(e === m.reaction ? "" : e));
    b.setAttribute("aria-pressed", e === m.reaction);
    return b;
  }));
  row.classList.toggle("none", !m.reaction);
  closed();
  return row;
}

function linkTo(text, address) {
  const link = make("a", "", text);
  link.href = address;
  link.target = "_blank";
  link.rel = "noreferrer noopener";
  return link;
}

const looked = new Map(); // which result is open in each list, by message

function foundLinks(r) {
  const links = make("div", "links");
  if (r.map) links.append(linkTo("Map", r.map));
  if (r.call) links.append(linkTo(`Call ${r.phone}`, `tel:${r.call}`));
  for (const address of r.links || []) links.append(linkTo(new URL(address).host.replace(/^www\./, ""), address));
  return links;
}

const scoreOf = (r) => r.score && `★ ${r.score}${r.count ? ` (${r.count})` : ""}`;

// foundDetail has all that is known. Only the note is Daisy's.
function foundDetail(r) {
  const facts = [["When", r.when], ["Where", r.place], ["Kind", r.kind], ["Rating", scoreOf(r)], ["Price", r.price],
    ...(r.fields || []).map((f) => [f.own ? `${f.name} *` : f.name, f.value]), ["Address", r.address], ["Phone", !r.call && r.phone]];
  const list = make("dl", "");
  for (const [name, value] of facts) {
    if (value) list.append(make("dt", "", name), make("dd", "", value));
  }
  if (r.week) list.append(make("dt", "", "Open"), make("dd", "week", ...r.week.flatMap((h) => [make("span", "", h.day), make("span", "", h.hours)])));
  const about = make("div", "about-result", make("h3", "", r.title), make("div", "", r.note || ""), list);
  if (r.fields?.some((f) => f.own)) about.append(make("div", "when", ownWords));
  about.append(foundLinks(r));
  return about;
}

const ownWords = "* Filled in by Daisy, not copied from the source.";

// foundTable puts results side by side. The server found the best of each row.
function foundTable({ items, rows }) {
  const cell = (tag, i, ...children) => make(tag, items[i].pick ? "mine" : "", ...children);
  const line = (name, cells) => make("tr", "", make("th", "", name), ...cells);
  const best = () => {
    const mark = make("span", "best", "●");
    mark.title = "Best";
    mark.setAttribute("role", "img");
    mark.setAttribute("aria-label", "Best:");
    return mark;
  };
  const table = make("table", "", line("", items.map((r, i) => cell("th", i, make("b", "", r.title), ...(r.pick ? [make("span", "pick", "Daisy's pick")] : [])))));
  for (const row of rows) {
    table.append(line(row.own ? `${row.name} *` : row.name, row.cells.map((text, i) => {
      const wins = row.best?.includes(i);
      return cell("td", i, ...(wins ? [best(), make("b", "", text)] : [text || "–"]));
    })));
  }
  if (items.some((r) => r.note)) table.append(line("Daisy says", items.map((r, i) => cell("td", i, r.note || ""))));
  if (items.some((r) => r.map || r.call || r.links)) table.append(line("", items.map((r, i) => cell("td", i, foundLinks(r)))));
  const side = make("div", "side", table);
  if (rows.some((r) => r.own)) side.append(make("div", "when", ownWords));
  return side;
}

// foundState says whether it is open, without a break within a time.
function foundState(r, timed) {
  const open = (r.open || "").replace(/\s*([–-])\s*/g, "\u2060$1\u2060");
  if (r.closed || r.shut) return make("span", "state bad", r.closed || open);
  return make("span", "when", open || r.place || (timed ? "Hours not listed" : ""));
}

// foundRow has what results are compared by at the same place in each.
function foundRow(r, lead, timed) {
  const first = make("span", `lead ${lead}`, make("b", "", r[lead] || "–"));
  if (lead === "score" && r.count) first.append(make("span", "when", r.count));
  const name = make("span", "name", make("b", "", r.title));
  if (r.pick) name.append(" ", make("span", "pick", "Daisy's pick"));
  const aside = lead === "price" ? scoreOf(r) : r.price;
  const row = make("button", "option", ...(lead ? [first] : []), make("span", "", name, make("span", "when", r.kind || ""), foundState(r, timed)), make("span", "when", aside || ""));
  row.type = "button";
  return row;
}

// foundParts draws the results of a reply: all of them, and one in full to go
// beside them. On a narrow screen that one unfolds in the list.
function foundParts(m) {
  const { lead = "", items } = m.list, timed = items.some((r) => r.week);
  const rows = make("div", "rows"), detail = make("div", "detail");
  const pick = Math.max(0, items.findIndex((r) => r.pick));
  const show = () => {
    const open = looked.get(m.id) ?? (wide.matches ? pick : -1);
    rows.replaceChildren(...items.map((r, i) => {
      const row = foundRow(r, lead, timed);
      row.setAttribute("aria-pressed", String(i === open));
      row.addEventListener("click", () => {
        looked.set(m.id, i === open && !wide.matches ? -1 : i);
        show();
        rows.children[i].firstChild.focus();
      });
      const item = make("div", i === open ? "choice-item picked" : "choice-item", row);
      if (i === open) item.append(foundDetail(r)); // shown on a narrow screen only
      return item;
    }));
    detail.replaceChildren(foundDetail(items[open] || items[pick]));
  };
  show();
  return [rows, detail];
}

// foundMenu draws places to eat as a menu. Only what is known to be closed on the
// day goes at the bottom.
function foundMenu(m) {
  const { items } = m.list, timed = items.some((r) => r.week);
  const card = make("div", "carte");
  const closed = (r) => Boolean(r.closed || r.shut);
  const dish = (r) => {
    const i = items.indexOf(r), open = looked.get(m.id) === i;
    const name = make("span", "", r.title);
    if (r.pick && closed(r)) name.append(" ", make("span", "pick", "Daisy's pick")); // no heading says so there
    const row = make("button", "dish",
      make("span", "line", name, make("i", ""), make("b", "", r.score ? `★ ${r.score}` : "")),
      make("span", "desc", [r.note, r.kind, r.price].filter(Boolean).join(" · ")), foundState(r, timed));
    row.type = "button";
    row.setAttribute("aria-expanded", String(open));
    row.addEventListener("click", () => {
      looked.set(m.id, open ? -1 : i);
      show();
      card.querySelectorAll(".dish")[order.indexOf(r)].focus();
    });
    return open ? [row, foundDetail(r)] : [row];
  };
  const picks = items.filter((r) => r.pick && !closed(r));
  const parts = [["Daisy recommends", picks], [picks.length ? "Also serving" : "Serving", items.filter((r) => !r.pick && !closed(r))],
    ["Closed that day", items.filter(closed)]].filter(([, there]) => there.length);
  const order = parts.flatMap(([, there]) => there);
  const show = () => card.replaceChildren(...parts.flatMap(([name, there]) => [make("h4", "", name), ...there.flatMap(dish)]));
  show();
  return card;
}

// foundWhole draws the looks that take the whole width, or returns null.
function foundWhole(m) {
  if (m.list.rows) return foundTable(m.list);
  return m.list.look === "menu" ? foundMenu(m) : null;
}

const foundList = (m) => make("li", `found${m.list.lead ? "" : " plain"}${m.list.look === "menu" ? " paper" : ""}`,
  make("div", "head", make("b", "", m.list.title), make("span", "when", m.list.source || "")), foundWhole(m) || make("div", "both", ...foundParts(m)));

function aside(line, name = "noted") {
  const li = document.createElement("li");
  li.className = name;
  li.textContent = line;
  return li;
}

function timerText(t, due) {
  const at = new Date(due);
  const what = t.kind === "check" ? "Check" : "Reminder";
  const state = t.status === "pending" ? "" : ` (${t.status})`;
  return `${t.status === "pending" ? "⏰ " : ""}${what} ${day(at)} ${clock(at)}: ${t.text}${state}`;
}

function proposalState(p) {
  if (p.status === "pending") return `Daisy asks. Open until ${stampOf(p.expires_at)}.`;
  if (p.status === "expired") return "Expired, not done";
  const what = { approved: "Approved, done", rejected: "Rejected", outdated: "Not done: it had changed since", direct: "Done at once" }[p.status];
  return `${what} · ${stampOf(p.decided_at)}`;
}

async function decide(id, verb) {
  try {
    await api(`api/proposals/${encodeURIComponent(id)}/${verb}`, { method: "POST" });
    statusLine.textContent = "";
  } catch (err) {
    statusLine.textContent = err.message;
  }
  await refresh().catch(() => {});
  if (!$("results").hidden) showProposals();
}

// proposalItem shows a change exactly as it would be made.
function proposalItem(p) {
  const li = document.createElement("li");
  li.className = `proposal ${p.status}`;
  // The part before the first colon says what kind of change it is.
  const colon = p.text.indexOf(": ");
  const kind = make("div", "kind", colon < 0 ? "Daisy asks" : p.text.slice(0, colon));
  const text = make("div", "text", colon < 0 ? p.text : p.text.slice(colon + 2));
  const state = document.createElement("div");
  state.className = "address";
  state.textContent = proposalState(p);
  li.append(kind, text, state);
  if (p.status !== "pending") return li;
  const buttons = [["Approve", "approve"], ["Reject", "reject"]].map(([label, verb]) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = verb;
    button.textContent = label;
    button.addEventListener("click", () => {
      for (const b of buttons) b.disabled = true;
      return decide(p.id, verb);
    });
    return button;
  });
  const row = document.createElement("div");
  row.className = "choice";
  row.append(...buttons);
  li.append(row);
  return li;
}

// failedNote goes under a message that did not arrive or got no reply.
function failedNote(text, ...buttons) {
  const row = make("div", "choice", ...buttons.map(([name, act]) => {
    const button = make("button", name === "Retry" ? "approve" : "", name);
    button.type = "button";
    button.disabled = pending !== null;
    button.addEventListener("click", act);
    return button;
  }));
  return make("div", "failed", make("span", "state bad", text), row);
}

function unsentBubble(m) {
  const li = bubble({ role: "user", content: m.content }, "");
  li.append(failedNote("Not sent", ["Retry", () => deliver(m)], ["Edit", () => {
    keepUnsent(unsent.filter((o) => o.key !== m.key));
    input.value = [m.content, input.value].filter(Boolean).join("\n");
    draw();
    input.focus();
  }]));
  return li;
}

// shownAs is what one entry of the chat looks like.
function shownAs(m, at) {
  if (m.proposal) return [proposalItem(m)];
  if (m.timer) return [aside(timerText(m, m.timer), m.status === "pending" ? "noted waiting" : "noted")];
  if (!m.role) return [aside(`Remembered: ${m.text}`)];
  const li = bubble(m, label(clock(at), m));
  if (m.id === waiting.unanswered && pending !== m.id) {
    li.append(failedNote(waiting.started ? "No reply, but Daisy had started on it" : "No reply", ["Retry", () => answerAgain(m.id)]));
  }
  if (!m.list) return [li];
  // While it is kept above the message box, it is not here as well.
  return [li, m.id === choice?.message ? aside(`${m.list.title}: shown below`) : foundList(m)];
}

// Once it is quiet, room grows under the chat and pushes old messages off the
// screen. They are all still there when scrolling up.
const HOUR = 3600000;
const quietFor = HOUR, goneAfter = 4 * HOUR;
const roomGap = 8, fadeOver = 96; // pixels
let room = 0; // pixels
let seen = null; // the newest message the user has seen on any device, and when
let follow = true; // the newest message is in view
let ticked = Date.now(), active = Date.now(); // when drift last ran, and the user last did something

// page is how far this has got: what is up to line is old, and its end is at lift
// of the way from the bottom of the screen to the top. That started from base,
// after everything up to at was seen at since.
let page = null;
try {
  page = JSON.parse(localStorage.getItem("page"));
} catch {
  // It starts over.
}

const atBottom = () => scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 40;

// below is how much there is from the first message after a time.
function below(line) {
  const items = [...$("log").children];
  let i = items.findIndex((li) => li.at > line);
  if (i < 0) return 0;
  if (items[i - 1]?.className === "day") i--;
  return $("log").getBoundingClientRect().bottom - items[i].getBoundingClientRect().top + roomGap;
}

function makeRoom() {
  if (!page || scroller.hidden) return;
  room = Math.max(0, page.lift * scroller.clientHeight - below(page.line));
  $("room").style.height = `${room}px`;
}

function fade() {
  const over = page && room > 0 && atBottom() ? Math.min(fadeOver, (1 - page.lift) * scroller.clientHeight, scroller.scrollTop) : 0;
  scroller.style.setProperty("--fade", `${over}px`);
  scroller.classList.toggle("fading", over > 0);
}

function toBottom() {
  makeRoom();
  scroller.scrollTop = scroller.scrollHeight;
  follow = true;
  fade();
}

// The day starts at 04:00, as it does for her.
function dayStart(now) {
  const d = new Date(now - 4 * HOUR);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate(), 4).getTime();
}

function advance(now) {
  const quiet = now - page.since;
  if (quiet < quietFor) return;
  if (page.line < page.at) {
    // From here on these are old too. Start from where they are now.
    makeRoom();
    page.base = Math.min(1, (room + below(page.at)) / scroller.clientHeight);
    page.line = page.at;
  }
  const part = page.since < dayStart(now) ? 1 : Math.min(1, (quiet - quietFor) / (goneAfter - quietFor));
  page.lift = page.base + (1 - page.base) * part;
}

function sawUpTo(at, since) {
  Object.assign(page, { at, since, base: page.lift });
}

async function tellSeen() {
  if (seen && seen.at >= page.at) return;
  try {
    const body = await api("api/seen", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ at: new Date(page.at).toISOString() }) });
    seen = seenOf(body.seen);
  } catch {
    // The next round tries again.
  }
}

const seenOf = (s) => (s ? { at: Date.parse(s.at), on: Date.parse(s.on) } : null);

// settle takes in what was seen here or on another device, and moves on.
function settle(now, newest) {
  advance(now);
  if (seen && seen.at > page.at) {
    sawUpTo(seen.at, seen.on);
    advance(now);
  }
  // A page that is just open somewhere does not mean that anyone looked.
  if (newest > page.at && now - active < 5 * 60000) sawUpTo(newest, now);
}

// drift moves the old messages up a little. It holds still while the user reads
// back or writes.
function drift() {
  if (document.hidden || scroller.hidden || !scroller.clientHeight || !messages.length) return;
  const now = Date.now(), away = now - ticked > quietFor, writing = input.value.trim() !== "";
  ticked = now;
  const newest = Math.max(...messages.map((m) => Date.parse(m.at)), ...proposals.map((p) => Date.parse(p.created_at)));
  page ??= { at: seen?.at ?? newest, since: seen?.on ?? now, line: 0, base: 0, lift: 0 };
  const stick = atBottom() || (away && !writing);
  if (writing || !stick) Object.assign(page, { base: page.lift, since: now });
  else settle(now, newest);
  try {
    localStorage.setItem("page", JSON.stringify(page));
  } catch {
    // It lasts as long as the page.
  }
  tellSeen();
  if (stick) toBottom();
  else makeRoom();
}

scroller.addEventListener("scroll", () => {
  if (scroller.hidden) return;
  follow = atBottom();
  fade();
});
new ResizeObserver(() => {
  if (follow && !scroller.hidden) toBottom();
}).observe(scroller);
for (const name of ["pointerdown", "pointermove", "keydown", "wheel", "touchstart", "visibilitychange"]) {
  document.addEventListener(name, () => (active = Date.now()), { passive: true });
}

// placed notes when an entry was, for what is old. One that failed never is.
function placed(items, m, at) {
  if (m.role || m.proposal) items[0].at = m.id === waiting.unanswered ? Infinity : at.getTime();
  return items;
}

// welcome shows a line to someone who has never said anything, once that is known.
let loaded = false;
function welcome() {
  $("welcome").hidden = !loaded || messages.length > 0 || unsent.length > 0 || pending !== null;
}

function draw({ stick = false } = {}) {
  welcome();
  const key = JSON.stringify([messages.map((m) => [m.id, m.reaction]), noted.map((n) => n.id), timers.map((t) => t.id + t.status), proposals.map((p) => p.id + p.status), pending, unsent, waiting.unanswered, hasMore, wide.matches, choice?.message]);
  if (key === drawn) return;
  drawn = key;
  const keep = stick || atBottom();
  const items = [];
  let last = "";
  const since = messages.length ? new Date(messages[0].at) : null;
  // Every timer shows where it was set, so none is set unseen. Those of
  // calendar events are listed under Timers.
  const asides = noted.concat(timers.filter((t) => !t.event).map((t) => ({ ...t, timer: t.at, at: t.created_at })), proposals.map((p) => ({ ...p, proposal: true, at: p.created_at })));
  const shown = messages.concat(asides.filter((n) => since && new Date(n.at) >= since));
  shown.sort((a, b) => new Date(a.at) - new Date(b.at));
  for (const m of shown) {
    const at = new Date(m.at);
    if (day(at) !== last) {
      last = day(at);
      const li = document.createElement("li");
      li.className = "day";
      li.textContent = last;
      items.push(li);
    }
    items.push(...placed(shownAs(m, at), m, at));
  }
  for (const m of unsent) {
    const li = m.key === pending?.key ? bubble({ role: "user", content: m.content }, "sending") : unsentBubble(m);
    li.at = Infinity;
    items.push(li);
  }
  $("log").replaceChildren(...items);
  $("older").hidden = !hasMore;
  if (keep) toBottom();
}

// cardTime says when a card's event is, as seen from now.
function cardTime(c, now) {
  if (!c.at) return "";
  const at = new Date(c.at), end = c.end ? new Date(c.end) : null;
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  const on = (d) => (day(d) === day(now) ? "" : day(d) === day(tomorrow) ? "tomorrow " : `${day(d)} `);
  if (c.all_day) {
    const last = new Date(end.getFullYear(), end.getMonth(), end.getDate() - 1);
    const until = day(last) > day(at) && day(last) > day(now) ? `, until ${on(last).trim()}` : "";
    return (at > now ? on(at) : "") + "all day" + until;
  }
  if (at <= now) return end ? `now, until ${on(end)}${clock(end)}` : `since ${clock(at)}`;
  const minutes = Math.ceil((at - now) / 60000);
  if (minutes < 60) return `${clock(at)}, in ${minutes} min`;
  return on(at) + clock(at) + (end ? `-${on(end) === on(at) ? "" : on(end)}${clock(end)}` : "");
}

// keepBottom keeps the newest message in view when the cards change the chat's size.
function keepBottom(change) {
  const keep = atBottom();
  change();
  if (keep) toBottom();
}

const SVG = "http://www.w3.org/2000/svg";
const skies = ["sun", "partly", "cloud", "fog", "rain", "snow", "storm", "night"]; // drawn in index.html

function make(tag, name, ...children) {
  const e = document.createElement(tag);
  e.className = name;
  e.append(...children);
  return e;
}

function skyIcon(sky) {
  const svg = document.createElementNS(SVG, "svg"), use = document.createElementNS(SVG, "use");
  svg.setAttribute("aria-hidden", "true");
  use.setAttribute("href", `#sky-${sky}`);
  svg.append(use);
  return svg;
}

const word = (d, options) => d.toLocaleDateString("en", options);

function drawDate(now) {
  $("weekday").textContent = word(now, { weekday: "long" });
  $("date").textContent = now.getDate();
  $("month").textContent = word(now, { month: "long", year: "numeric" });
}

// slot splits a card's time in the hour it starts and the rest.
function slot(c, now) {
  if (!c.at) return ["", ""];
  // The heading above it names the day, so the time is told as on that day.
  if (c.all_day) return ["", cardTime(c, new Date(Math.max(now, new Date(c.at))))];
  const at = new Date(c.at), end = c.end ? new Date(c.end) : null;
  const minutes = Math.ceil((at - now) / 60000);
  const on = (d) => (day(d) === day(at) ? "" : `${day(d)} `);
  const rest = [
    minutes <= 0 && "now",
    minutes > 0 && minutes < 60 && `in ${minutes} min`,
    end && `until ${on(end)}${clock(end)}`,
  ];
  return [clock(at), rest.filter(Boolean).join(", ")];
}

function hideButton(c) {
  const hide = make("button", "hide", "×");
  hide.type = "button";
  hide.title = "Hide this card";
  hide.setAttribute("aria-label", `Hide card: ${c.title}`);
  hide.addEventListener("click", async () => {
    try {
      await api(`api/cards/${encodeURIComponent(c.id)}`, { method: "DELETE" });
    } catch (err) {
      statusLine.textContent = err.message;
    }
    await refreshCards();
  });
  return hide;
}

// small is the line with details, and the source as a link.
function small(c, parts) {
  const line = make("div", "when", parts.filter(Boolean).join(" · "));
  if (!c.url) return line;
  const link = make("a", "", new URL(c.url).host);
  link.href = c.url;
  link.target = "_blank";
  link.rel = "noreferrer noopener";
  line.append(" · ", link);
  return line;
}

function ticketEnd(e) {
  const stand = [e.terminal && `Terminal ${e.terminal}`, e.gate && `Gate ${e.gate}`, e.belt && `Belt ${e.belt}`].filter(Boolean).join(" · ");
  const time = make("time", "", e.clock);
  if (e.planned && e.planned !== e.clock) time.append(" ", make("s", "", e.planned));
  return make("div", "end", make("b", "", e.airport), make("span", "when", e.city || ""), time, make("span", "when", stand));
}

// ends are both ends of a flight: as planned, and what is known now on top.
function ends(c) {
  const f = c.flight, known = (e) => Object.fromEntries(Object.entries(e || {}).filter(([, v]) => v));
  return [
    { airport: f.from, city: f.from_city, clock: f.depart, terminal: f.from_terminal, gate: f.from_gate, ...known(c.live?.from) },
    { airport: f.to, city: f.to_city, clock: f.arrive, terminal: f.to_terminal, gate: f.to_gate, ...known(c.live?.to) },
  ];
}

const phases = { departed: "Left the gate", en_route: "In the air", landed: "Landed", arrived: "Arrived" };

// flightState says how a flight is doing, and whether that is bad news.
function flightState(live) {
  if (live.cancelled) return ["Cancelled", true];
  if (live.diverted) return ["Diverted", true];
  if (phases[live.phase]) return [phases[live.phase], false];
  if (live.from.delay >= 15) return [`Delayed ${live.from.delay} min`, true];
  return [live.from.delay >= 5 ? `${live.from.delay} min late` : "On time", false];
}

// ticket draws a flight. Both times are local to their airport.
function ticket(c, next) {
  const f = c.flight;
  const plane = make("span", "plane", "✈\uFE0E");
  plane.setAttribute("aria-label", "to");
  plane.setAttribute("role", "img");
  const li = make("li", next ? "ticket next" : "ticket",
    make("div", "stub", make("b", "", f.number), make("span", "", f.airline || ""), hideButton(c)),
    make("div", "route", ticketEnd(c.ends[0]), plane, ticketEnd(c.ends[1])));
  const foot = make("div", "when", [c.rest, c.checked].filter(Boolean).join(" · "));
  if (c.state) foot.prepend(make("span", c.state[1] ? "state bad" : "state", c.state[0]), " ");
  if (foot.textContent) li.append(foot);
  return li;
}

// flying replaces a flight's times, which this device would show in its own zone.
function flying(c, now) {
  if (!c.flight) return {};
  const at = new Date(c.at), minutes = Math.ceil((at - now) / 60000), live = c.live;
  const [from, to] = ends(c);
  const out = { flight: c.flight, ends: [from, to], state: live && flightState(live), checked: live && `checked ${clock(new Date(live.checked))}` };
  if (live?.cancelled) return { ...out, rest: "", time: "cancelled" };
  if (minutes <= 0) {
    const maybe = live ? "" : ", if on time";
    return { ...out, rest: live ? "" : `Under way${maybe}`, time: `lands ${to.clock} local time${maybe}` };
  }
  const soon = minutes < 60 ? `in ${minutes} min` : "";
  const on = day(at) === day(now) ? "" : `${dayName(day(at), now)} `;
  return { ...out, rest: soon && `Leaves ${soon}`, time: [`${on}${from.clock} local time`, soon].filter(Boolean).join(", ") };
}

function trainEnd(name, at, planned, track) {
  const time = make("time", "", at);
  if (planned !== at) time.append(" ", make("s", "", planned));
  return make("div", "end", time, make("b", "", name), make("span", "when", track ? `Track ${track}` : ""));
}

function trainLeg(l, before, several) {
  const out = [];
  if (several) {
    const wait = before ? `${Math.round((new Date(l.leaves) - new Date(before.arrives)) / 60000)} min to change · ` : "";
    out.push(make("div", "leg", wait + [l.train, l.operator].filter(Boolean).join(", ")));
  }
  const arrow = make("span", "plane", "→");
  arrow.setAttribute("aria-label", "to");
  arrow.setAttribute("role", "img");
  out.push(make("div", "route", trainEnd(l.from, l.depart, l.planned_depart, l.track), arrow, trainEnd(l.to, l.arrive, l.planned_arrive, l.to_track)));
  return out;
}

// trainTicket draws a train journey, one row for each train.
function trainTicket(c, next) {
  const legs = c.trip.legs, changes = legs.length - 1;
  const head = changes ? [`${changes} change${changes > 1 ? "s" : ""}`, ""] : [legs[0].train, legs[0].operator || ""];
  const li = make("li", next ? "ticket train next" : "ticket train",
    make("div", "stub", make("b", "", head[0]), make("span", "", head[1]), hideButton(c)),
    ...legs.flatMap((l, i) => trainLeg(l, legs[i - 1], changes > 0)));
  if (c.text) li.append(make("div", "note", c.text));
  li.append(small(c, [c.rest, legs.every((l) => l.live) ? "live times" : "timetable", c.asOf]));
  return li;
}

// riding replaces a journey's times, which this device would show in its own zone.
function riding(c, now) {
  if (!c.trip) return {};
  const first = c.trip.legs[0], last = c.trip.legs[c.trip.legs.length - 1];
  const at = new Date(c.at), minutes = Math.ceil((at - now) / 60000);
  const out = { trip: c.trip, title: `${first.from} → ${last.to}` };
  if (minutes <= 0) return { ...out, rest: "Under way, if on time", time: `arrives ${last.arrive} local time, if on time` };
  const soon = minutes < 60 ? `in ${minutes} min` : "";
  const on = day(at) === day(now) ? "" : `${dayName(day(at), now)} `;
  return { ...out, rest: soon && `Leaves ${soon}`, time: [`${on}${first.depart} local time`, soon].filter(Boolean).join(", ") };
}

// themedCard draws timers, lists, mail and parcels as what they are.
function themedCard(c) {
  const draw = { todo: listSheet, mail: envelope, parcel: carton, remind: ring, check: ring }[c.kind];
  return draw && draw(c);
}

function listSheet(c) {
  const rows = c.items.map((item) => {
    const box = make("input", "");
    box.type = "checkbox";
    box.checked = Boolean(item.done);
    box.addEventListener("change", async () => {
      try {
        await sendTodo(item.id, { status: box.checked ? "done" : "open" });
      } catch (err) {
        statusLine.textContent = err.message;
      }
      await refreshCards();
    });
    return make("label", "tick", box, make("span", "", item.text));
  });
  if (c.more) rows.push(make("span", "rest", `and ${c.more} more`));
  const head = make("div", "head", make("b", "", c.name), make("span", "count", `${c.items.filter((item) => !item.done).length + c.more} open`), hideButton(c));
  return make("li", "themed sheet", head, make("div", "lines", ...rows));
}

const timerKinds = { remind: "Reminder", check: "Daisy checks" };

function ring(c) {
  if (!c.left) return null;
  const dial = make("div", "dial", make("span", "", c.left));
  dial.style.setProperty("--left", `${c.share}%`);
  const what = make("div", "body", make("small", "", timerKinds[c.kind]), make("div", "title", c.name), make("time", "", c.due));
  return make("li", "themed ring", dial, what, hideButton(c));
}

function envelope(c) {
  const stamp = make("span", "stamp", titled("mail", "", mailLogo(c.server || "")));
  const open = make("button", "letter", make("span", "from", c.text), make("span", "subject", c.name), make("span", "go", "Open in the chat \u2192"));
  open.type = "button";
  open.addEventListener("click", () => showMessage(c.source));
  return make("li", "themed envelope", make("div", "flap", make("small", "", "Pressing mail")), stamp, open, hideButton(c));
}

// courierLink is for a parcel that is not followed: there is no progress to show.
function courierLink(p) {
  const link = make("a", "track", `Track at ${p.courier || "the courier"}`);
  link.href = p.link;
  link.target = "_blank";
  link.rel = "noreferrer noopener";
  return link;
}

// carton is a parcel: a cardboard box with tape and a label. The marks are how far it is.
function carton(c) {
  const p = c.parcel, marks = make("div", "route-marks");
  marks.setAttribute("aria-hidden", "true");
  for (let i = 1; i <= 4; i++) marks.append(make("i", i <= p.step ? "done" : ""));
  const label = make("div", "label", make("div", "title", c.name), make("div", p.bad ? "state bad" : "state", c.text), /^https?:\/\//i.test(p.link || "") ? courierLink(p) : marks);
  if (p.last) label.append(make("div", "when", p.last, p.last_time ? " · " : "", make("span", "moment", p.last_time || "")));
  label.append(make("div", "number", [p.courier, p.number].filter(Boolean).join(" · ")));
  return make("li", "themed carton", make("div", "tape", make("small", "", "Parcel")), label, hideButton(c));
}

// ringing is what a timer's ring shows: the share of the wait still to go.
function ringing(c, now) {
  const at = new Date(c.at), since = new Date(c.since || now), minutes = Math.max(0, Math.ceil((at - now) / 60000));
  const share = at > since ? Math.round((100 * Math.max(0, at - now)) / (at - since)) : 0;
  const due = `${day(at) === day(now) ? "at" : "tomorrow"} ${clock(at)}`;
  return { share, due, left: minutes < 60 ? `${minutes}m` : `${Math.round(minutes / 60)}h` };
}

function cardItem(c, next) {
  const own = themedCard(c);
  if (own) return own;
  if (c.trip) return trainTicket(c, next);
  if (c.flight) return ticket(c, next);
  const body = make("div", "body", make("div", "title", c.title));
  if (c.text) body.append(make("div", "title", c.text));
  body.append(small(c, [c.rest, c.location, c.asOf]));
  return make("li", next ? "card next" : "card", make("time", "", c.hour), body, hideButton(c));
}

// dayName heads the cards of a later day.
function dayName(on, now) {
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  return on === day(tomorrow) ? "Tomorrow" : word(new Date(`${on}T00:00`), { weekday: "long", day: "numeric", month: "long" });
}

// deckItems lists the cards by day, today's first, with a line for now.
function deckItems(items, now) {
  const today = day(now), next = items.find((c) => c.ahead);
  const out = [];
  for (const on of [...new Set([today, ...items.map((c) => c.on).sort()])]) {
    if (on !== today) out.push(make("li", "later", dayName(on, now)));
    out.push(...items.filter((c) => c.on === on).map((c) => cardItem(c, c === next)));
  }
  out.splice(items.filter((c) => c.passed).length, 0, nowLine);
  if (!items.length) out.push(make("li", "empty", "Nothing coming up"));
  return out;
}

// freshness fades the weather from two hours old; the server drops it at six.
function freshness(asOf, now) {
  const hours = (now - asOf) / 3600000;
  return Math.round(Math.min(1, Math.max(0.4, 1 - (hours - 2) * 0.15)) * 20) / 20;
}

let weatherCard = null;
const weatherFull = () => localStorage.getItem("weather") === "full"; // this device's own choice

function foldSky() {
  localStorage.setItem("weather", weatherFull() ? "small" : "full");
  drawSky(weatherCard);
}

// drawSky shows the weather as one line, or in full. A tap goes from one to the other.
function drawSky(c) {
  weatherCard = c;
  $("sky").hidden = !c;
  if (!c) return;
  const w = c.weather;
  const full = weatherFull();
  $("sky").className = `w-${w.sky}${full ? "" : " folded"}`;
  $("sky").style.opacity = c.fresh;
  const range = make("small", "", `↑${w.high}° ↓${w.low}°`), words = make("span", "words", c.text || c.title);
  const face = button("", foldSky, "face");
  face.title = full ? "Make it small" : "Show more";
  face.setAttribute("aria-expanded", String(full));
  if (full) face.replaceChildren(skyIcon(w.sky), make("span", "", make("span", "degrees", `${w.temp}° `, range), words));
  else face.replaceChildren(skyIcon(w.sky), make("b", "", `${w.temp}°`), words, range);
  $("sky").replaceChildren(face, ...(full ? [small(c, [c.asOf]), hideButton(c)] : []));
}

function drawStrip(first, weather, more, now) {
  const leaf = make("span", "mini", make("i", "", word(now, { weekday: "short" })), String(now.getDate()));
  const next = first
    ? make("span", "coming", make("b", "", first.title), make("span", "when", [first.time || first.text, more && `${more} more`].filter(Boolean).join(" · ")))
    : make("span", "coming", make("span", "when", "Nothing coming up"));
  $("strip").replaceChildren(leaf, next, musicChip);
  if (!weather) return;
  const chip = make("span", "chip", skyIcon(weather.weather.sky), `${weather.weather.temp}°`);
  chip.style.opacity = weather.fresh;
  $("strip").append(chip);
}

const nowLine = make("li", "now", make("span", ""));
const musicChip = make("span", "chip", "\u266a"); // on a phone, where the card is folded away
musicChip.hidden = true;
let dealt = "";

// written says when a card's text was written, and how fresh that is.
function written(c, now) {
  if (!c.as_of) return { asOf: "", fresh: 1 };
  const as = new Date(c.as_of);
  return { asOf: `as of ${day(as) === day(now) ? "" : `${day(as)} `}${clock(as)}`, fresh: freshness(as, now) };
}

// themed is what the themed cards show besides the rest.
function themed(c, now) {
  const { kind, title, items = [], more = 0, source = "", server = "", parcel = null } = c;
  return { kind, name: title, items, more, source, server, parcel, ...(c.since ? ringing(c, now) : {}) };
}

function cardView(c, now) {
  const [hour, rest] = slot(c, now);
  const at = c.at ? new Date(c.at) : null, timed = Boolean(at) && !c.all_day;
  return {
    id: c.id,
    title: ({ check: "⏰ Check: ", remind: "⏰ " }[c.kind] || "") + c.title + (c.tentative ? " (tentative)" : ""),
    time: cardTime(c, now), hour, rest,
    ...themed(c, now),
    ...flying(c, now),
    ...riding(c, now),
    on: day(at > now ? at : now),
    ...written(c, now),
    ahead: timed && at > now,
    passed: timed && at <= now,
    location: c.location || "",
    text: c.text || "",
    url: /^https?:\/\//i.test(c.url || "") ? c.url : "",
    weather: skies.includes(c.weather?.sky) ? c.weather : null,
  };
}

function drawCards(cards) {
  const now = new Date();
  nowLine.children[0].textContent = clock(now);
  const all = cards.map((c) => cardView(c, now));
  const key = JSON.stringify([day(now), all]);
  if (key === dealt) return; // keeps the focus and scroll position
  dealt = key;
  // One sky is enough; a second weather card stays in the list.
  const weather = all.find((c) => c.weather);
  const items = all.filter((c) => c !== weather);
  $("deck").replaceChildren(...deckItems(items, now));
  drawSky(weather);
  drawStrip(items[0], weather, items.length - 1, now);
}

// pressMusic sends a tap to the speaker, and then looks what came of it.
async function pressMusic(p, action, volume) {
  try {
    await sendJSON("api/music", "POST", { id: p.id, action, volume });
    statusLine.textContent = "";
    if (action !== "hide" && action !== "show") await new Promise((done) => setTimeout(done, 700)); // the speaker takes a moment
  } catch (err) {
    statusLine.textContent = err.message;
    musicDrawn = ""; // what was tapped did not happen
  }
  await refreshMusic();
}

function musicSign(id) {
  const svg = document.createElementNS(SVG, "svg"), use = document.createElementNS(SVG, "use");
  svg.setAttribute("aria-hidden", "true");
  use.setAttribute("href", `#music-${id}`);
  svg.append(use);
  return svg;
}

function musicButton(sign, label, act, name = "") {
  const b = button("", act, name);
  b.replaceChildren(sign);
  b.title = label;
  b.setAttribute("aria-label", label);
  return b;
}

function playButton(p) {
  const act = p.state === "paused" ? "play" : "pause";
  return musicButton(musicSign(act), act === "play" ? "Play" : "Pause", () => pressMusic(p, act), "main");
}

// coverOf is the picture, or a plain tile if there is none.
function coverOf(p, name) {
  const tile = () => {
    const plain = make("span", `${name} tile`, "\u266a");
    plain.setAttribute("aria-hidden", "true");
    return plain;
  };
  if (!p.cover) return tile();
  const img = make("img", name);
  img.alt = "";
  img.addEventListener("error", () => img.replaceWith(tile()));
  img.src = `api/music/cover/${p.cover}`;
  return img;
}

const musicText = (p) => make("span", "text", make("span", "song", p.title || "No title"), make("span", "by", p.artist),
  make("span", "room", p.state === "paused" ? `${p.name} \u00b7 paused` : p.name));

let playing = [], musicDrawn = "[]";
let unfolded = ""; // the speaker whose card is open
let sliding = false; // a finger is on the volume

// unfold opens the card of a speaker, or with "" none.
function unfold(id) {
  unfolded = id;
  drawMusic();
  [...$("playing").children].find((li) => li.className === "record full")?.scrollIntoView?.({ block: "nearest" });
}

function slimCard(p) {
  const open = button("", () => unfold(p.id), "unfold");
  open.replaceChildren(coverOf(p, "thumb"), musicText(p));
  open.title = "Show the cover and controls";
  return make("li", "record slim", coverOf(p, "wash"), open, playButton(p));
}

function volumeRow(p) {
  const slider = make("input", "");
  Object.assign(slider, { type: "range", min: 0, max: 100, value: p.volume });
  slider.setAttribute("aria-label", `Volume of ${p.name}`);
  slider.addEventListener("pointerdown", () => { sliding = true; });
  for (const end of ["pointerup", "pointercancel", "blur"]) slider.addEventListener(end, () => { sliding = false; });
  slider.addEventListener("change", () => pressMusic(p, "volume", Number(slider.value)));
  return make("div", "vol", musicSign("low"), slider, musicSign("high"));
}

function fullCard(p) {
  const keys = make("div", "keys", musicButton(musicSign("prev"), "Previous", () => pressMusic(p, "previous")), playButton(p),
    musicButton(musicSign("next"), "Next", () => pressMusic(p, "next")));
  const over = make("div", "over", musicText(p), keys);
  if (p.volume >= 0) over.append(volumeRow(p));
  const away = button("Hide", () => pressMusic(p, "hide"), "away");
  away.title = "Hide this card. A line to show it again stays.";
  const back = (sign, name) => musicButton(sign, "Make it small again", () => unfold(""), name);
  return make("li", "record full", back(coverOf(p, "cover"), "shut"), over, away, back(musicSign("fold"), "fold"));
}

// showAgain is what is left of cards that were hidden.
function showAgain(hidden) {
  return button(`\u266a Show music: ${hidden.map((p) => p.name).join(", ")}`, async () => {
    for (const p of hidden) await pressMusic(p, "show");
  }, "unhide");
}

function drawMusic() {
  const hidden = playing.filter((p) => p.hidden), rows = playing.filter((p) => !p.hidden).map((p) => (p.id === unfolded ? fullCard(p) : slimCard(p)));
  musicChip.hidden = !rows.length;
  if (hidden.length) rows.push(make("li", "hidden-music", showAgain(hidden)));
  keepBottom(() => $("playing").replaceChildren(...rows));
}

// refreshMusic shows what is on. Other cards do not wait for it.
async function refreshMusic() {
  try {
    const got = await api("api/music");
    const key = JSON.stringify(got.playing || []);
    if (key === musicDrawn || sliding) return; // keeps the focus, and the slider under the finger
    musicDrawn = key;
    playing = got.playing || [];
    drawMusic();
  } catch {
    // As with the cards.
  }
}

async function refreshCards() {
  drawDate(new Date());
  try {
    const { cards } = await api("api/cards");
    keepBottom(() => drawCards(cards));
  } catch {
    // The chat reports connection trouble; the next poll tries again.
  }
}

// --- What there is to pick from. It stays until something is picked or it is dismissed.

let choice = null, selected = "", offered = "";
let tapped = false; // the user has looked at one themselves
const wide = matchMedia("(min-width: 60rem)");
const tight = 5; // minutes to change trains
const minutesBetween = (from, to) => Math.round((new Date(to) - new Date(from)) / 60000);
const outer = (o) => [o.legs[0], o.legs[o.legs.length - 1]];

function lasting(minutes) {
  const hours = Math.floor(minutes / 60);
  return hours ? `${hours} h ${pad(minutes % 60)}` : `${minutes} min`;
}

function clockOf(at, planned) {
  const time = make("time", "", at);
  if (planned && planned !== at) time.append(" ", make("s", "", planned));
  return time;
}

const tripMinutes = (o) => minutesBetween(outer(o)[0].leaves, outer(o)[1].arrives);

// rideLine draws the ride as a line, as long as it takes beside the others.
function rideLine(legs) {
  const line = make("span", "ride"), room = make("span", "room", line);
  room.setAttribute("aria-hidden", "true");
  const longest = Math.max(...choice.options.map(tripMinutes));
  line.style.width = `${Math.round((100 * tripMinutes({ legs })) / longest)}%`;
  legs.forEach((l, i) => {
    if (i) {
      const wait = make("i", "wait");
      wait.style.flexGrow = Math.max(1, minutesBetween(legs[i - 1].arrives, l.leaves));
      line.append(wait);
    }
    const part = make("i", "");
    part.style.flexGrow = Math.max(1, minutesBetween(l.leaves, l.arrives));
    line.append(part);
  });
  return room;
}

function waits(legs) {
  return legs.slice(1).map((l, i) => minutesBetween(legs[i].arrives, l.leaves));
}

function optionRow(o) {
  const [first, last] = outer(o), changes = o.legs.length - 1;
  const row = make("button", "option",
    make("span", "times", clockOf(first.depart, first.planned_depart), rideLine(o.legs), clockOf(last.arrive, last.planned_arrive)),
    make("span", "when", [first.track && `Track ${first.track}`, changes ? "" : first.train].filter(Boolean).join(" · ")),
    make("span", "when", `${lasting(tripMinutes(o))}, ${changes ? `${changes} change${changes > 1 ? "s" : ""}` : "direct"}`));
  const marks = [];
  if (o.id === choice.suggested) marks.push(make("span", "pick", "Daisy's pick"));
  if (waits(o.legs).some((m) => m < tight)) marks.push(make("span", "state bad", "Tight change"));
  if (marks.length) row.append(make("span", "marks", ...marks));
  row.type = "button";
  row.dataset.id = o.id;
  row.setAttribute("aria-pressed", String(o.id === selected));
  row.addEventListener("click", () => {
    tapped = true;
    // Where the detail unfolds in the list, a second tap folds it.
    selected = selected === o.id && !wide.matches ? "" : o.id;
    drawChoice();
    document.querySelector(`#options [data-id="${o.id}"]`)?.focus();
    if (!wide.matches) document.querySelector(".picked")?.scrollIntoView({ block: "start" });
  });
  return row;
}

function stopRow(name, at, planned, track, kind) {
  return make("div", `stop ${kind}`, clockOf(at, planned), make("i", "dot"), make("b", "", name), make("span", "when", track ? `Track ${track}` : ""));
}

function legDetail(l, before) {
  const out = [];
  if (before) {
    const minutes = minutesBetween(before.arrives, l.leaves);
    out.push(make("div", "change", make("span", minutes < tight ? "state bad" : "when", `${minutes} min to change`)));
  }
  const about = make("div", "about", make("span", "", [l.train, l.operator].filter(Boolean).join(", ") + (l.toward ? ` to ${l.toward}` : "")));
  if (l.stops?.length) {
    const more = make("details", "", make("summary", "", `${l.stops.length} stop${l.stops.length > 1 ? "s" : ""} on the way`));
    more.append(...l.stops.map((s) => make("div", "", make("time", "", s.at), ` ${s.name}`)));
    about.append(more);
  }
  out.push(make("div", "train-leg", stopRow(l.from, l.depart, l.planned_depart, l.track, "board"), about, stopRow(l.to, l.arrive, l.planned_arrive, l.to_track, "leave")));
  return out;
}

async function choose(button, method, path, done) {
  button.disabled = true;
  try {
    await api(`api/choice/${path}`, { method });
    statusLine.textContent = done;
  } catch (err) {
    statusLine.textContent = err.message;
  }
  button.disabled = false;
  await Promise.all([refreshChoice(), refreshCards()]);
}

function detailOf(o) {
  const use = make("button", "use", "Use this one");
  use.type = "button";
  use.addEventListener("click", () => choose(use, "POST", `pick/${encodeURIComponent(o.id)}`, "Put with your day. It is not a booking."));
  const live = o.legs.every((l) => l.live) ? "Live times" : o.legs.some((l) => l.live) ? "Partly live times" : "Timetable only";
  return make("div", "trip", ...o.legs.flatMap((l, i) => legDetail(l, o.legs[i - 1])), make("div", "foot", make("span", "when", live), use));
}

function moreButton(side, there) {
  const more = make("button", "more", side === "later" ? "Later" : "Earlier");
  more.type = "button";
  more.hidden = !there;
  more.addEventListener("click", () => choose(more, "POST", `${side}/${encodeURIComponent(choice.id)}`, ""));
  return more;
}

function optionList(now) {
  const out = [];
  let on = "";
  for (const o of choice.options) {
    if (o.legs[0].date !== on) {
      on = o.legs[0].date;
      out.push(make("div", "on", on === day(now) ? "Today" : dayName(on, now)));
    }
    const li = make("div", o.id === selected ? "choice-item picked" : "choice-item", optionRow(o));
    if (o.id === selected) li.append(detailOf(o)); // shown on a narrow screen only
    out.push(li);
  }
  return out;
}

// drawListed keeps the results of a reply in view while they are talked about.
function drawListed() {
  const m = { id: choice.message, list: choice.list }, whole = foundWhole(m);
  $("choice").classList.toggle("whole", Boolean(whole));
  $("choice").classList.toggle("paper", choice.list.look === "menu");
  const [rows, detail] = whole ? [whole, ""] : foundParts(m);
  $("choosing").textContent = choice.title;
  $("source").replaceChildren(make("span", "when", [`as of ${stampOf(choice.as_of)}`, choice.list.source].filter(Boolean).join(" · ")));
  $("options").replaceChildren(rows);
  $("options").scrollTop = 0;
  $("detail").replaceChildren(detail);
}

function drawChoice() {
  $("choice").hidden = !choice;
  if (!choice) return $("picker").querySelectorAll("#options, #detail").forEach((e) => e.replaceChildren());
  const listed = choice.kind === "results";
  $("choice").classList.toggle("found", listed);
  $("choice").classList.toggle("plain", listed && !choice.list.lead);
  if (!listed) $("choice").classList.remove("whole", "paper");
  $("dismiss").title = listed ? "Close the panel; this goes back in the chat" : "Close the panel";
  if (listed) return drawListed();
  const now = new Date(), top = $("options").scrollTop;
  if (!tapped || !choice.options.some((o) => o.id === selected)) selected = wide.matches ? choice.suggested || choice.options[0].id : "";
  $("choosing").textContent = choice.title;
  const link = make("a", "when", new URL(choice.url).host);
  link.href = choice.url;
  link.target = "_blank";
  link.rel = "noreferrer noopener";
  $("source").replaceChildren(make("span", "when", `as of ${stampOf(choice.as_of)} · `), link);
  $("options").replaceChildren(moreButton("earlier", choice.earlier), ...optionList(now), moreButton("later", choice.later));
  $("options").scrollTop = top;
  const o = choice.options.find((one) => one.id === selected);
  $("detail").replaceChildren(...(o ? [detailOf(o)] : []));
}

async function refreshChoice() {
  try {
    const { choice: now } = await api("api/choice");
    const key = JSON.stringify(now);
    if (key === offered) return; // keeps the focus, the scroll position and what is unfolded
    offered = key;
    if (now?.id !== choice?.id) tapped = false;
    choice = now;
    keepBottom(drawChoice);
    if (messages.length) keepBottom(draw);
  } catch {
    // The chat reports connection trouble; the next poll tries again.
  }
}

$("dismiss").addEventListener("click", () => choose($("dismiss"), "DELETE", encodeURIComponent(choice.id), ""));
wide.addEventListener("change", drawChoice);
wide.addEventListener("change", () => draw());

$("strip").addEventListener("click", () => {
  const open = $("strip").getAttribute("aria-expanded") === "true";
  keepBottom(() => $("strip").setAttribute("aria-expanded", String(!open)));
});

// refresh picks up what other devices said, and what was forgotten.
async function refresh(options) {
  refreshCards();
  refreshMusic();
  refreshChoice();
  const body = await api("api/messages");
  const latest = body.messages;
  // Keep older pages only if they still join up with the newest one.
  const join = latest.length ? messages.findIndex((m) => m.id === latest[0].id) : -1;
  const older = join > 0 ? messages.slice(0, join) : [];
  if (!older.length) hasMore = body.more;
  messages = older.concat(latest);
  loaded = true;
  noted = body.noted;
  timers = body.timers;
  proposals = body.proposals;
  waiting = body.waiting;
  seen = seenOf(body.seen);
  const missing = unsent.filter((m) => !waiting.received.includes(m.key));
  if (missing.length < unsent.length) keepUnsent(missing);
  if (dropped && !waiting.answering) {
    dropped = false;
    statusLine.textContent = "";
  }
  const open = proposals.filter((p) => p.status === "pending").length;
  const badge = () => (open ? [make("span", "badge", String(open))] : []);
  $("logs").replaceChildren("Logs", ...badge());
  $("menu").replaceChildren("☰", ...badge()); // what waits for a tap shows with the menu closed
  $("menu").setAttribute("aria-label", open ? `Menu, approvals waiting: ${open}` : "Menu");
  const ahead = timers.filter((t) => t.status === "pending").length;
  $("timers").textContent = ahead ? `Timers (${ahead})` : "Timers";
  // She loses her petals as she fills up, and has them back after tidying.
  const left = 10 - Math.round(body.fill * 10);
  [...$("petals").children].forEach((petal, i) => petal.toggleAttribute("hidden", i >= left));
  $("full").textContent = `${Math.round(body.fill * 100)}% full; tidied up when full`;
  $("gauge").setAttribute("aria-label", $("full").textContent);
  draw(options);
  drift();
}

async function loadOlder() {
  const body = await api(`api/messages?before=${encodeURIComponent(messages[0].id)}`);
  const fromBottom = scroller.scrollHeight - scroller.scrollTop;
  messages = body.messages.concat(messages);
  hasMore = body.more;
  draw();
  scroller.scrollTop = scroller.scrollHeight - fromBottom;
}

$("older").addEventListener("click", async () => {
  try {
    await loadOlder();
  } catch (err) {
    statusLine.textContent = err.message;
  }
});

const erased = (forgot) => (forgot ? forgot.messages + forgot.notes + forgot.events + forgot.timers + forgot.cards + forgot.todos + forgot.places + forgot.parcels : 0);

// exchange waits for a reply, and shows how it went.
async function exchange(what, path, content) {
  if (pending !== null) return;
  pending = what;
  sendButton.disabled = true;
  dropped = false;
  statusLine.textContent = "Thinking…";
  draw({ stick: true });
  let line = "";
  try {
    const body = await api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(content) });
    if (erased(body.forgot)) {
      messages = []; // drop erased items from older pages too
      line = `Erased ${body.forgot.messages} messages, ${body.forgot.notes} notes, ${body.forgot.events} events, ${body.forgot.timers} timers, ${body.forgot.cards} cards, ${body.forgot.todos} list items, ${body.forgot.places} places and ${body.forgot.parcels} parcels.`;
    }
  } catch (err) {
    if (erased(err.body?.forgot)) messages = [];
    line = err.body ? `No reply: ${err.message}` : "No connection to Daisy.";
  }
  pending = null;
  sendButton.disabled = false;
  statusLine.textContent = line;
  await refresh({ stick: true }).catch(() => draw({ stick: true }));
  if (waiting.answering && line) {
    dropped = true;
    statusLine.textContent = "The connection dropped. Daisy is still answering.";
  }
}

// deliver sends a message, also one that may have arrived already: the server
// knows it by its key.
const zoneHere = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
const deliver = (m) => exchange(m, "api/messages", { ...m, zone: zoneHere() });
const answerAgain = (id) => exchange(id, `api/messages/${encodeURIComponent(id)}/retry`, {});

$("compose").addEventListener("submit", (event) => {
  event.preventDefault();
  const content = input.value;
  if (!content.trim() || sendButton.disabled) return;
  closeSearch();
  input.value = "";
  const key = [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, "0")).join("");
  const m = { key, content };
  keepUnsent([...unsent, m]);
  deliver(m);
});

// A file is taken at once. A line in the message says which, and can be removed.
$("add").addEventListener("click", () => $("file").click());
$("file").addEventListener("change", async () => {
  for (const file of $("file").files) {
    statusLine.textContent = `Adding ${file.name}\u2026`;
    try {
      const { id } = await api(`api/files?name=${encodeURIComponent(file.name)}`, { method: "POST", body: file });
      input.value = [input.value, `\ud83d\udcce ${file.name} [${id}]`].filter(Boolean).join("\n");
      statusLine.textContent = "";
    } catch (err) {
      statusLine.textContent = err.message;
    }
  }
  $("file").value = "";
});

// Enter sends with a keyboard; on a touch screen it stays a newline.
input.addEventListener("keydown", (event) => {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing && matchMedia("(pointer: fine)").matches) {
    event.preventDefault();
    $("compose").requestSubmit();
  }
});

function closeSearch() {
  $("notify").hidden = true;
  $("results").hidden = true;
  const back = scroller.hidden && follow;
  scroller.hidden = false;
  if (back) toBottom();
}

$("search").addEventListener("submit", async (event) => {
  event.preventDefault();
  const q = $("query").value.trim();
  if (!q) return closeSearch();
  $("notify").hidden = true;
  try {
    const { messages: hits } = await api(`api/search?q=${encodeURIComponent(q)}`);
    $("found").textContent = hits.length ? `${hits.length} found, newest first` : "Nothing found";
    $("hits").replaceChildren(...hits.flatMap((m) => [bubble(m, label(`${day(new Date(m.at))} ${clock(new Date(m.at))}`, m)), ...(m.list ? [foundList(m)] : [])]));
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
});

// showMessage goes to a message in the chat, loading older pages as needed.
async function showMessage(id) {
  closeSearch();
  while (hasMore && !messages.some((m) => m.id === id)) await loadOlder();
  [...$("log").children].find((li) => li.dataset.id === id)?.scrollIntoView({ block: "center" });
}

function fetched(f) {
  const li = document.createElement("li");
  li.className = "fetched";
  const page = /^https?:\/\//i.test(f.url); // else a mail
  const link = document.createElement(page ? "a" : "span");
  if (page) {
    link.href = f.url;
    link.target = "_blank";
    link.rel = "noreferrer noopener";
  }
  link.textContent = f.title || f.url;
  const address = document.createElement("span");
  address.className = "address";
  address.textContent = f.error ? `${f.url} (failed: ${f.error})` : f.url;
  const from = document.createElement("button");
  from.type = "button";
  from.className = "time";
  const at = new Date(f.at);
  from.textContent = `${day(at)} ${clock(at)} · ${f.message.slice(0, 80) || "on its own"}`;
  from.disabled = !f.message;
  from.addEventListener("click", () => showMessage(f.message_id).catch((err) => (statusLine.textContent = err.message)));
  li.append(link, address, from);
  return li;
}

// logTabs switches between the two logs.
function logTabs(current) {
  const tabs = [["Approvals", showProposals], ["Links", showLinks]].map(([name, show]) => {
    const tab = button(name, show, name === current ? "approve" : "");
    tab.setAttribute("aria-pressed", String(name === current));
    return tab;
  });
  return make("li", "add choice", ...tabs);
}

async function showLinks() {
  try {
    $("notify").hidden = true;
    const { fetches } = await api("api/fetches");
    $("found").textContent = fetches.length ? "Pages and mails opened, newest first" : "Nothing opened yet";
    $("hits").replaceChildren(logTabs("Links"), ...fetches.map(fetched));
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

function timerItem(t) {
  const li = document.createElement("li");
  li.className = t.status === "pending" ? "fetched" : "fetched past";
  const text = document.createElement("span");
  text.textContent = timerText(t, t.at);
  const set = document.createElement("span");
  set.className = "address";
  const made = new Date(t.created_at);
  set.textContent = t.event ? (t.event === "brief" ? "every day" : "from the calendar") : `set ${day(made)} ${clock(made)}${t.depth ? ", by the assistant's own check" : ""}`;
  li.append(text, set);
  if (t.status === "pending") {
    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.textContent = "Cancel";
    cancel.addEventListener("click", async () => {
      try {
        await api(`api/timers/${encodeURIComponent(t.id)}`, { method: "DELETE" });
      } catch (err) {
        statusLine.textContent = err.message;
      }
      await showTimers();
      await refresh().catch(() => {});
    });
    li.append(cancel);
  }
  return li;
}

function reminderItem(r) {
  const li = document.createElement("li");
  li.className = "fetched";
  const text = document.createElement("span");
  text.textContent = `📅 Reminder ${stampOf(r.at)}: ${r.title}`;
  const from = document.createElement("span");
  from.className = "address";
  from.textContent = `from the calendar, for ${stampOf(r.start)}${r.repeats ? ", repeats" : ""}`;
  li.append(text, from);
  return li;
}

function briefItem(at) {
  const li = document.createElement("li");
  li.className = "fetched";
  const text = document.createElement("span");
  text.textContent = at ? `☀️ Morning brief ${stampOf(at)}` : "☀️ Morning brief: off";
  const how = document.createElement("span");
  how.className = "address";
  how.textContent = `${at ? "every day; skipped if you write first" : ""}${at ? ". " : ""}Tell Daisy to change it.`;
  li.append(text, how);
  return li;
}

async function showTimers() {
  try {
    const { timers: all, reminders, brief_at: brief } = await api("api/timers");
    const waiting = all.filter((t) => t.status === "pending").sort((a, b) => new Date(a.at) - new Date(b.at));
    const past = all.filter((t) => t.status !== "pending").reverse().slice(0, 50);
    const count = waiting.length + reminders.length;
    $("found").textContent = count ? `${count} waiting` : "No timers waiting";
    $("hits").replaceChildren(briefItem(brief), ...waiting.map(timerItem), ...reminders.map(reminderItem), ...(past.length ? [heading("History")] : []), ...past.map(timerItem));
    $("notify").hidden = false;
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

$("timers").addEventListener("click", showTimers);

// Browsers allow this only over HTTPS, and only from a click.
$("notify").addEventListener("click", async () => {
  try {
    if (!("serviceWorker" in navigator) || !("PushManager" in window)) {
      throw new Error("needs HTTPS (see Getting started in the docs), and on iPhone the page added to the home screen");
    }
    if ((await Notification.requestPermission()) !== "granted") throw new Error("permission was not given");
    const { key } = await api("api/push");
    const bytes = Uint8Array.from(atob(key.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
    await navigator.serviceWorker.register("sw.js");
    const registration = await navigator.serviceWorker.ready;
    const subscription = await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: bytes });
    await api("api/push", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(subscription),
    });
    statusLine.textContent = "Notifications are on for this device.";
  } catch (err) {
    statusLine.textContent = `No notifications: ${err.message}`;
  }
});

const stampOf = (at) => `${day(new Date(at))} ${clock(new Date(at))}`;

function heading(line) {
  const li = document.createElement("li");
  li.className = "day";
  li.textContent = line;
  return li;
}

// memoryItem shows one note or event, with a way back to where it came from.
function memoryItem(text, details, source) {
  const li = document.createElement("li");
  li.className = "fetched";
  const main = document.createElement("span");
  main.textContent = text;
  const more = document.createElement("span");
  more.className = "address";
  more.textContent = details.filter(Boolean).join(" · ");
  li.append(main, more);
  if (source) {
    const from = document.createElement("button");
    from.type = "button";
    from.className = "time";
    from.textContent = "show message";
    from.addEventListener("click", () => showMessage(source).catch((err) => (statusLine.textContent = err.message)));
    li.append(from);
  }
  return li;
}

function signalItems(signals) {
  if (!signals.length) return [];
  return [heading("Signals, newest first"), ...signals.map((s) => memoryItem(s.name, [stampOf(s.at), s.source]))];
}

function memoryItems(memory) {
  const out = [heading("Settings")];
  for (const s of memory.settings) out.push(memoryItem(`${s.name}: ${s.value}`, ["tell Daisy to change it"]));
  for (const [title, notes] of [["Facts", memory.facts], ["Open matters", memory.open]]) {
    out.push(heading(`${title} (${notes.length})`));
    for (const n of notes) {
      const until = n.until ? `until ${n.until}` : "no end date";
      out.push(memoryItem(n.text, [`noted ${day(new Date(n.created_at))}`, until, n.reason], n.source));
    }
  }
  if (memory.gone.length) {
    out.push(heading("Gone lately"));
    for (const i of memory.gone) out.push(memoryItem(i.text, [i.why, i.until && `until ${i.until}`], i.source));
  }
  out.push(heading(memory.cleanups.length ? "Cleanups, newest first" : "No cleanup has run yet"));
  for (const c of memory.cleanups) {
    const from = c.from ? ` from ${stampOf(c.from)}` : "";
    out.push(heading(`${stampOf(c.at)} · ${c.cause} · covered talk${from} to ${stampOf(c.through)}`));
    const verdicts = [["Added", c.added], ["Changed", c.changed], ["Dropped", c.removed]];
    for (const [verb, items] of verdicts) {
      for (const i of items) {
        const details = [i.was && `was: ${i.was}`, i.until && `until ${i.until}`, i.why && `why: ${i.why}`];
        out.push(memoryItem(`${verb}: ${i.text}`, details, i.source));
      }
    }
    if (verdicts.every(([, items]) => !items.length)) out.push(memoryItem("Nothing changed", []));
  }
  return out;
}

$("memory").addEventListener("click", async () => {
  try {
    const [memory, { signals }] = await Promise.all([api("api/memory"), api("api/signals")]);
    $("notify").hidden = true;
    $("found").textContent = "What is remembered. To change it, say so in the chat.";
    $("hits").replaceChildren(...memoryItems(memory), ...signalItems(signals));
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
});

async function showProposals() {
  try {
    const { proposals: all } = await api("api/proposals");
    $("notify").hidden = true;
    $("found").textContent = all.length ? "What Daisy asked to change, newest first" : "Daisy has not asked for anything yet";
    $("hits").replaceChildren(logTabs("Approvals"), ...all.map(proposalItem));
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

$("logs").addEventListener("click", showProposals);

// serviceState says how a service is doing, and whether that is bad news.
function serviceState(s) {
  if (s.last_failed && !(new Date(s.last_ok || 0) >= new Date(s.last_failed))) return [s.problem, true];
  if (s.uncounted) return ["On", false];
  return [s.last_ok ? "Works" : "Not used yet", false];
}

function serviceCount(s) {
  if (s.uncounted) return "";
  const failed = s.failed ? `, ${s.failed} failed` : "";
  return `${s.today} requests today, ${s.month} this month${failed}`;
}

// What kind of service an ID is. Names the user gave follow the first word, and
// what is not listed here is a calendar of theirs.
const kinds = { mail: "mail", files: "page", brave: "search", pages: "page", firecrawl: "page", liteparse: "page", flightbyte: "flight", ship24: "parcel", packy: "parcel", transitous: "train",
  applemaps: "map", photon: "map", home: "home", music: "music", plex: "music", push: "push", tailscale: "network", model: "model", alexandria: "data" };

const kindOf = (s) => kinds[s.id.split(" ")[0]] || "calendar";

// The Services view has these groups, in this order.
const serviceGroups = [
  ["Model", ["model"]],
  ["Calendars and mail", ["calendar", "mail"]],
  ["Web and documents", ["search", "page", "data"]],
  ["Travel and places", ["flight", "train", "map"]],
  ["Parcels", ["parcel"]],
  ["Music", ["music", "plex"]],
  ["Home and devices", ["home", "push", "network"]],
];

// grouped lists services by kind, in each group first what is set up.
function grouped(services) {
  return serviceGroups.flatMap(([name, of]) => {
    const here = services.filter((s) => of.includes(kindOf(s)));
    const sorted = [...here.filter((s) => s.on), ...here.filter((s) => !s.on)];
    return here.length ? [heading(name), ...sorted.map(serviceItem)] : [];
  });
}

// titled is a name with the icon of its kind before it.
function titled(kind, name, logo) {
  const svg = document.createElementNS(SVG, "svg"), use = document.createElementNS(SVG, "use");
  svg.setAttribute("class", "icon");
  svg.setAttribute("aria-hidden", "true");
  use.setAttribute("href", `#icon-${kind}`);
  svg.append(use);
  if (!logo) return make("b", "", svg, name);
  // A build without this logo shows the icon of the kind.
  const img = make("img", "icon logo");
  img.alt = "";
  img.addEventListener("error", () => img.replaceWith(svg));
  img.src = `logos/${logo.includes(".") ? logo : `${logo}.svg`}`;
  return make("b", "", img, name);
}

// Whose logo an account gets. services.go does the same for the Services view.
function mailLogo(server) {
  const host = server.toLowerCase().split(":")[0];
  if (host === "imap.gmail.com") return "gmail";
  if (host === "imap.mail.me.com") return "icloud.png";
  if (host === "outlook.office365.com" || host === "imap-mail.outlook.com") return "outlook";
  return host.startsWith("imap") && host.includes(".zoho.") ? "zoho" : "";
}

function calendarLogo(c) {
  if (c.type === "google") return "google-calendar";
  return c.type === "caldav" && /^https:\/\/([^/]+\.)?icloud\.com([:/]|$)/i.test(c.url) ? "icloud.png" : "";
}

const disclaimer = () => make("li", "address", "Names and logos belong to their owners. Daisy is not affiliated with or endorsed by any of them; they only show which outside service is meant.");

function serviceItem(s) {
  const li = make("li", s.on ? "fetched" : "fetched past", titled(kindOf(s), s.name, s.logo));
  if (s.on) {
    const [state, bad] = serviceState(s);
    li.firstChild.append(" ", make("span", bad ? "state bad" : "state good", state));
  }
  li.append(make("span", "address", [s.for, s.on && s.detail].filter(Boolean).join(" · ")));
  if (!s.on) {
    li.firstChild.append(" ", make("span", "state", "Not set up"));
    li.append(make("span", "address", s.where || s.setting ? s.where || `set ${s.setting}` : "turn on under ☰ Timers, on each device"));
    const links = [["How to set it up", s.guide], ["Website", s.website]].filter(([, address]) => address);
    li.append(make("span", "address", ...links.flatMap(([text, address], i) => [i ? " · " : "", linkTo(text, address)])));
    return li;
  }
  const last = s.last_ok ? `last worked ${stampOf(s.last_ok)}` : "";
  li.append(make("span", "address", [serviceCount(s), s.allowance, last].filter(Boolean).join(" · ")));
  li.append(serviceLinks(s));
  return li;
}

// serviceLinks leads to the pages of a service that is set up.
function serviceLinks(s) {
  const links = [];
  if (/^https?:\/\//.test(s.dashboard || "")) {
    const here = /^(127\.|\[::1\])|(^|\.)localhost$/.test(new URL(s.dashboard).hostname);
    links.push([here ? "Dashboard (only on the computer Daisy runs on)" : "Dashboard", s.dashboard]);
  }
  if (s.website) links.push(["Website", s.website]);
  if (!links.length && s.guide) links.push(["About", s.guide]);
  return make("span", "address", ...links.flatMap(([text, address], i) => [i ? " \u00b7 " : "", linkTo(text, address)]));
}

$("services").addEventListener("click", async () => {
  try {
    const { services, since } = await api("api/services");
    $("notify").hidden = true;
    $("found").textContent = since ? `Services, counted since ${since}` : "Services";
    $("hits").replaceChildren(...grouped(services), disclaimer());
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
});

// The user's lists of things to do.
let newList = ""; // named on the page, with nothing on it yet

const sendTodo = (id, edit) => sendJSON(`api/todos${id ? `/${encodeURIComponent(id)}` : ""}`, id ? "PATCH" : "POST", edit);

function lineField(value, hint) {
  const box = textField(value);
  box.placeholder = hint;
  box.maxLength = 300;
  box.spellcheck = true;
  box.setAttribute("autocapitalize", "sentences");
  return box;
}

function listField(value, names) {
  const box = lineField(value, "todo"), known = make("datalist", "", ...names.map((name) => {
    const option = make("option", "");
    option.value = name;
    return option;
  }));
  known.id = `names-${Math.random().toString(36).slice(2)}`;
  box.maxLength = 40;
  box.setAttribute("list", known.id);
  return { box, row: field("List", box, known) };
}

// act does something to a list and shows how it is then, ready to add to the list
// that is named, if any.
async function act(run, name) {
  try {
    await run();
    statusLine.textContent = "";
  } catch (err) {
    statusLine.textContent = err.message;
    return;
  }
  await showTodos(name);
}

// todoAdder is the line below a list to add to it. The day shows once there is text.
function todoAdder(name) {
  const text = lineField("", `Add to ${name}`), due = textField("", "date");
  text.setAttribute("aria-label", `Add to ${name}`);
  const form = make("form", "connect adder", text, make("button", "approve", "Add"), field("By, if there is a day", due));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    if (text.value.trim()) act(() => sendTodo("", { text: text.value, list: name, due: due.value }), name);
  });
  return { text, row: make("li", "", form) };
}

// listMaker asks for the name of a new list, which then opens to add to.
function listMaker(names) {
  const li = make("li", "listmaker"), start = button("New list", () => {
    const name = lineField("", "Name of the list");
    name.setAttribute("aria-label", "Name of the list");
    name.maxLength = 40;
    const form = make("form", "connect adder", name, make("button", "approve", "Create"), button("Cancel", () => li.replaceChildren(start)));
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const wanted = name.value.trim().replace(/\s+/g, " ");
      if (!wanted) return;
      newList = names.find((one) => one.toLowerCase() === wanted.toLowerCase()) || wanted;
      showTodos(newList);
    });
    li.replaceChildren(form);
    name.focus();
  });
  li.append(start);
  return li;
}

function todoEditor(t, names) {
  const text = lineField(t.text, ""), list = listField(t.list, names), due = textField(t.due || "", "date");
  const form = make("form", "connect", field("What", text), make("div", "pair", list.row, field("By", due)), make("div", "choice", make("button", "approve", "Save"),
    button("Remove", () => act(() => sendTodo(t.id, { status: "removed" }))), button("Cancel", () => showTodos())));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    act(() => sendTodo(t.id, { text: text.value, list: list.box.value, due: due.value }));
  });
  return form;
}

function todoItem(t, names) {
  const open = !t.done_at && !t.removed_at;
  const box = make("input", ""), words = make("span", "", t.text);
  box.type = "checkbox";
  box.checked = !open;
  box.addEventListener("change", () => act(() => sendTodo(t.id, { status: open ? "done" : "open" })));
  const li = make("li", open ? "fetched todo" : "fetched past todo", make("label", "tick", box, words));
  if (!open) {
    const by = t.closed_by ? ` by ${t.closed_by}` : "";
    words.append(" ", make("span", "address", t.removed_at ? `removed ${stampOf(t.removed_at)}${by}` : `done ${stampOf(t.done_at)}${by}`));
    return li;
  }
  const late = t.due && t.due < day(new Date(dayStart(new Date())));
  if (t.due) words.append(" ", make("span", late ? "state bad" : "address", `${late ? "overdue, " : ""}by ${t.due}`));
  if (t.by) words.append(" ", make("span", "address", `from ${t.by}`));
  li.append(button("Edit", () => li.replaceChildren(todoEditor(t, names))));
  return li;
}

// listHead names a list, and has the button to share it or to take a shared one away.
function listHead(list, count, canShare) {
  const li = make("li", "listname", `${list.name}${count ? ` (${count})` : ""}${list.shared ? " \u00b7 shared" : ""}`);
  const ask = (text, question, run) => {
    const start = button(text, () => start.replaceWith(make("div", "choice", make("span", "", question), button(text, () => act(run)), button("Cancel", () => showTodos()))));
    li.append(" ", start);
  };
  if (list.shared && !count) ask("Delete list", "Delete it for everyone?", () => api(`api/lists/${encodeURIComponent(list.name)}`, { method: "DELETE" }));
  if (!list.shared && canShare && list.name !== "todo" && !list.twin) {
    ask("Share", "Everyone in the household will see it and can change it.", async () => {
      await sendJSON("api/lists", "POST", { name: list.name });
      newList = "";
    });
  }
  return li;
}

// listsOf puts the user's own lists first, then the shared ones. The two can have
// the same name.
function listsOf(todos, shared) {
  const same = (a, b) => a.toLowerCase() === b.toLowerCase();
  const own = [...new Set(["todo", ...todos.filter((t) => !t.shared).map((t) => t.list), ...(newList && !shared.some((s) => same(s.name, newList)) ? [newList] : [])])];
  const theirs = [...new Set([...shared.map((s) => s.name), ...todos.filter((t) => t.shared && !t.done_at && !t.removed_at).map((t) => t.list)])];
  return [...own.map((name) => ({ name, shared: false, twin: theirs.some((s) => same(s, name)) })), ...theirs.map((name) => ({ name, shared: true }))];
}

// showTodos shows every list with a line to add to it, and puts the cursor in that
// of the list named.
async function showTodos(name) {
  try {
    const { todos, shared = [], can_share: canShare } = await api("api/todos");
    const all = listsOf(todos, shared), names = [...new Set(all.map((l) => l.name))];
    const open = todos.filter((t) => !t.done_at && !t.removed_at);
    const closed = todos.filter((t) => t.done_at || t.removed_at).sort((a, b) => new Date(b.removed_at || b.done_at) - new Date(a.removed_at || a.done_at));
    let cursor;
    const lists = all.flatMap((list) => {
      const items = open.filter((t) => t.list === list.name && Boolean(t.shared) === list.shared).map((t) => todoItem(t, names));
      if (!items.length && !list.shared && list.name !== "todo" && list.name !== newList) return [];
      const head = listHead(list, items.length, canShare);
      // What is added by that name goes on the shared one.
      if (list.twin) return [head, ...items, make("li", "address", "Yours only. There is a shared list with this name too, so move these to another list to add more.")];
      const adder = todoAdder(list.name);
      if (list.name === name) cursor = adder.text;
      return [head, ...items, adder.row];
    });
    $("notify").hidden = true;
    $("found").textContent = open.length ? `${open.length} to do` : "Nothing to do";
    const old = make("details", "", make("summary", "", `Done or removed in the last 30 days (${closed.length})`),
      make("ol", "closed", ...closed.map((t) => {
        const li = todoItem(t, names);
        li.append(make("span", "address", t.list));
        return li;
      })));
    $("hits").replaceChildren(...lists, listMaker(names), ...(closed.length ? [make("li", "", old)] : []));
    scroller.hidden = true;
    $("results").hidden = false;
    cursor?.focus();
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

$("todos").addEventListener("click", () => { newList = ""; showTodos(); });

// The places the user wants to go, or has been.
let placeFilter = "";

// mapLink opens in Apple Maps on an iPhone, and on the web elsewhere.
const atApple = (p) => (p.link || "").startsWith("https://maps.apple.com/");

function mapLink(p) {
  if (atApple(p)) return p.link;
  const known = p.lat || p.lon, name = known ? p.name : [p.name, ...(p.address ? [p.address] : [p.area, p.country])].filter(Boolean).join(", ");
  return `https://maps.apple.com/?q=${encodeURIComponent(name)}${known ? `&ll=${p.lat},${p.lon}` : ""}`;
}

function outside(text, address) {
  const a = make("a", "", text);
  a.href = address;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  return a;
}

const placeLine = (p) => [p.kind, p.address || [p.area, p.country].filter(Boolean).join(", ")].filter(Boolean).join(" \u00b7 ");

// placeForm is for a place to add, or one that is there. What was found on the
// map comes filled in.
function placeForm(p, error) {
  const name = lineField(p.name || "", "Name"), notes = make("textarea", ""), tags = lineField(p.tags || "", "food, books");
  const address = lineField(p.address || "", ""), area = lineField(p.area || "", ""), country = lineField(p.country || "", "");
  const kind = lineField(p.kind || "", ""), link = textField(p.link || "", "url"), visited = textField(p.visited || "", "date");
  notes.value = p.notes || "";
  notes.rows = 4;
  const more = make("details", "", make("summary", "", "Address, link and more"), make("div", "connect", field("Address", address),
    make("div", "pair", field("Town", area), field("Country", country)), field("Kind", kind), field("Link", link), field("Been there on", visited)));
  more.open = !p.id && !p.address;
  const send = make("button", "approve", "Save"), note = make("span", "state bad", error || "");
  const form = make("form", "connect", field("Name", name), field("Why, tips, anything", notes), field("Tags, with commas", tags), more,
    make("div", "choice", send, button("Cancel", () => showPlaces())), note);
  note.hidden = !error;
  form.noValidate = true; // the browser says nothing about a field that is folded away
  if (p.id) form.querySelector?.(".choice")?.append(button("Remove", () => removePlace(p, form)));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const now = { ...p, name: name.value, notes: notes.value, tags: tags.value, address: address.value, area: area.value,
      country: country.value, kind: kind.value, link: link.value, visited: visited.value };
    send.disabled = true;
    try {
      await sendJSON(`api/places${p.id ? `/${encodeURIComponent(p.id)}` : ""}`, p.id ? "PUT" : "POST", now);
      await showPlaces();
    } catch (err) {
      note.textContent = err.message;
      note.hidden = false;
      send.disabled = false;
    }
  });
  return form;
}

function removePlace(p, form) {
  form.replaceChildren(make("span", "", `Remove ${p.name} for good?`), make("div", "choice", button("Remove", async () => {
    try {
      await api(`api/places/${encodeURIComponent(p.id)}`, { method: "DELETE" });
      await showPlaces();
    } catch (err) {
      statusLine.textContent = err.message;
    }
  }), button("Cancel", () => showPlaces())));
}

function matchItem(m, li) {
  return make("li", "fetched", make("b", "", m.name), make("span", "address", placeLine(m)),
    make("div", "choice", button("Add", () => li.replaceChildren(placeForm(m)), "approve"), outside("Map", mapLink(m))));
}

// placeFinder looks a place up on the map, to have it filled in.
function placeFinder() {
  const li = make("li", "fetched"), text = lineField("", "Add a place: its name and town"), send = make("button", "approve", "Find");
  const form = make("form", "connect adder", text, send), found = make("ol", "closed");
  text.setAttribute("aria-label", "Name and town of a place to add");
  const self = (label) => button(label, () => li.replaceChildren(placeForm({ name: text.value.trim() })));
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (!text.value.trim()) return;
    send.disabled = true;
    found.replaceChildren(make("li", "address", "Looking\u2026"));
    try {
      const { matches } = await api(`api/places/find?q=${encodeURIComponent(text.value.trim())}`);
      const credit = outside("Map data from OpenStreetMap", "https://www.openstreetmap.org/copyright");
      found.replaceChildren(...matches.map((m) => matchItem(m, li)), make("li", "address", matches.length ? "Not there? " : "Nothing found. "),
        make("li", "", self("Enter it yourself")), make("li", "address", credit));
    } catch (err) {
      found.replaceChildren(make("li", "state bad", err.message), make("li", "", self("Enter it yourself")));
    }
    send.disabled = false;
  });
  li.append(form, found);
  return li;
}

// importOne asks once more after a pause if it fails. The place can be there after
// all, if only the answer got lost.
async function importOne(guide, item) {
  const ask = () => sendJSON("api/places/import", "POST", { guide: guide.name, item });
  try {
    return await ask();
  } catch {
    await new Promise((done) => setTimeout(done, 3000));
    return ask();
  }
}

// failedItem says which place it was, by a link if the guide has no name for it.
function failedItem({ item, why, at }) {
  const name = item.name || `Place ${at} in the link`;
  const li = make("li", "", item.id ? outside(name, `https://maps.apple.com/place?${item.id.startsWith("I") ? "place-id" : "auid"}=${item.id}`) : make("span", "", name), " ");
  li.append(make("span", "state bad", why));
  return li;
}

// runImport keeps the places of a guide one by one. Those there already are quick,
// so that it can be done again after it was broken off.
async function runImport(li, guide, items) {
  const note = make("span", ""), failed = [];
  let added = 0, there = 0, stop = false, inRow = 0;
  li.replaceChildren(make("b", "", guide.name || "From Apple Maps"), note, button("Stop", () => { stop = true; }));
  for (const [i, item] of items.entries()) {
    if (stop || !li.isConnected) break;
    note.textContent = `${i + 1} of ${items.length}\u2026 Keep this page open.`;
    try {
      const done = await importOne(guide, item);
      if (done.added) added += 1; else there += 1;
      inRow = 0;
    } catch (err) {
      failed.push({ item, why: err.message, at: guide.items.indexOf(item) + 1 });
      inRow += 1;
      if (inRow === 5) break; // it is not about these places
    }
  }
  const left = items.length - added - there - failed.length;
  note.textContent = `${added} added, ${there} there already${failed.length ? `, ${failed.length} failed` : ""}${left ? `, ${left} not done` : ""}.`;
  const rest = failed.map((f) => f.item).concat(items.slice(items.length - left));
  const row = make("div", "choice", button("Show places", () => showPlaces(), "approve"));
  if (rest.length) row.append(button("Try the rest again", () => runImport(li, guide, rest)));
  li.replaceChildren(make("b", "", guide.name || "From Apple Maps"), note, ...(failed.length ? [make("ol", "closed", ...failed.map(failedItem))] : []), row);
}

// guideItem imports a place or a guide of Apple Maps from its link.
function guideItem() {
  const li = make("li", ""), start = button("Import from Apple Maps", () => {
    const link = textField("", "url"), send = make("button", "approve", "Read"), note = make("span", "state bad");
    link.placeholder = "Link to a place or guide";
    link.setAttribute("aria-label", "Link to a place or guide");
    note.hidden = true;
    const form = make("form", "connect adder", link, send, button("Cancel", () => { li.className = ""; li.replaceChildren(start); }));
    form.noValidate = true; // it can be text with a link in it
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      send.disabled = true;
      note.hidden = true;
      try {
        const guide = await sendJSON("api/places/guide", "POST", { link: link.value });
        if (guide.single) return await runImport(li, { ...guide, name: "" }, guide.items);
        const slow = guide.items.filter((i) => i.id).length;
        li.replaceChildren(make("b", "", guide.name || "Guide"), make("span", "", `${guide.items.length} places. This takes about ${Math.max(1, Math.ceil(slow / 30))} min.`),
          make("div", "choice", button("Import", () => runImport(li, guide, guide.items), "approve"), button("Cancel", () => showPlaces())));
      } catch (err) {
        note.textContent = err.message;
        note.hidden = false;
        send.disabled = false;
      }
    });
    li.className = "fetched";
    li.replaceChildren(make("span", "address", "In Apple Maps open a place or a guide, tap Share and copy the link."), form, note);
    link.focus();
  });
  li.append(start);
  return li;
}

// whereAmI asks the device, which asks the user.
const whereAmI = () => new Promise((done, failed) => {
  if (!window.isSecureContext || !navigator.geolocation) return failed(new Error("This only works over HTTPS, or on the machine Daisy runs on."));
  navigator.geolocation.getCurrentPosition((p) => done({ lat: p.coords.latitude, lon: p.coords.longitude }),
    (err) => failed(new Error(err.code === 1 ? "This device does not let the page see where you are." : "This device could not tell where you are.")),
    { enableHighAccuracy: true, timeout: 20000, maximumAge: 60000 });
});

const farText = (km) => (km < 1 ? `${Math.max(50, Math.round(km * 20) * 50)} m` : `${Math.round(km)} km`);

// spotFinder offers what the map has right here, to keep one.
async function spotFinder(li, at) {
  const here = { ...at, visited: day(new Date(dayStart(new Date()))) };
  const self = button("Enter it yourself", () => li.replaceChildren(placeForm(here)));
  try {
    const { matches } = await api("api/here/spots");
    li.replaceChildren(make("ol", "closed", ...matches.map((m) => matchItem({ ...m, visited: here.visited }, li)), make("li", "", self),
      make("li", "address", outside("Map data from OpenStreetMap", "https://www.openstreetmap.org/copyright"))));
  } catch (err) {
    li.replaceChildren(make("span", "state bad", err.message), self);
  }
}

// hereItem shows what is near, on the user's tap. No model is involved.
function hereItem() {
  const li = make("li", ""), start = button("I'm here", async () => {
    start.disabled = true;
    try {
      const at = await whereAmI();
      const { near } = await sendJSON("api/here", "POST", at);
      const keep = make("li", "fetched");
      keep.append(button("Keep this spot", () => spotFinder(keep, at)));
      li.replaceChildren(make("ol", "closed", make("li", "listname", near.length ? "Near you" : "None of your places is near"),
        ...near.map((p) => make("li", p.visited ? "fetched past" : "fetched", make("b", "", p.name),
          make("span", "address", `${farText(p.km)}${p.visited ? `, been there on ${p.visited}` : ""}`), make("div", "choice", outside("Map", mapLink(p))))),
        keep, make("li", "", button("Forget where I am", async () => {
          await api("api/here", { method: "DELETE" }).catch((err) => (statusLine.textContent = err.message));
          start.disabled = false;
          li.replaceChildren(start);
        }))));
    } catch (err) {
      start.disabled = false;
      li.replaceChildren(start, make("span", "state bad", err.message));
    }
  });
  li.append(start);
  return li;
}

function placeItem(p) {
  const li = make("li", p.visited ? "fetched past" : "fetched", make("b", "", p.name), make("span", "address", placeLine(p)));
  if (p.notes) li.append(make("span", "notes", p.notes));
  if (p.tags) li.append(make("span", "address", `# ${p.tags}`));
  if (p.visited) li.append(make("span", "address", `been there on ${p.visited}`));
  const row = make("div", "choice", outside("Map", mapLink(p)));
  if (p.link && !atApple(p)) row.append(outside("Link", p.link));
  if (!p.visited) row.append(button("Been there", async () => {
    try {
      await sendJSON(`api/places/${encodeURIComponent(p.id)}`, "PUT", { ...p, visited: day(new Date(dayStart(new Date()))) });
      await showPlaces();
    } catch (err) {
      statusLine.textContent = err.message;
    }
  }));
  row.append(button("Edit", () => li.replaceChildren(placeForm(p))));
  li.append(row);
  return li;
}

// placeItems lists what fits the filter by country and town, been there last.
function placeItems(all) {
  const words = placeFilter.toLowerCase().split(/\s+/).filter(Boolean);
  const fits = all.filter((p) => {
    const text = [p.name, p.kind, p.address, p.area, p.country, p.tags, p.notes].join(" ").toLowerCase();
    return words.every((w) => text.includes(w));
  });
  const key = (p) => [p.visited ? 1 : 0, p.country || "\uffff", p.area || "", p.name].join("\n");
  fits.sort((a, b) => key(a).localeCompare(key(b)));
  let group = "";
  return fits.flatMap((p) => {
    const name = p.visited ? "Been there" : p.country || "Elsewhere", items = name === group ? [] : [make("li", "listname", name)];
    group = name;
    return [...items, placeItem(p)];
  });
}

async function showPlaces() {
  try {
    const { places } = await api("api/places");
    const list = make("ol", "closed"), filter = lineField(placeFilter, "Filter: a town, a tag, a word"), top = [placeFinder(), hereItem(), guideItem()];
    const draw = () => list.replaceChildren(...placeItems(places));
    filter.setAttribute("aria-label", "Filter");
    filter.addEventListener("input", () => { placeFilter = filter.value; draw(); });
    draw();
    if (places.length) top.push(make("li", "", filter));
    $("notify").hidden = true;
    const open = places.filter((p) => !p.visited).length;
    $("found").textContent = places.length ? `${open} to see, ${places.length - open} seen` : "No places yet";
    $("hits").replaceChildren(...top, make("li", "", list));
    statusLine.textContent = "";
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

$("places").addEventListener("click", () => { placeFilter = ""; showPlaces(); });

// What the user connects: mail accounts and calendars. A password goes to the server and
// never comes back.
const PROVIDERS = {
  gmail: { name: "Gmail", server: "imap.gmail.com", hint: "Needs an app password, for which 2-Step Verification must be on.", link: "https://myaccount.google.com/apppasswords" },
  icloud: { name: "iCloud", server: "imap.mail.me.com", hint: "The email address is your iCloud Mail one, such as name@icloud.com, even if you sign in to Apple with another. The password is an app-specific one: make it under Sign-In and Security.", link: "https://account.apple.com/" },
  zoho: { name: "Zoho", server: "imap.zoho.com", ask: true, hint: "Turn on IMAP Access in the mail settings, which also show the right server. With two-factor authentication on, make an application-specific password." },
  other: { name: "Other", server: "", ask: true, hint: "Any provider with IMAP. Many want an app password." },
};
const CHECKS = { asked: "only when I ask", brief: "when I ask, and for the morning brief", new: "all day, and tell me what is pressing" };

const providerOf = (server) => Object.keys(PROVIDERS).find((key) => PROVIDERS[key].server === server) || "other";

function button(text, act, name = "") {
  const b = make("button", name, text);
  b.type = "button";
  b.addEventListener("click", act);
  return b;
}

function field(text, control, ...more) {
  return make("label", "field", make("span", "", text), control, ...more);
}

function textField(value, type = "text") {
  const box = make("input", "");
  box.type = type;
  box.value = value;
  box.autocomplete = type === "password" ? "new-password" : "off";
  box.setAttribute("autocapitalize", "none");
  box.spellcheck = false;
  return box;
}

function pickOne(options, value) {
  const select = make("select", "", ...Object.entries(options).map(([key, text]) => {
    const option = make("option", "", text);
    option.value = key;
    return option;
  }));
  select.value = value;
  return select;
}

function tick(text, on) {
  const box = make("input", "");
  box.type = "checkbox";
  box.checked = on;
  return { box, row: make("label", "tick", box, make("span", "", text)) };
}

const sendJSON = (path, method, body) => api(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

// busy keeps a form from being used while something runs, and says how it went.
async function busy(form, note, text, run) {
  form.disabled = true;
  note.className = "address";
  note.textContent = text;
  try {
    await run();
  } catch (err) {
    note.className = "state bad";
    note.textContent = err.message;
  }
  form.disabled = false;
}

// signIn is the part of the form that says where the mailbox is.
function signIn(old) {
  const kind = pickOne(Object.fromEntries(Object.entries(PROVIDERS).map(([key, p]) => [key, p.name])), old ? providerOf(old.server) : "gmail");
  const server = textField(old?.server || PROVIDERS.gmail.server), user = textField(old?.user || "", "email"), password = textField("", "password");
  const where = field("Server", server), hint = make("div", "address");
  const show = () => {
    const p = PROVIDERS[kind.value];
    where.hidden = !p.ask;
    hint.replaceChildren(p.hint, ...(p.link ? [" ", linkTo("Make one", p.link)] : []));
  };
  kind.addEventListener("change", () => {
    server.value = PROVIDERS[kind.value].server;
    show();
  });
  show();
  if (old) password.placeholder = "unchanged";
  return {
    rows: [field("Provider", kind), where, field("Email address", user), field("Password", password), hint],
    values: () => ({ server: server.value.trim(), user: user.value.trim(), password: password.value }),
  };
}

// allowed is the part that says what Daisy may do there.
function allowed(old, folders) {
  const chosen = old?.folders || ["INBOX"];
  const boxes = [...new Set([...chosen, ...folders])].map((name) => ({ name, ...tick(name, chosen.includes(name)) }));
  const use = textField(old?.for || ""), check = pickOne(CHECKS, old?.check || "asked");
  const write = tick("Daisy may sort mail and write drafts, but can never send or delete.", old?.access === "write");
  const free = tick("Adding a label that exists needs no tap. All the rest always does.", Boolean(old?.ask) && old.ask !== "always");
  const show = () => (free.row.hidden = !write.box.checked);
  write.box.addEventListener("change", show);
  show();
  use.placeholder = "such as: my personal mail";
  return {
    rows: [make("div", "field", make("span", "", "Folders Daisy may open, at most 10"), make("div", "folders", ...boxes.map((b) => b.row))),
      field("What it is for", use), field("When Daisy looks", check), write.row, free.row],
    values: () => ({
      folders: boxes.filter((b) => b.box.checked).map((b) => b.name), for: use.value, check: check.value, access: write.box.checked ? "write" : "read",
      ask: !write.box.checked ? "" : free.box.checked ? (old?.ask === "never" ? "never" : "smart") : "always",
    }),
  };
}

// mailForm adds an account, or changes one.
function mailForm(old) {
  const form = make("fieldset", "connect"), note = make("div", "address"), rest = make("div", "rest");
  note.setAttribute("role", "status");
  const name = textField(old?.name || ""), login = signIn(old);
  let rules = null;
  name.placeholder = "such as: personal";
  const save = () => busy(form, note, "Saving\u2026", async () => {
    const body = { name: name.value.trim(), ...login.values(), ...rules.values() };
    if (!body.folders.length) throw new Error("Choose at least one folder.");
    await sendJSON(`api/connections/mail${old ? `/${encodeURIComponent(old.name)}` : ""}`, old ? "PUT" : "POST", body);
    await showConnections(old ? `${old.name} is changed.` : `${body.name} is connected.`);
  });
  const show = (folders) => {
    const before = rules?.values();
    rules = allowed(before ? { ...old, ...before } : old, folders);
    rest.replaceChildren(...rules.rows, button("Save", save, "approve"));
  };
  const connect = () => busy(form, note, "Connecting\u2026", async () => {
    const { folders } = await sendJSON("api/connections/folders", "POST", { name: old?.name || "", ...login.values() });
    show(folders);
    note.textContent = "It works. Now say what Daisy may do.";
  });
  if (old) show([]);
  form.append(...(old ? [] : [field("Name, in small letters", name)]), ...login.rows, make("div", "choice", button(old ? "Connect again, to see all folders" : "Connect", connect), button("Cancel", () => showConnections())), note, rest);
  return make("li", "fetched", make("b", "", old ? `Change ${old.name}` : "Add mail"), form);
}

// Kinds of calendar. Those with a url are CalDAV.
const CALENDARS = {
  apple: { name: "Apple (iCloud)", type: "caldav", url: "https://caldav.icloud.com", hint: "The email address is the one you sign in to your iPhone or account.apple.com with. It need not end in icloud.com. The password is an app-specific one, not your usual one: make it under Sign-In and Security.", link: "https://account.apple.com/" },
  caldav: { name: "Other CalDAV server", type: "caldav", url: "", hint: "The address starts with https://. Many servers want an app password." },
  ics: { name: "Link (.ics), read only", type: "ics", hint: "In Google Calendar it is called the secret address in iCal format. TripIt has one too. Whoever has the link can read the calendar." },
  google: { name: "Google, also to write", type: "google", hint: "Needs a service account that the calendar is shared with. The steps are in the docs, under Calendars." },
};
const ASKS = { always: "every change waits for my tap", smart: "not if a check finds that I asked for exactly that", never: "not for what I ask in the chat" };

function calendarKind(c) {
  if (c.type !== "caldav") return c.type;
  return c.url === CALENDARS.apple.url ? "apple" : "caldav";
}

// calendarPlace is the part of the form that says where the calendar is. An account
// is one that is connected already, for another of its calendars.
function calendarPlace(old, changed, account) {
  const from = old || account;
  const kind = pickOne(Object.fromEntries(Object.entries(CALENDARS).map(([key, c]) => [key, c.name])), from ? calendarKind(from) : "apple");
  const url = textField(from?.url || "", "url"), user = textField(from?.user || "", "email"), password = textField("", "password");
  const link = textField("", "password"), id = textField(old?.id || ""), key = make("textarea", "");
  key.rows = 3;
  key.spellcheck = false;
  key.placeholder = old ? "unchanged" : "the whole text of the JSON file";
  if (old) password.placeholder = link.placeholder = "unchanged";
  if (account) password.placeholder = "the same as before";
  const hint = make("div", "address"), rows = make("div", "rest");
  const parts = {
    caldav: () => [...(kind.value === "apple" ? [] : [field("Server", url)]), field(kind.value === "apple" ? "Email address of your Apple Account" : "User name or email address there", user), field(kind.value === "apple" ? "App-specific password" : "Password", password)],
    ics: () => [field("Link", link)],
    google: () => [field("Calendar ID", id), field("Key of the service account", key)],
  };
  const show = () => {
    const c = CALENDARS[kind.value];
    hint.replaceChildren(c.hint, ...(c.link ? [" ", linkTo("Make one", c.link)] : []));
    rows.replaceChildren(...parts[c.type](), hint);
  };
  kind.addEventListener("change", () => {
    show();
    changed();
  });
  show();
  const values = {
    caldav: () => ({ url: CALENDARS[kind.value].url || url.value.trim(), user: user.value.trim(), secret: password.value }),
    ics: () => ({ secret: link.value.trim() }),
    google: () => ({ id: id.value.trim(), secret: key.value.trim() }),
  };
  const type = () => CALENDARS[kind.value].type;
  // Another kind of calendar is another calendar, so that cannot change.
  return { rows: [...(old ? [] : [field("Kind", kind)]), rows], type, values: () => ({ type: type(), ...values[type()]() }) };
}

// calendarRules is the part that says what Daisy may do there. The calendars to
// choose from are only known for CalDAV.
function calendarRules(type, old, found) {
  const names = [...new Set([...(old?.calendar ? [old.calendar] : []), ...found.map((c) => c.name)])];
  const which = pickOne(Object.fromEntries(names.map((name) => [name, name])), old?.calendar || names[0]);
  const use = textField(old?.for || ""), write = tick("Daisy may add, change and remove events", old ? old.access === "write" : false);
  const ask = pickOne(ASKS, old?.ask || "always"), asks = field("When that needs my tap", ask);
  const show = () => {
    const fixed = type === "ics" || Boolean(found.find((c) => c.name === which.value)?.read_only);
    if (fixed) write.box.checked = false;
    write.box.disabled = fixed;
    write.row.hidden = type === "ics";
    asks.hidden = !write.box.checked;
  };
  which.addEventListener("change", show);
  write.box.addEventListener("change", show);
  show();
  use.placeholder = type === "ics" ? "such as: my flights and hotels" : "such as: things my partner needs to know";
  return {
    rows: [...(type === "caldav" ? [field("Calendar", which)] : []), field("What belongs in it, in your words", use), write.row, asks],
    values: () => ({
      ...(type === "caldav" ? { calendar: which.value } : {}), for: use.value,
      access: write.box.checked ? "write" : "read", ask: write.box.checked ? ask.value : "",
    }),
  };
}

// calendarForm adds a calendar, or changes one. With an account it adds another from
// there, and leaves out those that are taken.
function calendarForm(old, account, taken = []) {
  const form = make("fieldset", "connect"), note = make("div", "address"), rest = make("div", "rest"), first = make("div", "choice");
  note.setAttribute("role", "status");
  const name = textField(old?.name || "");
  name.placeholder = "such as: family";
  let rules = null;
  const save = () => busy(form, note, "Connecting\u2026", async () => {
    const body = { name: name.value.trim(), ...place.values(), ...rules.values() };
    await sendJSON(`api/connections/calendars${old ? `/${encodeURIComponent(old.name)}` : ""}`, old ? "PUT" : "POST", body);
    await showConnections(old ? `${old.name} is changed.` : `${body.name} is connected.`);
  });
  const show = (found) => {
    const before = rules?.values();
    rules = calendarRules(place.type(), before ? { ...old, ...before } : old, found);
    rest.replaceChildren(...rules.rows, button("Save", save, "approve"));
  };
  const connect = () => busy(form, note, "Connecting\u2026", async () => {
    const { calendars } = await sendJSON("api/connections/calendars/find", "POST", { name: old?.name || "", ...place.values() });
    if (!calendars.length) throw new Error("There are no calendars in this account.");
    const same = account && place.values().url === account.url && place.values().user === account.user;
    const free = calendars.filter((c) => !same || !taken.includes(c.name));
    if (!free.length) throw new Error("All calendars of this account are connected already.");
    show(free);
    note.textContent = "It works. Now choose the calendar.";
  });
  // Only CalDAV has to be asked first which calendars there are.
  const start = () => {
    const asks = place.type() === "caldav";
    first.replaceChildren(...(asks ? [button(old ? "Connect again, to see all calendars" : "Connect", connect)] : []), button("Cancel", () => showConnections()));
    rules = null;
    note.textContent = "";
    rest.replaceChildren();
    if (old || !asks) show([]);
  };
  const place = calendarPlace(old, start, account);
  start();
  form.append(...(old ? [] : [field("Name, in small letters", name)]), ...place.rows, first, note, rest);
  if (account) connect();
  return make("li", "fetched", make("b", "", old ? `Change ${old.name}` : "Add a calendar"), form);
}

const ACCESS = {
  read: "Find files only",
  write: "Also save new files, each after my tap",
  manage: "Also move, rename and delete, each after my tap",
  full: "Full access: without a tap, and replace files",
};

// folderForm adds a folder of documents, or changes one.
function folderForm(old) {
  const form = make("fieldset", "connect"), note = make("div", "address");
  note.setAttribute("role", "status");
  const name = textField(old?.name || ""), url = textField(old?.url || "", "url");
  const user = textField(old?.user || ""), password = textField("", "password"), use = textField(old?.for || "");
  const access = pickOne(ACCESS, old?.access || "read");
  const read = tick("Daisy may read what is in the files. The text goes to the model.", Boolean(old?.read));
  const own = tick("This folder is for Daisy's own use, with full access: files you add to the chat are put here.", Boolean(old?.own));
  name.placeholder = "such as: papers";
  url.placeholder = "https://nas.example:5006/documents";
  if (old) password.placeholder = "unchanged";
  const save = () => busy(form, note, "Connecting\u2026", async () => {
    const body = { name: name.value.trim(), url: url.value.trim(), user: user.value.trim(), password: password.value, for: use.value.trim(), access: access.value, own: own.box.checked, read: read.box.checked };
    await sendJSON(`api/connections/documents${old ? `/${encodeURIComponent(old.name)}` : ""}`, old ? "PUT" : "POST", body);
    await showConnections(old ? `${old.name} is changed.` : `${body.name} is connected.`);
  });
  form.append(...(old ? [] : [field("Name, in small letters", name)]), field("WebDAV address of the folder", url), field("User", user),
    field("Password", password), field("What is in it (optional)", use), field("What Daisy may do", access), read.row, own.row,
    make("div", "address", "A user that only reaches this folder is safest."),
    make("div", "choice", button("Save", save, "approve"), button("Cancel", () => showConnections())), note);
  return make("li", "fetched", make("b", "", old ? `Change ${old.name}` : "Add a folder"), form);
}

function folderItem(f) {
  return connectionItem(f, "documents", `Folder ${f.name}`, [[f.user, f.url, f.for].filter(Boolean).join(" \u00b7 "), f.own ? "for Daisy's own use" : ACCESS[f.access || "read"] + (f.read ? ", and read them" : "")], folderForm);
}

// musicForm connects Music Assistant, or changes how.
function musicForm(old) {
  const form = make("fieldset", "connect"), note = make("div", "address");
  note.setAttribute("role", "status");
  const url = textField(old?.url || "", "url"), token = textField("", "password");
  url.placeholder = "http://192.168.1.10:8095";
  if (old) token.placeholder = "unchanged";
  const save = () => busy(form, note, "Connecting\u2026", async () => {
    await sendJSON("api/connections/music", "PUT", { url: url.value.trim(), token: token.value });
    await showConnections("Music Assistant is connected.");
  });
  form.append(field("Address of Music Assistant", url), field("Access token", token),
    make("div", "address", "Make a token in Music Assistant, under Settings, Profile, Security. What is playing and what Daisy finds goes to the model."),
    make("div", "choice", button("Save", save, "approve"), button("Cancel", () => showConnections())), note);
  return make("li", "fetched", make("b", "", old ? "Change Music Assistant" : "Add Music Assistant"), form);
}

const musicItem = (m) => connectionItem({ ...m, name: "Music Assistant" }, "music", "Music Assistant", [m.url, "Daisy plays what you ask for in the chat"], musicForm);

// plexForm connects a Plex server, or changes how. The token comes from a sign-in
// on the site of Plex, and never passes through the page.
function plexForm(old) {
  const form = make("fieldset", "connect"), note = make("div", "address"), step = make("div", "choice");
  note.setAttribute("role", "status");
  const url = textField(old?.url || "", "url");
  url.placeholder = "http://192.168.1.10:32400";
  const signInto = () => busy(form, note, "Asking Plex\u2026", async () => {
    const { page } = await sendJSON("api/connections/plex/signin", "POST", { url: url.value.trim() });
    step.replaceChildren(linkTo("Open Plex to sign in", page));
    note.textContent = "Sign in there as the owner of the server. Then come back and tap Save.";
  });
  const save = () => busy(form, note, "Connecting\u2026", async () => {
    await sendJSON("api/connections/plex", "PUT", { url: url.value.trim() });
    await showConnections("Plex is connected.");
  });
  step.append(button(old ? "Sign in again" : "Sign in with Plex", signInto));
  form.append(field("Address of your Plex server", url), step,
    make("div", "address", "What is playing and what Daisy finds goes to the model."),
    make("div", "choice", button("Save", save, "approve"), button("Cancel", () => showConnections())), note);
  return make("li", "fetched", make("b", "", old ? "Change Plex" : "Add Plex"), form);
}

const plexItem = (p) => connectionItem({ ...p, name: "Plex" }, "plex", "Plex", [p.url, "Daisy plays what you ask for in the chat"], plexForm);

function showForm(form) {
  $("found").textContent = "Connections";
  $("hits").replaceChildren(form);
}

// connectionItem lists an account. The about lines say what it is, and more are
// buttons besides the usual ones.
function connectionItem(m, kind, title, about, form, ...more) {
  const logo = { mail: () => mailLogo(m.server), calendars: () => calendarLogo(m), documents: () => "", music: () => "", plex: () => "" }[kind]();
  const note = make("div", "address"), box = make("fieldset", "connect");
  const act = (text, run) => () => busy(box, note, text, run);
  const path = `api/connections/${kind}${["music", "plex"].includes(kind) ? "" : `/${encodeURIComponent(m.name)}`}`; // there is one of each of these
  const row = make("div", "choice");
  const remove = button("Remove", () => {
    row.replaceChildren(make("span", "", "Forget how to get in, and disconnect?"), button("Remove", act("Removing\u2026", async () => {
      await api(path, { method: "DELETE" });
      await showConnections(`${m.name} is removed.`);
    })), button("Cancel", () => row.replaceChildren(change, ...more, remove)));
  });
  const change = button("Change", () => showForm(form(m)));
  row.append(change, ...more, remove);
  box.append(row, note);
  const li = make("li", "fetched", titled({ mail: "mail", calendars: "calendar", documents: "page", music: "music", plex: "music" }[kind], title, logo), ...about.map((line) => make("span", "address", line)));
  if (m.problem) li.append(make("div", "", make("span", "state bad", m.problem)));
  li.append(box);
  return li;
}

const toYou = (text) => text.replaceAll(" I ", " you ").replace("tell me", "tells you").replace("my tap", "your tap");

function mailItem(m) {
  const may = m.access === "write" ? "Daisy can sort and write drafts" : "Daisy can only read";
  return connectionItem(m, "mail", `Mail ${m.name}`, [[m.user, m.server, m.for].filter(Boolean).join(" \u00b7 "),
    `${m.folders.join(", ")} \u00b7 ${may} \u00b7 looks ${toYou(CHECKS[m.check])}`], mailForm);
}

function calendarItem(c, _, all) {
  const taken = all.filter((o) => o.type === c.type && o.url === c.url && o.user === c.user).map((o) => o.calendar);
  const more = c.type === "caldav" ? [button("Add another from this account", () => showForm(calendarForm(null, c, taken)))] : [];
  const where = { caldav: [c.calendar, c.user, c.url], ics: ["link"], google: ["Google", c.id] }[c.type] || [];
  const may = c.access === "write" ? `Daisy can change it; ${toYou(ASKS[c.ask])}` : "Daisy can only read";
  return connectionItem(c, "calendars", `Calendar ${c.name}`, [[...where, c.for].filter(Boolean).join(" \u00b7 "), may], calendarForm, ...more);
}

function lockedItem(problem) {
  const form = make("fieldset", "connect"), note = make("div", "address");
  form.append(make("div", "choice", button("Start over", () => busy(form, note, "\u2026", async () => {
    await api("api/connections/reset", { method: "POST" });
    await showConnections("The old file is set aside. Add your accounts again.");
  }))), note);
  return make("li", "fetched", make("b", "", "Your connections cannot be opened"), make("div", "", make("span", "state bad", problem)),
    make("span", "address", "If the key file still exists, put it back and restart. Otherwise start over and enter your accounts again. The old file is kept."), form);
}

async function showConnections(news = "") {
  try {
    const { mail, calendars, documents, music, plex, locked, problem } = await api("api/connections");
    $("notify").hidden = true;
    $("found").textContent = news || "Connections. Passwords are kept encrypted and never shown.";
    const top = locked ? [lockedItem(problem)] : problem ? [make("li", "fetched", make("span", "state bad", problem))] : [make("li", "add choice", button("Add mail", () => showForm(mailForm(null)), "approve"), button("Add a calendar", () => showForm(calendarForm(null)), "approve"), button("Add a folder", () => showForm(folderForm(null)), "approve"), ...(music ? [] : [button("Add Music Assistant", () => showForm(musicForm(null)), "approve")]), ...(plex ? [] : [button("Add Plex", () => showForm(plexForm(null)), "approve")]))];
    $("hits").replaceChildren(...top, ...mail.map(mailItem), ...calendars.map(calendarItem), ...documents.map(folderItem), ...(music ? [musicItem(music)] : []), ...(plex ? [plexItem(plex)] : []), disclaimer());
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

$("connections").addEventListener("click", () => showConnections());

// personItem is someone the owner has let in, or had.
function personItem(p) {
  const note = make("div", "address"), box = make("fieldset", "connect"), row = make("div", "choice");
  const path = `api/people/${encodeURIComponent(p.id)}`;
  const act = (text, run) => () => busy(box, note, text, run);
  const sure = (question, yes, run) => () => row.replaceChildren(make("span", "", question), button(yes, act("\u2026", run)), button("Cancel", usual));
  const remove = sure("They cannot get in any more. What is kept of them stays until you erase it.", "Remove", async () => {
    await api(path, { method: "DELETE" });
    await showPeople(`${p.name} is removed.`);
  });
  const erase = sure("Erase their whole Daisy, with its backups here? This cannot be undone.", "Erase", async () => {
    await api(`${path}/data`, { method: "DELETE" });
    await showPeople(`Everything of ${p.name} is erased.`);
  });
  const back = act("\u2026", async () => {
    await sendJSON("api/people", "POST", { login: p.login, name: p.name });
    await showPeople(`${p.name} is back.`);
  });
  const usual = () => row.replaceChildren(...(p.removed_at ? [button("Let in again", back), button("Erase", erase)] : [button("Remove", remove)]));
  usual();
  box.append(row, note);
  const state = p.problem ? [make("div", "", make("span", "state bad", p.problem))] : [];
  return make("li", "fetched", make("b", "", p.name), make("div", "address", p.removed_at ? `${p.login} \u00b7 removed` : p.login), ...state, box);
}

function personForm() {
  const form = make("fieldset", "connect"), note = make("div", "address"), name = textField(""), login = textField("", "email");
  note.setAttribute("role", "status");
  login.placeholder = "anna@example.org";
  form.append(field("Name", name), field("Their Tailscale login", login), make("div", "choice", button("Add", () => busy(form, note, "\u2026", async () => {
    await sendJSON("api/people", "POST", { login: login.value, name: name.value });
    await showPeople(`${name.value.trim()} is let in, at the same address as you.`);
  }), "approve")), note);
  return make("li", "fetched", make("b", "", "Let someone in"), form);
}

async function showPeople(news = "") {
  try {
    const { people } = await api("api/people");
    $("notify").hidden = true;
    $("found").textContent = news || "People. Each has a Daisy of their own and sees nothing of yours.";
    $("hits").replaceChildren(personForm(), ...people.map(personItem));
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
}

$("people").addEventListener("click", () => showPeople());
api("api/me").then(({ owner }) => ($("people").hidden = !owner)).catch(() => {});

$("close").addEventListener("click", closeSearch);

function showMenu(open) {
  $("views").hidden = !open;
  $("menu").setAttribute("aria-expanded", String(open));
}
$("menu").addEventListener("click", () => showMenu($("views").hidden));
$("views").addEventListener("click", () => showMenu(false));
document.addEventListener("pointerdown", (event) => {
  if (!event.target.closest("#views, #menu")) showMenu(false);
});
document.addEventListener("keydown", (event) => {
  if (event.key !== "Escape") return;
  if ($("views").hidden) return closeSearch();
  showMenu(false);
  $("menu").focus();
});

function poll() {
  if (pending === null && !document.hidden) refresh().catch(drift);
}
document.addEventListener("visibilitychange", poll);

// tellZone says where this device's clock is when the page is opened or comes into
// view. A page that is just left open somewhere says nothing.
function tellZone() {
  if (!document.hidden) sendJSON("api/zone", "POST", { zone: zoneHere() }).catch(() => {});
}
document.addEventListener("visibilitychange", tellZone);
tellZone();
setInterval(poll, 10000);

refresh({ stick: true }).catch((err) => (statusLine.textContent = err.message));

// The theme is this device's own choice; auto follows the system.
const THEMES = ["auto", "light", "dark"];
function showTheme(theme) {
  document.documentElement.dataset.theme = theme;
  $("theme").textContent = `Theme: ${theme}`;
}
showTheme(THEMES.includes(localStorage.getItem("theme")) ? localStorage.getItem("theme") : "auto");
$("theme").addEventListener("click", () => {
  const next = THEMES[(THEMES.indexOf(document.documentElement.dataset.theme) + 1) % THEMES.length];
  localStorage.setItem("theme", next);
  showTheme(next);
});
