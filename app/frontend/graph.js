import { call } from "./bridge.js";
import { store, applySettings } from "./store.js";
import { speed, bytes, esc } from "./format.js";
import { hostIcon } from "./hosts.js";

const KEY = "godl.stats";
const MAX_SAMPLES = 900;
const SERIES = ["--color-accent", "--color-success", "--color-warning", "--color-danger", "--color-icon", "--color-text", "--color-text-muted", "--color-border-strong"];
const DASH = ["", "6 3", "2 3", "8 3 2 3", "", "6 3", "2 3", "8 3 2 3"];

const samples = [];
const hostSum = new Map();
let record = { total: 0, hosts: {}, line: 0 };
let windowSecs = 300;
let drops = 0;
let peakRecent = [];
let dropArmed = true;
let sessionPeak = 0;
let prevNet = null;
let history = null;
let historyAt = 0;

export async function refreshHistory(force = false) {
  if (!force && Date.now() - historyAt < 30000) return;
  historyAt = Date.now();
  try {
    history = await call("History", 30);
  } catch {}
}

function historySection() {
  if (!history?.days?.length) return "";
  const W = 640, H = 150, L = 58, B = 20, T = 8;
  const max = niceMax(Math.max(0, ...history.days.map((d) => d.total)));
  const bw = (W - L - 8) / history.days.length;
  const bars = history.days.map((d, i) => { const h = (d.total / max) * (H - B - T); return `<rect class="g-bar-rect" x="${(L + i * bw + 1).toFixed(1)}" y="${(H - B - h).toFixed(1)}" width="${Math.max(1, bw - 2).toFixed(1)}" height="${h.toFixed(1)}"><title>${esc(d.date)}: ${esc(bytes(d.total))}</title></rect>`; }).join("");
  const ticks = [0, 0.5, 1].map((f) => `<line class="g-grid" x1="${L}" x2="${W - 8}" y1="${(H - B - f * (H - B - T)).toFixed(1)}" y2="${(H - B - f * (H - B - T)).toFixed(1)}"/><text class="g-axis" x="${L - 6}" y="${(H - B - f * (H - B - T) + 4).toFixed(1)}" text-anchor="end">${esc(bytes(max * f))}</text>`).join("");
  const first = history.days[0].date, last = history.days[history.days.length - 1].date;
  const rows = Object.entries(history.hosts).sort((a, b) => b[1] - a[1]).slice(0, 10).map(([h, n]) => `<tr><td>${hostIcon(h)}${esc(h)}</td><td class="num">${bytes(n)}</td></tr>`).join("");
  return `<section class="g-box" data-testid="graph-history"><h3>Last 30 days</h3><svg class="g-svg" viewBox="0 0 ${W} ${H}" role="img" aria-label="Downloaded data per day">${ticks}${bars}<text class="g-axis" x="${L}" y="${H - 5}">${esc(first)}</text><text class="g-axis" x="${W - 8}" y="${H - 5}" text-anchor="end">${esc(last)}</text></svg><p class="hint" style="padding:0 var(--space-3)">Total: <b data-testid="history-total">${esc(bytes(history.total))}</b></p><table class="plain g-hosts"><thead><tr><th>Host</th><th>Downloaded</th></tr></thead><tbody>${rows || '<tr><td colspan="2" class="empty">Nothing downloaded yet.</td></tr>'}</tbody></table></section>`;
}
let net = { supported: null, iface: "", rx: 0, tx: 0, peakRx: 0 };

try {
  const saved = JSON.parse(localStorage.getItem(KEY) || "null");
  if (saved) record = { total: saved.total || 0, hosts: saved.hosts || {}, line: saved.line || 0 };
} catch {}

function persist() {
  try {
    localStorage.setItem(KEY, JSON.stringify(record));
  } catch {}
}

export function recordNet(c) {
  const now = Date.now();
  if (!c?.supported) {
    net.supported = false;
    return;
  }
  net.supported = true;
  net.iface = c.iface;
  if (prevNet) {
    const dt = (now - prevNet.t) / 1000;
    const diff = (a, b) => (a >= b ? a - b : b < 2 ** 32 ? a + 2 ** 32 - b : 0);
    if (dt > 0) {
      net.rx = diff(c.rx, prevNet.rx) / dt;
      net.tx = diff(c.tx, prevNet.tx) / dt;
      net.peakRx = Math.max(net.peakRx, net.rx);
      if (net.rx > (record.line || 0)) { record.line = net.rx; persist(); }
    }
  }
  prevNet = { t: now, rx: c.rx, tx: c.tx };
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
  samples.push({ t: Date.now(), total, per, running, sysRx: net.supported ? net.rx : null, sysTx: net.tx });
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
  refreshHistory(force).then(() => {});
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
  const sysNow = net.supported ? net.rx : 0;
  const capacity = store.settings.lineSpeedMbit > 0 ? store.settings.lineSpeedMbit * 125000 : Math.max(record.line || 0, sysNow);
  const ours = Math.min(cur, sysNow || cur);
  const others = Math.max(0, sysNow - ours);
  const free = Math.max(0, capacity - Math.max(sysNow, ours));
  const pct = (v) => (capacity > 0 ? Math.min(100, (v / capacity) * 100).toFixed(1) : 0);
  const bandwidth = net.supported === false
    ? `<section class="g-box" data-testid="graph-bandwidth"><h3>Bandwidth on this computer</h3><p class="empty">The system does not give network counters here, so other applications cannot be measured.</p></section>`
    : `<section class="g-box" data-testid="graph-bandwidth"><h3>Bandwidth on this computer</h3>
      <div class="g-share" role="img" aria-label="${esc(`goDownloader ${speed(ours)}, other applications ${speed(others)}, free ${speed(free)}`)}"><span class="s-ours" style="width:${pct(ours)}%"></span><span class="s-others" style="width:${pct(others)}%"></span><span class="s-free" style="width:${pct(free)}%"></span></div>
      <ul class="g-legend"><li><i class="sw s-ours"></i><span>goDownloader: <b data-testid="bw-ours">${esc(speed(ours))}</b></span></li><li><i class="sw s-others"></i><span>Other applications and system: <b data-testid="bw-others">${esc(speed(others))}</b></span></li><li><i class="sw s-free"></i><span>Free: <b data-testid="bw-free">${esc(speed(free))}</b></span></li><li><span>System upload: <b data-testid="bw-up">${esc(speed(net.supported ? net.tx : 0))}</b></span></li></ul>
      <div class="g-bar"><label for="lineSpeed">Connection speed (Mbit/s)</label><input id="lineSpeed" data-testid="graph-line-speed" type="text" inputmode="numeric" maxlength="5" placeholder="0" value="${store.settings.lineSpeedMbit || ""}"><span class="hint">0 or empty: the fastest speed seen so far (${esc(speed(record.line || 0))}) is used.</span></div>
      ${chart([{ key: "system", area: true, points: list.map((s) => s.sysRx ?? 0) }, { key: "ours", points: list.map((s) => Math.min(s.total, s.sysRx ?? s.total)) }, { key: "others", points: list.map((s) => Math.max(0, (s.sysRx ?? 0) - s.total)) }], xs, "Bandwidth of the computer", "graph-system")}
      <p class="hint" style="padding:0 var(--space-3) var(--space-3)">Measured on ${esc(net.iface || "all network interfaces")}. The traffic of other applications is the rest of the system traffic, the operating system does not report it per program without extra privileges.</p>
    </section>`;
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
    ${bandwidth}
    <section class="g-box"><h3>Network speed</h3>${chart([{ key: "total", area: true, points: list.map((s) => s.total) }], xs, "Network speed", "graph-total")}</section>
    <section class="g-box"><h3>Speed of each download</h3>${chart(top.map(([id, e]) => ({ key: e.name, points: list.map((s) => s.per[id]?.v || 0) })), xs, "Speed of each download", "graph-each")}<ul class="g-legend" data-testid="graph-legend">${legend || '<li class="empty">No download is running.</li>'}</ul></section>
    ${historySection()}
    <section class="g-box"><h3>File hosts</h3><table class="plain g-hosts" data-testid="graph-hosts"><thead><tr><th>Host</th><th>Now</th><th>Average</th><th>Maximum reached</th><th>Loaded</th></tr></thead><tbody>${rows || '<tr><td colspan="5" class="empty">Nothing measured yet.</td></tr>'}</tbody></table></section>
  </div>`;
  root.querySelector("#graphWindow").addEventListener("change", (e) => { windowSecs = Number(e.target.value); renderGraph(root); });
  root.querySelector("#lineSpeed")?.addEventListener("input", (e) => { e.target.value = e.target.value.replace(/\D/g, "").slice(0, 5); });
  root.querySelector("#lineSpeed")?.addEventListener("change", async (e) => {
    applySettings(await call("UpdateSettings", { lineSpeedMbit: Number(e.target.value || 0) }));
    renderGraph(root);
  });
  root.querySelector("#graphReset").addEventListener("click", () => { record = { total: 0, hosts: {}, line: 0 }; hostSum.clear(); drops = 0; sessionPeak = 0; persist(); renderGraph(root); });
}
