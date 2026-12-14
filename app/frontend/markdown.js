import { call } from "./bridge.js";

const INLINE = /(`[^`\n]+`|\*\*[^*\n]+\*\*|__[^_\n]+__|\[[^\]\n]+\]\(https:\/\/[^)\s]+\)|https:\/\/[^\s<>)\]]+|\*[^*\n]+\*|\b_[^_\n]+_\b)/;

function link(parent, text, href) {
  const a = document.createElement("a");
  a.textContent = text;
  a.href = href;
  a.rel = "noopener noreferrer";
  a.addEventListener("click", async (ev) => {
    ev.preventDefault();
    try {
      await call("OpenURL", href);
    } catch {
      a.title = "Only links of this project can be opened from here";
    }
  });
  parent.append(a);
}

function inline(parent, text) {
  for (const part of text.split(INLINE)) {
    if (!part) continue;
    let m;
    if (part.startsWith("`") && part.endsWith("`") && part.length > 2) {
      const c = document.createElement("code");
      c.textContent = part.slice(1, -1);
      parent.append(c);
    } else if ((m = /^(\*\*|__)([^]+)\1$/.exec(part))) {
      const b = document.createElement("strong");
      inline(b, m[2]);
      parent.append(b);
    } else if ((m = /^\[([^\]]+)\]\((https:\/\/[^)\s]+)\)$/.exec(part))) {
      link(parent, m[1], m[2]);
    } else if (/^https:\/\/\S+$/.test(part)) {
      link(parent, part, part);
    } else if ((m = /^(\*|_)([^]+)\1$/.exec(part)) && part.length > 2) {
      const i = document.createElement("em");
      inline(i, m[2]);
      parent.append(i);
    } else {
      parent.append(document.createTextNode(part));
    }
  }
}

function add(root, tag, text) {
  const el = document.createElement(tag);
  inline(el, text);
  root.append(el);
  return el;
}

export function renderMarkdown(root, source) {
  root.replaceChildren();
  const lines = String(source || "").replace(/<!--[^]*?-->/g, "").replace(/\r\n?/g, "\n").split("\n");
  let para = [];
  let list = null;
  const flush = () => {
    if (para.length) add(root, "p", para.join(" "));
    para = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    let m;
    if (/^```/.test(line)) {
      flush(); list = null;
      const pre = document.createElement("pre");
      const code = [];
      for (i++; i < lines.length && !/^```/.test(lines[i]); i++) code.push(lines[i]);
      pre.textContent = code.join("\n");
      root.append(pre);
    } else if (/^\s*$/.test(line)) {
      flush(); list = null;
    } else if (/^#{1,6}\s*$/.test(line) || /^(-{3,}|\*{3,})\s*$/.test(line)) {
      flush(); list = null;
      root.append(document.createElement("hr"));
    } else if ((m = /^(#{1,6})\s+(.*)$/.exec(line))) {
      flush(); list = null;
      add(root, "h" + Math.min(6, m[1].length + 2), m[2].replace(/\s+#+\s*$/, ""));
    } else if ((m = /^\s*([-*+]|\d+[.)])\s+(.*)$/.exec(line))) {
      flush();
      const ordered = /\d/.test(m[1]);
      if (!list || list.tagName !== (ordered ? "OL" : "UL")) {
        list = document.createElement(ordered ? "ol" : "ul");
        root.append(list);
      }
      add(list, "li", m[2]);
    } else if ((m = /^>\s?(.*)$/.exec(line))) {
      flush(); list = null;
      let last = root.lastElementChild;
      if (!last || last.tagName !== "BLOCKQUOTE") last = root.appendChild(document.createElement("blockquote"));
      add(last, "p", m[1]);
    } else {
      list = null;
      para.push(line.trim());
    }
  }
  flush();
}
