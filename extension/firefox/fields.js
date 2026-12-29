// GoVault field detection. pickFields works on plain descriptions of a
// page's inputs, not on the DOM, so it can be tested without a browser;
// fill.js describes the inputs and acts on the choice.
(function (root) {
"use strict";

// One regular expression per role, matched against a field's name, id,
// placeholder, label and aria-label. German terms are included because
// the author's sites use them.
const USERNAME_HINT = /user|login|e-?mail|account|benutzer|anmelde|nutzer|identifier|kennung/;
const TOTP_HINT = /(^|[^a-z])(otp|totp|2fa|mfa|one.?time|verification.?code|auth.?code|security.?code|sicherheitscode|bestätigungscode|einmalcode)([^a-z]|$)/;
const SEARCH_HINT = /search|suche|query/;
const TEXT_TYPES = new Set(["", "text", "email", "tel"]);

function hintOf(input) {
  return [input.name, input.id, input.placeholder, input.label, input.ariaLabel]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
}

function usableInput(input) {
  return input.visible && !input.disabled && !input.readOnly;
}

// pickFields chooses the inputs to fill. inputs: [{type, name, id,
// autocomplete, placeholder, label, ariaLabel, visible, disabled,
// readOnly, form}] in document order, form being an index or -1. Returns
// indices into inputs, or -1 where no field fits.
function pickFields(inputs) {
  const all = inputs.map((input, index) => ({
    ...input,
    index,
    type: (input.type || "").toLowerCase(),
    autocomplete: (input.autocomplete || "").toLowerCase(),
    hint: hintOf(input),
  }));
  const usable = all.filter(usableInput);
  const isText = (i) => TEXT_TYPES.has(i.type) && !SEARCH_HINT.test(i.hint);

  // A sign-up or change form asks for a new password; filling a saved one
  // there would be wrong.
  const passwords = usable.filter((i) => i.type === "password" && !i.autocomplete.includes("new-password"));
  const password = passwords.find((i) => i.autocomplete.includes("current-password")) || passwords[0];

  const isTotp = (i) =>
    (TEXT_TYPES.has(i.type) || i.type === "number") &&
    (i.autocomplete.includes("one-time-code") || TOTP_HINT.test(i.hint) || i.name === "code" || i.id === "code");
  const totp = usable.find((i) => isTotp(i) && i !== password);

  const named = (i) => i.autocomplete.includes("username") || i.autocomplete.includes("email") || i.type === "email" || USERNAME_HINT.test(i.hint);
  let username;
  if (password) {
    // The username sits before the password in the same form; prefer a
    // field that says what it is, else take the nearest one.
    const before = usable.filter((i) => isText(i) && i !== totp && i.index < password.index && i.form === password.form);
    username = before.filter(named).pop() || before.pop();
  } else {
    // A first step that asks only for the username.
    username = usable.find((i) => isText(i) && i !== totp && named(i));
  }

  return {
    username: username ? username.index : -1,
    password: password ? password.index : -1,
    totp: totp ? totp.index : -1,
  };
}

// ---- Cards and identities ----
//
// pickFormFields(inputs, kind) chooses the fields of a payment form
// (kind "card") or an address form ("identity"). inputs are described as
// for pickFields, plus tag ("input" or "select") and maxLength. It
// returns {key: index} for the keys found. The autocomplete attribute
// decides first; names, labels and placeholders decide for the rest.

const AUTOCOMPLETE = {
  card: {
    "cc-name": "name",
    "cc-number": "number",
    "cc-exp": "exp",
    "cc-exp-month": "expMonth",
    "cc-exp-year": "expYear",
    "cc-csc": "code",
  },
  identity: {
    "honorific-prefix": "title",
    "given-name": "firstName",
    "additional-name": "middleName",
    "family-name": "lastName",
    name: "fullName",
    organization: "company",
    email: "email",
    tel: "phone",
    "tel-national": "phone",
    "street-address": "address1",
    "address-line1": "address1",
    "address-line2": "address2",
    "address-line3": "address3",
    "postal-code": "postalCode",
    "address-level2": "city",
    "address-level1": "state",
    country: "country",
    "country-name": "country",
    username: "username",
  },
};

// Hints in the order they are tried: the more specific first, so a
// "card holder name" is not taken for the card number and "address 2"
// not for "address".
const HINTS = {
  card: [
    ["code", /cvc|cvv|csc|cvn|security.?code|sicherheitscode|prüf|card.?code|kartencode/],
    ["name", /holder|inhaber|name.?on.?card|cc.?name|card.?name|titulaire/],
    ["number", /card.?(number|no|num)|cc.?(number|num|no)|kartennummer|kreditkartennummer|numéro.?de.?carte|^cardnumber$/],
    ["expMonth", /(exp|ablauf|gültig|valid).*(month|monat|mm\b)|^(month|monat|mm)$/],
    ["expYear", /(exp|ablauf|gültig|valid).*(year|jahr|yy|jj)|^(year|jahr|yy|yyyy|jj|jjjj)$/],
    ["exp", /exp|ablauf|gültig|valid.?(thru|until)|mm.?\/.?(yy|jj)/],
  ],
  identity: [
    ["username", /user.?name|benutzername|login.?name/],
    ["email", /e-?mail/],
    ["company", /company|firma|organi[sz]ation|unternehmen|société/],
    ["firstName", /first.?name|vorname|given.?name|fname|prénom/],
    ["middleName", /middle.?name|zweiter.?vorname/],
    ["lastName", /last.?name|nachname|surname|family.?name|lname|nom.?de.?famille/],
    ["title", /^(title|anrede|salutation)$|anrede|salutation/],
    ["address2", /address.?(line)?.?2|addr2|adresszusatz|zusatz|apartment|suite/],
    ["address3", /address.?(line)?.?3|addr3/],
    ["postalCode", /zip|postal|post.?code|plz|postleitzahl|code.?postal/],
    ["city", /city|stadt|\bort\b|^ort|wohnort|town|locality|ville/],
    ["state", /state|province|bundesland|county|region/],
    ["country", /country|\bland\b|^land|pays/],
    ["phone", /phone|tel|mobil|handy|fon\b/],
    ["address1", /street|straße|strasse|address|adresse|addr1|anschrift/],
    ["fullName", /full.?name|your.?name|^name$|\bname\b|vollständiger.?name/],
  ],
};

const FORM_TYPES = new Set(["", "text", "email", "tel", "number"]);

function pickFormFields(inputs, kind) {
  const all = inputs.map((input, index) => ({
    ...input,
    index,
    tag: (input.tag || "input").toLowerCase(),
    type: (input.type || "").toLowerCase(),
    tokens: (input.autocomplete || "").toLowerCase().split(/\s+/),
    hint: hintOf(input),
  }));
  const usable = all.filter((i) => usableInput(i) && (i.tag === "select" || FORM_TYPES.has(i.type)) && !SEARCH_HINT.test(i.hint));
  const picked = {};
  const taken = new Set();
  const take = (key, i) => {
    if (picked[key] === undefined && !taken.has(i.index)) {
      picked[key] = i.index;
      taken.add(i.index);
    }
  };
  for (const i of usable) {
    for (const token of i.tokens) {
      const key = AUTOCOMPLETE[kind][token];
      if (key) {
        take(key, i);
        break;
      }
    }
  }
  for (const i of usable) {
    // A field whose autocomplete names another purpose is left alone.
    const declared = i.tokens.some((t) => t.startsWith("cc-") || Object.hasOwn(AUTOCOMPLETE.identity, t));
    if (taken.has(i.index) || declared) {
      continue;
    }
    for (const [key, re] of HINTS[kind]) {
      if (picked[key] === undefined && re.test(i.hint)) {
        take(key, i);
        break;
      }
    }
  }
  // A month and a year field make a combined expiry field unlikely; a
  // full name and its parts are not both filled.
  if (picked.expMonth !== undefined && picked.expYear !== undefined) {
    delete picked.exp;
  }
  if (picked.firstName !== undefined && picked.lastName !== undefined) {
    delete picked.fullName;
  }
  return picked;
}

// expiryText formats month and year for a combined expiry field, as the
// field's placeholder or length suggests: MM/YY by default.
function expiryText(input, month, year) {
  const mm = String(month).padStart(2, "0");
  const yyyy = String(year).length === 2 ? `20${year}` : String(year);
  const hint = `${input.placeholder || ""}`.toLowerCase();
  if (/yyyy|jjjj|aaaa/.test(hint) || input.maxLength === 7) {
    return `${mm}/${yyyy}`;
  }
  if (input.maxLength === 4) {
    return `${mm}${yyyy.slice(2)}`;
  }
  const sep = /mm\s?-\s?(yy|jj)/.test(hint) ? "-" : /mm\s\/\s(yy|jj)/.test(hint) ? " / " : "/";
  return `${mm}${sep}${yyyy.slice(2)}`;
}

// optionFor picks the option of a select that stands for value: equal
// value or text, then a number equal to it (01 = 1, 27 = 2027), then a
// text that starts with it.
function optionFor(options, value) {
  const v = String(value).trim().toLowerCase();
  if (!v) {
    return -1;
  }
  const norm = options.map((o) => ({ value: String(o.value).trim().toLowerCase(), text: String(o.text).trim().toLowerCase() }));
  let i = norm.findIndex((o) => o.value === v || o.text === v);
  if (i >= 0) {
    return i;
  }
  if (/^\d+$/.test(v)) {
    const n = Number(v);
    i = norm.findIndex((o) => [o.value, o.text].some((x) => /^\d+$/.test(x) && (Number(x) === n || Number(x) + 2000 === n || Number(x) === n + 2000)));
    if (i >= 0) {
      return i;
    }
  }
  return v.length >= 2 ? norm.findIndex((o) => o.text.startsWith(v)) : -1;
}

// collect returns the elements under start that match selector, in
// document order, including those inside shadow roots. Web components
// often put their inputs there, out of reach of querySelectorAll. Content
// scripts in Firefox can open closed shadow roots, too.
function collect(start, selector) {
  const out = [];
  const visit = (node) => {
    for (let el = node.firstElementChild; el; el = el.nextElementSibling) {
      if (el.matches(selector)) {
        out.push(el);
      }
      const shadow = el.openOrClosedShadowRoot || el.shadowRoot;
      if (shadow) {
        visit(shadow);
      }
      visit(el);
    }
  };
  visit(start);
  return out;
}

// fill.js may be injected into the same page more than once; the
// function scope above keeps that from redeclaring anything.
root.govaultPickFields = pickFields;
root.govaultCollect = collect;
root.govaultPickFormFields = pickFormFields;
root.govaultExpiryText = expiryText;
root.govaultOptionFor = optionFor;
if (typeof module !== "undefined") {
  module.exports = { pickFields, pickFormFields, expiryText, optionFor };
}
})(globalThis);
