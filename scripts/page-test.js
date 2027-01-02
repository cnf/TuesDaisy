// Loads the whole app.js against a stand-in for the page and the server, with a
// clock of its own. It cannot tell how things look.
"use strict";
process.env.TZ = "Europe/Brussels";
const fs = require("fs"), path = require("path"), vm = require("vm"), assert = require("assert");
const source = fs.readFileSync(path.join(__dirname, "../internal/server/static/app.js"), "utf8");
const HEIGHT = 600, MESSAGE = 100;
const TOP = 28; // the date and a gap are above the first message of a day

class Node {
  constructor(tag) {
    Object.assign(this, { tag, kids: [], on: {}, attrs: {}, className: "", dataset: {}, value: "", hidden: false });
    this.style = { setProperty() {} };
    this.classList = { toggle() {}, add() {}, remove() {} };
  }
  get children() { return this.kids.filter((k) => k instanceof Node); }
  get firstChild() { return this.kids[0] ?? null; }
  append(...x) { this.kids.push(...x); }
  replaceChildren(...x) { this.kids = x; }
  addEventListener(name, f) { (this.on[name] ??= []).push(f); }
  fire(name, event = {}) { for (const f of this.on[name] || []) f({ preventDefault() {}, ...event }); }
  setAttribute(k, v) { this.attrs[k] = v; }
  getAttribute(k) { return this.attrs[k] ?? null; }
  toggleAttribute() {}
  focus() {}
  querySelectorAll() { return []; }
  set textContent(v) { this.kids = [v]; }
  get textContent() { return this.kids.map((k) => (k instanceof Node ? k.textContent : String(k))).join("|"); }
  get size() { return this.className.startsWith("message") ? MESSAGE : 20; }
}

// open starts the page. Server and storage are shared by what is passed in.
function open(server, clock, storage = {}) {
  const ids = {}, el = (id) => (ids[id] ??= new Node(id)), polls = [];
  const log = el("log"), scroller = el("scroll");
  let top = 0;
  const total = () => log.children.reduce((sum, li) => sum + li.size, 0);
  const whole = () => total() + (parseFloat(el("room").style.height) || 0);
  Object.defineProperties(scroller, {
    clientHeight: { get: () => HEIGHT },
    scrollHeight: { get: () => Math.max(HEIGHT, whole()) },
    scrollTop: { get: () => top, set: (v) => (top = Math.max(0, Math.min(v, whole() - HEIGHT))) },
  });
  const place = (li) => log.children.slice(0, log.children.indexOf(li)).reduce((sum, one) => sum + one.size, 0) - top;
  log.getBoundingClientRect = () => ({ bottom: total() - top });
  el("log").replaceChildren = (...items) => {
    log.kids = items;
    for (const li of items) li.getBoundingClientRect = () => ({ top: place(li) });
  };
  class Clock extends Date {
    constructor(...args) { super(...(args.length ? args : [clock.now])); }
    static now() { return clock.now; }
  }
  const document = Object.assign(new Node("document"), { getElementById: el, createElement: (t) => new Node(t), createElementNS: (_, t) => new Node(t), querySelector: () => null, documentElement: { dataset: {} } });
  const context = {
    document, URL, Date: Clock, console, crypto: globalThis.crypto, setTimeout, navigator: {},
    setInterval: (f) => polls.push(f), matchMedia: () => ({ matches: true, addEventListener() {} }),
    ResizeObserver: class { observe() {} },
    localStorage: { getItem: (k) => storage[k] ?? null, setItem: (k, v) => (storage[k] = v) },
    fetch: async (url, options) => {
      const [status, body] = server.answer(url, options, clock.now);
      return { ok: status === 200, status, json: async () => JSON.parse(JSON.stringify(body)) };
    },
  };
  context.window = context.self = context;
  vm.runInNewContext(source, context);
  const wait = () => new Promise((done) => setTimeout(done, 10));
  return {
    el, scroller, wait,
    at: async (time) => { clock.now = Date.parse(time); polls.forEach((f) => f()); await wait(); },
    touch: () => document.fire("keydown", { key: "a" }),
    send: async (text) => { el("input").value = text; el("compose").fire("submit"); await wait(); },
    where: (text) => { const li = log.children.find((one) => one.textContent.includes(text)); return li && place(li); },
    end: () => total() - top,
  };
}

function newServer() {
  const s = { messages: [], seen: null, down: false, open: "" };
  s.add = (role, content, time) => s.messages.push({ id: `m${s.messages.length}`, role, content, at: new Date(time).toISOString() });
  s.answer = (url, options, now) => {
    if (url === "api/seen") {
      s.seen = { at: JSON.parse(options.body).at, on: new Date(now).toISOString() };
      return [200, { seen: s.seen }];
    }
    if (url === "api/messages" && options) {
      const m = JSON.parse(options.body);
      s.add("user", m.content, now);
      s.received = [m.key];
      if (s.down) { s.open = s.messages.at(-1).id; return [502, { error: "down", user: {} }]; }
      s.add("assistant", `re: ${m.content}`, now + 1);
      return [200, { forgot: null }];
    }
    if (url === "api/messages") {
      const waiting = { answering: false, received: s.received || [], unanswered: s.open || undefined };
      return [200, { messages: s.messages, more: false, noted: [], timers: s.messages.slice(0, 1).map((m) => ({ id: "t1", status: "pending", text: "tea", at: m.at, created_at: m.at })), proposals: [], fill: 0.3, waiting, seen: s.seen }];
    }
    if (url === "api/todos") return [200, { todos: s.todos }];
    if (url === "api/connections") return [200, { mail: [], documents: [], calendars: s.calendars || [], music: s.music, plex: s.plex }];
    if (url === "api/connections/plex/signin") {
      s.asked = JSON.parse(options.body);
      return [200, { page: "https://app.plex.tv/auth#?code=abc" }];
    }
    if (url === "api/connections/music" || url === "api/connections/plex") {
      s.saved = [options.method, options.body && JSON.parse(options.body)];
      return [200, {}];
    }
    if (url === "api/connections/calendars/find") {
      s.asked = JSON.parse(options.body);
      return [200, { calendars: [{ name: "Family" }, { name: "Work" }] }];
    }
    if (url === "api/proposals") return [200, { proposals: s.proposals }];
    if (url === "api/fetches") return [200, { fetches: s.fetches }];
    if (url === "api/music") {
      if (options) (s.pressed ??= []).push(JSON.parse(options.body));
      return [200, { playing: s.playing || [] }];
    }
    if (url === "api/services") return [200, { services: s.services }];
    if (url === "api/places") return [200, { places: s.places }];
    return [200, { choice: null, cards: s.cards || [] }];
  };
  return s;
}

function evening() {
  const server = newServer();
  for (let i = 0; i < 10; i++) server.add(i % 2 ? "assistant" : "user", `old ${i}.`, `2026-12-30T21:0${i}:00+01:00`);
  return server;
}

const near = (got, want, why) => assert(Math.abs(got - want) < 15, `${why}: ${got}, not ${want}`);

async function day() {
  const server = evening(), clock = { now: Date.parse("2026-12-30T21:10:00+01:00") }, storage = {};
  const page = open(server, clock, storage);
  await page.wait();
  assert.equal(page.el("status").textContent, "");
  assert.equal(page.el("timers").textContent, "Timers (1)");
  near(page.end(), HEIGHT, "loads at the newest message");
  await page.at("2026-12-30T22:05:00+01:00");
  near(page.end(), HEIGHT, "stays for an hour");
  await page.at("2026-12-30T23:40:00+01:00");
  near(page.end(), HEIGHT / 2, "halfway after two and a half");
  page.touch();
  await page.send("late");
  near(page.where("late"), HEIGHT / 2, "carries on below the old ones");
  // The brief comes while the page is closed.
  server.add("assistant", "brief", "2026-12-31T10:00:00+01:00");
  clock.now = Date.parse("2026-12-31T10:30:00+01:00");
  const morning = open(server, clock, storage);
  await morning.wait();
  near(morning.where("brief"), TOP, "the brief is at the top");
  assert(morning.where("re: late") < 0, "the evening is off the screen");
  // Reading back holds still, also when it is quiet for long.
  morning.scroller.scrollTop = 100;
  for (const time of ["11:00", "11:50", "12:40", "13:30", "14:20"]) await morning.at(`2026-12-31T${time}:00+01:00`);
  near(morning.scroller.scrollTop, 100, "reading");
}

async function holds() {
  const server = evening(), clock = { now: Date.parse("2026-12-30T21:10:00+01:00") };
  const page = open(server, clock);
  await page.wait();
  page.el("input").value = "a draft";
  await page.at("2026-12-31T09:00:00+01:00");
  near(page.end(), HEIGHT, "a draft keeps it");
  page.el("input").value = "";
  page.touch();
  server.down = true;
  await page.send("failing");
  await page.at("2026-12-31T20:00:00+01:00");
  near(page.where("failing"), TOP, "what failed stays");
  assert(page.el("log").textContent.includes("No reply"));
}

async function otherDevice() {
  const server = evening(), clock = { now: Date.parse("2026-12-30T21:10:00+01:00") };
  await open(server, clock).wait();
  assert(server.seen, "the server was told");
  clock.now = Date.parse("2026-12-31T09:00:00+01:00");
  const phone = open(server, clock);
  await phone.wait();
  near(phone.end(), 0, "an empty page");
  // One that comes while nobody is there is not taken as seen.
  await phone.at("2026-12-31T09:20:00+01:00");
  server.add("assistant", "reminder", "2026-12-31T09:30:00+01:00");
  await phone.at("2026-12-31T09:31:00+01:00");
  await phone.at("2026-12-31T18:00:00+01:00");
  near(phone.where("reminder"), TOP, "not seen yet");
  phone.touch();
  await phone.at("2026-12-31T18:01:00+01:00");
  await phone.at("2026-12-31T23:00:00+01:00");
  near(phone.end(), 0, "seen, and gone");
}

// A day on a list ends at 04:00 too.
async function lists() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T03:00:00+01:00") };
  const item = (id, text, due) => ({ id, list: "todo", text, due, created_at: "2026-12-30T12:00:00Z" });
  server.todos = [item("i1", "plumber", "2026-12-30"), item("i2", "milk"), { ...item("i3", "bread"), done_at: "2026-12-30T13:00:00Z" }];
  const page = open(server, clock);
  await page.wait();
  const show = async () => {
    page.el("todos").fire("click");
    await page.wait();
    assert.equal(page.el("status").textContent, "");
    assert.equal(page.el("found").textContent, "2 to do");
    return page.el("hits").textContent;
  };
  const night = await show();
  assert(night.includes("by 2026-12-30") && !night.includes("overdue"), `not overdue before 04:00: ${night}`);
  assert(night.includes("milk") && night.includes("bread"), night);
  clock.now = Date.parse("2026-12-31T05:00:00+01:00");
  const morning = await show();
  assert(morning.includes("overdue, by 2026-12-30"), `overdue after 04:00: ${morning}`);
}

async function places() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  server.places = [{ id: "l1", name: "Atomium", country: "Belgium", lat: 50.9, lon: 4.3, visited: "2026-12-01" }, { id: "l2", name: "Leakey's", country: "United Kingdom", area: "Inverness", lat: 57.4, lon: -4.2, notes: "old books" }];
  const page = open(server, clock);
  await page.wait();
  page.el("places").fire("click");
  await page.wait();
  assert.equal(page.el("status").textContent, "");
  assert.equal(page.el("found").textContent, "1 to see, 1 seen");
  const text = page.el("hits").textContent;
  assert(text.indexOf("Leakey's") < text.indexOf("Atomium") && text.includes("old books"), text);
}

async function parcel() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  server.cards = [{ id: "b1-in_transit", kind: "parcel", title: "keyboard", text: "on its way, expected Mon 4 Jan", expires_at: "2027-03-01T00:00:00Z", parcel: { step: 2, number: "ZZ12345", courier: "zz-post", last: "Sorted", last_time: "2026-12-31 09:00" } },
    { id: "b2-linked", kind: "parcel", title: "books", text: "not followed", expires_at: "2027-03-01T00:00:00Z", parcel: { step: 0, number: "ZZ9", courier: "Near Post", link: "https://post.test/ZZ9" } }];
  const page = open(server, clock);
  await page.wait();
  const text = page.el("deck").textContent;
  for (const part of ["keyboard", "expected Mon 4 Jan", "Sorted", "2026-12-31 09:00", "zz-post · ZZ12345", "Track at Near Post"]) assert(text.includes(part), `${part}: ${text}`);
}

// Every kind of service has a group, or it would be missing from the page.
async function services() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  const ids = [...source.match(/const kinds = \{([^}]*)\}/)[1].matchAll(/(\w+): "/g)].map((m) => m[1]);
  assert(ids.includes("packy") && ids.includes("model"), ids.join());
  server.services = [...ids, "calendar Work"].reverse().map((id) => ({ id, name: `<${id}>`, for: "x", on: id !== "ship24", today: 0, month: 0, setting: "KEY" }));
  const page = open(server, clock);
  await page.wait();
  page.el("services").fire("click");
  await page.wait();
  assert.equal(page.el("status").textContent, "");
  const text = page.el("hits").textContent;
  for (const s of server.services) assert.equal(text.split(s.name).length, 2, `${s.name} is there once: ${text}`);
  const order = ["Calendars and mail", "<calendar Work>", "Travel and places", "<flightbyte>", "Parcels", "<packy>", "<ship24>", "Not set up", "Home and devices"].map((part) => text.indexOf(part));
  assert(order.every((at, i) => at >= 0 && (!i || at > order[i - 1])), `${order}: ${text}`);
}

// A second calendar of an account needs no password, and the first is not offered.
async function sameAccount() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  server.calendars = [{ name: "family", type: "caldav", url: "https://caldav.icloud.com", user: "me@x.test", calendar: "Family", for: "us", access: "write", ask: "always" }];
  const page = open(server, clock);
  await page.wait();
  page.el("connections").fire("click");
  await page.wait();
  const find = (node, text) => (node.tag === "button" && node.textContent === text ? node : node.children.map((kid) => find(kid, text)).find(Boolean));
  find(page.el("hits"), "Add another from this account").fire("click");
  await page.wait();
  assert.deepEqual(server.asked, { name: "", type: "caldav", url: "https://caldav.icloud.com", user: "me@x.test", secret: "" });
  const text = page.el("hits").textContent;
  assert(text.includes("Now choose the calendar") && text.includes("Work") && !text.includes("Family"), text);
}

// Music Assistant is added once, and then shown with its address.
async function music() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  const page = open(server, clock);
  await page.wait();
  page.el("connections").fire("click");
  await page.wait();
  const hits = page.el("hits");
  const find = (node, fits) => (fits(node) ? node : node.children.map((kid) => find(kid, fits)).find(Boolean));
  const press = (text) => find(hits, (n) => n.tag === "button" && n.textContent === text).fire("click");
  press("Add Music Assistant");
  find(hits, (n) => n.tag === "input" && n.type === "url").value = " http://music:8095 ";
  find(hits, (n) => n.tag === "input" && n.type === "password").value = "abc";
  server.music = { url: "http://music:8095" };
  press("Save");
  await page.wait();
  assert.deepEqual(server.saved, ["PUT", { url: "http://music:8095", token: "abc" }]);
  assert(hits.textContent.includes("http://music:8095") && !hits.textContent.includes("Add Music Assistant"), hits.textContent);
  press("Remove");
  press("Remove");
  await page.wait();
  assert.equal(server.saved[0], "DELETE");
  assert.equal(page.el("status").textContent, "");
}

// Plex is signed in to on its own site, so the page never has a token.
async function plex() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  const page = open(server, clock);
  await page.wait();
  page.el("connections").fire("click");
  await page.wait();
  const hits = page.el("hits");
  const find = (node, fits) => (fits(node) ? node : node.children.map((kid) => find(kid, fits)).find(Boolean));
  const press = (text) => find(hits, (n) => n.tag === "button" && n.textContent === text).fire("click");
  press("Add Plex");
  find(hits, (n) => n.tag === "input" && n.type === "url").value = " http://plex:32400 ";
  press("Sign in with Plex");
  await page.wait();
  assert.deepEqual(server.asked, { url: "http://plex:32400" });
  assert.equal(find(hits, (n) => n.tag === "a").href, "https://app.plex.tv/auth#?code=abc");
  server.plex = { url: "http://plex:32400" };
  press("Save");
  await page.wait();
  assert.deepEqual(server.saved, ["PUT", { url: "http://plex:32400" }]);
  assert(hits.textContent.includes("http://plex:32400") && !hits.textContent.includes("Add Plex"), hits.textContent);
  press("Remove");
  press("Remove");
  await page.wait();
  assert.equal(server.saved[0], "DELETE");
  assert.equal(page.el("status").textContent, "");
}

// The weather is one line until it is tapped, and the device remembers which.
async function weather() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") }, kept = {};
  server.cards = [{ id: "k1", kind: "note", title: "Ghent", text: "Light rain", as_of: "2026-12-31T10:50:00Z", expires_at: "2026-12-31T18:00:00Z", weather: { sky: "rain", temp: 7, high: 9, low: 4 } }];
  let page = open(server, clock, kept);
  await page.wait();
  const sky = () => page.el("sky"), tap = () => sky().children[0].fire("click");
  assert(sky().className === "w-rain folded" && ["7°", "Light rain", "↑9° ↓4°"].every((part) => sky().textContent.includes(part)), sky().textContent);
  assert(!sky().textContent.includes("as of"), sky().textContent);
  tap();
  assert(sky().className === "w-rain" && sky().textContent.includes("as of"), sky().textContent);
  page = open(server, clock, kept);
  await page.wait();
  assert.equal(sky().className, "w-rain", "still in full after a reload");
  tap();
  assert.equal(sky().className, "w-rain folded");
}

// What is on is a slim row, and opens to the cover with all buttons, one at a time.
async function playing() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  server.playing = [{ id: "k", name: "Kitchen", state: "playing", title: "Blue", artist: "Someone", album: "", volume: 98, cover: "abc" }, { id: "a", name: "Amp", state: "paused", title: "", artist: "", album: "", volume: -1 }];
  const page = open(server, clock);
  await page.wait();
  const cards = () => page.el("playing").children;
  const find = (node, fits) => (fits(node) ? node : node.children.map((kid) => find(kid, fits)).find(Boolean));
  const press = (card, label) => find(card, (n) => n.attrs["aria-label"] === label).fire("click");
  const unfold = (card) => find(card, (n) => n.className === "unfold").fire("click");
  const kinds = () => cards().map((c) => c.className).join();
  assert.equal(kinds(), "record slim,record slim");
  assert(["Blue", "Someone", "Kitchen"].every((part) => cards()[0].textContent.includes(part)), cards()[0].textContent);
  assert.equal(find(cards()[0], (n) => n.tag === "img").src, "api/music/cover/abc");
  assert(cards()[1].textContent.includes("Amp · paused") && !find(cards()[1], (n) => n.tag === "img"), cards()[1].textContent);
  press(cards()[1], "Play");
  unfold(cards()[1]);
  assert.equal(kinds(), "record slim,record full");
  assert(!find(cards()[1], (n) => n.tag === "input"), "no volume that cannot be set");
  unfold(cards()[0]);
  assert.equal(kinds(), "record full,record slim");
  press(cards()[0], "Next");
  const slider = find(cards()[0], (n) => n.tag === "input");
  slider.fire("pointerdown");
  server.playing = [{ ...server.playing[0], title: "Green" }, server.playing[1]];
  await page.at("2026-12-31T12:00:10+01:00");
  assert.equal(find(cards()[0], (n) => n.tag === "input"), slider, "not taken from under the finger");
  slider.value = "40";
  slider.fire("pointerup");
  slider.fire("change");
  await page.at("2026-12-31T12:00:20+01:00");
  assert(kinds() === "record full,record slim" && cards()[0].textContent.includes("Green"), cards()[0].textContent);
  assert.deepEqual(server.pressed, [{ id: "a", action: "play" }, { id: "k", action: "next" }, { id: "k", action: "volume", volume: 40 }]);
  press(cards()[0], "Make it small again");
  assert.equal(kinds(), "record slim,record slim");
  server.playing = [{ ...server.playing[0], hidden: true }, server.playing[1]];
  await page.at("2026-12-31T12:00:25+01:00");
  assert(kinds() === "record slim,hidden-music" && cards()[1].textContent.includes("Show music: Kitchen"), cards()[1].textContent);
  find(cards()[1], (n) => n.className === "unhide").fire("click");
  await page.wait();
  assert.deepEqual(server.pressed.at(-1), { id: "k", action: "show" });
  server.playing = [];
  await page.at("2026-12-31T12:00:30+01:00");
  assert.equal(cards().length, 0, "gone once it stops");
  assert.equal(page.el("status").textContent, "");
}

// Logs opens with the approvals, and has the links beside them.
async function logs() {
  const server = evening(), clock = { now: Date.parse("2026-12-31T12:00:00+01:00") }, at = "2026-12-31T10:00:00Z";
  server.proposals = [{ id: "p1", status: "approved", text: "Add to family: dinner", decided_at: at, expires_at: at }];
  server.fetches = [{ url: "https://x.test/", title: "A page", at, message: "look", message_id: "m0" }];
  const page = open(server, clock);
  await page.wait();
  page.el("logs").fire("click");
  await page.wait();
  const hits = page.el("hits"), tab = (name) => hits.children[0].children.find((b) => b.textContent === name);
  assert(hits.textContent.includes("dinner") && !hits.textContent.includes("A page"), hits.textContent);
  assert.equal(tab("Approvals").getAttribute("aria-pressed"), "true");
  tab("Links").fire("click");
  await page.wait();
  assert(hits.textContent.includes("A page") && !hits.textContent.includes("dinner"), hits.textContent);
  assert.equal(tab("Links").getAttribute("aria-pressed"), "true");
  assert.equal(page.el("status").textContent, "");
}

// Only a chat in which nothing was ever said has the line for who is new.
async function newcomer() {
  const clock = { now: Date.parse("2026-12-31T12:00:00+01:00") };
  const page = open(newServer(), clock);
  page.el("welcome").hidden = true; // as in index.html
  await page.wait();
  assert.equal(page.el("status").textContent, "");
  assert.equal(page.el("welcome").hidden, false, "a new user is welcomed");
  await page.send("hello");
  assert.equal(page.el("welcome").hidden, true, "gone once they write");
  const known = open(evening(), { now: Date.parse("2027-01-02T12:00:00+01:00") });
  await known.wait();
  assert.equal(known.el("welcome").hidden, true, "not on a fresh page in the morning");
}

process.on("unhandledRejection", (err) => { console.error(err); process.exit(1); });
(async () => {
  await day();
  await holds();
  await otherDevice();
  await lists();
  await places();
  await parcel();
  await services();
  await sameAccount();
  await logs();
  await music();
  await plex();
  await weather();
  await playing();
  await newcomer();
  console.log("Page: loads, makes room and shows lists, places, parcels and services as it should.");
})();
