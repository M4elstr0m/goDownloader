// A coloured message at the bottom of the window; inside the open dialog when there is one, so it is never hidden behind it.
export function toast(message, kind = "ok") {
  const host = document.querySelector("dialog[open]") || document.body;
  const el = document.createElement("div");
  el.className = `toast ${kind}`;
  el.setAttribute("role", "status");
  el.dataset.testid = `toast-${kind}`;
  el.textContent = message;
  host.append(el);
  setTimeout(() => el.remove(), kind === "ok" ? 7000 : 10000);
}

// Shows a result line in an element: big and green when it worked, red when it did not, plain while working.
export function showResult(el, message, kind = "") {
  el.textContent = message;
  el.classList.toggle("ok-text", kind === "ok");
  el.classList.toggle("error", kind === "err");
}
