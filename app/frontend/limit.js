import { call, windowAction } from "./bridge.js";
import { setByteUnit } from "./format.js";
import { initI18n } from "./i18n.js";
import { applyTheme } from "./settings.js";
import { esc } from "./format.js";

const STEP = [1024, 1024 ** 2, 1024 ** 3];

function split(bytes) {
  for (let i = STEP.length - 1; i >= 0; i--) {
    if (bytes >= STEP[i] && bytes % STEP[i] === 0 && bytes / STEP[i] <= 999) return [bytes / STEP[i], i];
  }
  return [Math.min(999, Math.round(bytes / STEP[0])), 0];
}

export async function startLimitView() {
  const s = await call("Settings");
  setByteUnit(s.byteUnit);
  await initI18n(s.language);
  await applyTheme(s.theme);
  const names = s.byteUnit === "o" ? ["Ko", "Mo", "Go"] : ["KB", "MB", "GB"];
  const [value, unit] = s.speedLimitOn ? split(s.speedLimit) : ["", 0];
  document.body.classList.add("limit-view");
  const root = document.getElementById("limitView");
  root.hidden = false;
  root.innerHTML = `<div class="lv-head"><span>Speed limit</span><button data-win="Close" aria-label="Close" data-testid="limit-close"></button></div>
    <form class="lv-body" data-testid="limit-form">
      <label for="limitValue">Maximum download speed per second</label>
      <div class="lv-row">
        <input id="limitValue" data-testid="limit-value" type="text" inputmode="numeric" maxlength="3" pattern="[0-9]{1,3}" autocomplete="off" placeholder="0" value="${value}">
        <select id="limitUnit" data-testid="limit-unit" aria-label="Unit">${names.map((n, i) => `<option value="${i}" ${i === unit ? "selected" : ""}>${esc(n)}</option>`).join("")}</select>
      </div>
      <p class="hint">Leave empty or 0 for no limit.</p>
      <div class="dialog-actions"><span id="limitError" class="error" data-testid="limit-error"></span><button type="button" id="limitOff" data-testid="limit-off">No limit</button><button type="submit" data-testid="limit-apply">Apply</button></div>
    </form>`;
  const input = document.getElementById("limitValue");
  input.addEventListener("input", () => { input.value = input.value.replace(/\D/g, "").slice(0, 3); });
  input.focus();
  const apply = async (n, u) => {
    try {
      await call("UpdateSettings", { speedLimitOn: n > 0, speedLimit: n > 0 ? n * STEP[u] : 0 });
      await windowAction("Close");
    } catch (e) {
      document.getElementById("limitError").textContent = e?.message || String(e);
    }
  };
  root.querySelector("form").addEventListener("submit", (e) => {
    e.preventDefault();
    apply(Number(input.value || 0), Number(document.getElementById("limitUnit").value));
  });
  document.getElementById("limitOff").addEventListener("click", () => apply(0, 0));
  root.querySelector("[data-win=Close]").addEventListener("click", () => windowAction("Close"));
}
