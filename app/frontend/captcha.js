import { call } from "./bridge.js";
import { store, subscribe } from "./store.js";

const $ = (id) => document.getElementById(id);
let dismissed = new Set();

function current() {
  return [...store.captchas.values()].find((c) => !dismissed.has(c.id));
}

function sync() {
  const dlg = $("captchaDialog");
  const c = current();
  if (!c) {
    if (dlg.open) dlg.close();
    return;
  }
  if (dlg.open && Number(dlg.dataset.id) === c.id) return;
  dlg.dataset.id = c.id;
  $("captchaCount").textContent = store.captchas.size > 1 ? `(${store.captchas.size} waiting)` : "";
  $("captchaWhat").textContent = c.link ? `${c.host}: ${c.link}` : c.host;
  $("captchaPrompt").textContent = c.prompt || "Enter the characters you see.";
  $("captchaImage").src = c.image || "";
  $("captchaAnswer").value = "";
  if (!dlg.open) dlg.showModal();
  $("captchaAnswer").focus();
}

async function answer() {
  const id = Number($("captchaDialog").dataset.id);
  const text = $("captchaAnswer").value.trim();
  if (!text) return;
  await call("AnswerCaptcha", id, text);
}

export function captchaCount() {
  return store.captchas.size;
}

export function reopenCaptchas() {
  dismissed = new Set();
  sync();
}

export function initCaptcha() {
  $("captchaSubmit").addEventListener("click", () => answer().catch(() => {}));
  $("captchaAnswer").addEventListener("keydown", (e) => {
    if (e.key === "Enter") answer().catch(() => {});
  });
  $("captchaSkip").addEventListener("click", () => call("SkipCaptcha", Number($("captchaDialog").dataset.id)).catch(() => {}));
  $("captchaLater").addEventListener("click", () => {
    dismissed.add(Number($("captchaDialog").dataset.id));
    sync();
  });
  $("captchaDialog").addEventListener("cancel", (e) => {
    e.preventDefault();
    $("captchaLater").click();
  });
  subscribe(sync);
}
