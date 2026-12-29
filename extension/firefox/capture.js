// GoVault capture script, in every http(s) page and frame. When the
// user submits a form with a password, it tells the background page the
// username and password, so GoVault can offer to save them. It reads the
// page only on a submit, a click on a button or Enter in a field, and
// sends nothing else.
"use strict";

(() => {
  if (globalThis.__govaultCapture) {
    return;
  }
  globalThis.__govaultCapture = true;

  function visible(el) {
    return el.type !== "hidden" && el.getClientRects().length > 0;
  }

  function describe(el, forms) {
    return {
      type: el.type,
      name: el.name,
      id: el.id,
      autocomplete: el.getAttribute("autocomplete") || "",
      placeholder: el.placeholder,
      label: el.labels && el.labels[0] ? el.labels[0].textContent.trim() : "",
      ariaLabel: el.getAttribute("aria-label") || "",
      visible: visible(el),
      disabled: el.disabled,
      readOnly: el.readOnly,
      form: el.form ? forms.indexOf(el.form) : -1,
    };
  }

  // credentials reads what the user typed in root (a form, else the
  // whole page): the new password of a sign-up or change form if there
  // is one, else the password, and the username before it.
  function credentials(root) {
    const forms = [...document.forms];
    const inputs = globalThis.govaultCollect(root, "input").filter((el) => !el.disabled);
    const passwords = inputs.filter((el) => el.type === "password" && el.value && visible(el));
    const fresh = passwords.filter((el) => (el.getAttribute("autocomplete") || "").includes("new-password"));
    // On a change form the last filled field is the new password.
    const password = fresh.length ? fresh[fresh.length - 1] : passwords.length > 1 ? passwords[passwords.length - 1] : passwords[0];
    // Username: the field pickFields would fill, looking at the page as
    // if the password field were the login form's.
    const described = inputs.map((el) => describe(el, forms));
    const picked = globalThis.govaultPickFields(described);
    let username = picked.username >= 0 ? inputs[picked.username].value.trim() : "";
    if (password && !username) {
      const before = inputs.filter((el) => (el.type === "email" || el.type === "text") && el.value && visible(el) && el.compareDocumentPosition(password) & Node.DOCUMENT_POSITION_FOLLOWING);
      username = before.length ? before[before.length - 1].value.trim() : "";
    }
    return { username, password: password ? password.value : "" };
  }

  let lastSent = "";
  function report(root) {
    const { username, password } = credentials(root);
    const key = `${username}\n${password}`;
    if ((!username && !password) || key === lastSent) {
      return;
    }
    lastSent = key;
    const msg = password ? { type: "captured", username, password } : { type: "capturedUsername", username };
    browser.runtime.sendMessage(msg).catch(() => {});
  }

  document.addEventListener("submit", (e) => report(e.target), true);
  // Pages that sign in by script send no submit event.
  document.addEventListener(
    "click",
    (e) => {
      if (!e.isTrusted) {
        return;
      }
      // The click may come from inside a shadow root; look at the real
      // target, not the host element the document sees.
      const target = (e.composedPath && e.composedPath()[0]) || e.target;
      const button = target.closest && target.closest('button, input[type="submit"], input[type="button"], [role="button"]');
      if (button) {
        report(button.form || document);
      }
    },
    true,
  );
  document.addEventListener(
    "keydown",
    (e) => {
      const target = (e.composedPath && e.composedPath()[0]) || e.target;
      if (e.isTrusted && e.key === "Enter" && target instanceof HTMLInputElement) {
        report(target.form || document);
      }
    },
    true,
  );
})();
