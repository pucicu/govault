"use strict";

const $ = (id) => document.getElementById(id);
const t = (key, subs) => browser.i18n.getMessage(key, subs) || key;

async function ask(type, params = {}) {
  const reply = await browser.runtime.sendMessage({ ...params, type });
  if (!reply || !reply.ok) {
    const err = new Error(reply ? reply.error : t("errorGeneric"));
    err.code = reply && reply.code;
    throw err;
  }
  return reply.result;
}

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key === "dataset") {
      Object.assign(node.dataset, value);
    } else if (key.startsWith("on")) {
      node.addEventListener(key.slice(2), value);
    } else if (key in node) {
      node[key] = value;
    } else {
      node.setAttribute(key, value);
    }
  }
  node.append(...children.filter((c) => c !== null && c !== undefined && c !== false));
  return node;
}

function notice(text = "", kind = "") {
  const n = $("notice");
  n.hidden = !text;
  n.textContent = text;
  n.className = kind;
}

// ---- Navigation ----
//
// Each view is a function that returns its content. Opening a submenu
// pushes the current view, so Back (and Escape) return to it.

const history = [];
let current = null;

function render(view) {
  current = view;
  const content = view();
  Promise.resolve(content).then((nodes) => {
    if (current !== view) {
      return;
    }
    $("view").replaceChildren(...[].concat(nodes));
    const first = $("view").querySelector("[autofocus]");
    if (first) {
      first.focus();
    }
  }, (err) => notice(err.message, "error"));
}

function open(view) {
  if (current) {
    history.push(current);
  }
  notice();
  render(view);
}

function back() {
  const prev = history.pop();
  if (prev) {
    notice();
    render(prev);
  }
}

// ---- Rows ----

function row({ ico, title, sub, count, chevron, onclick, disabled, extra }) {
  return el(
    "button",
    { className: "row", type: "button", onclick, disabled: Boolean(disabled) },
    ico,
    el("span", { className: "text" }, el("span", { className: "title", textContent: title }), sub ? el("span", { className: "sub", textContent: sub }) : null),
    extra || null,
    count !== undefined ? el("span", { className: "count", textContent: String(count) }) : null,
    chevron ? el("span", { className: "chev" }, icon("chevron", "currentColor", 14)) : null,
  );
}

function backRow(title) {
  const r = row({ ico: icon("back", "currentColor", 14), title, onclick: back });
  r.classList.add("back");
  return el("section", {}, r);
}

function section(...rows) {
  return el("section", {}, ...rows.flat().filter(Boolean));
}

const AVATAR_COLORS = ["#4f7cac", "#8e5ea2", "#3e9c6f", "#c0713a", "#b0485d", "#47828f", "#7a6f3a"];

function avatar(it) {
  if (it.type !== 1) {
    const s = TYPE_STYLE[it.type] || TYPE_STYLE[2];
    return icon(s.icon, s.color, 20);
  }
  const name = (it.host || it.name || "?").replace(/^www\./, "");
  let h = 0;
  for (const ch of name) {
    h = (h * 31 + ch.codePointAt(0)) >>> 0;
  }
  return el("span", { className: "avatar", textContent: name.charAt(0).toUpperCase(), style: `background:${AVATAR_COLORS[h % AVATAR_COLORS.length]}` });
}

function itemRow(it, forPage) {
  const badge = it.pending ? el("span", { className: "badge", textContent: t("pendingBadge"), title: t("pendingTitle") }) : null;
  return row({
    ico: avatar(it),
    title: it.name,
    sub: it.subtitle || it.host || "",
    extra: badge,
    chevron: !forPage,
    onclick: () => (forPage ? fillItem(it) : open(() => detailView(it.id))),
  });
}

// pageRow fills on click (a login, or with fill a card or identity); its
// arrow opens the item instead.
function pageRow(it, fill) {
  const r = row({
    ico: avatar(it),
    title: it.name,
    sub: it.subtitle || it.host || "",
    extra: it.pending ? el("span", { className: "badge", textContent: t("pendingBadge"), title: t("pendingTitle") }) : null,
    onclick: () => (fill ? fill(it) : fillItem(it)),
  });
  const more = el("button", { className: "icon-button", type: "button", title: t("showItem"), onclick: (e) => { e.stopPropagation(); open(() => detailView(it.id)); } }, icon("chevron", "currentColor", 14));
  return el("div", { style: "display:flex;align-items:center;padding-right:6px" }, r, more);
}

// ---- State ----

let status = null;
let pageItems = [];

async function fillItem(it) {
  notice(t("filling", [it.name]));
  try {
    const { filled, notes } = await ask("fill", { item: it.id });
    if (filled.length === 0) {
      notice(t("nothingFilled"), "error");
    } else if (notes.length) {
      notice(notes.join(" "));
    } else {
      window.close();
    }
  } catch (err) {
    notice(err.message, "error");
  }
}

async function fillFormItem(it) {
  notice(t("filling", [it.name]));
  try {
    await ask("fillForm", { item: it.id });
    window.close();
  } catch (err) {
    notice(err.message, "error");
  }
}

async function copyValue(itemID, key, label) {
  try {
    const { value } = await ask("secret", { item: itemID, field: key });
    await navigator.clipboard.writeText(value);
    notice(t("copied", [label]), "ok");
  } catch (err) {
    notice(err.message, "error");
  }
}

// ---- Views ----

function lockedView() {
  const select = el("select", { id: "account", hidden: status.accounts.length < 2 }, ...status.accounts.map((a) => el("option", { value: a.id, textContent: `${a.email} – ${a.server}` })));
  const password = el("input", { type: "password", autocomplete: "current-password", placeholder: t("masterPassword") });
  const touch = el("button", { className: "btn primary big-touchid", type: "button" }, icon("fingerprint", "currentColor", 18), t("unlockTouchID"));
  const hint = el("p", { className: "hint", textContent: t("setupHint") });
  const selected = () => select.value || (status.accounts[0] && status.accounts[0].id) || "";
  const update = () => {
    const a = status.accounts.find((x) => x.id === selected());
    touch.hidden = !(a && a.touchId);
    hint.hidden = Boolean(a && a.touchId);
  };
  select.addEventListener("change", update);
  update();

  async function unlock(pw) {
    notice(pw ? t("unlocking") : t("waitingTouchID"));
    try {
      status = await ask("unlock", { account: selected(), password: pw });
      password.value = "";
      history.length = 0;
      current = null;
      await start();
    } catch (err) {
      notice(err.code === "wrong_password" ? t("wrongPassword") : err.message, "error");
    }
  }
  touch.addEventListener("click", () => unlock(""));
  const form = el(
    "form",
    { className: "unlock", onsubmit: (e) => { e.preventDefault(); if (password.value) unlock(password.value); } },
    el("div", { className: "title", textContent: t("locked"), style: "font-weight:600" }),
    select,
    touch,
    password,
    el("button", { className: "btn", type: "submit", textContent: t("unlockPassword") }),
    hint,
  );
  if (!touch.hidden) {
    touch.setAttribute("autofocus", "");
  } else {
    password.setAttribute("autofocus", "");
  }
  return form;
}

const TYPE_ORDER = [1, 2, 3, 6, 8, 4, 7, 5];

async function homeView() {
  const [{ items }, ov, forms] = await Promise.all([ask("items"), ask("overview"), ask("pageForms")]);
  pageItems = items;
  const out = [];
  // A payment or address form: offer cards or identities first.
  for (const [kind, type, title] of [["card", 3, "cardsForForm"], ["identity", 4, "identitiesForForm"]]) {
    if (forms[kind] && ov.types[type] > 0) {
      const { items: candidates } = await ask("browse", { category: `type:${type}` });
      out.push(section(el("div", { className: "muted-row", textContent: t(title) }), candidates.map((it) => pageRow(it, fillFormItem))));
    }
  }
  out.push(section(items.length ? items.map(pageRow) : el("div", { className: "muted-row", textContent: t("noLoginsForPage") })));
  out.push(
    section(
      row({ ico: icon("star", "#d79b00"), title: t("favorites"), count: ov.favorites, chevron: true, onclick: () => open(() => listView(t("favorites"), "favorites")) }),
      row({ ico: icon("generator", "#5b6b7f"), title: t("generator"), chevron: true, onclick: () => open(generatorView) }),
    ),
  );
  const cats = TYPE_ORDER.filter((n) => ov.types[n] > 0).map((n) =>
    row({ ico: icon(TYPE_STYLE[n].icon, TYPE_STYLE[n].color), title: t(`type${n}`), count: ov.types[n], chevron: true, onclick: () => open(() => listView(t(`type${n}`), `type:${n}`)) }),
  );
  if (cats.length) {
    out.push(section(cats));
  }
  if (ov.folders && ov.folders.length) {
    out.push(section(row({ ico: icon("folder", "#4f8fd8"), title: t("folders"), chevron: true, onclick: () => open(() => foldersView(ov.folders)) })));
  }
  if (ov.pending > 0) {
    out.push(section(el("div", { className: "muted-row", style: "display:flex;gap:8px;align-items:center" }, icon("clock", "currentColor", 14), t("pendingNote", [String(ov.pending)]))));
  }
  return out;
}

async function listView(title, category) {
  const { items } = await ask("browse", { category });
  const pageIDs = new Set(pageItems.map((i) => i.id));
  return [backRow(title), section(items.length ? items.map((it) => (pageIDs.has(it.id) ? pageRow(it) : itemRow(it, false))) : el("div", { className: "muted-row", textContent: t("empty") }))];
}

function foldersView(folders) {
  return [
    backRow(t("folders")),
    section(
      folders.map((f) => {
        const name = f.id ? f.name : t("noFolder");
        return row({ ico: icon("folder", "#4f8fd8"), title: name, count: f.count, chevron: true, onclick: () => open(() => listView(name, `folder:${f.id}`)) });
      }),
    ),
  ];
}

function fieldLabel(f) {
  if (f.label) {
    return f.label;
  }
  const key = f.key.startsWith("uri:") ? "uri" : f.key;
  return t(`field_${key}`) === `field_${key}` ? key : t(`field_${key}`);
}

async function detailView(id) {
  const d = await ask("detail", { item: id });
  const forPage = pageItems.some((i) => i.id === id);
  const formItem = d.type === 3 || d.type === 4;
  const head = el("div", { className: "detail-head" }, avatar(d), el("div", { className: "text" }, el("div", { className: "title", textContent: d.name }), d.subtitle ? el("div", { className: "sub", textContent: d.subtitle, style: "color:var(--muted);font-size:12px" }) : null));
  const buttons = forPage || formItem ? el("div", { className: "buttons" }, el("button", { className: "btn primary", type: "button", textContent: t("fill"), onclick: () => (formItem ? fillFormItem(d) : fillItem(d)), autofocus: true })) : null;
  const fields = d.fields.map((f) => {
    const label = fieldLabel(f);
    const shown = f.secret ? "••••••••" : f.value;
    return el(
      "button",
      {
        className: "field",
        type: "button",
        disabled: Boolean(f.blocked),
        title: f.blocked ? t("blocked") : t("clickToCopy"),
        onclick: () => (f.secret ? copyValue(id, f.key, label) : navigator.clipboard.writeText(f.value).then(() => notice(t("copied", [label]), "ok"))),
      },
      el("span", { className: "text" }, el("span", { className: "label", textContent: label }), el("span", { className: "value", textContent: f.key === "totp" ? t("currentCode") : shown })),
      icon("copy", "currentColor", 14),
    );
  });
  return [backRow(t("back")), el("section", {}, head, buttons), section(fields.length ? fields : el("div", { className: "muted-row", textContent: t("empty") }))];
}

// ---- Generator ----

const GEN_KEY = "govault.generator";
const GEN_DEFAULT = { words: false, length: 20, digits: 2, symbols: 2, wordCount: 5, avoidAmbiguous: true };

function generatorSettings() {
  try {
    return { ...GEN_DEFAULT, ...JSON.parse(localStorage.getItem(GEN_KEY) || "{}") };
  } catch {
    return { ...GEN_DEFAULT };
  }
}

function strengthBits(o, value) {
  if (o.words) {
    return o.wordCount * 12.9;
  }
  const pool = 52 - (o.avoidAmbiguous ? 6 : 0) + (o.digits > 0 ? 10 : 0) + (o.symbols > 0 ? 8 : 0);
  return value.length * Math.log2(pool);
}

function generatorView() {
  let o = generatorSettings();
  const out = el("input", { type: "text", spellcheck: false, readOnly: false });
  const bar = el("span");
  const strength = el("div", { className: "strength" }, bar);

  async function regenerate() {
    try {
      const options = o.words ? { words: true, length: o.wordCount, digits: o.digits } : { length: o.length, digits: o.digits, symbols: o.symbols, avoidAmbiguous: o.avoidAmbiguous };
      const { value } = await ask("generate", { options });
      out.value = value;
      const bits = strengthBits(o, value);
      bar.style.width = `${Math.min(100, (bits / 128) * 100)}%`;
      bar.style.background = bits < 60 ? "var(--danger)" : bits < 80 ? "#e3a008" : "var(--ok)";
    } catch (err) {
      notice(err.message, "error");
    }
  }
  function save() {
    localStorage.setItem(GEN_KEY, JSON.stringify(o));
    regenerate();
  }
  function slider(labelKey, key, min, max) {
    const value = el("output", { textContent: String(o[key]) });
    const input = el("input", {
      type: "range",
      min,
      max,
      value: o[key],
      oninput: (e) => {
        o = { ...o, [key]: Number(e.target.value) };
        value.textContent = e.target.value;
        save();
      },
    });
    return el("div", { className: "slider" }, el("label", { textContent: t(labelKey) }), input, value);
  }
  const charsBtn = el("button", { type: "button", textContent: t("genCharacters") });
  const wordsBtn = el("button", { type: "button", textContent: t("genWords") });
  const options = el("div", { style: "display:flex;flex-direction:column;gap:8px" });
  function drawOptions() {
    charsBtn.className = o.words ? "" : "on";
    wordsBtn.className = o.words ? "on" : "";
    options.replaceChildren(
      ...(o.words
        ? [slider("genWordCount", "wordCount", 3, 10), slider("genDigits", "digits", 0, 1)]
        : [
            slider("genLength", "length", 8, 64),
            slider("genDigits", "digits", 0, 10),
            slider("genSymbols", "symbols", 0, 10),
            el("label", { className: "check" }, el("input", { type: "checkbox", checked: o.avoidAmbiguous, onchange: (e) => { o = { ...o, avoidAmbiguous: e.target.checked }; save(); } }), t("genAvoidAmbiguous")),
          ]),
    );
  }
  charsBtn.addEventListener("click", () => { o = { ...o, words: false }; drawOptions(); save(); });
  wordsBtn.addEventListener("click", () => { o = { ...o, words: true }; drawOptions(); save(); });
  drawOptions();
  regenerate();

  const fillBtn = el("button", {
    className: "btn primary",
    type: "button",
    textContent: t("fill"),
    autofocus: true,
    onclick: async () => {
      try {
        await ask("fillGenerated", { password: out.value });
        await navigator.clipboard.writeText(out.value);
        notice(t("generatedFilled"), "ok");
      } catch (err) {
        notice(err.message, "error");
      }
    },
  });
  const copyBtn = el("button", { className: "btn", type: "button", textContent: t("copy"), onclick: () => navigator.clipboard.writeText(out.value).then(() => notice(t("copied", [t("password")]), "ok")) });
  return [
    backRow(t("generator")),
    el(
      "div",
      { className: "gen" },
      el("div", { className: "gen-out" }, out, fillBtn),
      strength,
      el("div", { className: "buttons", style: "padding:0" }, copyBtn, el("button", { className: "btn", type: "button", textContent: t("regenerate"), onclick: regenerate })),
      el("div", { className: "seg" }, charsBtn, wordsBtn),
      options,
      el("p", { className: "hint", style: "margin:0;color:var(--muted);font-size:12px", textContent: t("generatorHint") }),
    ),
  ];
}

// ---- Settings ----

function syncedText(account) {
  if (!account || !account.lastSync) {
    return t("neverSynced");
  }
  const when = new Date(account.lastSync).toLocaleString(browser.i18n.getUILanguage(), { dateStyle: "short", timeStyle: "short" });
  return t("lastSynced", [when]);
}

// syncRow syncs at once: through the app when it runs, else the helper
// itself with the app's saved sign-in.
function syncRow(account) {
  const r = row({ ico: icon("sync"), title: t("syncNow"), sub: syncedText(account) });
  const sub = r.querySelector(".sub");
  r.onclick = async () => {
    r.disabled = true;
    sub.classList.remove("err");
    sub.textContent = t("syncing");
    try {
      const result = await ask("sync");
      status = result;
      const now = status.accounts.find((a) => a.id === status.unlocked) || account;
      sub.textContent = syncedText(now) + (result.via === "app" ? ` · ${t("syncedByApp")}` : "");
    } catch (err) {
      sub.classList.add("err");
      sub.textContent = err.code === "sync_slow" ? t("syncSlow") : err.code === "no_sign_in" ? t("syncNoSignIn") : `${t("syncFailed")}: ${err.message}`;
    } finally {
      r.disabled = false;
    }
  };
  return r;
}

function settingsView() {
  const account = status.accounts.find((a) => a.id === status.unlocked) || status.accounts[0];
  const rows = [];
  if (account) {
    rows.push(el("div", { className: "muted-row" }, el("div", { textContent: account.email, style: "color:var(--fg)" }), el("div", { textContent: account.server })));
  }
  if (!status.locked) {
    rows.push(syncRow(account));
  }
  if (!status.locked) {
    rows.push(row({ ico: icon("lock"), title: t("lockNow"), onclick: async () => { status = await ask("lock"); history.length = 0; current = null; start(); } }));
  }
  if (account && account.touchId) {
    rows.push(
      row({
        ico: icon("fingerprint"),
        title: t("touchIDOff"),
        sub: t("touchIDOffSub"),
        onclick: async () => {
          status = await ask("forget", { account: account.id });
          history.length = 0;
          current = null;
          start();
        },
      }),
    );
  }
  return [backRow(t("settings")), section(rows), section(el("div", { className: "muted-row", textContent: t("shortcutHint") }))];
}

// ---- Search ----

let searchSeq = 0;

async function runSearch(query) {
  const seq = ++searchSeq;
  if (!query) {
    history.length = 0;
    current = null;
    render(homeView);
    return;
  }
  try {
    const { items } = await ask("search", { query });
    if (seq !== searchSeq) {
      return;
    }
    const pageIDs = new Set(pageItems.map((i) => i.id));
    const nodes = section(items.length ? items.map((it) => (pageIDs.has(it.id) ? pageRow(it) : itemRow(it, false))) : el("div", { className: "muted-row", textContent: t("nothingFound") }));
    history.length = 0;
    current = null;
    notice();
    // Back from an item returns to these results.
    render(() => nodes);
  } catch (err) {
    notice(err.message, "error");
  }
}

// ---- Keyboard ----

function focusables() {
  return [$("search"), ...$("view").querySelectorAll("button:not([disabled]), input:not([type=range]), select")].filter((n) => !n.hidden && n.offsetParent !== null);
}

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && history.length) {
    e.preventDefault();
    back();
    return;
  }
  if (e.key !== "ArrowDown" && e.key !== "ArrowUp") {
    return;
  }
  if (e.target instanceof HTMLInputElement && e.target.type === "range") {
    return;
  }
  const list = focusables();
  const i = list.indexOf(document.activeElement);
  const next = list[Math.max(0, Math.min(list.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)))];
  if (next) {
    e.preventDefault();
    next.focus();
  }
});

// ---- Start ----

async function start() {
  $("search").placeholder = t("searchPlaceholder");
  $("settings").title = t("settings");
  $("settings").replaceChildren(icon("gear", "currentColor", 18));
  try {
    await ask("ping");
    status = await ask("status");
  } catch (err) {
    $("search").disabled = true;
    notice(t("hostUnavailable", [err.message]), "error");
    return;
  }
  if (status.accounts.length === 0) {
    $("search").disabled = true;
    notice(t("noVault"));
    return;
  }
  $("search").disabled = status.locked;
  if (status.locked) {
    render(lockedView);
    return;
  }
  render(homeView);
  $("search").focus();
}

$("search").addEventListener("input", (e) => runSearch(e.target.value.trim()));
$("search").addEventListener("keydown", (e) => {
  if (e.key === "Enter") {
    // Enter on the search acts on the first result, as in the app.
    const first = $("view").querySelector(".row:not(.back)");
    if (first) {
      e.preventDefault();
      first.click();
    }
  }
});
$("settings").addEventListener("click", () => status && open(settingsView));

start();
