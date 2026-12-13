import { Call, Events } from "/wails/runtime.js";

const svc = (m, ...args) => Call.ByName(`godownloader/app.Service.${m}`, ...args);
const $ = (id) => document.getElementById(id);

const links = new Map();
const speeds = new Map();
let selected = null;

function human(n) {
  if (n == null || n < 0) return "?";
  const u = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i === 0 ? n.toFixed(0) : n.toFixed(1)) + " " + u[i];
}

function host(l) {
  try { return new URL(l.url).hostname; } catch { return ""; }
}

function render() {
  const rows = $("rows");
  rows.replaceChildren();
  let total = 0;
  for (const l of links.values()) {
    const tr = document.createElement("tr");
    if (l.id === selected) tr.className = "selected";
    tr.addEventListener("click", () => { selected = l.id; render(); });
    const pct = l.size > 0 ? Math.min(100, (l.done / l.size) * 100) : 0;
    const speed = l.state === "downloading" ? speeds.get(l.id) || 0 : 0;
    total += speed;
    const cells = [
      [l.name, ""],
      [l.error ? `${l.state}: ${l.error}` : l.state, `state-${l.state}`],
      [null, ""],
      [human(l.size), "num"],
      [speed ? human(speed) + "/s" : "", "num"],
      [host(l), "num"],
    ];
    for (const [text, cls] of cells) {
      const td = document.createElement("td");
      td.className = cls;
      if (text === null) {
        const bar = document.createElement("div");
        bar.className = "bar";
        const fill = document.createElement("i");
        fill.style.width = pct + "%";
        bar.append(fill);
        td.append(bar);
      } else {
        td.textContent = text;
        td.title = text;
      }
      tr.append(td);
    }
    rows.append(tr);
  }
  $("count").textContent = `${links.size} link${links.size === 1 ? "" : "s"}`;
  $("speed").textContent = human(total) + "/s";
  const sel = links.get(selected);
  $("pause").disabled = !sel || !["downloading", "queued"].includes(sel.state);
  $("resume").disabled = !sel || !["paused", "failed"].includes(sel.state);
  $("remove").disabled = !sel;
}

const last = new Map();
Events.On("link", (ev) => {
  const { Kind, Link } = ev.data;
  if (Kind === "removed") {
    links.delete(Link.id);
    if (selected === Link.id) selected = null;
  } else {
    if (Kind === "progress") {
      const prev = last.get(Link.id);
      const now = performance.now();
      if (prev && now > prev.t) {
        const inst = ((Link.done - prev.done) * 1000) / (now - prev.t);
        speeds.set(Link.id, (speeds.get(Link.id) || inst) * 0.7 + inst * 0.3);
      }
      last.set(Link.id, { done: Link.done, t: now });
    } else {
      speeds.delete(Link.id);
      last.delete(Link.id);
    }
    links.set(Link.id, Link);
  }
  render();
});

for (const tab of document.querySelectorAll(".tab")) {
  tab.addEventListener("click", () => {
    document.querySelectorAll(".tab").forEach((t) => t.classList.toggle("active", t === tab));
    document.querySelectorAll(".panel").forEach((p) => p.classList.toggle("active", p.id === tab.dataset.tab));
  });
}

$("add").addEventListener("click", () => { $("addErrors").textContent = ""; $("addDialog").showModal(); $("urls").focus(); });
$("addCancel").addEventListener("click", () => $("addDialog").close());
$("addOk").addEventListener("click", async () => {
  const text = $("urls").value;
  $("addOk").disabled = true;
  try {
    const failures = (await svc("Add", text)) || [];
    if (failures.length) {
      $("addErrors").textContent = failures.join("\n");
    } else {
      $("urls").value = "";
      $("addDialog").close();
    }
  } catch (e) {
    $("addErrors").textContent = String(e);
  } finally {
    $("addOk").disabled = false;
  }
});
$("pause").addEventListener("click", () => svc("Pause", selected));
$("resume").addEventListener("click", () => svc("Resume", selected));
$("remove").addEventListener("click", () => svc("Remove", selected));
$("aboutClose").addEventListener("click", () => $("aboutDialog").close());
$("about").addEventListener("click", async () => {
  const a = await svc("About");
  $("version").textContent = a.version;
  $("unofficial").textContent = a.unofficial;
  $("disclaimer").textContent = a.disclaimer;
  $("aboutDialog").showModal();
});

(async () => {
  const a = await svc("About");
  $("dir").textContent = a.dir;
  for (const l of (await svc("Links")) || []) links.set(l.id, l);
  render();
})();
