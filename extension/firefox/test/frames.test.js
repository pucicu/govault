"use strict";
const test = require("node:test");
const assert = require("node:assert");
const { siteOf, frameAllowed } = require("../frames.js");

test("siteOf", () => {
  assert.strictEqual(siteOf("www.example.com"), "example.com");
  assert.strictEqual(siteOf("login.shop.co.uk"), "shop.co.uk");
  assert.strictEqual(siteOf("a.b.example.de"), "example.de");
  assert.strictEqual(siteOf("localhost"), "localhost");
  assert.strictEqual(siteOf("192.168.1.1"), "192.168.1.1");
  assert.strictEqual(siteOf("fritz.box"), "fritz.box");
});

test("addresses and passwords stay on the site", () => {
  assert.ok(frameAllowed("identity", "https://shop.example/checkout", "https://pay.shop.example/frame"));
  assert.ok(!frameAllowed("identity", "https://shop.example/", "https://ads.tracker.test/"));
  assert.ok(!frameAllowed("password", "https://shop.example/", "https://js.stripe.com/"));
});

test("cards also go to payment providers over https", () => {
  assert.ok(frameAllowed("card", "https://shop.example/", "https://js.stripe.com/v3/elements-inner-card"));
  assert.ok(frameAllowed("card", "https://shop.example/", "https://checkoutshopper-live.adyen.com/x"));
  assert.ok(!frameAllowed("card", "https://shop.example/", "http://js.stripe.com/"));
  assert.ok(!frameAllowed("card", "https://shop.example/", "https://evil-stripe.com/"));
  assert.ok(!frameAllowed("card", "https://shop.example/", "https://ads.tracker.test/"));
});

test("logins leave the check to the host; non-web frames never", () => {
  assert.ok(frameAllowed("login", "https://shop.example/", "https://auth.other.test/"));
  assert.ok(!frameAllowed("login", "https://shop.example/", "about:blank"));
  assert.ok(!frameAllowed("card", "about:addons", "https://js.stripe.com/"));
});
