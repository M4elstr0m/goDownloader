import { call, onEvent } from "./bridge.js";

export const store = {
  links: new Map(),
  settings: { downloadDir: "", maxParallel: 3, chunks: 1, speedLimitOn: false, speedLimit: 0, removeFinished: "never", ifExists: "rename", paused: false },
  running: false,
  selection: new Set(),
  anchor: null,
  collapsed: new Set(),
  filters: {
    downloads: { field: "name", text: "", mode: "all" },
    grabber: { field: "name", text: "", types: new Set(), hosters: new Set() },
  },
  listeners: new Set(),
};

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
  const [links, settings, running] = await Promise.all([call("Links"), call("Settings"), call("Running")]);
  store.links = new Map((links || []).map((l) => [l.id, l]));
  store.settings = settings;
  store.running = running;
  changed();
}

export function applySettings(s) {
  if ((s.rev ?? 0) >= (store.settings.rev ?? 0)) store.settings = s;
}

export async function start() {
  await reload();
  await onEvent(async (ev) => {
    switch (ev.Kind) {
      case "removed":
        store.links.delete(ev.Link.id);
        store.selection.delete(ev.Link.id);
        break;
      case "order":
        await reload();
        return;
      case "settings":
        applySettings(ev.Settings);
        store.running = await call("Running");
        break;
      default:
        store.links.set(ev.Link.id, ev.Link);
    }
    changed();
  });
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
