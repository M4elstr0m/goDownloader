import { call } from "./bridge.js";
import { t } from "./i18n.js";
import { renderGraph } from "./graph.js";
import { icon } from "./icons.js";
import { hostIcon } from "./hosts.js";
import { bytes, speed, eta, esc, statusText, fileType, iconForName } from "./format.js";
import { captchaCount, reopenCaptchas } from "./captcha.js";
import { persistUi, store, subscribe, changed, linksIn, groups, matches, packageKey } from "./store.js";

const $ = (id) => document.getElementById(id);
let activeTab = "downloads";
let settingsOpen = false;
let graphOpen = false;

export function currentTab() {
  return activeTab;
}

export function selectTab(name) {
  activeTab = name;
  renderTabs();
  for (const p of ["downloads", "grabber", "graph", "settings"]) {
    $(`panel-${p}`).classList.toggle("active", p === name);
  }
  changed();
}

function renderTabs() {
  const t = [
    ["downloads", "download", "Downloads"],
    ["grabber", "grabber", "Links"],
  ];
  if (graphOpen) t.push(["graph", "graph", "Network"]);
  if (settingsOpen) t.push(["settings", "settings", "Settings"]);
  $("tabs").innerHTML = t
    .map(([id, ic, label]) => `<div class="tab ${id === activeTab ? "active" : ""}" role="tab" data-tab="${id}" data-testid="tab-${id}">${icon(ic)}<span>${label}</span>${id === "settings" || id === "graph" ? `<button class="close" data-testid="tab-${id}-close" aria-label="Close ${label}">✕</button>` : ""}</div>`)
    .join("");
}

export function openGraph() {
  graphOpen = true;
  selectTab("graph");
  renderGraph($("panel-graph"));
}

export function openSettings() {
  settingsOpen = true;
  selectTab("settings");
}

function closeGraph() {
  graphOpen = false;
  selectTab("downloads");
}

function closeSettings() {
  settingsOpen = false;
  selectTab("downloads");
}

export function initStatusbar() {
  $("statusbar").addEventListener("click", (e) => {
    if (e.target.closest("[data-testid=status-captcha]")) reopenCaptchas();
  });
}

export function initTabs() {
  $("tabs").addEventListener("click", (e) => {
    const tab = e.target.closest(".tab");
    if (e.target.closest(".close")) return tab?.dataset.tab === "graph" ? closeGraph() : closeSettings();
    if (tab) selectTab(tab.dataset.tab);
  });
  renderTabs();
}

const dlCols = [
  ["name", "Name", 22], ["size", "Size", 10], ["host", "Hoster", 8], ["conn", "Connection", 9], ["status", "Status", 8],
  ["speed", "Speed", 7], ["eta", "ETA", 7], ["loaded", "Bytes Loaded", 10], ["progress", "Progress", 9], ["dest", "Save to", 11], ["comment", "Comment", 5],
];
const lgCols = [["name", "Name", 40], ["dest", "Save to", 26], ["size", "Size", 10], ["host", "Hoster", 12], ["avail", "Availability", 12]];

function isSelected(l) {
  return store.selection.has(l.id);
}

function tooltips(l) {
  const dir = l.dest ? l.dest.replace(/[\\/][^\\/]*$/, "") : "";
  return { name: l.name, status: statusText(l), dest: dir, comment: l.comment || "", host: l.host, avail: l.online ? "Online" : l.error || "Offline" };
}

function cells(tab, l) {
  const remaining = l.size > 0 ? l.size - l.done : -1;
  const pct = l.size > 0 ? Math.min(100, (l.done / l.size) * 100) : 0;
  const dir = l.dest ? l.dest.replace(/[\\/][^\\/]*$/, "") : "";
  const bar = `<div class="bar ${l.state === "finished" ? "done" : ""}"><i style="width:${pct}%"></i><span>${pct.toFixed(2)} %</span></div>`;
  const avail = l.online ? "Online" : "Offline";
  return {
    name: `${l.variants ? `<select class="variant" data-variant data-testid="variant-${l.id}" title="${esc(t("Choose the version to download"))}">${l.variants.map((v) => `<option value="${v.id}" ${v.id === l.id ? "selected" : ""}>${esc(variantLabel(v))}</option>`).join("")}</select>` : ""}<span class="cell-icon" data-icon="${iconForName(l.name, l.kind)}" ${l.kind ? `data-kind="${esc(l.kind)}" title="${esc(l.kind)}"` : ""}>${icon(iconForName(l.name, l.kind)) || icon("file")}</span>${esc(l.name)}`,
    size: l.size > 0 || l.state === "finished" ? bytes(l.size) : "?",
    host: hostIcon(l.host) + esc(l.host),
    conn: l.connections ? String(l.connections) : "",
    status: esc(statusText(l)),
    speed: l.state === "downloading" ? speed(l.speed) : "",
    eta: l.state === "downloading" ? eta(remaining, l.speed) : "",
    loaded: bytes(l.done),
    progress: bar,
    dest: esc(dir),
    comment: esc(l.comment || ""),
    avail: `<span class="${l.online ? "st-online" : "st-offline"}">${avail}</span>`,
  };
}

function statusClass(l) {
  return l.state === "failed" ? "st-failed" : l.state === "finished" ? "st-finished" : l.state === "paused" ? "st-paused" : "";
}

function packageCells(tab, g) {
  const size = g.links.reduce((n, l) => n + (l.size > 0 ? l.size : 0), 0);
  const done = g.links.reduce((n, l) => n + l.done, 0);
  const finished = g.links.filter((l) => l.state === "finished").length;
  const spd = g.links.reduce((n, l) => n + (l.state === "downloading" ? l.speed : 0), 0);
  const pct = size > 0 ? Math.min(100, (done / size) * 100) : 0;
  const base = Object.fromEntries((tab === "downloads" ? dlCols : lgCols).map(([k]) => [k, ""]));
  return {
    ...base,
    size: bytes(size),
    status: tab === "downloads" ? `${finished} / ${g.links.length}` : "",
    speed: spd ? speed(spd) : "",
    loaded: bytes(done),
    progress: `<div class="bar ${finished === g.links.length ? "done" : ""}"><i style="width:${pct}%"></i><span>${pct.toFixed(2)} %</span></div>`,
    avail: tab === "grabber" ? `${g.links.filter((l) => l.online).length} online` : "",
  };
}

const sortKeys = {
  name: (l) => l.name.toLowerCase(), size: (l) => l.size, host: (l) => l.host, conn: (l) => l.connections, status: (l) => l.state,
  speed: (l) => l.speed, eta: (l) => (l.speed ? (l.size - l.done) / l.speed : Infinity), loaded: (l) => l.done,
  progress: (l) => (l.size > 0 ? l.done / l.size : 0), dest: (l) => l.dest, comment: (l) => l.comment || "", avail: (l) => (l.online ? 1 : 0),
};

function compare(col, dir) {
  const key = sortKeys[col];
  return (a, b) => {
    const x = key(a), y = key(b);
    return (x < y ? -1 : x > y ? 1 : 0) * dir;
  };
}

function renderTable(tab, cols, list) {
  const f = store.filters[tab];
  const sort = store.sort[tab];
  let gs = groups(list);
  if (sort.col) {
    const cmp = compare(sort.col, sort.dir);
    gs = gs.map((g) => ({ ...g, links: [...g.links].sort(cmp) }));
    if (sort.col === "name") gs.sort((a, b) => (a.name.toLowerCase() < b.name.toLowerCase() ? -1 : 1) * sort.dir);
    else if (sort.col === "size") gs.sort((a, b) => (a.links.reduce((n, l) => n + l.size, 0) - b.links.reduce((n, l) => n + l.size, 0)) * sort.dir);
  }
  const arrow = (k) => (sort.col === k ? icon(sort.dir > 0 ? "up" : "down").replace("<svg", '<svg class="sort"') : "");
  let html = `<colgroup>${cols.map(([k, , w]) => `<col data-col="${k}" style="width:${store.widths[tab][k] ?? w}%">`).join("")}</colgroup><thead><tr>${cols.map(([k, t]) => `<th data-col="${k}" data-testid="${tab}-th-${k}" ${sort.col === k ? `data-sort="${sort.dir > 0 ? "asc" : "desc"}" aria-sort="${sort.dir > 0 ? "ascending" : "descending"}"` : ""}><span class="th-in"><span class="th-text">${t}</span>${arrow(k)}</span>${k === cols[cols.length - 1][0] ? "" : `<span class="th-resize" data-resize="${k}" data-testid="${tab}-resize-${k}"></span>`}</th>`).join("")}</tr></thead><tbody>`;
  const rows = [];
  const head = html;
  for (const g of gs) {
    const matching = g.links.filter((l) => matches(l, f) && (tab !== "grabber" || (passesViews(l, f))));
    const visible = collapseVariants(matching);
    if (!visible.length) continue;
    const key = packageKey(tab, g.name);
    const collapsed = store.collapsed.has(key);
    const pc = packageCells(tab, { name: g.name, links: visible });
    const allSel = visible.every(isSelected);
    let html = `<tr class="row package ${allSel ? "selected" : ""}" data-pkg="${esc(g.name)}" data-testid="pkg-${esc(g.name)}">`;
    cols.forEach(([k], i) => {
      html += `<td data-col="${k}" class="${i === 0 ? "name" : ""}">${i === 0 ? `<span class="twisty" data-twisty>${collapsed ? "▸" : "▾"}</span><span class="cell-icon">${icon("package")}</span>${esc(g.name)} [${visible.length}]` : pc[k]}</td>`;
    });
    html += "</tr>";
    rows.push(html);
    if (collapsed) continue;
    for (const l of visible) {
      const c = cells(tab, l);
      let row = `<tr class="row link ${isSelected(l) ? "selected" : ""}" ${tab === "grabber" ? 'draggable="true"' : ""} data-id="${l.id}" data-testid="row-${l.id}" data-state="${l.state}" data-priority="${l.priority || 0}" ${l.disabled ? 'data-disabled="1"' : ""}>`;
      const tips = tooltips(l);
      cols.forEach(([k]) => {
        const cls = (k === "status" ? statusClass(l) : "") + (["size", "speed", "loaded"].includes(k) ? " num" : "") + (k === "name" ? " name" : "");
        row += `<td class="${cls}" data-col="${k}"${tips[k] ? ` title="${esc(tips[k])}"` : ""}>${c[k]}</td>`;
      });
      row += "</tr>";
      rows.push(row);
    }
  }
  return { head, rows };
}

// Several versions of one video (sizes, with or without sound) are one entry with a drop down, like the original.
function collapseVariants(links) {
  const families = new Map();
  for (const l of links) {
    if (!l.group || !["muxed", "video", "audio"].includes(l.kind) || l.state === "finished" || l.state === "downloading") continue;
    const key = `${l.group}|${l.kind === "audio" ? "audio" : "picture"}`;
    if (!families.has(key)) families.set(key, []);
    families.get(key).push(l);
  }
  const hidden = new Set();
  const shown = new Map();
  for (const list of families.values()) {
    if (list.length < 2) continue;
    const pick = list.find((l) => !l.disabled) || list[0];
    for (const l of list) if (l !== pick) hidden.add(l.id);
    shown.set(pick.id, list);
  }
  return links.filter((l) => !hidden.has(l.id)).map((l) => (shown.has(l.id) ? { ...l, variants: shown.get(l.id) } : l));
}

function variantLabel(l) {
  const q = l.kind === "audio" ? t("Audio") : l.height > 0 ? `${l.height}p` : l.name;
  const extra = l.kind === "video" ? ` ${t("video only")}` : "";
  return `${q}${extra}${l.size > 0 ? ` · ${bytes(l.size)}` : ""}`;
}

function passesViews(l, f) {
  if (f.types.size && !f.types.has(fileType(l.name))) return false;
  if (f.hosters.size && !f.hosters.has(l.host)) return false;
  return true;
}

function overviewDownloads(list) {
  const pkgs = new Set(list.map((l) => l.package)).size;
  const total = list.reduce((n, l) => n + (l.size > 0 ? l.size : 0), 0);
  const done = list.reduce((n, l) => n + l.done, 0);
  const run = list.filter((l) => l.state === "downloading");
  const spd = run.reduce((n, l) => n + l.speed, 0);
  const conns = run.reduce((n, l) => n + l.connections, 0);
  const kv = [
    ["Package(s)", pkgs, "pkgs"], ["Total Bytes", bytes(total), "total"], ["Bytes loaded", bytes(done), "loaded"], ["ETA", eta(total - done, spd), "eta"], ["Open Connections", conns, "conns"],
    ["Link(s)", list.length, "links"], ["Downloadspeed", speed(spd), "speed"], ["Remaining Bytes", bytes(total - done), "remaining"], ["Running Downloads", run.length, "running"],
  ];
  return `<h3>${icon("download")}Download Overview</h3><div class="overview-grid">${kv.map(([k, v, id]) => `<span class="k">${k}:</span><b data-testid="ov-${id}">${v}</b>`).join("")}</div>`;
}

function overviewGrabber(list) {
  const pkgs = new Set(list.map((l) => l.package)).size;
  const total = list.reduce((n, l) => n + (l.size > 0 ? l.size : 0), 0);
  const hosters = new Set(list.map((l) => l.host)).size;
  const online = list.filter((l) => l.online).length;
  const kv = [["Package(s)", pkgs, "pkgs"], ["Total Bytes", bytes(total), "total"], ["Hoster(s)", hosters, "hosters"], ["Link(s)", list.length, "links"], ["Online", online, "online"], ["Offline", list.length - online, "offline"]];
  return `<h3>${icon("download")}Overview</h3><div class="overview-grid">${kv.map(([k, v, id]) => `<span class="k">${k}:</span><b data-testid="ov-${id}">${v}</b>`).join("")}</div>`;
}

function bottomBar(tab) {
  const f = store.filters[tab];
  const fields = [["name", "File Name"], ["host", "Hoster"], ["package", "Package Name"], ["comment", "Comment"]];
  const fieldKey = { name: "name", host: "hoster", package: "package", comment: "comment" };
  const sel = `<select data-testid="${tab}-search-field">${fields.map(([k, t]) => `<option value="${fieldKey[k]}" ${f.field === fieldKey[k] ? "selected" : ""}>${t}</option>`).join("")}</select>`;
  const mode =
    tab === "downloads"
      ? `<select data-testid="downloads-filter"><option value="all" ${f.mode === "all" ? "selected" : ""}>All Downloads</option><option value="running" ${f.mode === "running" ? "selected" : ""}>Running Downloads</option><option value="finished" ${f.mode === "finished" ? "selected" : ""}>Finished Downloads</option><option value="failed" ${f.mode === "failed" ? "selected" : ""}>Failed Downloads</option></select>`
      : `<button data-testid="grabber-start-all" ${linksIn("grabber").some((l) => l.online) ? "" : "disabled"}>${icon("play")}Start all Downloads</button>`;
  const group = tab === "grabber" ? `<button data-testid="grabber-group" title="${esc(t("Put the selected links into one package (Ctrl+G), or drag them onto a package"))}" ${selectedIds().length ? "" : "disabled"}>${icon("package")}${t("New package")}</button>` : "";
  return `<button data-testid="${tab}-add">${icon("add")}Add New Links</button>${group}${sel}<input type="text" data-testid="${tab}-search" placeholder="Please enter the file name you are looking for..." value="${esc(f.text)}">${mode}`;
}

function renderViews() {
  const list = linksIn("grabber");
  const f = store.filters.grabber;
  const count = (fn) => list.reduce((m, l) => m.set(fn(l), (m.get(fn(l)) || 0) + 1), new Map());
  const ft = count((l) => fileType(l.name));
  const hs = count((l) => l.host);
  const section = (title, map, set, kind) => `<h3>${title}</h3>${[...map].map(([k, n]) => `<div class="view-row"><label for="v-${kind}-${esc(k)}">${esc(k)} (${n})</label><input type="checkbox" id="v-${kind}-${esc(k)}" data-view="${kind}" data-value="${esc(k)}" data-testid="view-${kind}-${esc(k)}" ${set.has(k) ? "checked" : ""}></div>`).join("")}`;
  return `<h3>Views</h3>${section("File Types", ft, f.types, "type")}${section("Hoster", hs, f.hosters, "host")}`;
}

let stable = { downloads: "", grabber: "" };
function setHTML(el, html, key) {
  if (stable[key] === html) return;
  stable[key] = html;
  el.innerHTML = html;
}

const tables = new Map();

const rowKey = (html) => html.slice(0, html.indexOf(">")).match(/data-(?:id|pkg)="[^"]*"/)?.[0] ?? html.slice(0, 80);

// Only the rows whose markup changed are replaced; the table is rebuilt when its shape changes.
function setTable(table, key, { head, rows }) {
  const prev = tables.get(key);
  const keys = rows.map(rowKey);
  const sameShape = prev && prev.head === head && prev.keys.length === keys.length && prev.keys.every((k, i) => k === keys[i]);
  if (!sameShape) {
    table.innerHTML = head + rows.join("") + "</tbody>";
  } else {
    const body = table.tBodies[0];
    for (let i = 0; i < rows.length; i++) {
      if (rows[i] !== prev.rows[i]) body.rows[i].outerHTML = rows[i];
    }
  }
  tables.set(key, { head, rows, keys });
}

function keepFocus(root, fn) {
  const a = document.activeElement;
  const id = a && root.contains(a) ? a.dataset.testid : null;
  const pos = a && a.selectionStart != null ? a.selectionStart : null;
  fn();
  if (id) {
    const n = root.querySelector(`[data-testid="${id}"]`);
    if (n) {
      n.focus();
      if (pos != null && n.setSelectionRange) n.setSelectionRange(pos, pos);
    }
  }
}

function build(panelId, tab) {
  const el = $(panelId);
  if (el.dataset.built) return;
  el.dataset.built = "1";
  el.innerHTML =
    tab === "downloads"
      ? `<div class="table-wrap" data-testid="downloads-table-wrap"><table data-testid="downloads-table"></table></div><div class="overview" data-testid="downloads-overview"></div><div class="bottombar" data-testid="downloads-bottom"></div>`
      : `<div class="split"><div class="table-wrap"><table data-testid="grabber-table"></table></div><aside class="views" data-testid="grabber-views"></aside></div><div class="overview" data-testid="grabber-overview"></div><div class="bottombar" data-testid="grabber-bottom"></div>`;
}

export function renderAll() {
  build("panel-downloads", "downloads");
  build("panel-grabber", "grabber");
  const dl = linksIn("downloads").filter((l) => {
    const m = store.filters.downloads.mode;
    return m === "all" || (m === "running" && l.state === "downloading") || (m === "finished" && l.state === "finished") || (m === "failed" && l.state === "failed");
  });
  const lg = linksIn("grabber");

  const d = renderTable("downloads", dlCols, dl);
  const dp = $("panel-downloads");
  const dt = dp.querySelector("table");
  const dsc = dp.querySelector(".table-wrap").scrollTop;
  setTable(dt, "downloads", d);
  dp.querySelector(".table-wrap").scrollTop = dsc;
  dp.querySelector(".overview").innerHTML = overviewDownloads(linksIn("downloads"));
  keepFocus(dp.querySelector(".bottombar"), () => setHTML(dp.querySelector(".bottombar"), bottomBar("downloads"), "dbb"));

  const g = renderTable("grabber", lgCols, lg);
  const gp = $("panel-grabber");
  setTable(gp.querySelector("table"), "grabber", g);
  setHTML(gp.querySelector(".views"), renderViews(), "views");
  gp.querySelector(".overview").innerHTML = overviewGrabber(lg);
  keepFocus(gp.querySelector(".bottombar"), () => setHTML(gp.querySelector(".bottombar"), bottomBar("grabber"), "gbb"));

  updateToolbar();
}

function selectedIds() {
  return [...store.selection].filter((id) => store.links.has(id));
}

function visibleIds(tab) {
  return [...$(`panel-${tab}`).querySelectorAll("tr.link")].map((r) => Number(r.dataset.id));
}

export function initTables(handlers) {
  for (const tab of ["downloads", "grabber"]) {
    const panel = $(`panel-${tab}`);
    panel.addEventListener("mousedown", (e) => {
      if ((e.shiftKey || e.ctrlKey || e.metaKey) && e.target.closest("tr.row") && !e.target.closest("select, input, button, textarea")) {
        e.preventDefault();
        getSelection()?.removeAllRanges();
      }
    });
    if (tab === "grabber") {
      panel.addEventListener("dragstart", (e) => {
        const row = e.target.closest?.("tr.link");
        if (!row) return;
        if (!rowSelected(row)) selectRow(tab, row, {});
        e.dataTransfer?.setData("text/plain", "godl-links");
      });
      const target = (e) => e.target.closest?.("tr.package");
      panel.addEventListener("dragover", (e) => {
        if (!target(e)) return;
        e.preventDefault();
        for (const r of panel.querySelectorAll("tr.drop")) r.classList.remove("drop");
        target(e).classList.add("drop");
      });
      panel.addEventListener("dragleave", (e) => target(e)?.classList.remove("drop"));
      panel.addEventListener("drop", (e) => {
        const row = target(e);
        if (!row) return;
        e.preventDefault();
        row.classList.remove("drop");
        handlers.moveToPackage(row.dataset.pkg);
      });
    }
    panel.addEventListener("click", (e) => {
      const th = e.target.closest("th[data-col]");
      if (th && !e.target.closest(".th-resize")) {
        const sort = store.sort[tab];
        if (sort.col !== th.dataset.col) store.sort[tab] = { col: th.dataset.col, dir: 1 };
        else if (sort.dir === 1) sort.dir = -1;
        else store.sort[tab] = { col: null, dir: 1 };
        persistUi();
        return changed();
      }
      const twisty = e.target.closest("[data-twisty]");
      const row = e.target.closest("tr.row");
      if (twisty && row) {
        const key = packageKey(tab, row.dataset.pkg);
        store.collapsed.has(key) ? store.collapsed.delete(key) : store.collapsed.add(key);
        persistUi();
        return changed();
      }
      if (row) return selectRow(tab, row, e);
      const btn = e.target.closest("button");
      if (btn?.dataset.testid === `${tab}-add`) handlers.openAdd();
      if (btn?.dataset.testid === "grabber-start-all") handlers.startAllGrabbed();
      if (btn?.dataset.testid === "grabber-group") handlers.groupSelected();
    });
    panel.addEventListener("change", async (e) => {
      const sel = e.target.closest("select[data-variant]");
      if (!sel) return;
      try {
        await call("ChooseVariant", Number(sel.value));
      } catch (err) {
        alert(err?.message || String(err));
      }
    });
    panel.addEventListener("pointerdown", (e) => {
      const grip = e.target.closest(".th-resize");
      if (!grip || e.button !== 0) return;
      e.preventDefault();
      const table = grip.closest("table");
      const cols = [...table.querySelectorAll("col")];
      const i = cols.findIndex((c) => c.dataset.col === grip.dataset.resize);
      const a = cols[i], b = cols[i + 1];
      const total = table.getBoundingClientRect().width;
      const startX = e.clientX, wa = parseFloat(a.style.width), wb = parseFloat(b.style.width);
      const min = 3;
      grip.setPointerCapture(e.pointerId);
      const move = (ev) => {
        const delta = ((ev.clientX - startX) / total) * 100;
        const na = Math.min(Math.max(wa + delta, min), wa + wb - min);
        a.style.width = `${na}%`;
        b.style.width = `${wa + wb - na}%`;
      };
      const up = () => {
        grip.removeEventListener("pointermove", move);
        grip.removeEventListener("pointerup", up);
        store.widths[tab][a.dataset.col] = parseFloat(a.style.width);
        store.widths[tab][b.dataset.col] = parseFloat(b.style.width);
        persistUi();
      };
      grip.addEventListener("pointermove", move);
      grip.addEventListener("pointerup", up);
    });
    panel.addEventListener("dblclick", (e) => {
      const grip = e.target.closest(".th-resize");
      if (!grip) return;
      delete store.widths[tab];
      store.widths[tab] = {};
      persistUi();
      changed();
    });
    panel.addEventListener("contextmenu", (e) => {
      const row = e.target.closest("tr.row");
      e.preventDefault();
      if (!row) {
        clearSelection();
        return handlers.contextMenu(tab, e.clientX, e.clientY);
      }
      if (!rowSelected(row)) selectRow(tab, row, {});
      handlers.contextMenu(tab, e.clientX, e.clientY);
    });
    panel.addEventListener("input", (e) => {
      const t = e.target.dataset.testid;
      if (t === `${tab}-search`) {
        store.filters[tab].text = e.target.value;
        changed();
      }
    });
    panel.addEventListener("change", (e) => {
      const t = e.target.dataset.testid;
      if (t === `${tab}-search-field`) store.filters[tab].field = e.target.value;
      else if (t === "downloads-filter") store.filters.downloads.mode = e.target.value;
      else if (e.target.dataset.view === "type") toggle(store.filters.grabber.types, e.target.dataset.value, e.target.checked);
      else if (e.target.dataset.view === "host") toggle(store.filters.grabber.hosters, e.target.dataset.value, e.target.checked);
      else return;
      changed();
    });
  }
  subscribe(renderAll);
}

function toggle(set, v, on) {
  on ? set.add(v) : set.delete(v);
}

function rowSelected(row) {
  if (row.dataset.id) return store.selection.has(Number(row.dataset.id));
  return row.classList.contains("selected");
}

function selectRow(tab, row, e) {
  let ids;
  if (row.dataset.id) {
    ids = [Number(row.dataset.id)];
  } else {
    ids = [...store.links.values()].filter((l) => l.package === row.dataset.pkg && (tab === "grabber") === (l.state === "grabbed")).map((l) => l.id);
  }
  if (e.shiftKey && store.anchor != null && row.dataset.id) {
    const vis = visibleIds(tab);
    const a = vis.indexOf(store.anchor);
    const b = vis.indexOf(ids[0]);
    if (a >= 0 && b >= 0) ids = vis.slice(Math.min(a, b), Math.max(a, b) + 1);
    store.selection = new Set(ids);
  } else if (e.ctrlKey || e.metaKey) {
    for (const id of ids) store.selection.has(id) ? store.selection.delete(id) : store.selection.add(id);
    store.anchor = ids[0];
  } else {
    store.selection = new Set(ids);
    store.anchor = ids[0];
  }
  changed();
}

let cursorId = null;

export function moveSelection(key, extend) {
  const tab = activeTab === "grabber" ? "grabber" : "downloads";
  const ids = visibleIds(tab);
  if (!ids.length) return;
  const from = cursorId != null && ids.includes(cursorId) ? cursorId : store.anchor;
  const cur = ids.indexOf(from);
  let next = cur;
  if (key === "ArrowDown") next = Math.min(ids.length - 1, cur + 1);
  else if (key === "ArrowUp") next = cur < 0 ? 0 : Math.max(0, cur - 1);
  else if (key === "Home") next = 0;
  else if (key === "End") next = ids.length - 1;
  if (next < 0) next = 0;
  const id = ids[next];
  cursorId = id;
  const anchor = store.anchor != null && ids.includes(store.anchor) ? ids.indexOf(store.anchor) : next;
  if (extend) {
    store.selection = new Set(ids.slice(Math.min(anchor, next), Math.max(anchor, next) + 1));
  } else {
    store.selection = new Set([id]);
    store.anchor = id;
  }
  changed();
  requestAnimationFrame(() => document.querySelector(`#panel-${tab} tr[data-id="${id}"]`)?.scrollIntoView({ block: "nearest" }));
}

export function selectAllVisible() {
  store.selection = new Set(visibleIds(activeTab === "grabber" ? "grabber" : "downloads"));
  changed();
}

export function getSelected() {
  return selectedIds();
}

export function clearSelection() {
  store.selection = new Set();
}

function updateToolbar() {
  const has = selectedIds().length > 0 && activeTab === "downloads";
  for (const id of ["top", "up", "down", "bottom"]) {
    const b = document.querySelector(`[data-testid="tb-move-${id}"]`);
    if (b) b.disabled = !has;
  }
  const pause = document.querySelector('[data-testid="tb-pause"]');
  if (pause) pause.classList.toggle("pressed", !!store.settings.paused);
  const start = document.querySelector('[data-testid="tb-start"]');
  if (start) start.classList.toggle("pressed", store.running);
  const rc = document.querySelector('[data-testid="tb-reconnect"]');
  if (rc) rc.classList.toggle("pressed", !!store.settings.autoReconnect);
  const clear = document.querySelector('[data-testid="tb-clear"]');
  if (clear) clear.disabled = !linksIn("downloads").some((l) => l.state === "finished");
  const sb = $("statusbar");
  const run = linksIn("downloads").filter((l) => l.state === "downloading");
  const totalSpeed = run.reduce((n, l) => n + l.speed, 0);
  document.title = run.length ? `goDownloader (${speed(totalSpeed)})` : "goDownloader";
  const nc = captchaCount();
  sb.innerHTML = `${nc ? `<span class="statuslink" data-testid="status-captcha">${nc > 1 ? t("{n} captchas waiting", { n: nc }) : t("1 captcha waiting")}</span>` : ""}<span class="unavailable" data-testid="status-premium" title="Accounts are not implemented yet">+ Add a Premium Account...</span><span style="margin-left:auto" data-testid="status-summary">${t("{n} running, {speed}", { n: run.length, speed: speed(run.reduce((n, l) => n + l.speed, 0)) })}${store.settings.speedLimitOn ? " (limited)" : ""}${store.settings.paused ? " (paused)" : ""}</span>`;
}
