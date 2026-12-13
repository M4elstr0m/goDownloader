const s = (body, vb = "0 0 24 24") => `<svg viewBox="${vb}" width="22" height="22" aria-hidden="true">${body}</svg>`;
const c = "var(--color-icon)";
const a = "var(--color-icon-accent)";

export const icons = {
  play: s(`<path d="M7 4l13 8-13 8z" fill="${a}" stroke="${c}" stroke-width="1.2" stroke-linejoin="round"/>`),
  pause: s(`<rect x="6" y="5" width="4" height="14" fill="${a}" stroke="${c}"/><rect x="14" y="5" width="4" height="14" fill="${a}" stroke="${c}"/>`),
  stop: s(`<rect x="6" y="6" width="12" height="12" fill="${a}" stroke="${c}" stroke-width="1.2"/>`),
  top: s(`<path d="M5 4h14M12 20V8M6 13l6-6 6 6" fill="none" stroke="${c}" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>`),
  up: s(`<path d="M12 20V6M6 12l6-6 6 6" fill="none" stroke="${c}" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>`),
  down: s(`<path d="M12 4v14M6 12l6 6 6-6" fill="none" stroke="${c}" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>`),
  bottom: s(`<path d="M5 20h14M12 4v12M6 11l6 6 6-6" fill="none" stroke="${c}" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"/>`),
  clipboard: s(`<rect x="5" y="5" width="14" height="16" rx="2" fill="var(--color-icon-folder)" stroke="var(--color-icon-folder-stroke)"/><rect x="9" y="3" width="6" height="4" rx="1" fill="var(--color-icon-folder-stroke)"/>`),
  reconnect: s(`<path d="M5 12a7 7 0 0 1 12-5M19 12a7 7 0 0 1-12 5M17 3v5h-5M7 21v-5h5" fill="none" stroke="${c}" stroke-width="2" stroke-linecap="round"/>`),
  premium: s(`<rect x="5" y="10" width="14" height="10" rx="2" fill="var(--color-icon-folder)" stroke="var(--color-icon-folder-stroke)"/><path d="M8 10V7a4 4 0 0 1 8 0v3" fill="none" stroke="var(--color-icon-folder-stroke)" stroke-width="2"/>`),
  clear: s(`<rect x="4" y="5" width="12" height="15" fill="var(--color-icon-paper)" stroke="${c}"/><path d="M14 3l7 7M21 3l-7 7" stroke="${"var(--color-icon-danger)"}" stroke-width="2.4" stroke-linecap="round"/>`),
  update: s(`<circle cx="12" cy="12" r="8" fill="none" stroke="${c}" stroke-width="2"/><path d="M10 8l6 4-6 4z" fill="${"var(--color-icon-ok)"}"/>`),
  help: s(`<circle cx="12" cy="12" r="8" fill="none" stroke="${c}" stroke-width="2"/><path d="M9.5 9.5a2.5 2.5 0 1 1 3.5 2.3c-.7.4-1 .9-1 1.7M12 17v.5" fill="none" stroke="${c}" stroke-width="2" stroke-linecap="round"/>`),
  add: s(`<path d="M12 5v14M5 12h14" stroke="${a}" stroke-width="3.2" stroke-linecap="round"/>`),
  download: s(`<path d="M12 4v10M7 10l5 5 5-5" fill="none" stroke="${"var(--color-icon-ok)"}" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/><path d="M5 20h14" stroke="${c}" stroke-width="2.4" stroke-linecap="round"/>`),
  grabber: s(`<circle cx="10" cy="10" r="6" fill="var(--color-icon-paper)" stroke="${c}" stroke-width="2"/><path d="M15 15l6 6" stroke="${c}" stroke-width="3" stroke-linecap="round"/>`),
  settings: s(`<path d="M4 20l9-9M15 4a5 5 0 0 0-4 7l-2 2 3 3 2-2a5 5 0 0 0 7-4l-3 2-2-2 2-3z" fill="none" stroke="${c}" stroke-width="2" stroke-linejoin="round"/>`),
  folder: s(`<path d="M3 7h7l2 2h9v10H3z" fill="var(--color-icon-folder)" stroke="var(--color-icon-folder-stroke)"/>`),
  package: s(`<path d="M4 8l8-4 8 4v9l-8 4-8-4z" fill="var(--color-icon-folder)" stroke="var(--color-icon-folder-stroke)"/><path d="M4 8l8 4 8-4M12 12v9" fill="none" stroke="var(--color-icon-folder-stroke)"/>`),
  file: s(`<path d="M6 3h9l4 4v14H6z" fill="var(--color-icon-paper)" stroke="${c}"/><path d="M9 11h7M9 14h7M9 17h5" stroke="${c}"/>`),
  home: s(`<path d="M4 12l8-7 8 7v8H4z" fill="var(--color-icon-danger)" stroke="var(--color-icon-danger)"/><rect x="10" y="14" width="4" height="6" fill="var(--color-icon-paper)"/>`),
};

export function icon(name) {
  return icons[name] || "";
}
