import { call } from "./bridge.js";
import { icon } from "./icons.js";
import { store } from "./store.js";
import { esc } from "./format.js";

let ifaces = [];
let vpn = { interface: "", up: false, guard: false, paused: false };
let error = "";

const DOH = [
  ["", "Off (system DNS)"],
  ["https://cloudflare-dns.com/dns-query", "Cloudflare"],
  ["https://dns.google/dns-query", "Google"],
  ["https://dns.quad9.net/dns-query", "Quad9"],
];

export const RECONNECT_PRESETS = [
  ["mullvad reconnect", "Mullvad VPN"],
  ["nordvpn connect", "NordVPN"],
  ["protonvpn-cli reconnect", "Proton VPN"],
  ["expressvpn connect smart", "ExpressVPN"],
];

export async function loadPrivacy() {
  [ifaces, vpn] = await Promise.all([call("Interfaces"), call("VPNStatus")]);
  ifaces = ifaces || [];
}

export function privacyBody() {
  const s = store.settings;
  const opt = (v, label, cur) => `<option value="${esc(v)}" ${v === cur ? "selected" : ""}>${esc(label)}</option>`;
  const names = ifaces.filter((i) => !i.loopback);
  const bound = s.bindInterface || "";
  const ifaceOpts = [opt("", "Off (use the default route)", bound)]
    .concat(names.map((i) => opt(i.name, `${i.name}${i.addr ? ` (${i.addr})` : ""}${i.up ? "" : " - down"}`, bound)))
    .concat(bound && !names.some((i) => i.name === bound) ? [opt(bound, `${bound} - not available`, bound)] : [])
    .join("");
  const dohOpts = DOH.map(([v, l]) => opt(v, l, s.dohUrl || "")).concat(s.dohUrl && !DOH.some(([v]) => v === s.dohUrl) ? [opt(s.dohUrl, s.dohUrl, s.dohUrl)] : []).join("");
  const status = !bound ? "No interface selected: traffic follows the normal route of your system." : vpn.up ? `Connected through ${bound}.` : `${bound} is not available, nothing connects.`;
  const proxyRows = (s.proxyRules || []).map((r, i) => `<tr data-testid="pr-row-${i}"><td>${esc(r.host)}</td><td><code>${esc(r.proxy)}</code></td><td><button data-pr-del="${i}" data-testid="pr-del-${i}">Remove</button></td></tr>`).join("") || '<tr><td colspan="3" class="empty" data-testid="pr-empty">No rules yet.</td></tr>';
  const uaRows = (s.uaRules || []).map((r, i) => `<tr data-testid="ua-row-${i}"><td>${esc(r.host)}</td><td><code>${esc(r.userAgent)}</code></td><td><button data-ua-del="${i}" data-testid="ua-del-${i}">Remove</button></td></tr>`).join("") || '<tr><td colspan="3" class="empty" data-testid="ua-empty">No rules yet.</td></tr>';
  return `<div class="settings-body" data-testid="settings-privacy">
    <h2>${icon("premium")}Network interface and VPN</h2>
    <p class="hint">Bind every download to one network interface, for example the one of your VPN (wg0, tun0, tailscale0). If that interface is missing or down, nothing connects, so your real address is never used.</p>
    <div class="srow"><span>Only use this interface</span><select data-testid="pv-iface" data-key="bindInterface">${ifaceOpts}</select></div>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="pv-guard" data-key="vpnGuard" ${s.vpnGuard ? "checked" : ""}>Stop all downloads when the interface disappears and resume them when it returns</span><span></span></div>
    <p data-testid="pv-status" class="${bound && !vpn.up ? "error" : "hint"}">${esc(status)}${vpn.paused ? " Downloads are paused by the VPN guard." : ""}</p>
    <h2>${icon("settings")}DNS over HTTPS</h2>
    <p class="hint">Resolve names through an encrypted DNS service instead of your provider's DNS. The lookup also goes through the selected interface.</p>
    <div class="srow"><span>DNS service</span><select data-testid="pv-doh" data-key="dohUrl">${dohOpts}</select></div>
    <h2>${icon("download")}Proxy rules per host</h2>
    <p class="hint">The first rule that matches the host of a link decides. Write a host (files.example.com), or .example.com for all its subdomains. The proxy is scheme://host:port, or the word direct to skip the proxy.</p>
    <table class="plain" data-testid="pr-table"><thead><tr><th>Host</th><th>Proxy</th><th></th></tr></thead><tbody>${proxyRows}</tbody></table>
    <div class="srow"><span><input type="text" data-testid="pr-host" placeholder=".example.com"></span><input type="text" data-testid="pr-proxy" placeholder="socks5://127.0.0.1:1080 or direct"></div>
    <div class="srow"><span class="error" data-testid="pv-error">${esc(error)}</span><button data-testid="pr-add">Add rule</button></div>
    <h2>${icon("help")}User agent per host</h2>
    <p class="hint">Some hosts only accept certain clients. The value you write here is sent instead of the default for matching hosts. goDownloader never changes its identity on its own.</p>
    <table class="plain" data-testid="ua-table"><thead><tr><th>Host</th><th>User agent</th><th></th></tr></thead><tbody>${uaRows}</tbody></table>
    <div class="srow"><span><input type="text" data-testid="ua-host" placeholder=".example.com"></span><input type="text" data-testid="ua-value" placeholder="MyClient/1.0"></div>
    <div class="srow"><span></span><button data-testid="ua-add">Add rule</button></div>
  </div>`;
}

export async function privacyClick(e, root, saveSettings, render) {
  const q = (id) => root.querySelector(`[data-testid=${id}]`);
  const s = store.settings;
  const save = async (patch) => {
    try {
      await saveSettings(patch);
      error = "";
    } catch (err) {
      error = err.message || String(err);
    }
    render(root);
    return true;
  };
  const del = e.target.closest("[data-pr-del]");
  if (del) return save({ proxyRules: (s.proxyRules || []).filter((_, i) => i !== Number(del.dataset.prDel)) });
  const delUa = e.target.closest("[data-ua-del]");
  if (delUa) return save({ uaRules: (s.uaRules || []).filter((_, i) => i !== Number(delUa.dataset.uaDel)) });
  if (e.target.closest("[data-testid=pr-add]")) {
    const host = q("pr-host").value.trim();
    const proxy = q("pr-proxy").value.trim();
    if (!host || !proxy) {
      error = "Enter a host and a proxy.";
      render(root);
      return true;
    }
    return save({ proxyRules: [...(s.proxyRules || []), { host, proxy }] });
  }
  if (e.target.closest("[data-testid=ua-add]")) {
    const host = q("ua-host").value.trim();
    const userAgent = q("ua-value").value.trim();
    if (!host || !userAgent) {
      error = "Enter a host and a user agent.";
      render(root);
      return true;
    }
    return save({ uaRules: [...(s.uaRules || []), { host, userAgent }] });
  }
  return false;
}
