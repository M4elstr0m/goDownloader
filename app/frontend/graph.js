import { call } from "./bridge.js";
import { store, applySettings } from "./store.js";
import { speed, bytes, eta, esc } from "./format.js";
import { hostIcon } from "./hosts.js";
import { t } from "./i18n.js";

const KEY = "godl.stats";
const MAX_SAMPLES = 3600;
const SERIES = ["--color-accent", "--color-success", "--color-warning", "--color-danger", "--color-icon", "--color-text", "--color-text-muted", "--color-border-strong"];
const DASH = ["", "6 3", "2 3", "8 3 2 3", "", "6 3", "2 3", "8 3 2 3"];
const RANGES = [[60, () => t("1 minute")], [300, () => t("5 minutes")], [900, () => t("15 minutes")], [3600, () => t("1 hour")]];

const samples = [];
const hostSum = new Map();
const chartData = new Map();
let record = { total: 0, hosts: {}, line: 0 };
let windowSecs = 300;
let histDays = 30;
let drops = 0;
let peakRecent = [];
let dropArmed = true;
let sessionPeak = 0;
let prevNet = null;
let history = null;
let historyAt = 0;
let historyFor = 30;
let hovering = false;
let hidden = new Set();
let speedState = null;
let speedAt = 0;
let speedBusy = false;
let net = { supported: null, iface: "", rx: 0, tx: 0, peakRx: 0 };

// Everything on this panel belongs to the running session and is forgotten when the program closes.
function persist() {}

async function resetEverything() {
  record = { total: 0, hosts: {}, line: 0 };
  hostSum.clear();
  samples.length = 0;
  drops = 0;
  sessionPeak = 0;
  peakRecent.length = 0;
  dropArmed = true;
  net.peakRx = 0;
  history = null;
  historyAt = 0;
  speedState = null;
  speedAt = 0;
  try {
    await call("ResetHistory");
    await call("SpeedtestClear");
  } catch {}
  await refreshHistory(true);
}

export async function refreshHistory(force = false) {
  if (!force && historyFor === histDays && Date.now() - historyAt < 30000) return;
  historyAt = Date.now();
  historyFor = histDays;
  try {
    history = await call("History", histDays);
  } catch {}
}

async function refreshSpeed(force = false) {
  if (!force && speedState && Date.now() - speedAt < 5000) return;
  speedAt = Date.now();
  try {
    speedState = await call("SpeedtestStatus");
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
  let conns = 0;
  const queue = { downloading: 0, queued: 0, paused: 0, grabbed: 0, finished: 0, failed: 0 };
  for (const l of store.links.values()) {
    if (l.state in queue) queue[l.state]++;
    if (l.state !== "downloading") continue;
    per[l.id] = { v: l.speed || 0, name: l.name, host: l.host };
    hosts[l.host] = (hosts[l.host] || 0) + (l.speed || 0);
    total += l.speed || 0;
    conns += l.connections || 0;
  }
  const running = Object.keys(per).length;
  samples.push({ t: Date.now(), total, per, hosts, running, conns, queue, sysRx: net.supported ? net.rx : null, sysTx: net.tx });
  if (samples.length > MAX_SAMPLES) samples.shift();

  sessionPeak = Math.max(sessionPeak, total);
  let dirty = false;
  if (total > record.total) { record.total = total; dirty = true; }
  for (const [h, v] of Object.entries(hosts)) {
    const e = hostSum.get(h) || { sum: 0, n: 0 };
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

const count = (n) => (Number.isInteger(n) ? String(n) : n.toFixed(1));

function clock(ts) {
  const d = new Date(ts);
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function lineChart({ id, label, series, xs, fmt = speed, stacked = false, height = 190 }) {
  const W = 640, H = height, L = 76, R = 10, T = 10, B = 22;
  const shown = series.map((s, i) => ({ ...s, i, off: hidden.has(`${id}:${s.key}`) }));
  const live = shown.filter((s) => !s.off);
  let tops = live.map((s) => s.points);
  if (stacked) {
    const acc = new Array(xs.length).fill(0);
    tops = live.map((s) => s.points.map((v, k) => (acc[k] += v)));
  }
  const max = niceMax(Math.max(0, ...tops.flat()));
  const t0 = xs.length ? xs[0] : Date.now() - windowSecs * 1000;
  const span = Math.max(1, (xs.length ? xs[xs.length - 1] : Date.now()) - t0);
  const x = (tm) => L + ((tm - t0) / span) * (W - L - R);
  const y = (v) => T + (1 - v / max) * (H - T - B);
  let g = "";
  for (let i = 0; i <= 4; i++) {
    const v = (max / 4) * i;
    g += `<line class="g-grid" x1="${L}" x2="${W - R}" y1="${y(v)}" y2="${y(v)}"/><text class="g-axis" x="${L - 6}" y="${y(v) + 4}" text-anchor="end">${esc(fmt(v))}</text>`;
  }
  const secs = Math.round(span / 1000);
  g += `<text class="g-axis" x="${L}" y="${H - 5}">-${secs >= 120 ? Math.round(secs / 60) + "m" : secs + "s"}</text><text class="g-axis" x="${W - R}" y="${H - 5}" text-anchor="end">now</text>`;
  let body = "";
  const base = new Array(xs.length).fill(0);
  live.forEach((s, n) => {
    const top = tops[n];
    const pts = top.map((v, k) => `${x(xs[k]).toFixed(1)},${y(v).toFixed(1)}`).join(" ");
    if (!pts) return;
    const color = `var(${SERIES[s.i % SERIES.length]})`;
    let area = "";
    if (stacked && xs.length > 1) {
      const lower = base.map((v, k) => `${x(xs[k]).toFixed(1)},${y(v).toFixed(1)}`).reverse().join(" ");
      area = `<polygon class="g-area" style="fill:${color};opacity:.35" points="${pts} ${lower}"/>`;
      top.forEach((v, k) => (base[k] = v));
    } else if (s.area && xs.length > 1) {
      area = `<polygon class="g-area" points="${L},${y(0)} ${pts} ${x(xs[xs.length - 1]).toFixed(1)},${y(0)}"/>`;
    }
    body += `${area}<polyline class="g-line" data-series="${esc(s.key)}" fill="none" stroke="${color}" stroke-dasharray="${stacked ? "" : DASH[s.i % DASH.length]}" points="${pts}"/>`;
  });
  chartData.set(id, { xs, series: live.map((s) => ({ label: s.label || s.key, points: s.points, color: `var(${SERIES[s.i % SERIES.length]})` })), fmt, L, R, W, t0, span });
  const legend = shown.map((s) => `<li><button type="button" class="g-toggle${s.off ? " off" : ""}" data-toggle="${esc(id + ":" + s.key)}" aria-pressed="${!s.off}"><svg width="22" height="10" aria-hidden="true"><line x1="0" x2="22" y1="5" y2="5" stroke="var(${SERIES[s.i % SERIES.length]})" stroke-width="3" stroke-dasharray="${stacked ? "" : DASH[s.i % DASH.length]}"/></svg><span>${esc(s.label || s.key)}</span></button></li>`).join("");
  return `<svg class="g-svg" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(label)}" data-testid="${id}" data-chart="${id}">${g}${body}<line class="g-cross" x1="0" x2="0" y1="${T}" y2="${H - B}" visibility="hidden"/></svg>${legend ? `<ul class="g-legend g-legend-small">${legend}</ul>` : ""}`;
}

function spark(points, color = "--color-accent") {
  if (points.length < 2) return `<svg class="g-spark" viewBox="0 0 100 24" aria-hidden="true"></svg>`;
  const max = Math.max(1, ...points);
  const step = 100 / (points.length - 1);
  const pts = points.map((v, i) => `${(i * step).toFixed(1)},${(22 - (v / max) * 20).toFixed(1)}`).join(" ");
  return `<svg class="g-spark" viewBox="0 0 100 24" aria-hidden="true" preserveAspectRatio="none"><polygon points="0,24 ${pts} 100,24" fill="var(${color})" opacity=".2"/><polyline points="${pts}" fill="none" stroke="var(${color})" stroke-width="1.5" vector-effect="non-scaling-stroke"/></svg>`;
}

function donut(parts, label, testid) {
  const total = parts.reduce((n, p) => n + p.n, 0);
  let off = 25;
  const rings = total === 0 ? "" : parts.filter((p) => p.n > 0).map((p) => {
    const pct = (p.n / total) * 100;
    const el = `<circle r="15.9155" cx="21" cy="21" fill="none" stroke="var(${p.color})" stroke-width="6" stroke-dasharray="${pct.toFixed(2)} ${(100 - pct).toFixed(2)}" stroke-dashoffset="${off.toFixed(2)}"><title>${esc(p.label)}: ${p.n}</title></circle>`;
    off -= pct;
    return el;
  }).join("");
  const legend = parts.map((p) => `<li><i class="sw" style="background:var(${p.color})"></i><span>${esc(p.label)}: <b>${p.n}</b></span></li>`).join("");
  return `<div class="g-donut" data-testid="${testid}"><svg viewBox="0 0 42 42" role="img" aria-label="${esc(label)}"><circle r="15.9155" cx="21" cy="21" fill="none" stroke="var(--color-progress-track)" stroke-width="6"/>${rings}<text x="21" y="23.5" text-anchor="middle" class="g-donut-n">${total}</text></svg><ul class="g-legend g-col">${legend}</ul></div>`;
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

function historySection() {
  if (!history?.days?.length) return "";
  const W = 640, H = 150, L = 58, B = 20, T = 8;
  const max = niceMax(Math.max(0, ...history.days.map((d) => d.total)));
  const bw = (W - L - 8) / history.days.length;
  const bars = history.days.map((d, i) => { const h = (d.total / max) * (H - B - T); return `<rect class="g-bar-rect" x="${(L + i * bw + 1).toFixed(1)}" y="${(H - B - h).toFixed(1)}" width="${Math.max(1, bw - 2).toFixed(1)}" height="${h.toFixed(1)}"><title>${esc(d.date)}: ${esc(bytes(d.total))}</title></rect>`; }).join("");
  const ticks = [0, 0.5, 1].map((f) => `<line class="g-grid" x1="${L}" x2="${W - 8}" y1="${(H - B - f * (H - B - T)).toFixed(1)}" y2="${(H - B - f * (H - B - T)).toFixed(1)}"/><text class="g-axis" x="${L - 6}" y="${(H - B - f * (H - B - T) + 4).toFixed(1)}" text-anchor="end">${esc(bytes(max * f))}</text>`).join("");
  const first = history.days[0].date, last = history.days[history.days.length - 1].date;
  const ranked = Object.entries(history.hosts).sort((a, b) => b[1] - a[1]).slice(0, 10);
  const top = ranked.length ? ranked[0][1] : 1;
  const rows = ranked.map(([h, n]) => `<tr><td>${hostIcon(h)}${esc(h)}</td><td class="g-share-cell"><span class="g-meter"><i style="width:${((n / top) * 100).toFixed(1)}%"></i></span></td><td class="num">${bytes(n)}</td><td class="num">${history.total ? ((n / history.total) * 100).toFixed(1) : 0}%</td></tr>`).join("");
  const today = history.days[history.days.length - 1].total;
  const range = [7, 30, 90].map((d) => `<option value="${d}" ${histDays === d ? "selected" : ""}>${t("{n} days", { n: d })}</option>`).join("");
  return `<section class="g-box" data-testid="graph-history"><h3>Downloaded data per day</h3><div class="g-bar"><label for="histDays">Time range</label><select id="histDays" data-testid="graph-history-range">${range}</select><span class="hint">${esc(t("Today:"))} <b>${esc(bytes(today))}</b></span></div><svg class="g-svg" viewBox="0 0 ${W} ${H}" role="img" aria-label="Downloaded data per day">${ticks}${bars}<text class="g-axis" x="${L}" y="${H - 5}">${esc(first)}</text><text class="g-axis" x="${W - 8}" y="${H - 5}" text-anchor="end">${esc(last)}</text></svg><p class="hint" style="padding:0 var(--space-3)">Total: <b data-testid="history-total">${esc(bytes(history.total))}</b></p><table class="plain g-hosts"><thead><tr><th>Host</th><th></th><th>Downloaded</th><th>Share</th></tr></thead><tbody>${rows || '<tr><td colspan="4" class="empty">Nothing downloaded yet.</td></tr>'}</tbody></table></section>`;
}

function activeSection() {
  const act = [...store.links.values()].filter((l) => l.state === "downloading").sort((a, b) => (b.speed || 0) - (a.speed || 0)).slice(0, 8);
  const rows = act.map((l) => {
    const pct = l.size > 0 ? Math.min(100, ((l.done || 0) / l.size) * 100) : 0;
    return `<tr><td class="g-name" title="${esc(l.name)}">${hostIcon(l.host)}${esc(l.name)}</td><td class="g-share-cell"><span class="g-meter"><i style="width:${pct.toFixed(1)}%"></i></span></td><td class="num">${pct.toFixed(0)}%</td><td class="num">${speed(l.speed || 0)}</td><td class="num">${l.speed > 0 && l.size > 0 ? esc(eta(l.size - (l.done || 0), l.speed)) : "~"}</td></tr>`;
  }).join("");
  return `<section class="g-box g-wide" data-testid="graph-active"><h3>Running downloads</h3><table class="plain g-hosts"><thead><tr><th>Name</th><th></th><th>Done</th><th>Speed</th><th>ETA</th></tr></thead><tbody>${rows || `<tr><td colspan="5" class="empty">${esc(t("No download is running."))}</td></tr>`}</tbody></table></section>`;
}

function speedtestSection() {
  const st = speedState ? { ...speedState, results: speedState.results || [] } : null;
  if (!st) return `<section class="g-box" data-testid="graph-speedtest"><h3>Speed test</h3><p class="empty">...</p></section>`;
  const last = st.results[st.results.length - 1];
  const tiles = last ? `<div class="g-cards g-cards-small"><div class="g-card"><span class="k">Download</span><b data-testid="st-down">${esc(last.down.toFixed(1))} Mbit/s</b></div><div class="g-card"><span class="k">Upload</span><b data-testid="st-up">${esc(last.up.toFixed(1))} Mbit/s</b></div><div class="g-card"><span class="k">Ping</span><b data-testid="st-ping">${esc(last.ping.toFixed(1))} ms</b></div><div class="g-card"><span class="k">Jitter</span><b>${esc(last.jitter.toFixed(1))} ms</b></div></div><p class="hint" style="padding:0 var(--space-3)" data-testid="st-where">${esc(last.server)}${last.location ? " (" + esc(last.location) + ")" : ""}, ${esc(last.isp || "")}${last.interface ? ", " + esc(last.interface) : ""}${last.vpn ? " (VPN)" : ""}, ${esc(new Date(last.time).toLocaleString())}</p>` : "";
  let control;
  if (!st.available) {
    control = `<p class="hint" style="padding:var(--space-3)" data-testid="st-missing">${esc(st.problem || "")}. ${esc(t("Install the official Speedtest CLI by Ookla (speedtest.net/apps/cli) and make sure the command speedtest works, then reopen this page."))}</p>`;
  } else {
    control = `<div class="g-bar" style="padding:var(--space-3)"><label class="with-check"><input type="checkbox" data-testid="st-accept" id="stAccept" ${st.accepted ? "checked" : ""}> <span>${esc(t("I accept Ookla's license and privacy policy (speedtest.net/about/eula, speedtest.net/about/privacy). The test contacts Ookla and shows them your address."))}</span></label></div><div class="g-bar" style="padding:0 var(--space-3) var(--space-3)"><button id="stRun" data-testid="st-run" ${!st.accepted || st.running || speedBusy ? "disabled" : ""}>${st.running ? t("Testing...") : t("Run a speed test")}</button>${st.interface ? `<span class="hint">${esc(t("Uses the selected interface: {name}", { name: st.interface }))}</span>` : ""}${st.error ? `<span class="error" data-testid="st-error">${esc(st.error)}</span>` : ""}<button id="stClear" data-testid="st-clear" ${st.results.length ? "" : "disabled"}>Clear results</button></div>`;
  }
  let chart = "";
  if (st.results.length > 1) {
    const rs = st.results.slice(-60);
    chart = lineChart({ id: "graph-speedtest-chart", label: "Speed test results", xs: rs.map((r) => Date.parse(r.time)), fmt: (v) => v.toFixed(0) + " Mbit/s", height: 170, series: [{ key: "down", label: "Download", area: true, points: rs.map((r) => r.down) }, { key: "up", label: "Upload", points: rs.map((r) => r.up) }] });
  }
  return `<section class="g-box" data-testid="graph-speedtest"><h3>Speed test (Ookla)</h3>${tiles}${chart}${control}</section>`;
}

export function renderGraph(root, force = true) {
  refreshHistory(force).then(() => {});
  refreshSpeed(force).then(() => {});
  if (!force && root.querySelector(".graph") && (hovering || root.contains(document.activeElement))) return;
  const list = visible();
  const xs = list.map((s) => s.t);
  const nonzero = list.filter((s) => s.total > 0);
  const avg = nonzero.length ? nonzero.reduce((n, s) => n + s.total, 0) / nonzero.length : 0;
  const last = list.length ? list[list.length - 1] : null;
  const cur = last ? last.total : 0;
  const running = last ? last.running : 0;
  const q = last ? last.queue : { downloading: 0, queued: 0, paused: 0, grabbed: 0, finished: 0, failed: 0 };
  const top = perDownload(list);
  let remaining = 0;
  for (const l of store.links.values()) if (l.state === "downloading" || l.state === "queued") remaining += Math.max(0, (l.size || 0) - (l.done || 0));
  const todayBytes = history?.days?.length ? history.days[history.days.length - 1].total : 0;
  const cards = [
    [t("Current speed"), speed(cur), "cur", spark(list.map((s) => s.total))],
    [t("Average speed"), speed(avg), "avg", ""],
    [t("Peak this session"), speed(sessionPeak), "peak", ""],
    [t("Record"), speed(record.total), "record", ""],
    [t("Network drops"), String(drops), "drops", ""],
    [t("Active downloads"), String(running), "active", spark(list.map((s) => s.running), "--color-success")],
    [t("Open connections"), String(last ? last.conns : 0), "conns", spark(list.map((s) => s.conns), "--color-warning")],
    [t("Remaining"), remaining > 0 ? bytes(remaining) : "0 B", "remaining", ""],
    [t("Time left"), remaining > 0 && cur > 0 ? eta(remaining, cur) : "~", "etaall", ""],
    [t("Downloaded today"), bytes(todayBytes), "today", ""],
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
      ${lineChart({ id: "graph-system", label: "Bandwidth of the computer", xs, series: [{ key: "system", label: "System", area: true, points: list.map((s) => s.sysRx ?? 0) }, { key: "ours", label: "goDownloader", points: list.map((s) => Math.min(s.total, s.sysRx ?? s.total)) }, { key: "others", label: "Others", points: list.map((s) => Math.max(0, (s.sysRx ?? 0) - s.total)) }] })}
      <p class="hint" style="padding:0 var(--space-3) var(--space-3)">Measured on ${esc(net.iface || "all network interfaces")}. The traffic of other applications is the rest of the system traffic, the operating system does not report it per program without extra privileges.</p>
    </section>`;
  const hostNames = [...new Set(list.flatMap((s) => Object.keys(s.hosts || {})))].filter(Boolean).slice(0, SERIES.length);
  const hostRows = new Set([...hostSum.keys(), ...Object.keys(record.hosts)]);
  const bytesBy = {};
  for (const l of store.links.values()) bytesBy[l.host] = (bytesBy[l.host] || 0) + (l.done || 0);
  const lastHosts = last ? last.hosts || {} : {};
  const rows = [...hostRows].filter(Boolean).sort().map((h) => {
    const e = hostSum.get(h);
    return `<tr data-host="${esc(h)}"><td>${hostIcon(h)}${esc(h)}</td><td class="num">${speed(lastHosts[h] || 0)}</td><td class="num">${e && e.n ? speed(e.sum / e.n) : "~"}</td><td class="num" data-testid="graph-host-max">${speed(record.hosts[h] || 0)}</td><td class="num">${bytes(bytesBy[h] || 0)}</td></tr>`;
  }).join("");
  const queueParts = [
    { label: t("Running"), n: q.downloading, color: "--color-success" },
    { label: t("Waiting"), n: q.queued, color: "--color-accent" },
    { label: t("Paused"), n: q.paused, color: "--color-warning" },
    { label: t("In the Links tab"), n: q.grabbed, color: "--color-text-muted" },
    { label: t("Finished"), n: q.finished, color: "--color-icon" },
    { label: t("Failed"), n: q.failed, color: "--color-danger" },
  ];
  const ranges = RANGES.map(([s, label]) => `<option value="${s}" ${windowSecs === s ? "selected" : ""}>${label()}</option>`).join("");
  root.innerHTML = `<div class="graph" data-testid="graph-view">
    <div class="g-bar"><label for="graphWindow">Time range</label><select id="graphWindow" data-testid="graph-window">${ranges}</select><button id="graphReset" data-testid="graph-reset">Reset records</button></div>
    <div class="g-cards">${cards.map(([k, v, id, sp]) => `<div class="g-card"><span class="k">${k}</span><b data-testid="graph-${id}">${esc(v)}</b>${sp}</div>`).join("")}</div>
    <div class="g-grid2">
      <section class="g-box"><h3>Network speed</h3>${lineChart({ id: "graph-total", label: "Network speed", xs, series: [{ key: "total", label: "Total", area: true, points: list.map((s) => s.total) }] })}</section>
      <section class="g-box"><h3>Speed by host</h3>${lineChart({ id: "graph-hostsplit", label: "Speed by host", xs, stacked: true, series: hostNames.map((h) => ({ key: h, label: h, points: list.map((s) => (s.hosts || {})[h] || 0) })) })}</section>
      <section class="g-box"><h3>Speed of each download</h3>${lineChart({ id: "graph-each", label: "Speed of each download", xs, series: top.map(([id, e]) => ({ key: e.name, label: e.name, points: list.map((s) => s.per[id]?.v || 0) })) })}${top.length ? "" : `<p class="empty" data-testid="graph-legend-empty">${esc(t("No download is running."))}</p>`}</section>
      <section class="g-box"><h3>Open connections</h3>${lineChart({ id: "graph-conns", label: "Open connections", xs, fmt: count, series: [{ key: "conns", label: "Connections", area: true, points: list.map((s) => s.conns) }, { key: "running", label: "Downloads", points: list.map((s) => s.running) }] })}</section>
      <section class="g-box"><h3>Queue</h3>${donut(queueParts, "Links by state", "graph-queue")}</section>
      ${bandwidth}
      ${speedtestSection()}
      ${historySection()}
      ${activeSection()}
    </div>
    <section class="g-box g-wide"><h3>File hosts</h3><table class="plain g-hosts" data-testid="graph-hosts"><thead><tr><th>Host</th><th>Now</th><th>Average</th><th>Maximum reached</th><th>Loaded</th></tr></thead><tbody>${rows || '<tr><td colspan="5" class="empty">Nothing measured yet.</td></tr>'}</tbody></table></section>
  </div>`;
  const legend = root.querySelector("[data-testid=graph-each]")?.nextElementSibling;
  if (legend?.classList.contains("g-legend")) legend.dataset.testid = "graph-legend";
}

let tip = null;
function showTip(svg, ev) {
  const d = chartData.get(svg.dataset.chart);
  if (!d || !d.xs.length) return;
  const rect = svg.getBoundingClientRect();
  const vx = ((ev.clientX - rect.left) / rect.width) * d.W;
  const frac = Math.min(1, Math.max(0, (vx - d.L) / (d.W - d.L - d.R)));
  const target = d.t0 + frac * d.span;
  let idx = 0;
  for (let i = 1; i < d.xs.length; i++) if (Math.abs(d.xs[i] - target) < Math.abs(d.xs[idx] - target)) idx = i;
  const cross = svg.querySelector(".g-cross");
  const cx = d.L + ((d.xs[idx] - d.t0) / d.span) * (d.W - d.L - d.R);
  cross.setAttribute("x1", cx);
  cross.setAttribute("x2", cx);
  cross.setAttribute("visibility", "visible");
  if (!tip) {
    tip = document.createElement("div");
    tip.className = "g-tip";
    tip.setAttribute("role", "tooltip");
    document.body.append(tip);
  }
  tip.replaceChildren();
  const head = document.createElement("b");
  head.textContent = clock(d.xs[idx]);
  tip.append(head);
  for (const s of d.series) {
    const row = document.createElement("div");
    const sw = document.createElement("i");
    sw.className = "sw";
    sw.style.background = s.color;
    row.append(sw, document.createTextNode(` ${s.label}: ${d.fmt(s.points[idx] ?? 0)}`));
    tip.append(row);
  }
  tip.hidden = false;
  tip.style.left = Math.min(window.innerWidth - tip.offsetWidth - 8, ev.clientX + 14) + "px";
  tip.style.top = Math.min(window.innerHeight - tip.offsetHeight - 8, ev.clientY + 14) + "px";
}

function hideTip(svg) {
  if (tip) tip.hidden = true;
  svg?.querySelector(".g-cross")?.setAttribute("visibility", "hidden");
}

async function pollSpeed(root) {
  await refreshSpeed(true);
  renderGraph(root);
  if (speedState?.running) setTimeout(() => pollSpeed(root), 2000);
}

export function initGraphEvents(root) {
  root.addEventListener("pointermove", (ev) => {
    const svg = ev.target.closest?.("svg[data-chart]");
    hovering = !!svg;
    if (svg) showTip(svg, ev);
  });
  root.addEventListener("pointerout", (ev) => {
    const svg = ev.target.closest?.("svg[data-chart]");
    if (svg && !svg.contains(ev.relatedTarget)) { hovering = false; hideTip(svg); }
  });
  root.addEventListener("change", async (ev) => {
    const el = ev.target;
    if (el.id === "graphWindow") { windowSecs = Number(el.value); renderGraph(root); }
    else if (el.id === "histDays") { histDays = Number(el.value); await refreshHistory(true); renderGraph(root); }
    else if (el.id === "lineSpeed") { applySettings(await call("UpdateSettings", { lineSpeedMbit: Number(el.value || 0) })); renderGraph(root); }
    else if (el.id === "stAccept") { await call("SpeedtestAccept", el.checked); await refreshSpeed(true); renderGraph(root); }
  });
  root.addEventListener("input", (ev) => {
    if (ev.target.id === "lineSpeed") ev.target.value = ev.target.value.replace(/\D/g, "").slice(0, 5);
  });
  root.addEventListener("click", async (ev) => {
    const b = ev.target.closest?.("button");
    if (!b) return;
    if (b.id === "graphReset") { await resetEverything(); renderGraph(root); }
    else if (b.dataset.toggle) { hidden.has(b.dataset.toggle) ? hidden.delete(b.dataset.toggle) : hidden.add(b.dataset.toggle); renderGraph(root); }
    else if (b.id === "stRun") {
      speedBusy = true;
      try { await call("SpeedtestStart"); } catch (e) { speedState = { ...(speedState || {}), error: e.message || String(e) }; }
      speedBusy = false;
      pollSpeed(root);
    } else if (b.id === "stClear") { await call("SpeedtestClear"); await refreshSpeed(true); renderGraph(root); }
  });
}
