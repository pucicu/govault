// GoVault save bar: the background page injects it into the top frame
// after the user signed in or registered with credentials GoVault does
// not have. It never sees the password; it only reports the user's
// choice. It lives in a closed shadow root and ignores synthetic clicks,
// so the page can neither read nor press it.
"use strict";

(async () => {
  const t = (key, subs) => browser.i18n.getMessage(key, subs) || key;
  const old = document.getElementById("govault-save-bar");
  if (old) {
    old.remove();
  }
  const info = await browser.runtime.sendMessage({ type: "barInfo" }).catch(() => null);
  if (!info || !info.ok || !info.result) {
    return;
  }
  const { state, name, username } = info.result;

  const host = document.createElement("div");
  host.id = "govault-save-bar";
  host.style.cssText = "all: initial; position: fixed; top: 12px; right: 12px; z-index: 2147483647;";
  const root = host.attachShadow({ mode: "closed" });
  const markup = `
    <style>
      .bar { font: 13px -apple-system, system-ui, sans-serif; color: #1d1d1f; background: #f5f5f7;
             border: 1px solid rgba(0,0,0,.15); border-radius: 10px; box-shadow: 0 8px 30px rgba(0,0,0,.25);
             padding: 12px 14px; width: 300px; }
      .head { display: flex; align-items: center; gap: 8px; font-weight: 600; margin-bottom: 4px; }
      .sub { color: #6e6e73; margin-bottom: 10px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .actions { display: flex; justify-content: flex-end; gap: 8px; }
      button { font: inherit; border-radius: 6px; padding: 4px 12px; border: 1px solid rgba(0,0,0,.2); background: #fff; color: inherit; cursor: pointer; }
      button.primary { background: #0a66d8; border-color: #0a66d8; color: #fff; }
      .done { color: #1a7f37; }
      .err { color: #c42b1c; }
      @media (prefers-color-scheme: dark) {
        .bar { background: #2c2c2e; color: #f5f5f7; border-color: rgba(255,255,255,.15); }
        .sub { color: #a1a1a6; }
        button { background: #3a3a3c; border-color: rgba(255,255,255,.2); }
      }
    </style>
    <div class="bar" role="dialog">
      <div class="head"><svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path d="M12 2 4 5v6c0 5 3.4 9.4 8 11 4.6-1.6 8-6 8-11V5z" fill="#1d6fe0"/><circle cx="12" cy="10" r="2.4" fill="#fff"/><path d="M11 11.5h2l.6 5h-3.2z" fill="#fff"/></svg><span class="title"></span></div>
      <div class="sub"></div>
      <div class="actions"><button class="no" type="button"></button><button class="primary yes" type="button"></button></div>
    </div>`;
  // Fixed markup, parsed apart from the page and without innerHTML.
  const parsed = new DOMParser().parseFromString(markup, "text/html");
  root.append(...[...parsed.head.childNodes, ...parsed.body.childNodes].map((n) => document.importNode(n, true)));
  root.querySelector(".title").textContent = state === "changed" ? t("saveBarUpdateTitle", [name]) : t("saveBarSaveTitle", [name]);
  root.querySelector(".sub").textContent = username || t("saveBarNoUsername");
  const yes = root.querySelector(".yes");
  const no = root.querySelector(".no");
  yes.textContent = state === "changed" ? t("saveBarUpdate") : t("saveBarSave");
  no.textContent = t("saveBarNotNow");

  async function decide(save) {
    yes.disabled = no.disabled = true;
    const reply = await browser.runtime.sendMessage({ type: "barDecision", save }).catch((err) => ({ ok: false, error: String(err) }));
    if (!save) {
      host.remove();
      return;
    }
    const sub = root.querySelector(".sub");
    if (reply && reply.ok) {
      sub.className = "sub done";
      sub.textContent = t("saveBarSaved");
      root.querySelector(".actions").remove();
      setTimeout(() => host.remove(), 4000);
    } else {
      sub.className = "sub err";
      sub.textContent = (reply && reply.error) || t("errorGeneric");
      no.disabled = false;
    }
  }
  yes.addEventListener("click", (e) => e.isTrusted && decide(true));
  no.addEventListener("click", (e) => e.isTrusted && decide(false));
  document.documentElement.append(host);
})();
