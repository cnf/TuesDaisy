"use strict";

const $ = (id) => document.getElementById(id);
const scroller = $("scroll"), input = $("input"), sendButton = $("send"), statusLine = $("status");

let messages = [];
let noted = []; // facts the assistant holds
let timers = [];
let pending = null; // text on its way to the server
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
  return li;
}

function aside(line) {
  const li = document.createElement("li");
  li.className = "noted";
  li.textContent = line;
  return li;
}

function timerText(t, due) {
  const at = new Date(due);
  const what = t.kind === "check" ? "Check" : "Reminder";
  const state = t.status === "pending" ? "" : ` (${t.status})`;
  return `⏰ ${what} ${day(at)} ${clock(at)}: ${t.text}${state}`;
}

function draw({ stick = false } = {}) {
  const key = JSON.stringify([messages.map((m) => m.id), noted.map((n) => n.id), timers.map((t) => t.id + t.status), pending, hasMore]);
  if (key === drawn) return;
  drawn = key;
  const atBottom = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 40;
  const items = [];
  let last = "";
  const since = messages.length ? new Date(messages[0].at) : null;
  // Every timer shows where it was set, so none is set unseen.
  const asides = noted.concat(timers.map((t) => ({ ...t, timer: t.at, at: t.created_at })));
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
    items.push(m.role ? bubble(m, label(clock(at), m)) : aside(m.timer ? timerText(m, m.timer) : `Remembered: ${m.text}`));
  }
  if (pending !== null) items.push(bubble({ role: "user", content: pending }, "sending"));
  $("log").replaceChildren(...items);
  $("older").hidden = !hasMore;
  if (stick || atBottom) scroller.scrollTop = scroller.scrollHeight;
}

// refresh picks up what other devices said, and what was forgotten.
async function refresh(options) {
  const body = await api("api/messages");
  const latest = body.messages;
  // Keep older pages only if they still join up with the newest one.
  const join = latest.length ? messages.findIndex((m) => m.id === latest[0].id) : -1;
  const older = join > 0 ? messages.slice(0, join) : [];
  if (!older.length) hasMore = body.more;
  messages = older.concat(latest);
  noted = body.noted;
  timers = body.timers;
  const waiting = timers.filter((t) => t.status === "pending").length;
  $("timers").textContent = waiting ? `Timers (${waiting})` : "Timers";
  $("gauge").value = body.fill;
  $("gauge").title = `${Math.round(body.fill * 100)}% full; tidied up when full`;
  draw(options);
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

$("compose").addEventListener("submit", async (event) => {
  event.preventDefault();
  const content = input.value;
  if (!content.trim() || sendButton.disabled) return;
  closeSearch();
  sendButton.disabled = true;
  pending = content;
  const known = new Set(messages.map((m) => m.id));
  input.value = "";
  statusLine.textContent = "Thinking…";
  draw({ stick: true });
  try {
    const body = await api("api/messages", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ content }),
    });
    pending = null;
    const forgot = body.forgot.messages + body.forgot.notes + body.forgot.events + body.forgot.timers;
    if (forgot) messages = []; // drop erased items from older pages too
    statusLine.textContent = forgot
      ? `Erased ${body.forgot.messages} messages, ${body.forgot.notes} notes, ${body.forgot.events} events and ${body.forgot.timers} timers.`
      : "";
    await refresh({ stick: true }).catch(() => {
      messages.push(body.user, body.reply);
      draw({ stick: true });
    });
  } catch (err) {
    pending = null;
    const gone = err.body?.forgot;
    if (gone && gone.messages + gone.notes + gone.events + gone.timers) messages = [];
    statusLine.textContent = `No reply: ${err.message}`;
    await refresh({ stick: true }).catch(() => draw());
    // Give the text back only if the server never logged it.
    if (!err.body?.user && !messages.some((m) => !known.has(m.id) && m.role === "user" && m.content === content)) input.value = content;
  } finally {
    sendButton.disabled = false;
  }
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
  scroller.hidden = false;
}

$("search").addEventListener("submit", async (event) => {
  event.preventDefault();
  const q = $("query").value.trim();
  if (!q) return closeSearch();
  $("notify").hidden = true;
  try {
    const { messages: hits } = await api(`api/search?q=${encodeURIComponent(q)}`);
    $("found").textContent = hits.length ? `${hits.length} found, newest first` : "Nothing found";
    $("hits").replaceChildren(...hits.map((m) => bubble(m, label(`${day(new Date(m.at))} ${clock(new Date(m.at))}`, m))));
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
  const link = document.createElement("a");
  link.href = /^https?:\/\//i.test(f.url) ? f.url : "#";
  link.target = "_blank";
  link.rel = "noreferrer noopener";
  link.textContent = f.title || f.url;
  const address = document.createElement("span");
  address.className = "address";
  address.textContent = f.error ? `${f.url} (failed: ${f.error})` : f.url;
  const from = document.createElement("button");
  from.type = "button";
  from.className = "time";
  const at = new Date(f.at);
  from.textContent = `${day(at)} ${clock(at)} · ${f.message.slice(0, 80)}`;
  from.addEventListener("click", () => showMessage(f.message_id).catch((err) => (statusLine.textContent = err.message)));
  li.append(link, address, from);
  return li;
}

$("links").addEventListener("click", async () => {
  try {
    $("notify").hidden = true;
    const { fetches } = await api("api/fetches");
    $("found").textContent = fetches.length ? "Pages fetched, newest first" : "No pages fetched yet";
    $("hits").replaceChildren(...fetches.map(fetched));
    scroller.hidden = true;
    $("results").hidden = false;
  } catch (err) {
    statusLine.textContent = err.message;
  }
});

function timerItem(t) {
  const li = document.createElement("li");
  li.className = "fetched";
  const text = document.createElement("span");
  text.textContent = timerText(t, t.at);
  const set = document.createElement("span");
  set.className = "address";
  const made = new Date(t.created_at);
  set.textContent = `set ${day(made)} ${clock(made)}${t.depth ? ", by the assistant's own check" : ""}`;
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

async function showTimers() {
  try {
    const { timers: all } = await api("api/timers");
    const waiting = all.filter((t) => t.status === "pending").sort((a, b) => new Date(a.at) - new Date(b.at));
    const past = all.filter((t) => t.status !== "pending").reverse().slice(0, 50);
    $("found").textContent = waiting.length ? `${waiting.length} waiting` : "No timers waiting";
    $("hits").replaceChildren(...waiting.concat(past).map(timerItem));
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
      throw new Error("needs HTTPS (see the README), and on iPhone the page added to the home screen");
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

$("close").addEventListener("click", closeSearch);
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape") closeSearch();
});

function poll() {
  if (pending === null && !document.hidden) refresh().catch(() => {});
}
document.addEventListener("visibilitychange", poll);
setInterval(poll, 10000);

refresh({ stick: true }).catch((err) => (statusLine.textContent = err.message));
