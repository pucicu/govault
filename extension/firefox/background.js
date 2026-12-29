// GoVault background page: the one place that talks to the native host
// (govault-nm). The popup and the page scripts send it requests with
// browser.runtime.sendMessage; it forwards them over a single native port
// and resolves each reply by its id. See docs/browser-extension.md.
"use strict";

const HOST = "dev.govault.browser";
const TIMEOUT_MS = 30000;
// Touch ID and the master password wait for the user.
const UNLOCK_TIMEOUT_MS = 180000;
// The host waits up to 70 s for a sync of its own.
const SYNC_TIMEOUT_MS = 90000;

let port = null;
let lastRestart = 0;
let nextId = 1;
const pending = new Map();

// ---- Toolbar icon ----
//
// The icon shows a padlock while the vault is locked. The host reports
// every change, also those the extension did not ask for (the app locked,
// the idle timer ran out). Without a host the vault is locked.

const ICON_SIZES = [16, 32];

function showLocked(locked) {
  const name = locked ? "govault-locked" : "govault";
  const path = {};
  for (const size of ICON_SIZES) {
    path[size] = `icons/${name}-${size}.png`;
  }
  browser.action.setIcon({ path }).catch(() => {});
  browser.action.setTitle({ title: locked ? t("iconLocked") : "GoVault" }).catch(() => {});
}

function failAll(message) {
  for (const { reject, timer } of pending.values()) {
    clearTimeout(timer);
    reject(new Error(message));
  }
  pending.clear();
}

function connect() {
  if (port) {
    return port;
  }
  port = browser.runtime.connectNative(HOST);
  port.onMessage.addListener((msg) => {
    if (msg.event === "state") {
      showLocked(Boolean(msg.result && msg.result.locked));
      return;
    }
    if (msg.result && typeof msg.result.locked === "boolean") {
      showLocked(msg.result.locked);
    }
    const entry = pending.get(msg.id);
    if (!entry) {
      return;
    }
    pending.delete(msg.id);
    clearTimeout(entry.timer);
    if (msg.error) {
      const err = new Error(msg.error.message || msg.error.code);
      err.code = msg.error.code;
      entry.reject(err);
    } else {
      entry.resolve(msg.result);
    }
  });
  let answered = false;
  port.onMessage.addListener(() => {
    answered = true;
  });
  port.onDisconnect.addListener((p) => {
    // The host ended: it was not installed, crashed, was updated or
    // Firefox closed the port. Whatever it had unlocked is locked now.
    const reason = (p && p.error && p.error.message) || "GoVault host disconnected";
    port = null;
    failAll(reason);
    showLocked(true);
    // A host that worked before is started again, so that the icon keeps
    // following the app. One that never answered is not retried.
    if (answered && Date.now() - lastRestart > 30000) {
      lastRestart = Date.now();
      setTimeout(() => request("ping").catch(() => {}), 2000);
    }
  });
  return port;
}

// request sends one request to the host and resolves with its result.
function request(type, params = {}) {
  return new Promise((resolve, reject) => {
    const id = nextId++;
    const timer = setTimeout(() => {
      pending.delete(id);
      reject(new Error("GoVault host did not answer"));
    }, type === "unlock" ? UNLOCK_TIMEOUT_MS : type === "sync" ? SYNC_TIMEOUT_MS : TIMEOUT_MS);
    pending.set(id, { resolve, reject, timer });
    try {
      connect().postMessage({ ...params, id, type });
    } catch (err) {
      pending.delete(id);
      clearTimeout(timer);
      reject(err);
    }
  });
}

async function activeTab() {
  const [tab] = await browser.tabs.query({ active: true, currentWindow: true });
  return tab;
}

function codedError(code, message) {
  const err = new Error(message);
  err.code = code;
  return err;
}

const t = (key, subs) => browser.i18n.getMessage(key, subs) || key;

// Start the host with the browser, so that the icon follows the app's
// unlock at once. The host is not installed: the icon stays locked.
showLocked(true);
request("ping").catch(() => {});

// pageOf checks that tab shows a web page and returns its address.
function pageOf(tab) {
  const page = new URL((tab && tab.url) || "about:blank");
  if (page.protocol !== "https:" && page.protocol !== "http:") {
    throw codedError("not_fillable", t("errorNotFillable"));
  }
  return page;
}

function isLocal(page) {
  return page.hostname === "localhost" || page.hostname === "127.0.0.1" || page.hostname === "[::1]";
}

// ---- Frames ----
//
// Fills go to every frame of the tab that may take them (frames.js), one
// frame at a time, so a frame that cannot be scripted does not stop the
// others. Frame addresses come from Firefox (webNavigation), not from the
// frames themselves.

async function framesOf(tab, kind) {
  let frames;
  try {
    frames = await browser.webNavigation.getAllFrames({ tabId: tab.id });
  } catch {
    frames = null;
  }
  if (!frames || frames.length === 0) {
    frames = [{ frameId: 0, url: tab.url }];
  }
  // The top frame first: it is where the user looks.
  frames.sort((a, b) => (a.frameId === 0 ? -1 : b.frameId === 0 ? 1 : 0));
  return frames.filter((f) => globalThis.govaultFrameAllowed(kind, tab.url, f.url));
}

// inFrame injects the fill script into one frame and runs func there
// with the frame's origin first; it returns undefined if it cannot.
async function inFrame(tab, frame, func, ...args) {
  const target = { tabId: tab.id, frameIds: [frame.frameId] };
  try {
    await browser.scripting.executeScript({ target, files: ["fields.js", "fill.js"] });
    const [res] = await browser.scripting.executeScript({ target, func, args: [new URL(frame.url).origin, ...args] });
    return res ? res.result : undefined;
  } catch {
    return undefined;
  }
}

function insecure(url) {
  const u = new URL(url);
  return u.protocol === "http:" && !isLocal(u);
}

// fill puts item's values into the login forms of the active tab. Each
// frame gets them only if the host finds that item matches the frame's
// own address, so a login never reaches another site's frame.
async function fill(item) {
  const tab = await activeTab();
  pageOf(tab);
  const frames = await framesOf(tab, "login");
  const filled = new Set();
  const notes = new Set();
  let sawFields = false;
  let sawInsecure = false;
  for (const frame of frames) {
    const fields = await inFrame(tab, frame, (origin) => globalThis.__govaultFill.detect(origin));
    if (!fields || !(fields.username || fields.password || fields.totp)) {
      continue;
    }
    sawFields = true;
    if (fields.password && insecure(frame.url)) {
      // Anyone on the network could read a password sent over plain HTTP.
      sawInsecure = true;
      continue;
    }
    const values = {};
    let matches = true;
    for (const field of ["username", "password", "totp"]) {
      if (!fields[field]) {
        continue;
      }
      try {
        values[field] = (await request("secret", { item, url: frame.url, field })).value;
      } catch (err) {
        if (err.code === "reprompt" || err.code === "hidden") {
          notes.add(err.message);
          continue;
        }
        if (err.code === "not_found") {
          matches = false;
          break;
        }
        throw err;
      }
    }
    if (!matches) {
      continue;
    }
    const done = await inFrame(tab, frame, (origin, v) => globalThis.__govaultFill.fill(origin, v), values);
    for (const f of done || []) {
      filled.add(f);
    }
  }
  if (filled.size === 0) {
    if (sawInsecure) {
      throw codedError("insecure", t("errorInsecure"));
    }
    throw codedError("no_fields", t(sawFields ? "errorOtherSite" : "errorNoFields"));
  }
  return { filled: [...filled], notes: [...notes] };
}

// pageURLs are the addresses of the tab and its web frames, for listing
// the logins of embedded sign-in frames too.
async function pageURLs() {
  const tab = await activeTab();
  const urls = new Set();
  if (tab && /^https?:/.test(tab.url || "")) {
    urls.add(tab.url);
    for (const f of await framesOf(tab, "login")) {
      urls.add(f.url);
    }
  }
  return [...urls].slice(0, 10);
}

// items lists the logins for the tab and its frames, without repeats.
async function pageItems() {
  const seen = new Map();
  for (const url of await pageURLs()) {
    try {
      const { items } = await request("items", { url });
      for (const it of items) {
        seen.set(it.id, it);
      }
    } catch (err) {
      if (err.code === "locked") {
        throw err;
      }
    }
  }
  return { items: [...seen.values()].sort((a, b) => a.name.localeCompare(b.name)) };
}

// pageForms tells the popup whether the active tab has a payment or an
// address form in a frame that may take one.
async function pageForms() {
  const out = { card: false, identity: false };
  try {
    const tab = await activeTab();
    pageOf(tab);
    for (const kind of ["card", "identity"]) {
      for (const frame of await framesOf(tab, kind)) {
        const found = await inFrame(tab, frame, (origin) => globalThis.__govaultFill.detectForms(origin));
        if (found && found[kind]) {
          out[kind] = true;
          break;
        }
      }
    }
  } catch {
    // A page that cannot be scripted has neither.
  }
  return out;
}

// fillForm puts a card or identity into the active tab's forms. Unlike a
// login it belongs to no site, so the user's click and the frame policy
// are the checks; a card is never filled into a plain-HTTP frame.
// Payment providers often split a card form into one frame per field;
// each frame fills what it has.
async function fillForm(item) {
  const tab = await activeTab();
  pageOf(tab);
  const { kind, values } = await request("formValues", { item });
  const filled = new Set();
  let sawInsecure = false;
  for (const frame of await framesOf(tab, kind)) {
    if (kind === "card" && insecure(frame.url)) {
      sawInsecure = true;
      continue;
    }
    const done = await inFrame(tab, frame, (origin, k, v) => globalThis.__govaultFill.fillForm(origin, k, v), kind, values);
    for (const f of done || []) {
      filled.add(f);
    }
  }
  if (filled.size === 0) {
    if (sawInsecure) {
      throw codedError("insecure", t("errorInsecureCard"));
    }
    throw codedError("no_fields", t(kind === "card" ? "errorNoCardFields" : "errorNoAddressFields"));
  }
  return { filled: [...filled] };
}

// fillGenerated puts a password from the generator into the new-password
// fields of the tab's frames on the same site.
async function fillGenerated(password) {
  const tab = await activeTab();
  pageOf(tab);
  let count = 0;
  let sawInsecure = false;
  for (const frame of await framesOf(tab, "password")) {
    if (insecure(frame.url)) {
      sawInsecure = true;
      continue;
    }
    count += (await inFrame(tab, frame, (origin, pw) => globalThis.__govaultFill.fillNew(origin, pw), password)) || 0;
    if (count) {
      break;
    }
  }
  if (!count) {
    throw codedError(sawInsecure ? "insecure" : "no_fields", t(sawInsecure ? "errorInsecure" : "errorNoPasswordField"));
  }
  return { filled: count };
}

// ---- Saving what the user typed ----
//
// capture.js reports a submitted username and password. If the vault
// does not have them, the background page keeps them for that tab, in
// memory only, and shows the save bar, again after the page that follows
// the submit has loaded. They are dropped after the user's choice, after
// CAPTURE_TTL_MS, or when the tab closes.

const CAPTURE_TTL_MS = 120000;
const captures = new Map(); // tabId -> {url, username, password, check, at}
const usernames = new Map(); // tabId -> {origin, username, at}, from a username-only step

function captureFor(tabId) {
  const c = captures.get(tabId);
  if (c && Date.now() - c.at > CAPTURE_TTL_MS) {
    captures.delete(tabId);
    return null;
  }
  return c || null;
}

async function showBar(tabId) {
  try {
    await browser.scripting.executeScript({ target: { tabId, frameIds: [0] }, files: ["savebar.js"] });
  } catch {
    // The page may be gone or one the extension cannot script.
  }
}

// captured offers to save what a frame of tab sent; frameURL, which
// Firefox reports, is the site the login is for.
async function captured(tab, frameURL, msg) {
  const page = new URL(frameURL);
  if (page.protocol !== "https:" && page.protocol !== "http:") {
    return;
  }
  let username = msg.username;
  const earlier = usernames.get(tab.id);
  if (!username && earlier && earlier.origin === page.origin && Date.now() - earlier.at < CAPTURE_TTL_MS) {
    username = earlier.username;
  }
  let check;
  try {
    check = await request("check", { url: frameURL, username, password: msg.password });
  } catch {
    // Locked or no host: nothing to offer.
    return;
  }
  if (check.state === "known") {
    return;
  }
  captures.set(tab.id, { url: frameURL, username, password: msg.password, check, at: Date.now() });
  await showBar(tab.id);
}

browser.tabs.onUpdated.addListener((tabId, change) => {
  // A full load ends with "complete"; a single-page application changes
  // only the URL. Either way the bar may need to be shown again.
  if ((change.status === "complete" || change.url) && captureFor(tabId)) {
    showBar(tabId);
  }
});
browser.tabs.onRemoved.addListener((tabId) => {
  captures.delete(tabId);
  usernames.delete(tabId);
});

// Requests from page scripts. Only the top frame of a tab may send them,
// and they concern that tab alone; the tab's address comes from Firefox,
// not from the page.
async function fromPage(msg, tab, frameURL) {
  switch (msg.type) {
    case "capturedUsername":
      if (typeof msg.username === "string" && msg.username) {
        usernames.set(tab.id, { origin: new URL(frameURL).origin, username: msg.username, at: Date.now() });
      }
      return null;
    case "captured":
      if (typeof msg.username === "string" && typeof msg.password === "string" && msg.password) {
        await captured(tab, frameURL, msg);
      }
      return null;
    case "barInfo": {
      const c = captureFor(tab.id);
      if (!c) {
        return null;
      }
      return { state: c.check.state, name: c.check.name, username: c.username };
    }
    case "barDecision": {
      const c = captureFor(tab.id);
      captures.delete(tab.id);
      if (!c || msg.save !== true) {
        return null;
      }
      const params = { url: c.url, username: c.username, password: c.password };
      if (c.check.state === "changed") {
        params.item = c.check.item;
      }
      return request("save", params);
    }
  }
  throw new Error("unknown request");
}

// Requests the popup may send, and the parameters each may carry;
// everything else is dropped.
const ALLOWED = {
  ping: [],
  status: [],
  unlock: ["account", "password"],
  lock: [],
  sync: [],
  forget: ["account"],
  items: [],
  search: ["query"],
  overview: [],
  browse: ["category"],
  detail: ["item"],
  secret: ["item", "field"],
  fill: ["item"],
  fillForm: ["item"],
  pageForms: [],
  generate: [],
  fillGenerated: ["password"],
};
const PAGE_TYPES = new Set(["capturedUsername", "captured", "barInfo", "barDecision"]);

async function fromPopup(msg) {
  const params = {};
  for (const key of ALLOWED[msg.type]) {
    if (typeof msg[key] === "string") {
      params[key] = msg[key];
    }
  }
  switch (msg.type) {
    case "fill":
      return fill(params.item);
    case "fillGenerated":
      return fillGenerated(params.password);
    case "fillForm":
      return fillForm(params.item);
    case "pageForms":
      return pageForms();
    case "items":
      return pageItems();
    case "secret":
      // Copying from the popup is the user's own choice in the
      // extension's window, so it is not tied to the current page.
      params.anyPage = true;
      break;
    case "generate":
      if (msg.options && typeof msg.options === "object") {
        const o = msg.options;
        params.options = { length: Number(o.length) || 0, digits: Number(o.digits) || 0, symbols: Number(o.symbols) || 0, avoidAmbiguous: o.avoidAmbiguous === true, words: o.words === true };
      }
      break;
  }
  return request(msg.type, params);
}

browser.runtime.onMessage.addListener((msg, sender) => {
  if (sender.id !== browser.runtime.id || !msg || typeof msg.type !== "string") {
    return undefined;
  }
  let work;
  if (sender.tab) {
    // A page script. Captures may come from any web frame (sign-in
    // frames); the save bar lives in the top frame only.
    const fromTop = sender.frameId === 0;
    const isCapture = msg.type === "captured" || msg.type === "capturedUsername";
    if (!PAGE_TYPES.has(msg.type) || !/^https?:/.test(sender.tab.url || "") || !/^https?:/.test(sender.url || "") || (!isCapture && !fromTop)) {
      return undefined;
    }
    work = fromPage(msg, sender.tab, sender.url);
  } else {
    if (!Object.hasOwn(ALLOWED, msg.type)) {
      return undefined;
    }
    work = fromPopup(msg);
  }
  return work.then(
    (result) => ({ ok: true, result }),
    (err) => ({ ok: false, code: err.code || "failed", error: String(err.message || err) }),
  );
});
