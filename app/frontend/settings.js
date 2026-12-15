import { toast } from "./feedback.js";
import { call } from "./bridge.js";
import { icon } from "./icons.js";
import { privacyBody, privacyClick, loadPrivacy, RECONNECT_PRESETS } from "./privacy.js";
import { remoteBody, remoteClick, loadRemote, remoteChanged } from "./remoteui.js";
import { automationBody, automationClick, automationToggle, loadAutomation } from "./automationui.js";
import { feedsBody, feedsClick, feedsToggle } from "./feedsui.js";
import { esc } from "./format.js";
import { store, subscribe, applySettings } from "./store.js";

const cats = [
  ["General", "home", true], ["Reconnect", "reconnect", true], ["Connection Manager", "download", true], ["Account Manager", "premium", true],
  ["Basic Authentication", "premium", true], ["Usenet", "download", true], ["Plugins", "settings", true], ["Captchas", "grabber", true], ["User Interface", "settings", true], ["Notifications", "help", true], ["Linkgrabber Filter", "grabber", true], ["Packagizer", "package", true], ["Scheduler", "download", true], ["Privacy", "premium", true], ["Feeds", "download", true], ["Automation", "settings", true], ["Remote", "grabber", true],
];

export async function saveSettings(patch) {
  applySettings(await call("UpdateSettings", patch));
}

let current = "General";
let accountList = [];
let accountError = "";

function accountsBody() {
  const rows = accountList.length
    ? accountList.map((a) => `<tr data-testid="acc-row-${esc(a.id)}"><td>${esc(a.host)}</td><td>${esc(a.username)}</td><td>${esc(new Date(a.created).toLocaleDateString())}</td><td><button data-remove="${esc(a.id)}" data-testid="acc-remove-${esc(a.username)}">Remove</button></td></tr>`).join("")
    : '<tr><td colspan="4" class="empty" data-testid="acc-empty">No accounts yet.</td></tr>';
  return `<div class="settings-body" data-testid="settings-accounts">
    <h2>${icon("premium")}${current}</h2>
    <p class="hint">Logins for hosters and for sites, ftp servers and proxies that ask for a basic authentication (the same list as the Account Manager). Passwords are kept in your system keychain, never in a file.</p>
    <p class="hint" data-testid="acc-token-hint">API token services: for real-debrid.com, alldebrid.com, premiumize.me and 1fichier.com put the API token or API key in the password field (the username can be anything). With one of these accounts the links of the sites the service supports go through it.</p>
    <table class="plain" data-testid="accounts-table"><thead><tr><th>Hoster</th><th>Username</th><th>Added</th><th></th></tr></thead><tbody>${rows}</tbody></table>
    <h2>Add account</h2>
    <div class="srow"><span>Hoster (domain)</span><input type="text" data-testid="acc-host" placeholder="example.org"></div>
    <div class="srow"><span>Username</span><input type="text" data-testid="acc-user" autocomplete="off"></div>
    <div class="srow"><span>Password</span><input type="password" data-testid="acc-pass" autocomplete="new-password"></div>
    <div class="srow"><span class="error" data-testid="acc-error">${esc(accountError)}</span><button data-testid="acc-add">Add account</button></div>
  </div>`;
}

function formSnapshot(root) {
  const snap = new Map();
  for (const el of root.querySelectorAll("input[data-testid], select[data-testid]")) {
    if (el.type !== "checkbox" && /^(pack|filter|acc)-/.test(el.dataset.testid)) snap.set(el.dataset.testid, el.value);
  }
  return snap;
}

function restoreForm(root, snap) {
  for (const [id, v] of snap) {
    const el = root.querySelector(`[data-testid="${id}"]`);
    if (el) el.value = v;
  }
}

function usenetBody() {
  const s = store.settings;
  return `<div class="settings-body" data-testid="settings-usenet">
    <h2>${icon("download")}Usenet</h2>
    <p class="hint">Add an NZB link (a URL ending in .nzb) to download from your Usenet provider. The login goes into the Account Manager using the server name as the hoster.</p>
    <div class="srow"><span>Server</span><input type="text" data-testid="usenet-host" data-key="usenetHost" placeholder="news.example.com" value="${esc(s.usenetHost || "")}"></div>
    <div class="srow"><span>Port (0 = 563 with TLS, 119 without)</span><input type="number" min="0" max="65535" data-testid="usenet-port" data-key="usenetPort" value="${s.usenetPort || 0}"></div>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="usenet-tls" data-key="usenetTls" ${s.usenetTls ? "checked" : ""}>Use an encrypted connection (TLS)</span><span></span></div>
    <div class="srow"><span>Connections per file</span><input type="number" min="1" max="30" data-testid="usenet-conns" data-key="usenetConnections" value="${s.usenetConnections || 4}"></div>
  </div>`;
}

let pluginList = [];

function pluginsBody() {
  const off = new Set(store.settings.disabledPlugins || []);
  const caps = (p) => [p.expands ? "folders and pages" : "", p.links ? "fresh links at download" : "", p.downloads ? "own downloader" : "", p.fallback ? "fallback for every http(s) link" : ""].filter(Boolean).join(", ");
  const rows = pluginList.map((p) => `<tr data-testid="plugin-row-${esc(p.name)}"><td><input type="checkbox" data-plugin="${esc(p.name)}" data-testid="plugin-on-${esc(p.name)}" ${off.has(p.name) ? "" : "checked"} ${p.fallback ? "disabled" : ""}></td><td>${esc(p.name)}</td><td>${esc(caps(p))}</td></tr>`).join("");
  return `<div class="settings-body" data-testid="settings-plugins">
    <h2>${icon("settings")}Plugins</h2>
    <p class="hint">Each plugin handles the links of one site or kind of page. A disabled plugin is skipped; its links fall back to the generic handling.</p>
    <table class="plain" data-testid="plugins-table"><thead><tr><th>On</th><th>Plugin</th><th>Abilities</th></tr></thead><tbody>${rows}</tbody></table>
  </div>`;
}

function captchasBody() {
  const s = store.settings;
  return `<div class="settings-body" data-testid="settings-captchas">
    <h2>${icon("grabber")}Captchas</h2>
    <p class="hint">Captchas are answered in a window inside this application. A challenge that gets no answer in time fails the link, which can then be started again.</p>
    <div class="srow"><span>Seconds to wait for an answer</span><input type="number" min="10" max="3600" data-testid="set-captcha-timeout" data-key="captchaTimeout" value="${s.captchaTimeout || 120}"></div>
    <h2>Solving services</h2>
    <p class="hint">Tried in this order before the window opens. Services with an API key need an account in the Account Manager: host 2captcha.com, rucaptcha.com, anti-captcha.com or capmonster.cloud, with the key in the password field. Tesseract is free and local (install it on your computer) and only reads image captchas. If every service fails, the window opens.</p>
    ${[["tesseract", "Tesseract (local, free, images only)"], ["2captcha", "2Captcha"], ["rucaptcha", "RuCaptcha"], ["anticaptcha", "Anti-Captcha"], ["capmonster", "CapMonster Cloud"]].map(([k, n]) => `<div class="srow"><span class="with-check"><input type="checkbox" data-testid="svc-${k}" data-svc="${k}" ${(s.captchaServices || []).includes(k) ? "checked" : ""}>${n}</span><span></span></div>`).join("")}
  </div>`;
}

function notificationsBody() {
  const s = store.settings;
  return `<div class="settings-body" data-testid="settings-notifications">
    <h2>${icon("help")}Notifications</h2>
    <p class="hint">Desktop notifications appear in the desktop application when the download queue becomes idle, with one summary per batch.</p>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-notify-page" data-key="notifyOff" data-invert="1" ${s.notifyOff ? "" : "checked"}>Show a notification when downloads finish</span><span></span></div>
  </div>`;
}

let reconnectResult = "";

function reconnectBody() {
  const s = store.settings;
  const mode = (v, t) => `<option value="${v}" ${s.reconnectMode === v ? "selected" : ""}>${t}</option>`;
  return `<div class="settings-body" data-testid="settings-reconnect">
    <h2>${icon("reconnect")}Reconnect</h2>
    <p class="hint">Get a new IP address from your provider when a site limits the current one. UPnP asks the router directly (UPnP must be enabled on it). A command runs a program you choose, without a shell.</p>
    <div class="srow"><span>Method</span><select data-testid="rc-mode" data-key="reconnectMode">${mode("off", "Off")}${mode("upnp", "UPnP router")}${mode("command", "Custom command")}</select></div>
    <div class="srow"><span>Command (for example: /usr/local/bin/reconnect-router)</span><input type="text" data-testid="rc-command" data-key="reconnectCommand" value="${esc(s.reconnectCommand || "")}" ${s.reconnectMode === "command" ? "" : "disabled"}></div>
    <div class="srow"><span>New VPN server (fills the command above)</span><select data-testid="rc-preset" data-preset><option value="">Presets...</option>${RECONNECT_PRESETS.map(([c, n]) => `<option value="${esc(c)}">${esc(n)}</option>`).join("")}</select></div>
    <div class="srow"><span>Router description URL (optional, found automatically)</span><input type="text" data-testid="rc-device" data-key="reconnectDevice" value="${esc(s.reconnectDevice || "")}" ${s.reconnectMode === "upnp" ? "" : "disabled"}></div>
    <div class="srow"><span>Address check URL (optional, returns your IP as text)</span><input type="text" data-testid="rc-ipcheck" data-key="reconnectIpCheck" value="${esc(s.reconnectIpCheck || "")}" ${s.reconnectMode === "off" ? "disabled" : ""}></div>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="rc-auto" data-key="autoReconnect" ${s.autoReconnect ? "checked" : ""}>Reconnect automatically when a site blocks the IP address</span><span></span></div>
    <div class="srow"><span class="error" data-testid="rc-error">${esc(connError)}</span><span class="with-browse"><button data-testid="rc-now" ${s.reconnectMode === "off" ? "disabled" : ""}>Reconnect now</button></span></div>
    <p data-testid="rc-result" class="${reconnectResult.startsWith("Done") ? "ok-text" : ""}">${esc(reconnectResult)}</p>
  </div>`;
}

let connError = "";

function connBody() {
  const s = store.settings;
  const mode = (v, t) => `<option value="${v}" ${s.proxyMode === v ? "selected" : ""}>${t}</option>`;
  return `<div class="settings-body" data-testid="settings-conn">
    <h2>${icon("download")}Connection Manager</h2>
    <p class="hint">Choose how downloads reach the internet. For a proxy that needs a login, add an account for the proxy host in Account Manager (the password is kept in the system keychain).</p>
    <div class="srow"><span>Proxy</span><select data-testid="proxy-mode" data-key="proxyMode">${mode("system", "Use the system proxy settings (environment)")}${mode("none", "No proxy")}${mode("custom", "Custom proxy")}</select></div>
    <div class="srow"><span>Proxy address</span><input type="text" data-testid="proxy-url" data-key="proxyUrl" placeholder="http://host:3128 or socks5://host:1080" value="${esc(s.proxyUrl || "")}" ${s.proxyMode === "custom" ? "" : "disabled"}></div>
    <div class="srow"><span>Do not use the proxy for</span><input type="text" data-testid="proxy-bypass" data-key="proxyBypass" placeholder="intranet.example, .local" value="${esc(s.proxyBypass || "")}" ${s.proxyMode === "custom" ? "" : "disabled"}></div>
    <div class="srow"><span class="error" data-testid="conn-error">${esc(connError)}</span><span></span></div>
  </div>`;
}

let themeList = [];
let languageList = [];
let themeError = "";
let themeEditor = { id: "", css: "" };
let customCss = "";

function uiBody() {
  const s = store.settings;
  const opts = themeList.map((t) => `<option value="${esc(t.id)}" ${(s.theme || "") === t.id ? "selected" : ""}>${esc(t.name)}</option>`).join("");
  const rows = themeList
    .map((t) => `<tr data-testid="theme-row-${esc(t.id || "dark")}"><td>${esc(t.name)}${t.builtin ? " (built in)" : ""}</td><td>${esc(t.author)}</td><td>${esc(t.description)}</td><td>${t.builtin ? "" : `<button data-theme-edit="${esc(t.id)}" data-testid="theme-edit-${esc(t.id)}">Edit</button> <button data-theme-delete="${esc(t.id)}" data-testid="theme-delete-${esc(t.id)}">Delete</button>`}</td></tr>`)
    .join("");
  return `<div class="settings-body" data-testid="settings-ui">
    <h2>${icon("settings")}User Interface</h2>
    <p class="hint">A theme is one CSS file. It can override the variables of the default theme and any other CSS rule. Themes may not load anything from the internet.</p>
    <div class="srow"><span>Language</span><select data-testid="set-language" data-key="language"><option value="">Automatic</option>${languageList.map((l) => `<option value="${esc(l.code)}" ${s.language === l.code ? "selected" : ""}>${esc(l.name)}</option>`).join("")}</select></div>
    <div class="srow"><span>Theme</span><select data-testid="set-theme" data-key="theme">${opts}</select></div>
    <table class="plain" data-testid="themes-table"><thead><tr><th>Name</th><th>Author</th><th>Description</th><th></th></tr></thead><tbody>${rows}</tbody></table>
    <h2>Add or edit a theme</h2>
    <p class="hint">Start from the template to see every variable. Saving with an existing name replaces that theme.</p>
    <div class="srow"><span>Theme id</span><input type="text" data-testid="theme-id" placeholder="my-theme" value="${esc(themeEditor.id)}"></div>
    <textarea class="css-editor" data-testid="theme-css" spellcheck="false" placeholder="/* name: My theme */\n:root { --color-window: #101418; }">${esc(themeEditor.css)}</textarea>
    <div class="srow"><span class="error" data-testid="theme-error">${esc(themeError)}</span><span class="with-browse"><button data-testid="theme-template">Start from template</button><label class="button-like">Load file...<input type="file" accept=".css,text/css" data-testid="theme-file" hidden></label><button data-testid="theme-save">Save theme</button><button data-testid="theme-save-use">Save and use</button></span></div>
    <h2>Custom CSS</h2>
    <p class="hint">Applied on top of the selected theme, for small personal tweaks.</p>
    <textarea class="css-editor short" data-testid="custom-css" spellcheck="false">${esc(customCss)}</textarea>
    <div class="srow"><span></span><button data-testid="custom-save">Apply custom CSS</button></div>
  </div>`;
}

function styleEl(id) {
  let el = document.getElementById(id);
  if (!el) {
    el = document.createElement("style");
    el.id = id;
    document.head.append(el);
  }
  return el;
}

export async function applyTheme(name) {
  let css = "";
  try {
    css = name ? await call("ThemeCSS", name) : "";
  } catch {
    css = "";
  }
  let custom = "";
  try {
    custom = await call("CustomCSS");
  } catch {
    custom = "";
  }
  styleEl("userTheme").textContent = css;
  styleEl("userCustom").textContent = custom;
  document.documentElement.dataset.theme = name || "dark";
}

async function loadThemes() {
  themeList = (await call("Themes")) || [];
  languageList = (await call("Locales")) || [];
  customCss = (await call("CustomCSS")) || "";
}

async function themeAction(root, fn) {
  themeError = "";
  const snap = { id: root.querySelector("[data-testid=theme-id]")?.value ?? "", css: root.querySelector("[data-testid=theme-css]")?.value ?? "" };
  themeEditor = snap;
  try {
    await fn();
  } catch (err) {
    themeError = err.message || String(err);
  }
  await loadThemes();
  render(root);
}

let filterError = "";
let packError = "";

const DAY_NAMES = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
let schedError = "";

function schedulerBody() {
  const rules = store.settings.schedules || [];
  const rows = rules.length
    ? rules.map((r, i) => `<tr data-testid="sched-row-${i}"><td><input type="checkbox" data-sched-toggle="${i}" data-testid="sched-enabled-${i}" ${r.enabled ? "checked" : ""}></td><td>${esc(r.time)}</td><td>${(r.days || []).length ? r.days.map((d) => DAY_NAMES[d]).join(" ") : "every day"}</td><td>${esc(r.action)}</td><td>${r.action === "speedlimit" || r.action === "maxparallel" ? r.value : ""}</td><td><button data-sched-remove="${i}" data-testid="sched-remove-${i}">Remove</button></td></tr>`).join("")
    : '<tr><td colspan="6" class="empty" data-testid="sched-empty">No schedules yet.</td></tr>';
  return `<div class="settings-body" data-testid="settings-scheduler">
    <h2>${icon("download")}Scheduler</h2>
    <p class="hint">Runs an action at a time of day (local time) while the app is open. Speed limit 0 turns the limit off.</p>
    <table class="plain" data-testid="sched-table"><thead><tr><th>On</th><th>Time</th><th>Days</th><th>Action</th><th>Value</th><th></th></tr></thead><tbody>${rows}</tbody></table>
    <h2>Add schedule</h2>
    <div class="srow"><span>Time</span><input type="time" data-testid="sched-time" value="23:00"></div>
    <div class="srow"><span>Days (none selected = every day)</span><span>${DAY_NAMES.map((n, d) => `<label><input type="checkbox" data-testid="sched-day-${d}">${n}</label>`).join(" ")}</span></div>
    <div class="srow"><span>Action</span><select data-testid="sched-action"><option value="start">Start downloads</option><option value="stop">Stop downloads</option><option value="pause">Pause</option><option value="resume">Resume from pause</option><option value="speedlimit">Set speed limit (KiB/s)</option><option value="maxparallel">Set parallel downloads</option></select></div>
    <div class="srow"><span>Value (speed limit or parallel downloads)</span><input type="number" min="0" data-testid="sched-value" value="0"></div>
    <div class="srow"><span class="error" data-testid="sched-error">${esc(schedError)}</span><button data-testid="sched-add">Add schedule</button></div>
  </div>`;
}

async function saveSchedules(root, rules) {
  const snap = formSnapshot(root);
  try {
    await saveSettings({ schedules: rules });
    schedError = "";
  } catch (err) {
    schedError = err.message || String(err);
    render(root);
    return restoreForm(root, snap);
  }
  render(root);
}

function packagizerBody() {
  const rules = store.settings.packagizer || [];
  const rows = rules.length
    ? rules.map((r, i) => `<tr data-testid="pack-row-${i}"><td><input type="checkbox" data-pack-toggle="${i}" data-testid="pack-enabled-${i}" ${r.enabled ? "checked" : ""}></td><td>${esc(r.field)}</td><td><code>${esc(r.pattern)}</code></td><td>${esc(r.package)}</td><td>${esc(r.folder)}</td><td><button data-pack-remove="${i}" data-testid="pack-remove-${i}">Remove</button></td></tr>`).join("")
    : '<tr><td colspan="6" class="empty" data-testid="pack-empty">No rules yet.</td></tr>';
  return `<div class="settings-body" data-testid="settings-packagizer">
    <h2>${icon("package")}Packagizer</h2>
    <p class="hint">The first enabled rule that matches a new link sets its package name and/or download folder (relative to the download folder, or absolute).</p>
    <table class="plain" data-testid="pack-table"><thead><tr><th>On</th><th>Match</th><th>Pattern</th><th>Package</th><th>Folder</th><th></th></tr></thead><tbody>${rows}</tbody></table>
    <h2>Add rule</h2>
    <div class="srow"><span>Match against</span><select data-testid="pack-field"><option value="name">File name</option><option value="url">URL</option><option value="host">Hoster</option></select></div>
    <div class="srow"><span>Regular expression</span><input type="text" data-testid="pack-pattern"></div>
    <div class="srow"><span>Package name (optional)</span><input type="text" data-testid="pack-package"></div>
    <div class="srow"><span>Download folder (optional)</span><input type="text" data-testid="pack-folder"></div>
    <div class="srow"><span class="error" data-testid="pack-error">${esc(packError)}</span><button data-testid="pack-add">Add rule</button></div>
  </div>`;
}

async function savePackagizer(root, rules) {
  const snap = formSnapshot(root);
  try {
    await saveSettings({ packagizer: rules });
    packError = "";
  } catch (err) {
    packError = err.message || String(err);
    render(root);
    return restoreForm(root, snap);
  }
  render(root);
}

function filtersBody() {
  const rules = store.settings.filters || [];
  const rows = rules.length
    ? rules.map((r, i) => `<tr data-testid="filter-row-${i}"><td><input type="checkbox" data-filter-toggle="${i}" data-testid="filter-enabled-${i}" ${r.enabled ? "checked" : ""}></td><td>${esc(r.field)}</td><td><code>${esc(r.pattern)}</code></td><td><button data-filter-remove="${i}" data-testid="filter-remove-${i}">Remove</button></td></tr>`).join("")
    : '<tr><td colspan="4" class="empty" data-testid="filter-empty">No filters yet.</td></tr>';
  return `<div class="settings-body" data-testid="settings-filters">
    <h2>${icon("grabber")}Linkgrabber Filter</h2>
    <p class="hint">Links matching an enabled rule are dropped while collecting links. Patterns are case-insensitive regular expressions.</p>
    <table class="plain" data-testid="filters-table"><thead><tr><th>On</th><th>Match</th><th>Pattern</th><th></th></tr></thead><tbody>${rows}</tbody></table>
    <h2>Add filter</h2>
    <div class="srow"><span>Match against</span><select data-testid="filter-field"><option value="name">File name</option><option value="url">URL</option><option value="host">Hoster</option></select></div>
    <div class="srow"><span>Regular expression</span><input type="text" data-testid="filter-pattern" placeholder="\\.(nfo|txt)$"></div>
    <div class="srow"><span class="error" data-testid="filter-error">${esc(filterError)}</span><button data-testid="filter-add">Add filter</button></div>
  </div>`;
}

async function saveFilters(root, rules) {
  const snap = formSnapshot(root);
  try {
    await saveSettings({ filters: rules });
    filterError = "";
  } catch (err) {
    filterError = err.message || String(err);
    render(root);
    return restoreForm(root, snap);
  }
  render(root);
}

async function refreshAccounts(root) {
  accountList = (await call("Accounts")) || [];
  render(root);
}

function render(root) {
  const s = store.settings;
  const sel = (v, opts) => opts.map(([val, t]) => `<option value="${val}" ${v === val ? "selected" : ""}>${t}</option>`).join("");
  root.innerHTML = `<div class="settings">
    <div class="settings-nav" data-testid="settings-nav">${cats.map(([n, ic, on]) => `<div class="cat ${n === current ? "active" : on ? "" : "unavailable"}" data-cat="${on ? n : ""}" data-testid="cat-${esc(n)}" title="${on ? "" : "Not implemented yet"}">${icon(ic)}<span>${n}</span></div>`).join("")}</div>
    ${current === "Account Manager" || current === "Basic Authentication" ? accountsBody() : current === "Usenet" ? usenetBody() : current === "Plugins" ? pluginsBody() : current === "Captchas" ? captchasBody() : current === "Notifications" ? notificationsBody() : current === "Connection Manager" ? connBody() : current === "Reconnect" ? reconnectBody() : current === "Linkgrabber Filter" ? filtersBody() : current === "User Interface" ? uiBody() : current === "Packagizer" ? packagizerBody() : current === "Scheduler" ? schedulerBody() : current === "Privacy" ? privacyBody() : current === "Feeds" ? feedsBody() : current === "Automation" ? automationBody() : current === "Remote" ? remoteBody(connError) : `<div class="settings-body" data-testid="settings-general">
      <h2>${icon("folder")}Download Folder</h2>
      <p class="hint">Set the default download path here. Changing default path here, affects only new downloads.</p>
      <div class="srow full"><span class="with-browse"><input type="text" data-testid="set-dir" data-key="downloadDir" value="${esc(s.downloadDir)}">${store.caps.pickFolder ? '<button data-testid="set-browse" data-browse>Browse</button>' : ""}</span></div>
      <h2>${icon("settings")}Download Management</h2>
      <p class="hint">Connection limits, Download order, Priorities, ...set up the Download controller details.</p>
      <h2>${icon("play")}Autostart Downloads</h2>
      <p class="hint">Choose if, and when the application should start pending downloads without user interaction.</p>
      <div class="srow"><span>Autostart downloads at application start</span><select data-testid="set-autostart" data-key="autostart">${sel(s.autostart, [["lastsession", "Only if downloads were running at last Session's end"], ["always", "Always"], ["never", "Never"]])}</select></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-notify" data-key="notifyOff" data-invert="1" ${s.notifyOff ? "" : "checked"}>Show a notification when downloads finish</span><span></span></div>
      <h2>${icon("package")}Archive Extraction</h2>
      <p class="hint">Archives (zip, tar, rar, 7z) are extracted into a folder named after the archive. Multi-part archives are extracted when all parts are done.</p>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-autoextract" data-key="autoExtract" ${s.autoExtract ? "checked" : ""}>Extract archives automatically after download</span><span></span></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-cnl" data-key="clickNLoad" ${s.clickNLoad ? "checked" : ""}>Enable Click'n'Load (browser add-ons and sites can send links to this app, local connections only)</span><span></span></div>
      <div class="srow"><span>Click'n'Load port</span><input type="number" min="1024" max="65535" data-testid="set-cnl-port" data-key="clickNLoadPort" value="${s.clickNLoadPort || 9666}"></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-keepawake" data-key="keepAwake" ${s.keepAwake ? "checked" : ""}>Keep the computer awake while downloads are running (Linux, macOS and Windows)</span><span></span></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-closetotray" data-key="closeToTray" ${s.closeToTray ? "checked" : ""}>Closing the window keeps the app running in the system tray (desktop app)</span><span></span></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-promooff" data-key="promoOff" ${s.promoOff ? "checked" : ""}>Never show the project showcase pop-up</span><span></span></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-autoupdate" data-key="autoUpdate" ${s.autoUpdate ? "checked" : ""}>Check for updates on start (from this project's GitHub releases)</span><span></span></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-autoinstall" data-key="autoInstall" ${s.autoInstall ? "checked" : ""}>Install updates automatically (signature checked, applies at the next start)</span><span></span></div>
      <div class="srow"><span>After all downloads are done</span><select data-testid="set-after" data-key="afterDownloads"><option value="" ${!s.afterDownloads ? "selected" : ""}>Keep the application open</option><option value="quit" ${s.afterDownloads === "quit" ? "selected" : ""}>Close the application</option><option value="suspend" ${s.afterDownloads === "suspend" ? "selected" : ""}>Put the computer to sleep</option><option value="shutdown" ${s.afterDownloads === "shutdown" ? "selected" : ""}>Shut the computer down</option></select></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-clipboard" data-key="clipboardMonitor" ${s.clipboardMonitor ? "checked" : ""}>Watch the clipboard and add links of supported sites to the Links tab (desktop app only)</span><span></span></div>
      <div class="srow"><span>Watch folder for .crawljob files</span><input type="text" data-testid="set-watchdir" data-key="watchDir" placeholder="(off)" value="${esc(s.watchDir || "")}"></div>
      <div class="srow"><span>Passwords to try (one per line)</span><textarea data-testid="set-extract-passwords" data-key="extractPasswords" rows="3">${esc(s.extractPasswords || "")}</textarea></div>
      <div class="srow"><span>Max. simultaneous Downloads</span><input type="number" min="1" max="32" data-testid="set-parallel" data-key="maxParallel" value="${s.maxParallel}"></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-perhost-on" data-key="maxPerHostOn" ${s.maxPerHostOn ? "checked" : ""}>Maximum of simultaneous downloads per host</span><input type="number" min="1" max="32" data-testid="set-perhost" data-key="maxPerHost" value="${s.maxPerHost}"></div>
      <div class="srow"><span>Max. Chunks per Download</span><input type="number" min="1" max="20" data-testid="set-chunks" data-key="chunks" value="${s.chunks}"></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-limit-on" data-key="speedLimitOn" ${s.speedLimitOn ? "checked" : ""}>Speed Limit (KiB/s)</span><input type="number" min="0" data-testid="set-limit" data-key="speedLimit" data-scale="1024" value="${Math.round(s.speedLimit / 1024)}"></div>
      <div class="srow"><span class="with-check"><input type="checkbox" data-testid="set-mediaone" data-key="mediaOneLink" ${s.mediaOneLink ? "checked" : ""}>Media pages: only one link with the best quality (otherwise every format is offered and the Media format and Quality menus choose)</span><span></span></div>
      <div class="srow"><span>Recheck offline and failed links</span><select data-testid="set-recheck" data-key="recheckHours" data-number="1">${sel(String(s.recheckHours || 0), [["0", "Never"], ["6", "Every 6 hours"], ["12", "Every 12 hours"], ["24", "Every day"], ["168", "Every week"]])}</select></div>
      <div class="srow"><span>Size units</span><select data-testid="set-byteunit" data-key="byteUnit">${sel(s.byteUnit || "B", [["B", "Bytes (B, KB, MB, GB)"], ["o", "Octets (o, Ko, Mo, Go)"]])}</select></div>
      <div class="srow"><span>Remove finished downloads:</span><select data-testid="set-remove" data-key="removeFinished">${sel(s.removeFinished, [["never", "never"], ["immediately", "immediately"]])}</select></div>
      <div class="srow"><span>If the file already exists:</span><select data-testid="set-exists" data-key="ifExists">${sel(s.ifExists, [["rename", "Rename new file"], ["overwrite", "Overwrite file"], ["skip", "Skip file"]])}</select></div>
    </div>`}</div>`;
}

const dirty = new Set();

function desired(el, s) {
  const v = s[el.dataset.key];
  if (el.type === "checkbox") return el.dataset.invert ? !v : Boolean(v);
  return el.dataset.scale ? String(Math.round(v / Number(el.dataset.scale))) : String(v);
}

function sync(root) {
  for (const el of root.querySelectorAll("[data-key]")) {
    if (el === document.activeElement || dirty.has(el.dataset.key)) continue;
    const want = desired(el, store.settings);
    if (el.type === "checkbox") el.checked = want;
    else if (el.value !== want) el.value = want;
  }
}

export function initSettings() {
  const root = document.getElementById("panel-settings");
  render(root);
  root.addEventListener("click", async (e) => {
    const cat = e.target.closest("[data-cat]");
    if (cat && cat.dataset.cat) {
      current = cat.dataset.cat;
      accountError = "";
      if (current === "User Interface") await loadThemes();
      if (current === "Privacy") await loadPrivacy();
      if (current === "Automation") await loadAutomation();
      if (current === "Remote") await loadRemote();
      if (current === "Plugins") pluginList = (await call("Plugins")) || [];
      return current === "Account Manager" || current === "Basic Authentication" ? refreshAccounts(root) : render(root);
    }
    if (current === "Privacy" && (await privacyClick(e, root, saveSettings, render))) return;
    if (current === "Feeds" && (await feedsClick(e, root, saveSettings, render))) return;
    if (current === "Automation" && (await automationClick(e, root, render))) return;
    if (current === "Remote" && (await remoteClick(e, root, render))) return;
    if (current === "User Interface") {
      const q = (id) => root.querySelector(`[data-testid=${id}]`);
      const t = e.target.closest("[data-testid]")?.dataset.testid || "";
      const del = e.target.closest("[data-theme-delete]");
      const edit = e.target.closest("[data-theme-edit]");
      if (del) {
        return themeAction(root, async () => {
          await call("DeleteTheme", del.dataset.themeDelete);
          await applyTheme((await call("Settings")).theme);
          store.settings = await call("Settings");
        });
      }
      if (edit) {
        return themeAction(root, async () => {
          themeEditor = { id: edit.dataset.themeEdit, css: await call("ThemeCSS", edit.dataset.themeEdit) };
        });
      }
      if (t === "theme-template") return themeAction(root, async () => { themeEditor = { id: q("theme-id").value, css: await call("ThemeTemplate") }; });
      if (t === "theme-save" || t === "theme-save-use") {
        return themeAction(root, async () => {
          const id = q("theme-id").value.trim();
          await call("InstallTheme", id, q("theme-css").value);
          themeEditor = { id, css: q("theme-css").value };
          if (t === "theme-save-use") {
            await saveSettings({ theme: id });
            await applyTheme(id);
          } else if ((store.settings.theme || "") === id) {
            await applyTheme(id);
          }
        });
      }
      if (t === "custom-save") {
        return themeAction(root, async () => {
          await call("SetCustomCSS", q("custom-css").value);
          await applyTheme(store.settings.theme);
        });
      }
    }
    const pl = e.target.closest("[data-plugin]");
    if (pl) {
      const off = new Set(store.settings.disabledPlugins || []);
      pl.checked ? off.delete(pl.dataset.plugin) : off.add(pl.dataset.plugin);
      await saveSettings({ disabledPlugins: [...off] });
      return render(root);
    }
    if (e.target.closest("[data-testid=rc-now]")) {
      reconnectResult = "Reconnecting...";
      render(root);
      try {
        const r = await call("ReconnectNow");
        reconnectResult = `Done in ${r.took || "?"}: ${r.oldIp || "?"} to ${r.newIp || "?"}`;
        toast("Reconnected.", "ok");
        connError = "";
      } catch (err) {
        reconnectResult = "";
        connError = err.message || String(err);
      }
      return render(root);
    }
    const st = e.target.closest("[data-sched-toggle]");
    if (st) return saveSchedules(root, (store.settings.schedules || []).map((r, i) => (i === Number(st.dataset.schedToggle) ? { ...r, enabled: st.checked } : r)));
    const sr = e.target.closest("[data-sched-remove]");
    if (sr) return saveSchedules(root, (store.settings.schedules || []).filter((_, i) => i !== Number(sr.dataset.schedRemove)));
    if (e.target.closest("[data-testid=sched-add]")) {
      const val = (id) => root.querySelector(`[data-testid=${id}]`).value;
      const days = [0, 1, 2, 3, 4, 5, 6].filter((d) => root.querySelector(`[data-testid=sched-day-${d}]`).checked);
      return saveSchedules(root, [...(store.settings.schedules || []), { enabled: true, time: val("sched-time"), days, action: val("sched-action"), value: Number(val("sched-value")) || 0 }]);
    }
    const sv = e.target.closest("[data-svc]");
    if (sv) {
      const cur = new Set([...root.querySelectorAll("[data-svc]")].filter((x) => x.checked).map((x) => x.dataset.svc));
      const order = ["tesseract", "2captcha", "rucaptcha", "anticaptcha", "capmonster"];
      return saveSettings({ captchaServices: order.filter((k) => cur.has(k)) });
    }
    const pt = e.target.closest("[data-pack-toggle]");
    if (pt) return savePackagizer(root, (store.settings.packagizer || []).map((r, i) => (i === Number(pt.dataset.packToggle) ? { ...r, enabled: pt.checked } : r)));
    const pr = e.target.closest("[data-pack-remove]");
    if (pr) return savePackagizer(root, (store.settings.packagizer || []).filter((_, i) => i !== Number(pr.dataset.packRemove)));
    if (e.target.closest("[data-testid=pack-add]")) {
      const v = (id) => root.querySelector(`[data-testid=${id}]`).value.trim();
      if (!v("pack-pattern")) {
        packError = "Enter a regular expression.";
        return render(root);
      }
      return savePackagizer(root, [...(store.settings.packagizer || []), { enabled: true, field: v("pack-field"), pattern: v("pack-pattern"), package: v("pack-package"), folder: v("pack-folder") }]);
    }
    const ft = e.target.closest("[data-filter-toggle]");
    if (ft) {
      const rules = (store.settings.filters || []).map((r, i) => (i === Number(ft.dataset.filterToggle) ? { ...r, enabled: ft.checked } : r));
      return saveFilters(root, rules);
    }
    const fr = e.target.closest("[data-filter-remove]");
    if (fr) return saveFilters(root, (store.settings.filters || []).filter((_, i) => i !== Number(fr.dataset.filterRemove)));
    if (e.target.closest("[data-testid=filter-add]")) {
      const pattern = root.querySelector("[data-testid=filter-pattern]").value;
      const field = root.querySelector("[data-testid=filter-field]").value;
      if (!pattern.trim()) {
        filterError = "Enter a regular expression.";
        return render(root);
      }
      return saveFilters(root, [...(store.settings.filters || []), { enabled: true, field, pattern }]);
    }
    if (e.target.closest("[data-browse]")) {
      const input = root.querySelector("[data-testid=set-dir]");
      try {
        const dir = await call("PickFolder", input.value);
        if (dir) {
          input.value = dir;
          input.dispatchEvent(new Event("change", { bubbles: true }));
        }
      } catch (err) {
        alert(err.message || String(err));
      }
      return;
    }
    const rm = e.target.closest("[data-remove]");
    if (rm) {
      await call("RemoveAccount", rm.dataset.remove);
      return refreshAccounts(root);
    }
    if (e.target.closest("[data-testid=acc-add]")) {
      const q = (id) => root.querySelector(`[data-testid=${id}]`).value.trim();
      try {
        await call("AddAccount", q("acc-host"), q("acc-user"), root.querySelector("[data-testid=acc-pass]").value);
        accountError = "";
        toast("Account added.", "ok");
      } catch (err) {
        accountError = err.message || String(err);
        const snap = formSnapshot(root);
        await refreshAccounts(root);
        return restoreForm(root, snap);
      }
      return refreshAccounts(root);
    }
  });
  root.addEventListener("change", (e) => {
    if (e.target.dataset?.testid === "theme-file" && e.target.files[0]) {
      const file = e.target.files[0];
      const reader = new FileReader();
      reader.onload = () => {
        const id = file.name.replace(/\.css$/i, "").replace(/[^A-Za-z0-9._-]/g, "-").replace(/^[^A-Za-z0-9]+/, "");
        themeEditor = { id, css: String(reader.result) };
        render(root);
      };
      reader.readAsText(file);
    }
  });
  root.addEventListener("input", (e) => {
    if (e.target.dataset.key) dirty.add(e.target.dataset.key);
  });
  root.addEventListener("change", async (e) => {
    const el = e.target;
    if (el.dataset.preset !== undefined && el.value) {
      try {
        await saveSettings({ reconnectMode: "command", reconnectCommand: el.value });
        connError = "";
      } catch (err) {
        connError = err.message || String(err);
      }
      return render(root);
    }
    if (current === "Feeds" && (await feedsToggle(el, saveSettings))) return;
    if (current === "Automation" && (await automationToggle(el, root, render))) return;
    const key = el.dataset.key;
    if (!key) return;
    let v = el.type === "checkbox" ? el.checked : (el.type === "number" || el.dataset.number) ? Number(el.value) : el.value;
    if (el.dataset.scale) v = Math.max(0, v) * Number(el.dataset.scale);
    if (el.dataset.invert) v = !v;
    try {
      await saveSettings({ [key]: v });
      connError = "";
    } catch (err) {
      connError = err.message || String(err);
    } finally {
      dirty.delete(key);
    }
    if (current === "Remote") {
      await remoteChanged();
      return render(root);
    }
    if (current === "Connection Manager" || current === "Reconnect") return render(root);
    if (key === "theme") await applyTheme(store.settings.theme);
    if (key === "language") return location.reload();
    sync(root);
  });
  let hadPicker = false;
  subscribe(() => {
    if (store.caps.pickFolder !== hadPicker) {
      hadPicker = store.caps.pickFolder;
      render(root);
    }
    if (current === "General") sync(root);
  });
}

export function renderSettingsNow() {
  sync(document.getElementById("panel-settings"));
}
