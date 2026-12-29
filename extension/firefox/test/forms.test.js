"use strict";
const test = require("node:test");
const assert = require("node:assert");
const { pickFormFields, expiryText, optionFor } = require("../fields.js");

const input = (props) => ({ tag: "input", type: "text", visible: true, disabled: false, readOnly: false, form: 0, ...props });

test("card form by autocomplete", () => {
  const got = pickFormFields(
    [
      input({ autocomplete: "cc-name" }),
      input({ autocomplete: "cc-number", type: "tel" }),
      input({ tag: "select", autocomplete: "cc-exp-month" }),
      input({ tag: "select", autocomplete: "cc-exp-year" }),
      input({ autocomplete: "cc-csc" }),
    ],
    "card",
  );
  assert.deepStrictEqual(got, { name: 0, number: 1, expMonth: 2, expYear: 3, code: 4 });
});

test("German card form by labels", () => {
  const got = pickFormFields(
    [
      input({ label: "Karteninhaber" }),
      input({ label: "Kartennummer" }),
      input({ label: "Gültig bis", placeholder: "MM/JJ" }),
      input({ label: "Prüfnummer" }),
      input({ name: "voucher" }),
    ],
    "card",
  );
  assert.deepStrictEqual(got, { name: 0, number: 1, exp: 2, code: 3 });
});

test("month and year fields drop the combined expiry", () => {
  const got = pickFormFields([input({ name: "cardnumber" }), input({ name: "exp-month" }), input({ name: "exp-year" })], "card");
  assert.deepStrictEqual(got, { number: 0, expMonth: 1, expYear: 2 });
});

test("address form", () => {
  const got = pickFormFields(
    [
      input({ name: "firstname", label: "Vorname" }),
      input({ name: "lastname", label: "Nachname" }),
      input({ name: "company", label: "Firma" }),
      input({ name: "street", label: "Straße und Hausnummer" }),
      input({ name: "street2", label: "Adresszusatz" }),
      input({ name: "zip", label: "PLZ" }),
      input({ name: "city", label: "Ort" }),
      input({ tag: "select", name: "country", label: "Land" }),
      input({ type: "email", name: "email" }),
      input({ type: "tel", name: "phone", label: "Telefon" }),
      input({ type: "password", name: "pw" }),
    ],
    "identity",
  );
  assert.deepStrictEqual(got, { firstName: 0, lastName: 1, company: 2, address1: 3, address2: 4, postalCode: 5, city: 6, country: 7, email: 8, phone: 9 });
});

test("full name only when there are no parts", () => {
  assert.deepStrictEqual(pickFormFields([input({ name: "name" }), input({ name: "email" })], "identity"), { fullName: 0, email: 1 });
  const parts = pickFormFields([input({ autocomplete: "name" }), input({ autocomplete: "given-name" }), input({ autocomplete: "family-name" })], "identity");
  assert.deepStrictEqual(parts, { firstName: 1, lastName: 2 });
});

test("username is not taken for the name; search fields are skipped", () => {
  const got = pickFormFields([input({ name: "q", placeholder: "Suche" }), input({ name: "username" }), input({ name: "name" })], "identity");
  assert.deepStrictEqual(got, { username: 1, fullName: 2 });
});

test("an identity field is not taken for a card", () => {
  const got = pickFormFields([input({ autocomplete: "email", name: "exp_email" }), input({ autocomplete: "cc-number" })], "card");
  assert.deepStrictEqual(got, { number: 1 });
});

test("expiry text follows the field", () => {
  assert.strictEqual(expiryText({ placeholder: "MM/YY" }, "3", "2027"), "03/27");
  assert.strictEqual(expiryText({ placeholder: "MM/YYYY" }, "3", "2027"), "03/2027");
  assert.strictEqual(expiryText({ placeholder: "MM / JJ" }, "11", "27"), "11 / 27");
  assert.strictEqual(expiryText({ maxLength: 4 }, "3", "2027"), "0327");
});

test("select options", () => {
  const months = [{ value: "", text: "Monat" }, ...Array.from({ length: 12 }, (_, i) => ({ value: String(i + 1).padStart(2, "0"), text: String(i + 1).padStart(2, "0") }))];
  assert.strictEqual(optionFor(months, "3"), 3);
  const years = [{ value: "26", text: "2026" }, { value: "27", text: "2027" }];
  assert.strictEqual(optionFor(years, "2027"), 1);
  const countries = [{ value: "AT", text: "Österreich" }, { value: "DE", text: "Deutschland" }];
  assert.strictEqual(optionFor(countries, "de"), 1);
  assert.strictEqual(optionFor(countries, "Deutschland"), 1);
  assert.strictEqual(optionFor(countries, "Deu"), 1);
  assert.strictEqual(optionFor(countries, "Germany"), -1);
});
