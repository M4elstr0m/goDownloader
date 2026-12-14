import { call } from "./bridge.js";

let dict = new Map();
let observer = null;
const ATTRS = ["title", "placeholder", "aria-label", "alt"];

export function t(key, vars) {
  let s = dict.get(key) ?? key;
  if (vars) s = s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? "");
  return s;
}

function translateText(node) {
  const raw = node.nodeValue;
  const key = raw.trim();
  if (!key) return;
  const hit = dict.get(key);
  if (hit && hit !== key) node.nodeValue = raw.replace(key, hit);
}

function translateAttrs(el) {
  for (const a of ATTRS) {
    const v = el.getAttribute?.(a);
    if (!v) continue;
    const hit = dict.get(v.trim());
    if (hit && hit !== v) el.setAttribute(a, hit);
  }
}

function translateTree(root) {
  if (root.nodeType === Node.TEXT_NODE) return translateText(root);
  if (root.nodeType !== Node.ELEMENT_NODE) return;
  if (root.matches?.("script, style, textarea, pre")) return;
  translateAttrs(root);
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (n.nodeType === Node.TEXT_NODE) {
      if (!n.parentElement?.closest("textarea, pre, script, style")) translateText(n);
    } else translateAttrs(n);
  }
}

export function pickLanguage(setting, available) {
  const codes = new Set(available.map((l) => l.code));
  const wanted = setting || (navigator.language || "en").toLowerCase();
  if (codes.has(wanted)) return wanted;
  const base = wanted.split("-")[0];
  return codes.has(base) ? base : "en";
}

export async function initI18n(setting) {
  let code = "en";
  try {
    code = pickLanguage(setting, (await call("Locales")) || []);
    if (code !== "en") dict = new Map(Object.entries((await call("LocaleStrings", code)) || {}));
  } catch {}
  document.documentElement.lang = code;
  if (dict.size === 0) return code;
  translateTree(document.body);
  observer?.disconnect();
  observer = new MutationObserver((muts) => {
    for (const m of muts) {
      if (m.type === "childList") m.addedNodes.forEach(translateTree);
      else if (m.type === "characterData") translateText(m.target);
      else if (m.type === "attributes") translateAttrs(m.target);
    }
  });
  observer.observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ATTRS });
  return code;
}
