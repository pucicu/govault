// GoVault fill script, injected into the frames of the active tab after
// fields.js when the user clicks Fill. It keeps no state between
// fills beyond the two functions below, and fills only if the frame is
// still on the origin the background page matched the login against.
"use strict";

(() => {
  if (globalThis.__govaultFill) {
    return;
  }

  function visible(el) {
    if (el.type === "hidden" || el.getClientRects().length === 0) {
      return false;
    }
    const style = getComputedStyle(el);
    return style.visibility !== "hidden" && style.display !== "none" && Number(style.opacity) !== 0;
  }

  function describe(el, forms) {
    return {
      tag: el.tagName.toLowerCase(),
      type: el.type,
      name: el.name,
      id: el.id,
      autocomplete: el.getAttribute("autocomplete") || "",
      placeholder: el.placeholder || "",
      label: el.labels && el.labels[0] ? el.labels[0].textContent.trim() : "",
      ariaLabel: el.getAttribute("aria-label") || "",
      visible: visible(el),
      disabled: el.disabled,
      readOnly: Boolean(el.readOnly),
      maxLength: el.maxLength > 0 ? el.maxLength : 0,
      form: el.form ? forms.indexOf(el.form) : -1,
    };
  }

  function scan() {
    const inputs = globalThis.govaultCollect(document, "input");
    const forms = [...document.forms];
    return { inputs, picked: globalThis.govaultPickFields(inputs.map((el) => describe(el, forms))) };
  }

  function scanForm(kind) {
    const els = globalThis.govaultCollect(document, "input, select");
    const forms = [...document.forms];
    return { els, picked: globalThis.govaultPickFormFields(els.map((el) => describe(el, forms)), kind) };
  }

  function selectValue(el, value) {
    const options = [...el.options].map((o) => ({ value: o.value, text: o.text }));
    const i = globalThis.govaultOptionFor(options, value);
    if (i < 0) {
      return false;
    }
    el.focus();
    el.selectedIndex = i;
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
    return true;
  }

  // setValue goes through the prototype's setter and fires the events a
  // user's typing would, so frameworks that track input see the value.
  function setValue(el, value) {
    el.focus();
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
    setter.call(el, value);
    // Frameworks listen to different events; send what typing and
    // leaving the field would. composed lets them cross shadow roots.
    el.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, composed: true }));
    el.dispatchEvent(new InputEvent("input", { bubbles: true, composed: true, inputType: "insertReplacementText", data: value }));
    el.dispatchEvent(new KeyboardEvent("keyup", { bubbles: true, composed: true }));
    el.dispatchEvent(new Event("change", { bubbles: true, composed: true }));
    el.dispatchEvent(new FocusEvent("blur", { composed: true }));
  }

  globalThis.__govaultFill = {
    // detect reports which fields the page has, so the background page
    // asks the host only for values it can use.
    detect(origin) {
      if (location.origin !== origin) {
        return null;
      }
      const { picked } = scan();
      return { username: picked.username >= 0, password: picked.password >= 0, totp: picked.totp >= 0 };
    },
    fill(origin, values) {
      if (location.origin !== origin) {
        return [];
      }
      const { inputs, picked } = scan();
      const filled = [];
      for (const field of ["username", "password", "totp"]) {
        if (picked[field] >= 0 && typeof values[field] === "string") {
          setValue(inputs[picked[field]], values[field]);
          filled.push(field);
        }
      }
      return filled;
    },
    // detectForms reports whether the page has a payment form or an
    // address form, so the popup can offer cards or identities.
    detectForms(origin) {
      if (location.origin !== origin) {
        return null;
      }
      const card = scanForm("card").picked;
      const id = scanForm("identity").picked;
      const address = ["address1", "postalCode", "city", "lastName", "firstName", "fullName"].filter((k) => id[k] !== undefined);
      return { card: card.number !== undefined, identity: address.length >= 2 };
    },
    // fillForm puts a card's or identity's values into the matching
    // fields and returns the keys it filled.
    fillForm(origin, kind, values) {
      if (location.origin !== origin) {
        return [];
      }
      const { els, picked } = scanForm(kind);
      const filled = [];
      for (const [key, index] of Object.entries(picked)) {
        const el = els[index];
        let value = values[key];
        if (key === "exp" && values.expMonth && values.expYear) {
          value = globalThis.govaultExpiryText(el, values.expMonth, values.expYear);
        } else if (key === "expMonth" && value && el.tagName !== "SELECT") {
          value = value.padStart(2, "0");
        } else if (key === "expYear" && value && el.tagName !== "SELECT" && el.maxLength === 2) {
          value = value.slice(-2);
        }
        if (!value) {
          continue;
        }
        if (el.tagName === "SELECT") {
          if (selectValue(el, value) || (key === "expMonth" && selectValue(el, value.padStart(2, "0")))) {
            filled.push(key);
          }
          continue;
        }
        setValue(el, value);
        filled.push(key);
      }
      return filled;
    },
    // fillNew puts a generated password into the page's new-password
    // fields (password and confirmation), else into its empty password
    // fields. It returns how many it filled.
    fillNew(origin, password) {
      if (location.origin !== origin) {
        return 0;
      }
      const fields = globalThis.govaultCollect(document, 'input[type="password"]').filter((el) => visible(el) && !el.disabled && !el.readOnly);
      const fresh = fields.filter((el) => (el.getAttribute("autocomplete") || "").includes("new-password"));
      const empty = fields.filter((el) => !el.value);
      const targets = fresh.length ? fresh : empty.length ? empty : fields.slice(0, 1);
      for (const el of targets) {
        setValue(el, password);
      }
      return targets.length;
    },
  };
})();
