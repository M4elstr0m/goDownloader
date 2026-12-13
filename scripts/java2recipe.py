#!/usr/bin/env python3
"""Translates the simple "fetch one page, regex the file or link" upstream plugins into recipes.

Only classes whose whole flow is one page request plus regex extraction are translated; anything with
forms, captchas, accounts, json, extra requests or regex features RE2 lacks is skipped. Each recipe gets a
fixture built from a sample string that matches its own regex (checked with Python's re, an independent engine).
"""
import json, os, re, sys, sre_parse

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
up = os.path.join(root, "upstream/trunk/src/jd/plugins")
RPATH = os.path.join(root, "plugins/recipe/recipes.json")
STR = r'"((?:[^"\\]|\\.)*)"'

def unjava(s):
    out, i = [], 0
    while i < len(s):
        if s[i] == "\\" and i + 1 < len(s):
            n = s[i + 1]
            out.append({"\\": "\\", '"': '"', "'": "'", "t": "\t", "n": "\n", "r": "\r"}.get(n, "\\" + n) if n in '\\"\'tnr' else "\\" + n)
            i += 2
        else:
            out.append(s[i]); i += 1
    return "".join(out)

def re2_ok(p):
    if re.search(r"\(\?[=!<]|\\[1-9]|\\Z|\\G|[*+?}]\+|\(\?>|\\h|\\R", p):
        return False
    return True

def clean(p):
    p = re.sub(r"^\(\?[is]+\)", "", p)
    return p

def sample(pattern):
    pat = sre_parse.parse(pattern, re.I | re.S)
    groups = {}
    def gen(items, depth=0):
        out = ""
        for op, av in items:
            name = str(op)
            if name == "LITERAL": out += chr(av)
            elif name == "ANY": out += "a"
            elif name == "IN":
                neg = any(str(o) == "NEGATE" for o, _ in av)
                if neg:
                    ban = set()
                    for o, a in av:
                        if str(o) == "LITERAL": ban.add(chr(a))
                        elif str(o) == "RANGE": ban |= {chr(c) for c in range(a[0], a[1] + 1)}
                        elif str(o) == "CATEGORY":
                            c = str(a)
                            if "SPACE" in c and "NOT" not in c: ban |= set(" \t\n\r")
                            if "DIGIT" in c and "NOT" not in c: ban |= set("0123456789")
                    out += next(ch for ch in "abcxyz1" if ch not in ban)
                else:
                    o, a = av[0]
                    if str(o) == "LITERAL": out += chr(a)
                    elif str(o) == "RANGE": out += chr(a[0])
                    elif str(o) == "CATEGORY":
                        c = str(a)
                        out += "1" if "DIGIT" in c and "NOT" not in c else (" " if "SPACE" in c and "NOT" not in c else "a")
                    else: raise ValueError("class")
            elif name == "CATEGORY":
                c = str(av)
                out += "1" if "DIGIT" in c and "NOT" not in c else (" " if "SPACE" in c and "NOT" not in c else "a")
            elif name == "BRANCH": out += gen(av[1][0], depth + 1)
            elif name in ("MAX_REPEAT", "MIN_REPEAT"):
                lo, hi, sub = av
                n = max(lo, 1) if depth > 0 or lo > 0 else 0
                out += gen(sub, depth + 1) * min(n, 3) if n else ""
            elif name == "SUBPATTERN":
                txt = gen(av[3], depth + 1)
                groups[av[0]] = txt
                out += txt
            elif name == "AT" or name == "ASSERT_NOT": pass
            elif name == "GROUPREF": raise ValueError("backref")
            elif name == "ASSERT": pass
            else: raise ValueError(name)
        return out
    return gen(pat), groups

def first_group(pattern, text):
    m = re.search(pattern, text, re.I | re.S)
    if not m: return None
    for g in m.groups():
        if g: return g
    return m.group(0)

def host_alt(domains):
    return "(?:" + "|".join(re.escape(d) for d in domains) + ")"

def domains_of(src):
    ds = []
    m = re.search(r'@(?:Host|Decrypter)Plugin\((.*?)\)\s*public class', src, re.S)
    if m:
        n = re.search(r'names\s*=\s*\{(.*?)\}', m.group(1), re.S)
        if n: ds += re.findall(r'"([^"]+)"', n.group(1))
    for arr in re.findall(r'ret\.add\(new String\[\]\s*\{(.*?)\}\)', src, re.S):
        ds += re.findall(r'"([^"]+)"', arr)
    return [d.lower().removeprefix("www.") for d in dict.fromkeys(ds) if re.fullmatch(r'[a-z0-9.-]+\.[a-z]{2,}', d, re.I)]

def url_pattern(src, domains):
    m = re.search(r'urls\s*=\s*\{\s*"((?:[^"\\]|\\.)*)"\s*\}', src)
    if m and "buildHostsPatternPart" not in m.group(1):
        return unjava(m.group(1))
    m = re.search(r'ret\.add\(((?:\s*"(?:[^"\\]|\\.)*"\s*\+?|\s*buildHostsPatternPart\(domains\)\s*\+?)+)\)', src)
    if not m: return None
    expr = m.group(1)
    out = ""
    for tok in re.findall(r'"((?:[^"\\]|\\.)*)"|(buildHostsPatternPart\(domains\))', expr):
        out += unjava(tok[0]) if tok[0] or not tok[1] else host_alt(domains)
    return out

def regexes(src, var_names, many=False):
    out = []
    for m in re.finditer(r'(\w+)\s*=\s*(?:this\.)?br\.getRegex\(' + STR + r'\)\.(getMatch\(0\)|getColumn\(0\))', src):
        if m.group(1) in var_names and (m.group(3).startswith("getColumn") == many):
            out.append(clean(unjava(m.group(2))))
    return out

BAD_RE = re.compile(r"\bForm\b|getFormbyProperty|getForm\(|submitForm|aptcha|\blogin\(|postPage|postRequest|createPostRequest|createGetRequest|getAjax|ajax|HLSDownloader|JSonStorage|restoreFromString|PluginJSonUtils|getJson|\bbrc\.|\bbr2\.|cloneBrowser|Cipher|Base64|\bMD5\b|eval\(|JavaScriptEngine|UrlQuery|\.loadFromString|Browser\(\)\.|new Browser|openRequestConnection")
def strip(src):
    src = re.sub(r"/\*.*?\*/", "", src, flags=re.S)
    src = re.sub(r"(?m)^\s*//.*$", "", src)
    return "\n".join(l for l in src.split("\n") if not l.startswith("import "))
OLD_BAD = ("Form", "aptcha", "login(", "restoreFromString", "Cipher", "postPage", "postRequest", "HLSDownloader", "Base64", "MD5", "eval(", "JavaScript", "JSonStorage", "Account account", "getAjax", "AjaxPostRequest", "createPostRequest", "createGetRequest", "ajax", "brc.", "br2.", "cloneBrowser", "UrlQuery", "PluginJSonUtils", "getJson")
DL_VARS = {"dllink", "DLLINK", "dlurl", "dllinkVideo", "finallink", "directlink", "dl_url", "DDLink"}
TITLE_VARS = {"filename", "title", "fileName", "name", "FILENAME"}

def translate(kind, cls, existing):
    src = open(os.path.join(up, kind, cls + ".java"), errors="ignore").read()
    if BAD_RE.search(strip(src)) or src.count("\n") > 330:
        return None
    ds = domains_of(src)
    if not ds: return None
    pat = url_pattern(src, ds)
    if not pat or not re2_ok(pat): return None
    pat = clean(pat)
    if kind == "hoster":
        if "getPage(" in src and not re.search(r'getPage\((?:link|downloadLink|parameter|param)\.(?:getPluginPatternMatcher|getDownloadURL)\(\)\)', src):
            return None
        if src.count("getPage(") + src.count("getPage (") > 1 and "br.getPage(" in src:
            n = len(re.findall(r'br\.getPage\(', src))
            if n > 1: return None
        dls = regexes(src, DL_VARS)
        if not dls or not all(re2_ok(d) for d in dls): return None
        titles = [t for t in regexes(src, TITLE_VARS) if re2_ok(t)]
        steps = [{"op": "get", "url": "{url}"}, {"op": "offline", "if": "status=404"}]
        for m in re.finditer(r'if\s*\((?:br|this\.br)\.containsHTML\(' + STR + r'\)\)\s*\{\s*throw new PluginException\(LinkStatus\.ERROR_FILE_NOT_FOUND', src):
            c = clean(unjava(m.group(1)))
            if re2_ok(c): steps.append({"op": "offline", "if": "body~" + c})
        ext = ""
        em = re.search(r'(?:ext|extDefault|default_extension|EXT)\s*=\s*"(\.[a-z0-9]{2,4})"', src)
        if em: ext = em.group(1)
        if titles:
            t = {"op": "re", "re": titles[0], "var": "title", "optional": True, "decode": "html"}
            if len(titles) > 1: t["alt"] = titles[1:]
            steps.append(t)
        d = {"op": "re", "re": dls[0], "var": "dl", "decode": "html"}
        if len(dls) > 1: d["alt"] = dls[1:]
        steps.append(d)
        name = "{title}" + (ext or "{ext}") if titles else ""
        steps.append({"op": "file", "url": "{dl}", "name": name})
        try:
            dl_s, _ = sample(dls[0]); page = ""
            exp_dl = first_group(dls[0], dl_s)
            exp_title = None
            if titles:
                t_s, _ = sample(titles[0]); exp_title = first_group(titles[0], t_s); page += t_s + "\n"
            page += dl_s
            if not exp_dl: return None
            from urllib.parse import urljoin
            url_s, _ = sample(pat)
            if not re.search(pat, url_s, re.I | re.S): return None
            if not url_s.startswith("http"): return None
            exp_url = urljoin(url_s, re.sub(r"&amp;", "&", exp_dl))
            if not exp_url.startswith("http"): return None
            if any(c in exp_url for c in " \t\n"): return None
            fexp = ""
            if titles:
                if not exp_title: return None
                tt = re.sub(r"&amp;", "&", exp_title).strip()
                if re.search(r"[&<>#]", tt): return None
                e = ext
                if not e:
                    from urllib.parse import urlparse
                    pth = urlparse(exp_url).path
                    e = os.path.splitext(pth)[1]
                fexp = tt + e
            else:
                from urllib.parse import urlparse
                fexp = os.path.basename(urlparse(exp_url).path) or "download"
            if re.search(r"[/\\:*?\"<>|]", fexp): return None
            ps = urlparse(url_s)
            r = {"name": cls.lower(), "class": cls, "hosts": ds, "match": pat, "auto": True, "steps": steps,
                 "test": {"url": url_s, "pages": {ps.path or "/": page, "/": page}, "file": exp_url, "name": fexp}}
            return r
        except Exception as e:
            return None
    else:
        if len(re.findall(r'br\.getPage\(', src)) != 1 or "setFollowRedirects(false)" in src: return None
        cols = regexes(src, set(re.findall(r'(\w+)\s*=\s*(?:this\.)?br\.getRegex', src)), many=True)
        if not cols or not all(re2_ok(c) for c in cols): return None
        if not re.search(r'for\s*\(.*?:\s*\w+\)\s*\{[^}]*createDownloadlink\(', src, re.S): return None
        pkg = [t for t in regexes(src, {"fpName", "title", "packageName", "fpname"}) if re2_ok(t)]
        steps = [{"op": "get", "url": "{url}"}, {"op": "offline", "if": "status=404"}]
        if pkg:
            steps += [{"op": "re", "re": pkg[0], "var": "pkg", "optional": True, "decode": "html"}, {"op": "package", "value": "{pkg}"}]
        steps.append({"op": "re", "re": cols[0], "var": "found", "all": True, "decode": "html"})
        steps.append({"op": "link", "var": "found"})
        try:
            from urllib.parse import urljoin, urlparse
            s1, _ = sample(cols[0]); exp = first_group(cols[0], s1)
            url_s, _ = sample(pat)
            if not exp or not re.search(pat, url_s, re.I | re.S) or not url_s.startswith("http"): return None
            exp_url = urljoin(url_s, re.sub(r"&amp;", "&", exp))
            if not exp_url.startswith("http") or any(c in exp_url for c in " \t\n"): return None
            ps = urlparse(url_s)
            return {"name": cls.lower(), "class": cls, "hosts": ds, "match": pat, "auto": True, "steps": steps,
                    "test": {"url": url_s, "pages": {ps.path or "/": s1, "/": s1}, "links": [exp_url]}}
        except Exception:
            return None

def main():
    R = json.load(open(RPATH))
    have = {r.get("class") for r in R} | {r["name"] for r in R}
    cov = open(os.path.join(root, "docs/plugin-coverage.md")).read()
    todo = re.findall(r'\| (hoster|decrypter) \| (\w+) \| [^|]*\| \s*\| \s*\|', cov)
    added = 0; seen_names = {r["name"] for r in R}
    for kind, cls in todo:
        if cls in have: continue
        try:
            r = translate(kind, cls, have)
        except Exception as e:
            r = None
        if not r: continue
        if r["name"] in seen_names: r["name"] += "-" + kind
        seen_names.add(r["name"]); R.append(r); added += 1
    json.dump(R, open(RPATH, "w"), indent=1)
    print("added", added, "total", len(R))

if __name__ == "__main__":
    main()
