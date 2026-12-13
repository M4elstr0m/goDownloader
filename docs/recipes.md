# Recipes: single-site plugins as data

`plugins/recipe/recipes.json` holds one entry per upstream class (or a group of classes with the same flow). The engine in `plugins/recipe/recipe.go` runs the steps against a page and returns links (`Expansion.Links`, followed by the matching plugin) or files (`Expansion.Items`, downloaded directly).

## Entry
| Field | Meaning |
|---|---|
| `name` | Unique name. |
| `class`, `kind` | Upstream class and `hoster` or `decrypter`; used by `scripts/plugin-coverage.py`. Kind defaults to hoster when a step is `file`. |
| `hosts` / `hostsFile` | Domains (subdomains match). `hostsFile` names a file under `plugins/recipe/hosts/` with one domain per line (PeerTube has 2,029). |
| `match` | Optional regular expression on the whole URL. Capture groups become `{id1}`, `{id2}`, `{id}`. |
| `steps` | Run in order, see below. |
| `test` | Fixture: `url`, `pages` (path or path?query to body; `REDIRECT <url>` answers 302, `STATUS 404` answers 404), expected `links` or `file` and `name`. One generic test runs every recipe against its fixture. |

Regular expressions are Go RE2, case-insensitive with dot matching newlines (like upstream's `Regex`). No look-ahead or back-references: use `body!~` instead of "page does not contain".

## Steps
`get`, `post` (form fields in `form`, or a JSON text in `body`), with `noFollow`, `header`, `if`. After a request: `{body}`, `{status}`, `{location}`, `{final}`.
`re` (first match into `var`, `all` for a list, `alt` for fallback patterns, `optional`, `decode`: `html`, `js`, `url`), `json` (dotted `path`, `*` for every element, `alt` paths), `httplinks` (every http link on the page, `skip`), `replace` (regular expression substitution on a variable or list), `set`, `loop` (`max`, `size`; runs `steps` with `{page}` and `{offset}` until no new output), `offline` (`if`: `status=404`, `noloc`, `body~re`, `body!~re`, `final~re`, `empty:var`, `has:var`), `package`, `link` (`var` or `value`; `url` template with `{_}` per element), `file` (`url`/`name`, or `var` for a list).
Templates use `{var}`; `{enc:var}` URL-encodes.

## Adding one
1. Read `upstream/trunk/src/jd/plugins/<hoster|decrypter>/<Class>.java`: URL pattern, which pages it fetches, which regular expressions it applies, what it names the file.
2. Add the entry and a fixture built from the real page if you can fetch it, otherwise from the regular expressions.
3. `go test ./plugins/recipe`, `python3 scripts/plugin-coverage.py`.
4. If the site answers plain clients, add a live test in `live/live_test.go` (media.ccc.de, PeerTube, Wallhaven and Streamable are examples).

Sites that need a form with a token, a captcha, a login or JavaScript are not recipes; they are Go plugins (see `plugins/onefichier`).
