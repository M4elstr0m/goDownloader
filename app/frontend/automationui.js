import { toast } from "./feedback.js";
import { call } from "./bridge.js";
import { icon } from "./icons.js";
import { store } from "./store.js";
import { esc } from "./format.js";

let hooks = [];
let targets = [];
let error = "";
let message = "";

export async function loadAutomation() {
  [hooks, targets] = await Promise.all([call("Hooks"), call("Notifications")]);
  hooks = hooks?.hooks || [];
  targets = targets?.targets || [];
}

const EVENTS = [["finish", "A download finished"], ["failed", "A download failed"], ["idle", "All downloads are done"], ["vpn", "The VPN interface is lost"]];

export function automationBody() {
  const desktop = store.caps.hooks;
  const note = desktop ? "" : `<p class="hint" data-testid="auto-desktop-only">Programs and notification targets can only be changed in the desktop application, or by editing hooks.json and notify.json in the configuration folder. Remote access can never change them.</p>`;
  const hookRows = hooks.length
    ? hooks.map((h, i) => `<tr data-testid="hook-row-${i}"><td><input type="checkbox" data-hook-toggle="${i}" data-testid="hook-enabled-${i}" ${h.enabled ? "checked" : ""} ${desktop ? "" : "disabled"}></td><td>${h.event === "finish" ? "Each finished file" : "All downloads done"}</td><td><code>${esc(h.program)} ${esc((h.args || []).map((a) => JSON.stringify(a)).join(" "))}</code></td><td>${desktop ? `<button data-hook-test="${i}" data-testid="hook-test-${i}">Test run</button> <button data-hook-del="${i}" data-testid="hook-del-${i}">Remove</button>` : ""}</td></tr>`).join("")
    : '<tr><td colspan="4" class="empty" data-testid="hook-empty">No programs yet.</td></tr>';
  const targetRows = targets.length
    ? targets.map((t, i) => `<tr data-testid="nt-row-${i}"><td><input type="checkbox" data-nt-toggle="${esc(t.id)}" data-testid="nt-enabled-${i}" ${t.enabled ? "checked" : ""} ${desktop ? "" : "disabled"}></td><td>${esc(t.kind)}</td><td>${esc(t.url)}</td><td>${esc((t.events || []).join(", "))}</td><td>${desktop ? `<button data-nt-test="${esc(t.id)}" data-testid="nt-test-${i}">Send a test</button> <button data-nt-del="${esc(t.id)}" data-testid="nt-del-${i}">Remove</button>` : ""}</td></tr>`).join("")
    : '<tr><td colspan="5" class="empty" data-testid="nt-empty">No targets yet.</td></tr>';
  const form = desktop
    ? `<h2>Add a program</h2>
    <p class="hint">The program is started directly, never through a shell. Each line below is one argument, and {file}, {dir}, {name}, {package}, {host}, {size} and {count} are replaced by the matching values. The program must be an absolute path, outside the download folder, and goDownloader refuses to run it again if the file changes.</p>
    <div class="srow"><span>When</span><select data-testid="hook-event"><option value="finish">Each finished file</option><option value="idle">All downloads done</option></select></div>
    <div class="srow"><span>Program (absolute path)</span><input type="text" data-testid="hook-program" placeholder="/usr/bin/notify-send"></div>
    <div class="srow"><span>Arguments (one per line)</span><textarea data-testid="hook-args" rows="3" placeholder="Download finished&#10;{name}"></textarea></div>
    <div class="srow"><span>Only file names matching (optional)</span><input type="text" data-testid="hook-match" placeholder="\\.mkv$"></div>
    <div class="srow"><span>Stop it after (seconds)</span><input type="text" inputmode="numeric" maxlength="3" data-testid="hook-timeout" value="30"></div>
    <div class="srow"><span class="error" data-testid="auto-error">${esc(error)}</span><button data-testid="hook-add">Add program</button></div>
    <h2>Add a notification target</h2>
    <p class="hint">Messages never contain more than the file name, package, host and size. The address of the target is kept secret and not shown again.</p>
    <div class="srow"><span>Service</span><select data-testid="nt-kind"><option value="webhook">Webhook (JSON)</option><option value="discord">Discord webhook</option><option value="ntfy">ntfy topic</option><option value="telegram">Telegram bot</option></select></div>
    <div class="srow"><span>Address, or bot token for Telegram</span><input type="text" data-testid="nt-url" autocomplete="off"></div>
    <div class="srow"><span>Chat id (Telegram only)</span><input type="text" data-testid="nt-chat"></div>
    <div class="srow"><span>Events</span><span>${EVENTS.map(([v, l]) => `<label class="with-check"><input type="checkbox" data-nt-event="${v}" ${v === "idle" || v === "failed" ? "checked" : ""}>${l}</label>`).join("<br>")}</span></div>
    <div class="srow"><span class="error" data-testid="nt-error">${esc(error)}</span><button data-testid="nt-add">Add target</button></div>`
    : "";
  return `<div class="settings-body" data-testid="settings-automation">
    <h2>${icon("settings")}Run a program</h2>
    ${note}
    <table class="plain" data-testid="hooks-table"><thead><tr><th>On</th><th>When</th><th>Command</th><th></th></tr></thead><tbody>${hookRows}</tbody></table>
    <p class="${message ? "ok-text" : "hint"}" data-testid="auto-message">${esc(message)}</p>
    <h2>${icon("help")}Notification targets</h2>
    <table class="plain" data-testid="targets-table"><thead><tr><th>On</th><th>Service</th><th>Address</th><th>Events</th><th></th></tr></thead><tbody>${targetRows}</tbody></table>
    ${form}
  </div>`;
}

export async function automationClick(e, root, render) {
  const q = (id) => root.querySelector(`[data-testid=${id}]`);
  const run = async (fn, okMessage = "") => {
    try {
      await fn();
      error = "";
      message = okMessage;
      if (okMessage) toast(okMessage, "ok");
    } catch (err) {
      error = err.message || String(err);
    }
    await loadAutomation();
    render(root);
    return true;
  };
  const delHook = e.target.closest("[data-hook-del]");
  if (delHook) return run(() => call("SetHooks", { hooks: hooks.filter((_, i) => i !== Number(delHook.dataset.hookDel)) }));
  const testHook = e.target.closest("[data-hook-test]");
  if (testHook) {
    const h = hooks[Number(testHook.dataset.hookTest)];
    if (!confirm(`Run this once now with example values?\n\n${h.program} ${(h.args || []).map((a) => JSON.stringify(a)).join(" ")}`)) return true;
    return run(async () => {
      const out = await call("TestHook", Number(testHook.dataset.hookTest));
      message = out ? `Output: ${out}` : "The program ran without output.";
    }, "The program ran without output.");
  }
  if (e.target.closest("[data-testid=hook-add]")) {
    const hook = {
      enabled: true,
      event: q("hook-event").value,
      program: q("hook-program").value.trim(),
      args: q("hook-args").value.split("\n").filter((l) => l !== ""),
      match: q("hook-match").value.trim(),
      timeoutSec: Number(q("hook-timeout").value || 30),
    };
    if (!confirm(`goDownloader will run this program ${hook.event === "finish" ? "after every finished file" : "when all downloads are done"}:\n\n${hook.program} ${hook.args.map((a) => JSON.stringify(a)).join(" ")}\n\nOnly continue if you wrote it yourself or trust it.`)) return true;
    return run(() => call("SetHooks", { hooks: [...hooks, hook] }), "Program saved.");
  }
  const delT = e.target.closest("[data-nt-del]");
  if (delT) return run(() => call("RemoveNotifyTarget", delT.dataset.ntDel));
  const testT = e.target.closest("[data-nt-test]");
  if (testT) return run(() => call("TestNotifyTarget", testT.dataset.ntTest), "Test message sent.");
  if (e.target.closest("[data-testid=nt-add]")) {
    const events = [...root.querySelectorAll("[data-nt-event]")].filter((c) => c.checked).map((c) => c.dataset.ntEvent);
    return run(() => call("AddNotifyTarget", { enabled: true, kind: q("nt-kind").value, url: q("nt-url").value.trim(), chat: q("nt-chat").value.trim(), events }), "Target added.");
  }
  return false;
}

export async function automationToggle(el, root, render) {
  if (el.dataset.hookToggle !== undefined) {
    const list = hooks.map((h, i) => (i === Number(el.dataset.hookToggle) ? { ...h, enabled: el.checked } : h));
    try {
      await call("SetHooks", { hooks: list });
      error = "";
    } catch (err) {
      error = err.message || String(err);
    }
    await loadAutomation();
    render(root);
    return true;
  }
  if (el.dataset.ntToggle !== undefined) {
    try {
      await call("EnableNotifyTarget", el.dataset.ntToggle, el.checked);
    } catch (err) {
      error = err.message || String(err);
    }
    await loadAutomation();
    render(root);
    return true;
  }
  return false;
}
