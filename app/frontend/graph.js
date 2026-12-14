import { store } from "./store.js";
import { speed, bytes, esc } from "./format.js";
import { hostIcon } from "./hosts.js";

const KEY = "godl.stats";
const MAX_SAMPLES = 900;
const SERIES = ["--color-accent", "--color-success", "--color-warning", "--color-danger", "--color-icon", "--color-text", "--color-text-muted", "--color-border-strong"];
const DASH = ["", "6 3", "2 3", "8 3 2 3", "", "6 3", "2 3", "8 3 2 3"];

const samples = [];
const hostSum = new Map();
let record = { total: 0, hosts: {} };
let windowSecs = 300;
let drops = 0;
let peakRecent = [];
let dropArmed = true;
let sessionPeak = 0;

try {
  const saved = JSON.parse(localStorage.getItem(KEY) || "null");
  if (saved) record = { total: saved.total || 0, hosts: saved.hosts || {} };
} catch {}

function persist() {
  try {
    localStorage.setItem(KEY, JSON.stringify(record));
  } catch {}
}

export function sample() {
  const per = {};
  const hosts = {};
  let total = 0;
  for (const l of store.links.values()) {
    if (l.state !== "downloading") continue;
    per[l.id] = { v: l.speed || 0, name: l.name, host: l.host };
    hosts[l.host] = (hosts[l.host] || 0) + (l.speed || 0);
    total += l.speed || 0;
  }
  const running = Object.keys(per).length;
  samples.push({ t: Date.now(), total, per, running });
  if (samples.length > MAX_SAMPLES) samples.shift();

  sessionPeak = Math.max(sessionPeak, total);
  let dirty = false;
  if (total > record.total) { record.total = total; dirty = true; }
  for (const [h, v] of Object.entries(hosts)) {
    const e = (hostSum.get(h) || { sum: 0, n: 0 });
    if (v > 0) { e.sum += v; e.n++; }
    hostSum.set(h, e);
    if (v > (record.hosts[h] || 0)) { record.hosts[h] = v; dirty = true; }
  }
  if (dirty) persist();

  peakRecent.push(total);
  if (peakRecent.length > 8) peakRecent.shift();
  const ref = Math.max(...peakRecent);
  if (running > 0 && ref > 100 * 1024 && total < ref * 0.4) {
    if (dropArmed) { drops++; dropArmed = false; }
  } else if (total >= ref * 0.7) dropArmed = true;
}

function visible() {
  const cut = Date.now() - windowSecs * 1000;
  return samples.filter((s) => s.t >= cut);
}

function niceMax(v) {
  if (v <= 0) return 1024;
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p;
  return 10 * p;
}

function chart(series, xs, label, testid) {
  const W = 640, H = 190, L = 58, R = 10, T = 10, B = 22;
  const max = niceMax(Math.max(0, ...series.flatMap((s) => s.points)));
  const t0 = xs.length ? xs[0] : Date.now() - windowSecs * 1000;
  const span = Math.max(1, (xs.length ? xs[xs.length - 1] : Date.now()) - t0);
  const x = (t) => L + ((t - t0) / span) * (W - L - R);
  const y = (v) => T + (1 - v / max) * (H - T - B);
  let g = "";
  for (let i = 0; i <= 4; i++) {
    const v = (max / 4) * i;
    g += `<line class="g-grid" x1="${L}" x2="${W - R}" y1="${y(v)}" y2="${y(v)}"/><text class="g-axis" x="${L - 6}" y="${y(v) + 4}" text-anchor="end">${esc(speed(v))}</text>`;
  }
  const secs = Math.round(span / 1000);
  g += `<text class="g-axis" x="${L}" y="${H - 5}">-${secs}s</text><text class="g-axis" x="${W - R}" y="${H - 5}" text-anchor="end">now</text>`;
  const lines = series
    .map((s, i) => {
      const pts = s.points.map((v, k) => `${x(xs[k]).toFixed(1)},${y(v).toFixed(1)}`).join(" ");
      if (!pts) return "";
      const area = s.area && s.points.length > 1 ? `<polygon class="g-area" points="${L},${y(0)} ${pts} ${x(xs[xs.length - 1]).toFixed(1)},${y(0)}"/>` : "";
      return `${area}<polyline class="g-line" data-series="${esc(s.key)}" fill="none" stroke="var(${SERIES[i % SERIES.length]})" stroke-dasharray="${DASH[i % DASH.length]}" points="${pts}"/>`;
    })
    .join("");
  return `<svg class="g-svg" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(label)}" data-testid="${testid}">${g}${lines}</svg>`;
}

function perDownload(list) {
  const totals = new Map();
  for (const s of list) for (const [id, p] of Object.entries(s.per)) {
    const e = totals.get(id) || { name: p.name, max: 0 };
    e.max = Math.max(e.max, p.v);
    totals.set(id, e);
  }
  return [...totals.entries()].sort((a, b) => b[1].max - a[1].max).slice(0, SERIES.length);
}

export function renderGraph(root, force = true) {
  if (!force && root.querySelector(".graph") && root.contains(document.activeElement)) return;
  const list = visible();
  const xs = list.map((s) => s.t);
  const nonzero = list.filter((s) => s.total > 0);
  const avg = nonzero.length ? nonzero.reduce((n, s) => n + s.total, 0) / nonzero.length : 0;
  const cur = list.length ? list[list.length - 1].total : 0;
  const running = list.length ? list[list.length - 1].running : 0;
  const top = perDownload(list);
  const cards = [
    ["Current speed", speed(cur), "cur"],
    ["Average speed", speed(avg), "avg"],
    ["Peak this session", speed(sessionPeak), "peak"],
    ["Record", speed(record.total), "record"],
    ["Network drops", String(drops), "drops"],
    ["Active downloads", String(running), "active"],
  ];
  const hostRows = new Set([...hostSum.keys(), ...Object.keys(record.hosts)]);
  const bytesBy = {};
  for (const l of store.links.values()) bytesBy[l.host] = (bytesBy[l.host] || 0) + (l.done || 0);
  const lastHosts = {};
  if (list.length) for (const p of Object.values(list[list.length - 1].per)) lastHosts[p.host] = (lastHosts[p.host] || 0) + p.v;
  const rows = [...hostRows].filter(Boolean).sort().map((h) => {
    const e = hostSum.get(h);
    return `<tr data-host="${esc(h)}"><td>${hostIcon(h)}${esc(h)}</td><td class="num">${speed(lastHosts[h] || 0)}</td><td class="num">${e && e.n ? speed(e.sum / e.n) : "~"}</td><td class="num" data-testid="graph-host-max">${speed(record.hosts[h] || 0)}</td><td class="num">${bytes(bytesBy[h] || 0)}</td></tr>`;
  }).join("");
  const legend = top.map(([id, e], i) => `<li><svg width="26" height="10" aria-hidden="true"><line x1="0" x2="26" y1="5" y2="5" stroke="var(${SERIES[i % SERIES.length]})" stroke-width="2" stroke-dasharray="${DASH[i % DASH.length]}"/></svg><span>${esc(e.name)}</span></li>`).join("");
  root.innerHTML = `<div class="graph" data-testid="graph-view">
    <div class="g-cards">${cards.map(([k, v, id]) => `<div class="g-card"><span class="k">${k}</span><b data-testid="graph-${id}">${esc(v)}</b></div>`).join("")}</div>
    <div class="g-bar"><label for="graphWindow">Time range</label><select id="graphWindow" data-testid="graph-window"><option value="60" ${windowSecs === 60 ? "selected" : ""}>1 minute</option><option value="300" ${windowSecs === 300 ? "selected" : ""}>5 minutes</option><option value="900" ${windowSecs === 900 ? "selected" : ""}>15 minutes</option></select><button id="graphReset" data-testid="graph-reset">Reset records</button></div>
    <section class="g-box"><h3>Network speed</h3>${chart([{ key: "total", area: true, points: list.map((s) => s.total) }], xs, "Network speed", "graph-total")}</section>
    <section class="g-box"><h3>Speed of each download</h3>${chart(top.map(([id, e]) => ({ key: e.name, points: list.map((s) => s.per[id]?.v || 0) })), xs, "Speed of each download", "graph-each")}<ul class="g-legend" data-testid="graph-legend">${legend || '<li class="empty">No download is running.</li>'}</ul></section>
    <section class="g-box"><h3>File hosts</h3><table class="plain g-hosts" data-testid="graph-hosts"><thead><tr><th>Host</th><th>Now</th><th>Average</th><th>Maximum reached</th><th>Loaded</th></tr></thead><tbody>${rows || '<tr><td colspan="5" class="empty">Nothing measured yet.</td></tr>'}</tbody></table></section>
  </div>`;
  root.querySelector("#graphWindow").addEventListener("change", (e) => { windowSecs = Number(e.target.value); renderGraph(root); });
  root.querySelector("#graphReset").addEventListener("click", () => { record = { total: 0, hosts: {} }; hostSum.clear(); drops = 0; sessionPeak = 0; persist(); renderGraph(root); });
}
