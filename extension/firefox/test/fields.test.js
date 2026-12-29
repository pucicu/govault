"use strict";
// Run: node --test extension/firefox/test
const test = require("node:test");
const assert = require("node:assert");
const { pickFields } = require("../fields.js");

const input = (props) => ({ type: "text", visible: true, disabled: false, readOnly: false, form: 0, ...props });

test("classic login form", () => {
  const got = pickFields([input({ type: "search", name: "q", form: -1 }), input({ name: "login" }), input({ type: "password", name: "pw" })]);
  assert.deepStrictEqual(got, { username: 1, password: 2, totp: -1 });
});

test("prefers the named field before the password", () => {
  const got = pickFields([input({ name: "email", type: "email" }), input({ name: "company" }), input({ type: "password" })]);
  assert.strictEqual(got.username, 0);
});

test("falls back to the nearest text field", () => {
  const got = pickFields([input({ name: "a" }), input({ name: "b" }), input({ type: "password" })]);
  assert.strictEqual(got.username, 1);
});

test("ignores fields of another form", () => {
  const got = pickFields([input({ name: "user", form: 0 }), input({ type: "password", form: 1 })]);
  assert.deepStrictEqual(got, { username: -1, password: 1, totp: -1 });
});

test("skips hidden, disabled and read-only fields", () => {
  const got = pickFields([
    input({ name: "user", visible: false }),
    input({ name: "username", disabled: true }),
    input({ type: "password", readOnly: true }),
    input({ type: "password" }),
  ]);
  assert.deepStrictEqual(got, { username: -1, password: 3, totp: -1 });
});

test("does not fill a sign-up password", () => {
  const got = pickFields([input({ name: "email" }), input({ type: "password", autocomplete: "new-password" })]);
  assert.deepStrictEqual(got, { username: 0, password: -1, totp: -1 });
});

test("prefers current-password on a change form", () => {
  const got = pickFields([
    input({ type: "password", autocomplete: "new-password" }),
    input({ type: "password", autocomplete: "current-password" }),
  ]);
  assert.strictEqual(got.password, 1);
});

test("username-only first step", () => {
  const got = pickFields([input({ name: "q", placeholder: "Search" }), input({ type: "email", name: "identifier" })]);
  assert.deepStrictEqual(got, { username: 1, password: -1, totp: -1 });
});

test("one-time code page", () => {
  for (const props of [{ autocomplete: "one-time-code" }, { name: "otp" }, { label: "Sicherheitscode" }, { name: "code", type: "number" }]) {
    const got = pickFields([input(props)]);
    assert.deepStrictEqual(got, { username: -1, password: -1, totp: 0 }, JSON.stringify(props));
  }
});

test("TOTP is not taken for the username", () => {
  const got = pickFields([input({ name: "user" }), input({ type: "password" }), input({ name: "totp" })]);
  assert.deepStrictEqual(got, { username: 0, password: 1, totp: 2 });
});

test("words that merely contain otp do not count", () => {
  const got = pickFields([input({ name: "footprint" })]);
  assert.strictEqual(got.totp, -1);
});
