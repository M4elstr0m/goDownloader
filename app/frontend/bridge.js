let wails = null;
let ready = null;

function init() {
  if (!ready) {
    ready = import("/wails/runtime.js").then((m) => { wails = m; }).catch(() => { wails = null; });
  }
  return ready;
}

export async function call(method, ...args) {
  await init();
  if (wails) {
    return wails.Call.ByName(`godownloader/app.Service.${method}`, ...args);
  }
  const resp = await fetch(`/api/${method}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(args) });
  const body = await resp.json();
  if (!resp.ok) throw new Error(body.error || resp.statusText);
  return body.result;
}

export async function onEvent(handler) {
  await init();
  if (wails) {
    wails.Events.On("link", (ev) => handler(ev.data));
    return;
  }
  const es = new EventSource("/api/events");
  es.onmessage = (m) => handler(JSON.parse(m.data));
  await new Promise((resolve) => {
    es.onopen = resolve;
  });
}

export async function windowAction(name) {
  await init();
  if (wails?.Window?.[name]) await wails.Window[name]();
}
