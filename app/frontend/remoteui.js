import { call } from "./bridge.js";
import { icon } from "./icons.js";
import { store } from "./store.js";
import { esc } from "./format.js";

let status = { enabled: false, addr: "", lan: false, hasToken: false };
let freshToken = "";
let error = "";

export async function loadRemote() {
  status = (await call("RemoteStatus")) || status;
}

export function remoteBody(settingsError) {
  const s = store.settings;
  const port = s.remotePort || 9667;
  const where = status.addr ? `Listening on ${status.addr}${status.lan ? " (all network interfaces)" : " (this computer only)"}.` : "Not listening.";
  const link = freshToken ? `http://${location.hostname === "" ? "localhost" : "this-computer"}:${port}/?token=${freshToken}` : "";
  return `<div class="settings-body" data-testid="settings-remote">
    <h2>${icon("settings")}Remote access</h2>
    <p class="hint">Control goDownloader from a browser (also on a phone) or from scripts. Every request needs the access token. Without it nothing is served.</p>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="rm-enabled" data-key="remoteApi" ${s.remoteApi ? "checked" : ""}>Enable remote access</span><span></span></div>
    <div class="srow"><span>Port</span><input type="number" min="1024" max="65535" data-testid="rm-port" data-key="remotePort" value="${port}"></div>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="rm-lan" data-key="remoteLan" ${s.remoteLan ? "checked" : ""}>Allow other devices on my network (otherwise only this computer)</span><span></span></div>
    <p class="hint">Traffic is not encrypted. On a network you do not fully trust, reach it through your VPN, Tailscale or an HTTPS reverse proxy.</p>
    <p data-testid="rm-status">${esc(where)}</p>
    <p class="error" data-testid="rm-error">${esc(error || settingsError || "")}</p>
    <div class="srow"><span>${status.hasToken ? "An access token exists. A new one replaces it." : "No access token yet."}</span><button data-testid="rm-token">Create a new access token</button></div>
    ${freshToken ? `<div class="srow full"><span>Copy it now, it is shown only once. Open the address below on the other device, or send it as Authorization: Bearer ...</span></div><div class="srow full"><input type="text" readonly data-testid="rm-token-value" value="${esc(freshToken)}"></div><div class="srow full"><input type="text" readonly data-testid="rm-link" value="${esc(link)}"></div>` : ""}
    <h2>${icon("help")}Scripting</h2>
    <p class="hint">GET /api/v1/status, GET /api/v1/links, POST /api/v1/links with {"urls": [...], "package": "...", "start": true}, POST /api/v1/start and /api/v1/stop. See docs/remote.md.</p>
  </div>`;
}

export async function remoteClick(e, root, render) {
  if (!e.target.closest("[data-testid=rm-token]")) return false;
  try {
    freshToken = await call("NewRemoteToken");
    error = "";
  } catch (err) {
    error = err.message || String(err);
  }
  await loadRemote();
  render(root);
  return true;
}

export async function remoteChanged() {
  await loadRemote();
}
