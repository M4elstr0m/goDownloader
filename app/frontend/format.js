const UNITS = { B: ["B", "KB", "MB", "GB", "TB"], o: ["o", "Ko", "Mo", "Go", "To"] };
let units = UNITS.B;

export function setByteUnit(mode) {
  units = UNITS[mode] || UNITS.B;
}

export function bytes(n) {
  if (n == null || n < 0) return "~";
  const u = units;
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i === 0 ? String(Math.round(n)) : n.toFixed(2)) + " " + u[i];
}

export function speed(n) {
  return bytes(n || 0) + "/s";
}

export function eta(remaining, bps) {
  if (!bps || remaining <= 0) return "~";
  const s = Math.round(remaining / bps);
  if (s < 60) return `${s} secs`;
  if (s < 3600) return `${Math.floor(s / 60)} mins, ${s % 60} secs`;
  return `${Math.floor(s / 3600)} hrs, ${Math.floor((s % 3600) / 60)} mins`;
}

export function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
}

export function statusText(l) {
  if (l.disabled) return "Disabled";
  if (l.encrypted === "encrypted") return "Finished (encrypted)";
  if (l.encrypted === "encrypting") return "Encrypting...";
  if (l.encrypted && l.encrypted !== "encrypted") return `Finished (${l.encrypted})`;
  if (l.encrypt && l.state !== "finished") return `${statusBase(l)} (will encrypt)`;
  return statusBase(l);
}

function statusBase(l) {
  switch (l.state) {
    case "downloading": return "Running";
    case "queued": return l.error ? `Waiting: ${l.error}` : "Waiting";
    case "paused": return "Stopped";
    case "finished": return l.error ? `Finished (${l.error})` : l.extracted ? `Finished (extracted: ${l.extracted})` : "Finished";
    case "failed": return l.error ? `Failed: ${l.error}` : "Failed";
    default: return l.state;
  }
}

const types = {
  Archives: ["zip", "rar", "7z", "tar", "gz", "bz2", "xz"],
  Audio: ["mp3", "flac", "ogg", "wav", "m4a", "aac"],
  Video: ["mp4", "mkv", "avi", "mov", "webm", "wmv"],
  Images: ["jpg", "jpeg", "png", "gif", "webp", "bmp", "svg"],
};

export function fileType(name) {
  const ext = (name.split(".").pop() || "").toLowerCase();
  for (const [k, list] of Object.entries(types)) if (list.includes(ext)) return k;
  return "Other";
}

const iconByExt = {
  "x-video": ["mp4", "mkv", "avi", "mov", "webm", "wmv", "m4v", "flv", "mpg", "mpeg", "ts", "3gp"],
  "k-audio": ["mp3", "flac", "ogg", "oga", "opus", "wav", "m4a", "aac", "wma", "mid"],
  "k-image": ["jpg", "jpeg", "png", "gif", "webp", "bmp", "svg", "tiff", "tif", "ico", "heic", "avif"],
  "x-archive": ["zip", "rar", "7z", "tar", "gz", "tgz", "bz2", "xz", "zst", "cab", "z01", "r00", "001"],
  "x-doc": ["pdf", "txt", "md", "doc", "docx", "odt", "rtf", "epub", "mobi", "xls", "xlsx", "ppt", "pptx", "csv", "nfo"],
  "x-code": ["js", "ts", "py", "go", "rs", "c", "h", "cpp", "java", "json", "xml", "html", "css", "sh", "yml", "yaml", "toml"],
  "x-disc": ["iso", "img", "bin", "cue", "dmg", "nrg", "mdf"],
  "x-app": ["exe", "msi", "deb", "rpm", "appimage", "apk", "pkg", "bat", "run"],
  "x-font": ["ttf", "otf", "woff", "woff2"],
  "k-subtitle": ["srt", "vtt", "ass", "ssa", "sub"],
};

// The icon of a link follows its extension (streams of a media page keep the icon of their kind).
export function iconForName(name, kind) {
  if (kind) return `k-${kind}`;
  const ext = (String(name).split(".").pop() || "").toLowerCase();
  for (const [icon, list] of Object.entries(iconByExt)) if (list.includes(ext)) return icon;
  return "file";
}
