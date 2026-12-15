import { windowAction, call } from "./bridge.js";
import { icon } from "./icons.js";
import { store, start, reload, changed, subscribe } from "./store.js";
import { sample, recordNet, renderGraph, initGraphEvents } from "./graph.js";
import { selectAllVisible, moveSelection, openGraph, initTabs, initStatusbar, initTables, renderAll, selectTab, openSettings, getSelected, clearSelection, currentTab } from "./ui.js";
import { initCaptcha } from "./captcha.js";
import { initSettings, saveSettings, renderSettingsNow, applyTheme } from "./settings.js";
import { esc } from "./format.js";
import { renderMarkdown } from "./markdown.js";
import { toast, showResult } from "./feedback.js";
import { initI18n, t } from "./i18n.js";

const $ = (id) => document.getElementById(id);
const err = (e) => alert(e?.message || String(e));

const toolbar = [
  ["start", "play", "Start all Downloads", () => call("Start")],
  ["pause", "pause", "Pause Downloads (limits speed to 10 KiB/s)", () => call("TogglePause")],
  ["stop", "stop", "Stop all Downloads", () => call("Stop")],
  "|",
  ["move-top", "top", "Move selected to top", () => move("top")],
  ["move-up", "up", "Move selected up", () => move("up")],
  ["move-down", "down", "Move selected down", () => move("down")],
  ["move-bottom", "bottom", "Move selected to bottom", () => move("bottom")],
  "|",
  ["clipboard", "clipboard", "Clipboard observer: add links copied to the clipboard", () => toggleClipboard()],
  ["reconnect", "reconnect", "Reconnect automatically when a site blocks the IP address", () => saveSettings({ autoReconnect: !store.settings.autoReconnect })],
  ["premium", "premium", "Use premium accounts (not implemented yet)", null],
  ["clear", "clear", "Remove finished downloads", () => call("ClearFinished")],
  "|",
  ["settings", "settings", "Settings", () => openSettings()],
  ["graph", "graph", "Network statistics", () => openGraph()],
  ["update", "update", "Check for updates", () => openUpdate()],
  ["help", "help", "About", () => openAbout()],
];

let clipboardOn = localStorage.getItem("clipboardObserver") === "1";
let lastClip = null;
let clipTimer = null;
const linkRe = /\b(?:https?|ftp):\/\/[^\s<>"'`]+/gi;

async function readClipboard() {
  try {
    return await navigator.clipboard.readText();
  } catch {
    return null;
  }
}

async function pollClipboard() {
  if (!clipboardOn || document.visibilityState !== "visible") return;
  const text = await readClipboard();
  if (text == null || text === lastClip) return;
  lastClip = text;
  if (!(text.match(linkRe) || []).length) return;
  try {
    const links = (await call("Grab", text, { dir: "", package: "", comment: "" })) || [];
    if (links.length) selectTab("grabber");
  } catch (e) {
    err(e);
  }
}

function applyClipboardState() {
  document.querySelector('[data-testid="tb-clipboard"]')?.classList.toggle("pressed", clipboardOn);
  clearInterval(clipTimer);
  clipTimer = clipboardOn ? setInterval(pollClipboard, 1000) : null;
}

async function toggleClipboard() {
  clipboardOn = !clipboardOn;
  localStorage.setItem("clipboardObserver", clipboardOn ? "1" : "0");
  lastClip = clipboardOn ? await readClipboard() : null;
  applyClipboardState();
}

function move(where) {
  const ids = getSelected();
  if (ids.length) call("Move", ids, where).catch(err);
}

function renderToolbar() {
  $("toolbar").innerHTML = toolbar
    .map((t) => (t === "|" ? '<div class="tb-sep"></div>' : `<button class="tb ${t[3] ? "" : "unavailable"}" data-testid="tb-${t[0]}" title="${esc(t[2])}" ${t[3] ? "" : "disabled"}>${icon(t[1])}</button>`))
    .join("");
  applyClipboardState();
  $("toolbar").addEventListener("click", (e) => {
    const b = e.target.closest("button.tb");
    if (!b) return;
    const item = toolbar.find((t) => t !== "|" && `tb-${t[0]}` === b.dataset.testid);
    item?.[3]?.();
  });
}

function menus() {
  const spin = (label, key, scale = 1) => ({ spin: true, label, key, scale });
  return {
    File: [
      { icon: "add", label: "Analyse Text with Links", shortcut: "Ctrl+L", action: openAdd },
      { icon: "package", label: "Load Linkcontainer", shortcut: "Ctrl+O", action: () => $("loadFile").click() },
      { icon: "folder", label: "Backup", action: async () => {
        const text = await call("Backup");
        const a = document.createElement("a");
        a.href = URL.createObjectURL(new Blob([text], { type: "application/json" }));
        a.download = "godownloader-backup.json";
        a.click();
        URL.revokeObjectURL(a.href);
        toast(t("Backup saved."), "ok");
      } },
      { icon: "reconnect", label: "Restart", shortcut: "Ctrl+Shift+R", disabled: true },
      { icon: "stop", label: "Exit", shortcut: "Ctrl+Q", action: () => call("Quit").catch(err) },
    ],
    Settings: [
      { icon: "settings", label: "Settings", action: () => openSettings() },
      "-",
      spin("Max. Chunks per Download", "chunks"),
      spin("Max. simultaneous Downloads", "maxParallel"),
      { check: true, label: "Speed Limit (KiB/s)", key: "speedLimitOn", valueKey: "speedLimit", scale: 1024 },
    ],
    Tools: [
      { icon: "package", label: "Extract Files", action: openExtract },
      ...(store.caps.hooks
        ? [
            "-",
            { icon: "m-password", label: "Encrypt a File or Folder...", action: () => openVault("encrypt") },
            { icon: "m-password", label: "Decrypt a File...", action: () => openVault("decrypt") },
          ]
        : []),
    ],
    Help: [
      { icon: "help", label: "Online Help", disabled: true },
      { icon: "file", label: "Create a Log", action: openLog },
      { icon: "update", label: "Find Updates", action: openUpdate },
      "-",
      { icon: "help", label: "Credits", action: openCredits },
      { icon: "help", label: "About goDownloader", action: openAbout },
    ],
  };
}

let openMenu = null;
let hoverOpenedAt = 0;
function closeMenus() {
  document.querySelectorAll("#menubar .menu").forEach((m) => m.remove());
  document.querySelectorAll(".menu-title.open").forEach((t) => t.classList.remove("open"));
  openMenu = null;
}

function menuHTML(items, name) {
  return items
    .map((it, i) => {
      if (it === "-") return '<div class="menu-sep"></div>';
      const id = `menu-${name}-${it.label.replace(/\W+/g, "-")}`;
      if (it.spin) return `<div class="menu-item" data-testid="${id}"><span class="mi">${icon("download")}</span><span>${it.label}</span><input type="number" min="1" data-testid="${id}-input" data-key="${it.key}" value="${store.settings[it.key]}"></div>`;
      if (it.check) return `<div class="menu-item" data-testid="${id}"><input type="checkbox" data-testid="${id}-check" data-key="${it.key}" ${store.settings[it.key] ? "checked" : ""}><span>${it.label}</span><input type="number" min="0" data-testid="${id}-input" data-key="${it.valueKey}" data-scale="${it.scale}" value="${Math.round(store.settings[it.valueKey] / it.scale)}"></div>`;
      return `<div class="menu-item ${it.disabled ? "disabled" : ""}" data-idx="${i}" data-testid="${id}"><span class="mi">${it.icon ? icon(it.icon) : ""}</span><span>${it.label}</span>${it.shortcut ? `<span class="shortcut">${it.shortcut}</span>` : ""}</div>`;
    })
    .join("");
}

function showMenu(title) {
  closeMenus();
  const all = menus();
  const items = all[title.dataset.menu];
  title.classList.add("open");
  const m = document.createElement("div");
  m.className = "menu";
  m.dataset.testid = `menu-${title.dataset.menu}`;
  m.style.left = `${title.offsetLeft}px`;
  m.style.top = `${title.offsetHeight}px`;
  m.innerHTML = menuHTML(items, title.dataset.menu);
  $("menubar").append(m);
  openMenu = title.dataset.menu;
  m.addEventListener("click", (e) => {
    const row = e.target.closest(".menu-item");
    if (!row || e.target.matches("input")) return;
    const it = items[Number(row.dataset.idx)];
    if (!it || it.disabled) return;
    closeMenus();
    it.action?.();
  });
  m.addEventListener("change", async (e) => {
    const el = e.target;
    let v = el.type === "checkbox" ? el.checked : Number(el.value);
    if (el.dataset.scale) v = Math.max(0, v) * Number(el.dataset.scale);
    await saveSettings({ [el.dataset.key]: v });
  });
}

async function loadContainer(file) {
  if (!file) return;
  const lower = file.name.toLowerCase();
  if (/\.(dlc|ccf|rsdf)$/.test(lower)) {
    err(new Error("This container format is not supported. Open the container in a text editor or paste its links with Analyse Text with Links."));
    return;
  }
  try {
    const text = await file.text();
    const links = (await call("Grab", text, { dir: "", package: "", comment: file.name })) || [];
    if (!links.length) throw new Error("No links found in " + file.name);
    selectTab("grabber");
    changed();
  } catch (e) {
    err(e);
  }
}

document.addEventListener("contextmenu", (e) => {
  if (!e.target.closest("input, textarea, [contenteditable]")) e.preventDefault();
});

function initTitlebar() {
  const bar = $("titlebar");
  bar.hidden = !store.caps.frameless;
  bar.onclick = (e) => {
    const b = e.target.closest("[data-win]");
    if (b) windowAction(b.dataset.win);
  };
}

function initMenubar() {
  $("loadFile").addEventListener("change", (e) => {
    loadContainer(e.target.files[0]);
    e.target.value = "";
  });
  $("menubar").innerHTML = ["File", "Settings", "Tools", "Help"].map((n) => `<div class="menu-title" role="menuitem" data-menu="${n}" data-testid="menu-title-${n}">${n}</div>`).join("");
  $("menubar").addEventListener("click", (e) => {
    const t = e.target.closest(".menu-title");
    if (!t) return;
    if (openMenu === t.dataset.menu && Date.now() - hoverOpenedAt > 400) closeMenus();
    else if (openMenu !== t.dataset.menu) showMenu(t);
  });
  $("menubar").addEventListener("mouseover", (e) => {
    const t = e.target.closest(".menu-title");
    if (t && openMenu && openMenu !== t.dataset.menu) {
      hoverOpenedAt = Date.now();
      showMenu(t);
    }
  });
  document.addEventListener("click", (e) => {
    if (!e.target.closest("#menubar")) closeMenus();
    if (!e.target.closest("#contextmenu")) $("contextmenu").hidden = true;
  });
}

function afterItems() {
  const cur = store.settings.afterDownloads || "";
  const mark = (v, label) => (cur === v ? "\u2713 " : "") + label;
  const set = (v) => () => saveSettings({ afterDownloads: v });
  return [
    [mark("shutdown", "Shut down the computer after all downloads"), set(cur === "shutdown" ? "" : "shutdown"), "ctx-after-shutdown"],
    [mark("suspend", "Put the computer to sleep after all downloads"), set(cur === "suspend" ? "" : "suspend"), "ctx-after-suspend"],
    [mark("quit", "Close the app after all downloads"), set(cur === "quit" ? "" : "quit"), "ctx-after-quit"],
  ];
}

const CTX_ICONS = { "ctx-start": "play", "ctx-stop": "stop", "ctx-reset": "reset", "ctx-extract": "extract", "ctx-remove": "remove", "ctx-delete-disk": "trash", "ctx-open-folder": "folder-open", "ctx-open-file": "file-open", "ctx-enable": "enable", "ctx-disable": "disable", "ctx-rename": "rename", "ctx-password": "password", "ctx-copy-urls": "copy", "ctx-properties": "info", "ctx-package": "package-move", "ctx-folder": "folder-set", "ctx-recheck": "recheck", "ctx-par2": "recheck", "ctx-add": "add-list", "ctx-start-grabbed": "play", "ctx-addlinks": "add-list", "ctx-startall": "play", "ctx-after-shutdown": "stop", "ctx-after-suspend": "pause", "ctx-after-quit": "remove", "ctx-stopall": "stop", "ctx-media": "play", "ctx-quality": "play", "ctx-encrypt": "password", "ctx-decrypt": "password" };

function showContext(tab, x, y) {
  const ids = getSelected();
  const picked = [...store.links.values()].filter((l) => ids.includes(l.id));
  const allDone = picked.length > 0 && picked.every((l) => l.state === "finished");
  const noneDone = picked.every((l) => l.state !== "finished");
  const archive = picked.some((l) => /\.(zip|rar|7z|tar|gz|tgz|bz2|xz|r\d\d)$/i.test(l.name || ""));
  const par2 = picked.some((l) => /\.par2$/i.test(l.name || ""));
  const curPrio = new Set(picked.map((l) => l.priority || 0));
  const prio = (label, v) => [(curPrio.size === 1 && curPrio.has(v) ? "\u2713 " : "") + label, () => call("SetPriority", ids, v), `ctx-prio-${v}`];
  const mediaMode = (mode) => () => call("SetMediaMode", ids, mode);
  const hasMedia = picked.some((l) => ["muxed", "video", "audio"].includes(l.kind)) && picked.some((l) => l.state !== "finished");
  const mediaItems = hasMedia
    ? [[t("Quality"), null, "ctx-quality", [
        [t("Best available"), () => call("SetMediaQuality", ids, "best"), "ctx-quality-best"],
        ...[1080, 720, 480, 360].map((h) => [`${h}p`, () => call("SetMediaQuality", ids, String(h)), `ctx-quality-${h}`]),
        [t("Lowest"), () => call("SetMediaQuality", ids, "worst"), "ctx-quality-worst"],
      ]],
      [t("Media format"), null, "ctx-media", [
        [t("Video with sound, one file"), mediaMode("muxed"), "ctx-media-muxed"],
        [t("Audio only"), mediaMode("audio"), "ctx-media-audio"],
        [t("Video only"), mediaMode("video"), "ctx-media-video"],
        [store.caps.ffmpeg ? t("Best video and audio, merged") : t("Best video and audio, merged (needs ffmpeg)"), mediaMode("merge"), "ctx-media-merge"],
      ]]]
    : [];
  const encryptable = picked.some((l) => !/\.age$/i.test(l.name || ""));
  const encrypted = picked.filter((l) => /\.age$/i.test(l.name || "") && l.state === "finished");
  const setEncryption = (mode) => async () => {
    if (mode === "") return call("SetEncryption", ids, "", "");
    const pw = await askNewPassword();
    if (pw !== null) {
      await call("SetEncryption", ids, mode, pw);
      toast(t("Encryption set: the files are encrypted as soon as they are finished."), "ok");
    }
  };
  const encryptItems = [
    ...(encryptable ? [[t("Encrypt"), null, "ctx-encrypt", [
      [t("Each file with a password..."), setEncryption("file"), "ctx-encrypt-file"],
      [t("Everything as one encrypted archive..."), setEncryption("bundle"), "ctx-encrypt-bundle"],
      ...(picked.some((l) => l.encrypt) ? [[t("Do not encrypt"), setEncryption(""), "ctx-encrypt-off"]] : []),
    ]]] : []),
    ...(encrypted.length ? [[t("Decrypt..."), async () => {
      const pw = await promptDialog(t("Password"), t("Password of the encrypted files"), "", { secret: true });
      if (pw === null) return;
      const made = await call("Decrypt", ids, pw);
      await promptDialog(t("Decrypted"), t("Written next to the encrypted files"), (made || []).join("\n"), { rows: 4, readonly: true, okText: "Close" });
    }, "ctx-decrypt"]] : []),
  ];
  const items =
    ids.length === 0
      ? [
          ["Add New Links...", () => openAdd(), "ctx-addlinks"],
          ["Start all Downloads", () => call("Start"), "ctx-startall"],
          ["Stop all Downloads", () => call("Stop"), "ctx-stopall"],
          ...afterItems(),
        ]
      : tab === "downloads"
      ? [
          ...(allDone ? [] : [
            ["Start", () => Promise.all(ids.map((id) => call("Resume", id))), "ctx-start"],
            ["Stop", () => Promise.all(ids.map((id) => call("Pause", id))), "ctx-stop"],
          ]),
          ["Reset", () => Promise.all(ids.map((id) => call("Reset", id))), "ctx-reset"],
          ...(allDone && archive ? [["Extract", async () => { await openExtract(); }, "ctx-extract"]] : []),
          ...(allDone ? [] : [["Check Online Status", async () => toast(t("{n} of {total} online.", { n: await call("Recheck", ids), total: ids.length }), "ok"), "ctx-recheck"]]),
          ["Properties...", async () => {
            const l = [...store.links.values()].find((x) => x.id === ids[0]);
            if (!l) return;
            const info = `URL: ${l.url}\nHoster: ${l.host}\nPlugin: ${l.plugin}\nSize: ${l.size}\nFile: ${l.dest}\nPriority: ${l.priority || 0}\n\nComment (edit and press OK):`;
            const c = await promptDialog("Properties", info, l.comment || "", { rows: 3 });
            if (c !== null) await call("SetComment", ids, c);
          }, "ctx-properties"],
          ...(allDone && par2 ? [["Verify PAR2", async () => {
            const text = await call("VerifyPar2", ids[0]);
            await promptDialog("PAR2 check", "Result", text, { rows: 8, readonly: true, okText: "Close" });
          }, "ctx-par2"]] : []),
          ["Open Folder", () => call("OpenFolder", ids[0]), "ctx-open-folder"],
          ...(allDone ? [["Open File", () => call("OpenFile", ids[0]), "ctx-open-file"]] : []),
          ...(allDone ? [] : [
            [t("Priority"), null, "ctx-priority", [prio(t("Highest"), 3), prio(t("Higher"), 2), prio(t("High"), 1), prio(t("Default"), 0), prio(t("Low"), -1)]],
            ["Enable", () => call("SetEnabled", ids, true), "ctx-enable"],
            ["Disable", () => call("SetEnabled", ids, false), "ctx-disable"],
          ]),
          ["Rename", async () => {
            const cur = [...store.links.values()].find((l) => l.id === ids[0]);
            const name = await promptDialog("Rename", "New file name", cur ? cur.name : "");
            if (name !== null) await call("Rename", ids[0], name);
          }, "ctx-rename"],
          ...(archive && !allDone ? [["Set Download Password", async () => {
            const pw = await promptDialog("Download password", "Password used to extract these archives", "");
            if (pw !== null) await call("SetPassword", ids, pw);
          }, "ctx-password"]] : []),
          ["Copy URLs", async () => {
            await promptDialog("URLs", "Select and copy", [...store.links.values()].filter((l) => ids.includes(l.id)).map((l) => l.url).join("\n"), { rows: 8, readonly: true, okText: "Close" });
          }, "ctx-copy-urls"],
          ["Move to Package...", async () => {
            const first = [...store.links.values()].find((l) => l.id === ids[0]);
            const name = await promptDialog("Package", "Package name (a new name renames or merges)", first ? first.package : "");
            if (name !== null) await call("SetPackage", ids, name);
          }, "ctx-package"],
          ...(allDone ? [] : [["Set Download Folder...", async () => {
            const dir = await promptDialog("Download folder", "Folder (relative to the download folder, or absolute)", store.settings.downloadDir);
            if (dir !== null) await call("SetFolder", ids, dir);
          }, "ctx-folder"]]),
          ...mediaItems,
          ...encryptItems,
          ["Remove from list", () => call("Remove", ids), "ctx-remove"],
          ["Delete from list and disk", async () => {
            const n = ids.length;
            if (await confirmDialog("Delete files", `Delete ${n} file${n > 1 ? "s" : ""} from disk? This cannot be undone.`)) await call("RemoveWithFiles", ids);
          }, "ctx-delete-disk"],
        ]
      : [
          ["Add to downloadlist", () => call("Commit", ids, false), "ctx-add"],
          ["Start Downloads", () => call("Commit", ids, true), "ctx-start-grabbed"],
          ["Check Online Status", async () => toast(t("{n} of {total} online.", { n: await call("Recheck", ids), total: ids.length }), "ok"), "ctx-recheck"],
          ["Copy URLs", async () => {
            await promptDialog("URLs", "Select and copy", [...store.links.values()].filter((l) => ids.includes(l.id)).map((l) => l.url).join("\n"), { rows: 8, readonly: true, okText: "Close" });
          }, "ctx-copy-urls"],
          ["Move to Package...", async () => {
            const first = [...store.links.values()].find((l) => l.id === ids[0]);
            const name = await promptDialog("Package", "Package name (a new name renames or merges)", first ? first.package : "");
            if (name !== null) await call("SetPackage", ids, name);
          }, "ctx-package"],
          ["Set Download Folder...", async () => {
            const dir = await promptDialog("Download folder", "Folder (relative to the download folder, or absolute)", store.settings.downloadDir);
            if (dir !== null) await call("SetFolder", ids, dir);
          }, "ctx-folder"],
          ...mediaItems,
          ...encryptItems,
          ["Remove from list", () => call("Remove", ids), "ctx-remove"],
        ];
  const m = $("contextmenu");
  const entry = ([t, , id, kids]) =>
    kids
      ? `<div class="menu-item has-sub" data-testid="${id}" data-parent="1"><span class="mi">${icon("m-" + (CTX_ICONS[id] || "priority"))}</span><span>${t}</span><span class="chev">\u25B8</span><div class="menu submenu" data-testid="${id}-menu">${kids.map(entry).join("")}</div></div>`
      : `<div class="menu-item" data-testid="${id}" data-act="${id}"><span class="mi">${icon("m-" + (CTX_ICONS[id] || "info"))}</span><span>${t}</span></div>`;
  m.innerHTML = items.map(entry).join("");
  m.hidden = false;
  const room = { w: document.documentElement.clientWidth, h: document.documentElement.clientHeight };
  m.style.left = `${Math.max(0, Math.min(x, room.w - m.offsetWidth - 4))}px`;
  m.style.top = `${Math.max(0, Math.min(y, room.h - m.offsetHeight - 4))}px`;
  m.classList.toggle("flip", x + m.offsetWidth * 2 > room.w);
  const flat = items.flatMap((i) => (i[3] ? i[3] : [i]));
  m.onclick = async (e) => {
    const row = e.target.closest(".menu-item");
    if (!row) return;
    if (row.dataset.parent) {
      row.classList.toggle("open");
      return;
    }
    m.hidden = true;
    const it = flat.find((i) => i[2] === row.dataset.act);
    try {
      await it[1]();
      if (tab === "grabber" && !/^ctx-(remove|media|quality|encrypt|recheck)/.test(row.dataset.act)) selectTab("downloads");
      clearSelection();
      changed();
    } catch (e2) {
      err(e2);
    }
  };
}

async function browseInto(input) {
  try {
    const dir = await call("PickFolder", input.value);
    if (dir) {
      input.value = dir;
      input.dispatchEvent(new Event("change", { bubbles: true }));
    }
  } catch (e) {
    err(e);
  }
}

function promptDialog(title, label, value, { rows = 1, readonly = false, okText = "OK", secret = false } = {}) {
  return new Promise((resolve) => {
    const dlg = $("promptDialog");
    $("promptTitle").textContent = title;
    $("promptLabel").textContent = label;
    const input = $("promptInput");
    input.rows = rows;
    input.readOnly = readonly;
    input.value = value || "";
    input.classList.toggle("secret", secret);
    $("promptOk").textContent = okText;
    const done = (v) => {
      dlg.close();
      $("promptOk").onclick = $("promptCancel").onclick = null;
      resolve(v);
    };
    $("promptOk").onclick = () => done(input.value);
    $("promptCancel").onclick = () => done(null);
    dlg.showModal();
    input.focus();
    input.select();
  });
}

function openVault(mode) {
  const encrypt = mode === "encrypt";
  $("vaultTitle").textContent = encrypt ? t("Encrypt a file or folder") : t("Decrypt a file");
  $("vaultPathLabel").textContent = encrypt ? t("File or folder") : t("Encrypted file (.age)");
  $("vaultOk").textContent = encrypt ? t("Encrypt") : t("Decrypt");
  $("vaultAgainRow").hidden = !encrypt;
  $("vaultDeleteRow").hidden = !encrypt;
  $("vaultPickFile").hidden = !store.caps.pickFile;
  $("vaultPickDir").hidden = !store.caps.pickFolder || !encrypt;
  for (const id of ["vaultPath", "vaultPass", "vaultPass2"]) $(id).value = "";
  $("vaultDelete").checked = false;
  $("vaultError").textContent = "";
  showResult($("vaultResult"), "");
  $("vaultDialog").dataset.mode = mode;
  $("vaultDialog").showModal();
  $("vaultPath").focus();
}

async function submitVault() {
  const mode = $("vaultDialog").dataset.mode;
  const pw = $("vaultPass").value;
  $("vaultError").textContent = "";
  showResult($("vaultResult"), "");
  if ([...pw].length < 8) {
    $("vaultError").textContent = t("The password needs at least 8 characters.");
    return;
  }
  if (mode === "encrypt" && pw !== $("vaultPass2").value) {
    $("vaultError").textContent = t("The two passwords are different.");
    return;
  }
  $("vaultOk").disabled = true;
  try {
    if (mode === "encrypt") {
      const out = await call("EncryptPath", $("vaultPath").value.trim(), pw, $("vaultDelete").checked);
      showResult($("vaultResult"), t("Done. Written: {path}", { path: out }), "ok");
      toast(t("File encrypted."), "ok");
    } else {
      const made = (await call("DecryptPath", $("vaultPath").value.trim(), pw)) || [];
      showResult($("vaultResult"), t("Done. Written: {path}", { path: made.join(", ") }), "ok");
      toast(t("File decrypted."), "ok");
    }
    $("vaultPass").value = "";
    $("vaultPass2").value = "";
  } catch (e) {
    $("vaultError").textContent = e.message || String(e);
  } finally {
    $("vaultOk").disabled = false;
  }
}

async function askNewPassword() {
  for (;;) {
    const first = await promptDialog(t("Password"), t("Choose a password (at least 8 characters). It is not stored on disk and cannot be recovered."), "", { secret: true });
    if (first === null) return null;
    if ([...first].length < 8) {
      alert(t("The password needs at least 8 characters."));
      continue;
    }
    const again = await promptDialog(t("Password"), t("Type the password again"), "", { secret: true });
    if (again === null) return null;
    if (again !== first) {
      alert(t("The two passwords are different."));
      continue;
    }
    return first;
  }
}

function confirmDialog(title, text) {
  return new Promise((resolve) => {
    const dlg = $("confirmDialog");
    $("confirmTitle").textContent = title;
    $("confirmText").textContent = text;
    const done = (v) => {
      dlg.close();
      $("confirmOk").onclick = $("confirmCancel").onclick = null;
      resolve(v);
    };
    $("confirmOk").onclick = () => done(true);
    $("confirmCancel").onclick = () => done(false);
    dlg.showModal();
    $("confirmCancel").focus();
  });
}

async function openAdd() {
  $("addBrowse").hidden = !store.caps.pickFolder;
  $("addDir").value = store.settings.downloadDir;
  $("addError").textContent = "";
  $("addDialog").showModal();
  $("addText").focus();
  fillFromClipboard();
}

// Like the original: when the clipboard holds links, they are already in the window.
async function fillFromClipboard() {
  try {
    let found = "";
    if (store.caps.hooks) found = (await call("ClipboardLinks")) || "";
    else {
      const text = (await navigator.clipboard?.readText?.()) || "";
      found = (text.match(/(?:https?|ftp):\/\/[^\s"'<>]+|magnet:\?[^\s"'<>]+/gi) || []).join("\n");
    }
    if (found && !$("addText").value.trim() && $("addDialog").open) {
      $("addText").value = found;
      $("addText").select();
    }
  } catch {}
}

async function submitAdd() {
  const text = $("addText").value;
  $("addContinue").disabled = true;
  try {
    const links = (await call("Grab", text, { dir: $("addDir").value.trim(), package: $("addPackage").value.trim(), comment: $("addComment").value.trim() })) || [];
    if (!links.length) {
      $("addError").textContent = "No new links found (the text has none, or they are already in the list).";
      return;
    }
    $("addText").value = "";
    $("addPackage").value = "";
    $("addComment").value = "";
    $("addDialog").close();
    selectTab("grabber");
    await offerQuality(links);
  } catch (e) {
    $("addError").textContent = e.message || String(e);
  } finally {
    $("addContinue").disabled = false;
  }
}

// Media pages come with several streams: first ask what to keep (video and audio, audio only, video only), then the size.
async function askDialog(dlg, ok, cancel) {
  return new Promise((resolve) => {
    const done = (v) => {
      dlg.close();
      ok.onclick = cancel.onclick = null;
      resolve(v);
    };
    ok.onclick = () => done(true);
    cancel.onclick = () => done(false);
    dlg.showModal();
  });
}

async function offerQuality(links) {
  if (store.settings.skipQualityPrompt) return;
  const media = links.filter((l) => ["muxed", "video", "audio"].includes(l.kind));
  const heights = [...new Set(media.filter((l) => l.kind !== "audio" && l.height > 0).map((l) => l.height))].sort((a, b) => b - a);
  const kinds = new Set(media.map((l) => l.kind));
  const asksKeep = kinds.has("audio") && (kinds.has("video") || kinds.has("muxed"));
  if (heights.length < 2 && !asksKeep) return;
  const ids = media.map((l) => l.id);
  try {
    let keep = "";
    if (asksKeep) {
      $("keepBoth").checked = true;
      $("keepVideo").closest("label").hidden = !(kinds.has("video") || kinds.has("muxed"));
      $("keepInfo").textContent = t("This page offers {n} streams.", { n: media.length });
      $("keepSkip").checked = false;
      const answer = await askDialog($("keepDialog"), $("keepOk"), $("keepCancel"));
      if ($("keepSkip").checked) await saveSettings({ skipQualityPrompt: true });
      if (!answer) return;
      keep = document.querySelector('input[name="keep"]:checked').value;
      if (keep === "audio") {
        await call("SetMediaMode", ids, "audio");
        return;
      }
      const both = kinds.has("video") && kinds.has("audio") && store.caps.ffmpeg ? "merge" : kinds.has("muxed") ? "muxed" : "";
      const mode = keep === "video" ? "video" : both;
      if (mode) await call("SetMediaMode", ids, mode);
    }
    if (heights.length < 2) return;
    const sel = $("qualitySelect");
    sel.innerHTML = [`<option value="best">${t("Best available")} (${heights[0] || "?"}p)</option>`, ...heights.map((h) => `<option value="${h}">${h}p</option>`), `<option value="worst">${t("Lowest")} (${heights[heights.length - 1] || "?"}p)</option>`].join("");
    const fmt = [["keep", t("As offered")]];
    if (kinds.has("muxed")) fmt.push(["muxed", t("Video with sound, one file")]);
    if (kinds.has("audio")) fmt.push(["audio", t("Audio only")]);
    if (kinds.has("video") || kinds.has("muxed")) fmt.push(["video", t("Video only")]);
    if (kinds.has("video") && kinds.has("audio")) fmt.push(["merge", store.caps.ffmpeg ? t("Best video and audio, merged") : t("Best video and audio, merged (needs ffmpeg)")]);
    $("qualityFormat").innerHTML = fmt.map(([v, l]) => `<option value="${v}">${esc(l)}</option>`).join("");
    $("qualityFormatRow").hidden = asksKeep;
    $("qualityInfo").textContent = t("{n} sizes found. You can change this later from the right click menu.", { n: heights.length || 1 });
    $("qualitySkip").checked = false;
    const answer = await askDialog($("qualityDialog"), $("qualityOk"), $("qualityCancel"));
    if ($("qualitySkip").checked) await saveSettings({ skipQualityPrompt: true });
    if (!answer) return;
    if (!asksKeep && $("qualityFormat").value !== "keep") await call("SetMediaMode", ids, $("qualityFormat").value);
    await call("SetMediaQuality", ids, sel.value);
  } catch (e) {
    err(e);
  }
}

async function openLog() {
  const lines = (await call("Log")) || [];
  $("logText").textContent = lines.length ? lines.join("\n") : "The log is empty.";
  $("logDialog").showModal();
}

async function openUpdate() {
  $("updateClose").textContent = "Close";
  $("updateClose").hidden = false;
  showResult($("updateStatus"), "");
  $("updateRestart").hidden = true;
  $("updateApply").hidden = true;
  $("updateNotes").replaceChildren();
  $("updateStatus").textContent = "Checking for updates...";
  $("updateDialog").showModal();
  try {
    const info = await call("CheckUpdate");
    if (info.available) {
      $("updateStatus").textContent = t("Version {latest} is available (you have {current}).", info);
      renderMarkdown($("updateNotes"), info.notes);
      $("updateApply").hidden = false;
    } else {
      showResult($("updateStatus"), t("You are up to date ({current}).", info), "ok");
    }
  } catch (e) {
    $("updateStatus").textContent = e.message || String(e);
  }
}

let updateOffered = "";

async function watchUpdates() {
  try {
    const info = await call("PendingUpdate");
    if (info?.available && info.latest !== updateOffered && !$("updateDialog").open) {
      updateOffered = info.latest;
      $("updateStatus").textContent = t("Version {latest} is available (you have {current}).", info);
      renderMarkdown($("updateNotes"), info.notes);
      $("updateApply").hidden = false;
      $("updateClose").textContent = "Later";
      $("updateClose").hidden = false;
      $("updateRestart").hidden = true;
      $("updateApply").disabled = false;
      $("updateDialog").showModal();
    }
  } catch {}
  setTimeout(watchUpdates, updateOffered ? 300000 : 15000);
}

async function applyUpdate() {
  $("updateApply").disabled = true;
  $("updateStatus").textContent = t("Downloading and verifying the update...");
  try {
    await call("ApplyUpdate");
    $("updateApply").hidden = true;
    $("updateClose").hidden = true;
    showResult($("updateStatus"), t("The update is installed."), "ok");
    toast(t("Update installed. Restart the app to use the new version."), "ok");
    if (store.caps.hooks) {
      $("updateRestart").hidden = false;
      $("updateRestart").focus();
    } else {
      showResult($("updateStatus"), t("The update is installed. Restart the program to use the new version."), "ok");
      $("updateClose").hidden = false;
      $("updateClose").textContent = t("Close");
    }
  } catch (e) {
    $("updateStatus").textContent = t("The update failed.");
    toast(t("Update failed: {error}", { error: e.message || String(e) }), "err");
    $("updateApply").disabled = false;
  }
}

async function restartApp() {
  $("updateRestart").disabled = true;
  try {
    await call("Restart");
  } catch (e) {
    $("updateRestart").disabled = false;
    toast(t("Could not restart: {error}", { error: e.message || String(e) }), "err");
  }
}

async function openExtract() {
  $("extractPassword").value = "";
  $("extractResult").textContent = getSelected().length ? "" : "Select finished archives in the download list first.";
  $("extractRun").disabled = !getSelected().length;
  $("extractDialog").showModal();
}

async function runExtract() {
  $("extractRun").disabled = true;
  $("extractResult").textContent = "Extracting...";
  try {
    const res = (await call("Extract", getSelected(), $("extractPassword").value)) || [];
    showResult($("extractResult"), res.map((r) => `${r.name || "#" + r.id}: ${r.error ? "failed, " + r.error : r.files + " files extracted"}`).join("\n"), res.length && res.every((r) => !r.error) ? "ok" : res.some((r) => !r.error) ? "" : "err");
    if (res.length && res.every((r) => !r.error)) toast(t("Extraction finished."), "ok");
  } catch (e) {
    $("extractResult").textContent = e.message || String(e);
  } finally {
    $("extractRun").disabled = false;
  }
}

const openLink = (url) => call("OpenURL", url).catch(err);

async function openCredits() {
  const p = await call("Promo");
  $("creditsAuthor").textContent = `${p.author.name}: ${p.author.bio}`;
  const g = $("creditsGithub");
  g.textContent = p.author.github;
  g.dataset.url = p.author.github;
  $("creditsProjects").innerHTML = (p.projects || []).length
    ? p.projects.map((x) => `<li><a href="#" data-url="${esc(x.url)}">${esc(x.name)}</a>: ${esc(x.description)}</li>`).join("")
    : "<li>More coming soon.</li>";
  $("creditsDialog").showModal();
}

async function startPromo() {
  const p = await call("Promo");
  const banner = $("sponsorBanner");
  if (p.sponsor?.enabled) {
    banner.innerHTML = `<a href="#" data-url="${esc(p.sponsor.url)}">${esc(p.sponsor.text)}</a> <button data-testid="sponsor-close">x</button>`;
    banner.hidden = false;
  }
  const project = await call("PromoTick");
  if (!project) return;
  $("promoName").textContent = project.name;
  $("promoText").textContent = project.description;
  $("promoOpen").dataset.url = project.url;
  $("promoDialog").showModal();
}

document.addEventListener("click", (e) => {
  const a = e.target.closest("[data-url]");
  if (a) {
    e.preventDefault();
    openLink(a.dataset.url);
  }
  if (e.target.matches("[data-testid=sponsor-close]")) $("sponsorBanner").hidden = true;
});
$("creditsClose").onclick = () => $("creditsDialog").close();
$("promoClose").onclick = async () => {
  if ($("promoOff").checked) await saveSettings({ promoOff: true });
  $("promoDialog").close();
};

async function openAbout() {
  const a = await call("About");
  $("aboutVersion").textContent = a.version;
  $("aboutUnofficial").textContent = a.unofficial;
  $("aboutCredits").textContent = a.credits;
  $("aboutDisclaimer").textContent = a.disclaimer;
  $("aboutDialog").showModal();
}

async function startAllGrabbed() {
  const ids = [...store.links.values()].filter((l) => l.state === "grabbed" && l.online).map((l) => l.id);
  await call("Commit", ids, true);
  selectTab("downloads");
}

initMenubar();
renderToolbar();
initTabs();
initGraphEvents($("panel-graph"));
async function moveToPackage(name) {
  const ids = getSelected();
  if (!ids.length) return;
  try {
    await call("SetPackage", ids, name);
  } catch (e) {
    err(e);
  }
}

async function groupSelected() {
  const ids = getSelected();
  if (!ids.length) return;
  const first = [...store.links.values()].find((l) => l.id === ids[0]);
  const name = await promptDialog("New package", "Package name for the selected links", ids.length > 1 ? "" : first ? first.package : "");
  if (name !== null && name.trim()) await moveToPackage(name);
}

initTables({ openAdd, startAllGrabbed, groupSelected, moveToPackage, contextMenu: showContext });
initSettings();
subscribe(() => {
  $("addBrowse").hidden = !store.caps.pickFolder;
});
initCaptcha();
initStatusbar();
$("addBrowse").addEventListener("click", () => browseInto($("addDir")));
$("addContinue").addEventListener("click", submitAdd);
$("addCancel").addEventListener("click", () => $("addDialog").close());
$("vaultOk").addEventListener("click", submitVault);
$("vaultCancel").addEventListener("click", () => $("vaultDialog").close());
$("vaultPickFile").addEventListener("click", async () => {
  try {
    const f = await call("PickFile", "");
    if (f) $("vaultPath").value = f;
  } catch (e) {
    $("vaultError").textContent = e.message || String(e);
  }
});
$("vaultPickDir").addEventListener("click", () => browseInto($("vaultPath")));
$("logClose").addEventListener("click", () => $("logDialog").close());
$("logCopy").addEventListener("click", () => navigator.clipboard?.writeText($("logText").textContent).catch(() => {}));
$("updateApply").addEventListener("click", applyUpdate);
$("updateRestart").addEventListener("click", restartApp);
$("updateClose").addEventListener("click", () => $("updateDialog").close());
$("extractRun").addEventListener("click", runExtract);
$("extractClose").addEventListener("click", () => $("extractDialog").close());
$("aboutClose").addEventListener("click", () => $("aboutDialog").close());
document.addEventListener("beforeinput", (e) => {
  if (e.inputType === "insertLineBreak" && e.target.matches?.("textarea") && e.target.rows <= 1) e.preventDefault();
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
    const dlg = document.querySelector("dialog[open]");
    const t0 = e.target;
    const field = t0.matches?.("input[type=text], input[type=password], input[type=number], input[type=search]");
    const line = t0.matches?.("textarea") && (t0.rows <= 1 || e.ctrlKey || e.metaKey) && !t0.readOnly;
    const main = dlg?.querySelector("button[data-default]");
    if (dlg && main && !main.disabled && (field || line)) {
      e.preventDefault();
      main.click();
      return;
    }
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "g" && currentTab() === "grabber" && !document.querySelector("dialog[open]")) {
    e.preventDefault();
    groupSelected();
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "l") {
    e.preventDefault();
    openAdd();
  }
  if (e.key === "Escape") closeMenus();
  const typing = e.target.closest?.("input, textarea, select");
  if (!typing && !document.querySelector("dialog[open]")) {
    if (e.key === "Delete") {
      const ids = getSelected();
      if (ids.length) call("Remove", ids).then(() => clearSelection()).catch(err);
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a") {
      e.preventDefault();
      selectAllVisible();
    }
    if (["ArrowUp", "ArrowDown", "Home", "End"].includes(e.key) && ["downloads", "grabber"].includes(currentTab())) {
      e.preventDefault();
      moveSelection(e.key, e.shiftKey);
    }
  }
});
selectTab("downloads");
const limitView = new URLSearchParams(location.search).get("view") === "limit";
if (limitView) import("./limit.js").then((m) => m.startLimitView());
else start().then(async () => {
  applyTheme(store.settings.theme);
  await initI18n(store.settings.language);
  renderAll();
  renderSettingsNow();
  initTitlebar();
  setInterval(async () => {
    try {
      recordNet(await call("NetStats"));
    } catch {}
    sample();
    if (currentTab() === "graph") renderGraph($("panel-graph"), false);
  }, 1000);
  setTimeout(watchUpdates, 1500);
  startPromo().catch(() => {});
});
window.__godl = { store, currentTab, toast };
