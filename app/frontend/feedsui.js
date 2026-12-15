import { call } from "./bridge.js";
import { icon } from "./icons.js";
import { store } from "./store.js";
import { esc } from "./format.js";

let message = "";
let messageKind = "";
let error = "";

export function feedsBody() {
  const feeds = store.settings.feeds || [];
  const rows = feeds.length
    ? feeds.map((f, i) => `<tr data-testid="feed-row-${i}"><td><input type="checkbox" data-feed-toggle="${i}" data-testid="feed-enabled-${i}" ${f.enabled ? "checked" : ""}></td><td>${esc(f.url)}</td><td class="num">${f.every}</td><td><code>${esc(f.match || "")}</code></td><td>${esc(f.package || "")}</td><td><button data-feed-check="${i}" data-testid="feed-check-${i}">Check now</button> <button data-feed-del="${i}" data-testid="feed-del-${i}">Remove</button></td></tr>`).join("")
    : '<tr><td colspan="6" class="empty" data-testid="feed-empty">No feeds yet.</td></tr>';
  return `<div class="settings-body" data-testid="settings-feeds">
    <h2>${icon("download")}Feeds</h2>
    <p class="hint">goDownloader checks RSS and Atom feeds and adds the links of new items to the Links tab. The first check only remembers what is already in the feed, unless you tick the box below.</p>
    <table class="plain" data-testid="feeds-table"><thead><tr><th>On</th><th>Feed</th><th>Minutes</th><th>Only items matching</th><th>Package</th><th></th></tr></thead><tbody>${rows}</tbody></table>
    <p data-testid="feed-message" class="${messageKind === "ok" ? "ok-text" : messageKind === "err" ? "error" : "hint"}">${esc(message)}</p>
    <h2>Add feed</h2>
    <div class="srow"><span>Feed address</span><input type="text" data-testid="feed-url" placeholder="https://example.org/feed.xml"></div>
    <div class="srow"><span>Check every (minutes)</span><input type="text" inputmode="numeric" maxlength="4" data-testid="feed-every" value="30"></div>
    <div class="srow"><span>Only items matching (regular expression, optional)</span><input type="text" data-testid="feed-match" placeholder="1080p"></div>
    <div class="srow"><span>Package name (optional)</span><input type="text" data-testid="feed-package"></div>
    <div class="srow"><span class="with-check"><input type="checkbox" data-testid="feed-existing">Also take the items that are already in the feed</span><span></span></div>
    <div class="srow"><span class="error" data-testid="feed-error">${esc(error)}</span><button data-testid="feed-add">Add feed</button></div>
  </div>`;
}

export async function feedsClick(e, root, saveSettings, render) {
  const q = (id) => root.querySelector(`[data-testid=${id}]`);
  const feeds = store.settings.feeds || [];
  const save = async (list) => {
    try {
      await saveSettings({ feeds: list });
      error = "";
    } catch (err) {
      error = err.message || String(err);
    }
    render(root);
    return true;
  };
  const del = e.target.closest("[data-feed-del]");
  if (del) return save(feeds.filter((_, i) => i !== Number(del.dataset.feedDel)));
  const check = e.target.closest("[data-feed-check]");
  if (check) {
    message = "Checking...";
    messageKind = "";
    render(root);
    try {
      const r = await call("CheckFeed", Number(check.dataset.feedCheck));
      message = `${r.new} new, ${r.added} added to the Links tab.`;
      messageKind = "ok";
    } catch (err) {
      message = err.message || String(err);
      messageKind = "err";
    }
    render(root);
    return true;
  }
  if (e.target.closest("[data-testid=feed-add]")) {
    return save([...feeds, { enabled: true, url: q("feed-url").value.trim(), every: Number(q("feed-every").value || 0), match: q("feed-match").value.trim(), package: q("feed-package").value.trim(), existing: q("feed-existing").checked }]);
  }
  return false;
}

export async function feedsToggle(el, saveSettings) {
  if (el.dataset.feedToggle === undefined) return false;
  const feeds = (store.settings.feeds || []).map((f, i) => (i === Number(el.dataset.feedToggle) ? { ...f, enabled: el.checked } : f));
  await saveSettings({ feeds });
  return true;
}
