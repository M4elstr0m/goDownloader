import { call, onEvent } from "./bridge.js";
import { setByteUnit } from "./format.js";

export const store = {
  links: new Map(),
  settings: { downloadDir: "", maxParallel: 3, chunks: 1, speedLimitOn: false, speedLimit: 0, removeFinished: "never", ifExists: "rename", paused: false, reconnectMode: "off", proxyMode: "system", usenetConnections: 4 },
  running: false,
  caps: { pickFolder: false },
  captchas: new Map(),
  selection: new Set(),
  anchor: null,
  collapsed: new Set(),
  widths: { downloads: {}, grabber: {} },
  sort: { downloads: { col: null, dir: 1 }, grabber: { col: null, dir: 1 } },
  filters: {
    downloads: { field: "name", text: "", mode: "all" },
    grabber: { field: "name", text: "", types: new Set(), hosters: new Set() },
  },
  listeners: new Set(),
};

const UI_KEY = "godl.ui";

export function persistUi() {
  try {
    localStorage.setItem(UI_KEY, JSON.stringify({ sort: store.sort, widths: store.widths, collapsed: [...store.collapsed] }));
  } catch {}
}

try {
  const saved = JSON.parse(localStorage.getItem(UI_KEY) || "null");
  if (saved?.sort) store.sort = { ...store.sort, ...saved.sort };
  if (saved?.widths) store.widths = { ...store.widths, ...saved.widths };
  if (saved?.collapsed) store.collapsed = new Set(saved.collapsed);
} catch {}

export function subscribe(fn) {
  store.listeners.add(fn);
}

let scheduled = false;
export function changed() {
  if (scheduled) return;
  scheduled = true;
  requestAnimationFrame(() => {
    scheduled = false;
    for (const fn of store.listeners) fn();
  });
}

export async function reload() {
  const [links, settings, running, captchas] = await Promise.all([call("Links"), call("Settings"), call("Running"), call("Captchas")]);
  store.caps = await call("Capabilities");
  store.captchas = new Map((captchas || []).map((c) => [c.id, c]));
  store.links = new Map((links || []).map((l) => [l.id, l]));
  store.settings = settings;
  setByteUnit(settings.byteUnit);
  store.running = running;
  changed();
}

export function applySettings(s) {
  if ((s.rev ?? 0) >= (store.settings.rev ?? 0)) {
    store.settings = s;
    setByteUnit(s.byteUnit);
  }
}

async function apply(ev) {
  switch (ev.Kind) {
    case "removed":
      store.links.delete(ev.Link.id);
      store.selection.delete(ev.Link.id);
      break;
    case "order":
      await reload();
      return;
    case "captcha":
      ev.CaptchaDone ? store.captchas.delete(ev.Captcha.id) : store.captchas.set(ev.Captcha.id, ev.Captcha);
      break;
    case "settings":
      applySettings(ev.Settings);
      store.running = await call("Running");
      break;
    case "progress":
      store.links.set(ev.Link.id, ev.Link);
      changedSoon();
      return;
    default:
      store.links.set(ev.Link.id, ev.Link);
  }
  changed();
}

let soon = null;
// Progress ticks arrive for every running download; a few repaints per second are plenty.
function changedSoon() {
  if (soon) return;
  soon = setTimeout(() => {
    soon = null;
    changed();
  }, 250);
}

export async function start() {
  let buffer = [];
  let live = false;
  await onEvent((ev) => {
    if (live) apply(ev);
    else buffer.push(ev);
  });
  await reload();
  const early = buffer;
  buffer = [];
  live = true;
  for (const ev of early) await apply(ev);
  if (early.length) await reload();
}

export function linksIn(tab) {
  const all = [...store.links.values()];
  return tab === "grabber" ? all.filter((l) => l.state === "grabbed") : all.filter((l) => l.state !== "grabbed");
}

export function groups(list) {
  const map = new Map();
  for (const l of list) {
    if (!map.has(l.package)) map.set(l.package, []);
    map.get(l.package).push(l);
  }
  return [...map].map(([name, links]) => ({ name, links }));
}

export function matches(l, f) {
  const text = f.text.trim().toLowerCase();
  if (!text) return true;
  const field = { name: l.name, hoster: l.host, package: l.package, comment: l.comment || "" }[f.field] ?? l.name;
  return field.toLowerCase().includes(text);
}

export function packageKey(tab, name) {
  return `${tab}:${name}`;
}
