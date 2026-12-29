// GoVault frame policy: which frames of a tab may receive which values.
// Pure functions, loaded by the background page and tested with Node.
"use strict";

(function (root) {
  // Second-level labels under which registries sell names, so that
  // "shop.co.uk" and not "co.uk" is the site.
  const SHARED_SECOND_LEVEL = new Set(["co", "com", "net", "org", "gov", "edu", "ac", "or", "ne", "go"]);

  // siteOf is a hostname's registrable domain, approximately: the last two
  // labels, or three under a country's shared second level (co.uk,
  // com.au). IP addresses and single labels are their own site.
  function siteOf(hostname) {
    const host = String(hostname).toLowerCase().replace(/\.$/, "");
    if (/^[\d.]+$/.test(host) || host.includes(":") || !host.includes(".")) {
      return host;
    }
    const labels = host.split(".");
    const n = labels.length;
    if (n >= 3 && labels[n - 1].length === 2 && SHARED_SECOND_LEVEL.has(labels[n - 2])) {
      return labels.slice(-3).join(".");
    }
    return labels.slice(-2).join(".");
  }

  // Hosts of payment providers whose card fields shops embed in iframes.
  // Cards may go there even though the frame belongs to another site.
  const PAYMENT_SITES = new Set([
    "stripe.com",
    "stripe.network",
    "adyen.com",
    "adyenpayments.com",
    "braintreegateway.com",
    "braintree-api.com",
    "paypal.com",
    "paypalobjects.com",
    "checkout.com",
    "mollie.com",
    "worldpay.com",
    "computop.com",
    "payone.com",
    "unzer.com",
    "klarna.com",
    "squareup.com",
    "recurly.com",
    "chargebee.com",
    "authorize.net",
    "globalpay.com",
    "datatrans.com",
    "saferpay.com",
    "nexi.it",
    "worldline.com",
  ]);

  function isWeb(url) {
    return url.protocol === "https:" || url.protocol === "http:";
  }

  // frameAllowed reports whether a frame may receive values of kind
  // ("login", "card", "identity", "password") on a tab. Logins are
  // checked again by the host against the frame's own address.
  function frameAllowed(kind, tabURL, frameURL) {
    let tab;
    let frame;
    try {
      tab = new URL(tabURL);
      frame = new URL(frameURL);
    } catch {
      return false;
    }
    if (!isWeb(tab) || !isWeb(frame)) {
      return false;
    }
    if (kind === "login") {
      return true;
    }
    const sameSite = siteOf(frame.hostname) === siteOf(tab.hostname);
    if (sameSite) {
      return true;
    }
    return kind === "card" && frame.protocol === "https:" && PAYMENT_SITES.has(siteOf(frame.hostname));
  }

  root.govaultSiteOf = siteOf;
  root.govaultFrameAllowed = frameAllowed;
  if (typeof module !== "undefined") {
    module.exports = { siteOf, frameAllowed };
  }
})(globalThis);
