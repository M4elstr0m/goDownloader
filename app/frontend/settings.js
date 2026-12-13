import { call } from "./bridge.js";
import { icon } from "./icons.js";
import { esc } from "./format.js";
import { store, subscribe, applySettings } from "./store.js";

const cats = [
  ["General", "home", true], ["Reconnect", "reconnect"], ["Connection Manager", "download"], ["Account Manager", "premium"],
  ["Basic Authentication", "premium"], ["Plugins", "settings"], ["Captchas", "grabber"], ["User Interface", "settings"], ["Notifications", "help"],
];

export async function saveSettings(patch) {
  applySettings(await call("UpdateSettings", patch));
}

function render(root) {
  const s = store.settings;
  const sel = (v, opts) => opts.map(([val, t]) => `<option value="${val}" ${v === val ? "selected" : ""}>${t}</option>`).join("");
  root.innerHTML = `<div class="settings">
    <div class="settings-nav" data-testid="settings-nav">${cats.map(([n, ic, on]) => `<div class="cat ${on ? "active" : "unavailable"}" data-testid="cat-${esc(n)}" title="${on ? "" : "Not implemented yet"}">${icon(ic)}<span>${n}</span></div>`).join("")}</div>
    <div class="settings-body" data-testid="settings-general">
      <h2>${icon("folder")}Download Folder</h2>
      <p class="hint">Set the default download path here. Changing default path here, affects only new downloads.</p>
      <div class="srow"><span></span><input type="text" data-testid="set-dir" data-key="downloadDir" value="${esc(s.downloadDir)}"></div>
      <h2>${icon("settings")}Download Management</h2>
      <p class="hint">Connection limits, Download order, Priorities, ...set up the Download controller details.</p>
      <div class="srow"><span>Max. simultaneous Downloads</span><input type="number" min="1" max="32" data-testid="set-parallel" data-key="maxParallel" value="${s.maxParallel}"></div>
      <div class="srow"><span>Max. Chunks per Download</span><input type="number" min="1" max="20" data-testid="set-chunks" data-key="chunks" value="${s.chunks}"></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-limit-on" data-key="speedLimitOn" ${s.speedLimitOn ? "checked" : ""}>Speed Limit (KiB/s)</span><input type="number" min="0" data-testid="set-limit" data-key="speedLimit" data-scale="1024" value="${Math.round(s.speedLimit / 1024)}"></div>
      <div class="srow"><span>Remove finished downloads:</span><select data-testid="set-remove" data-key="removeFinished">${sel(s.removeFinished, [["never", "never"], ["immediately", "immediately"]])}</select></div>
      <div class="srow"><span>If the file already exists:</span><select data-testid="set-exists" data-key="ifExists">${sel(s.ifExists, [["rename", "Rename new file"], ["overwrite", "Overwrite file"]])}</select></div>
    </div></div>`;
}

export function initSettings() {
  const root = document.getElementById("panel-settings");
  root.addEventListener("change", async (e) => {
    const el = e.target;
    const key = el.dataset.key;
    if (!key) return;
    let v = el.type === "checkbox" ? el.checked : el.type === "number" ? Number(el.value) : el.value;
    if (el.dataset.scale) v = Math.max(0, v) * Number(el.dataset.scale);
    await saveSettings({ [key]: v });
    render(root);
  });
  subscribe(() => {
    if (!root.classList.contains("active")) return;
    if (root.contains(document.activeElement) && root.dataset.built) return;
    root.dataset.built = "1";
    render(root);
  });
  render(root);
}

export function renderSettingsNow() {
  render(document.getElementById("panel-settings"));
}
