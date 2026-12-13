# 0016: Recipes, Click'n'Load, scheduler and debrid services

Status: accepted, 2026-12-13

## Context
After the plugin coverage count (1,796 upstream classes) the maintainer asked for everything to behave like the original and for a list of what is still missing. About 1,300 classes are small single-site plugins that fetch one or two pages and extract a link with a regular expression. The original app also has features around the plugins that were not ported yet: Click'n'Load, the folder watch, the clipboard monitor, the scheduler and the debrid services.

## Decisions
- **Recipes** (`plugins/recipe/recipes.json`): single-site flows are data, not code. A recipe lists steps (`get`, `post`, `re`, `json`, `httplinks`, `offline`, `link`, `file`, `package`) written by reading the upstream Java class. Every recipe carries a fixture (`test`) that is run by one generic test against a fake transport, so each site has at least one offline test. A mechanical Java translator was tried and dropped: its fixtures were generated from the same regular expressions it extracted, which proves nothing.
- Regular expressions use Go's RE2. Upstream patterns with look-ahead or back-references are rewritten (`body!~` condition for "page does not contain") or the class is left out and listed as uncovered.
- **Click'n'Load** listens on 127.0.0.1 only (default port 9666, setting `clickNLoad`). It is **off by default**, unlike the original, because a local listener that any web page can post to should be opted into. Host header must be a loopback name (DNS rebinding). Links go to the LinkGrabber, never straight to the download queue.
- **Folder watch** reads `.crawljob` files (JSON or key=value) and renames them to `.added` or `.failed`.
- **Clipboard monitor** (off by default) adds only links that a specific plugin supports.
- **Scheduler** runs start, stop, pause, resume, speed limit and parallel download actions by local time and weekday. Shutdown, standby and hibernate are not offered: system-wide actions need an explicit go-ahead from the maintainer.
- **Debrid services** (Real-Debrid, AllDebrid, Premiumize): the account's API token goes into the Account Manager (host `real-debrid.com`, `alldebrid.com`, `premiumize.me`, token in the password field). With such an account, links of hosts the service supports go through it. Only fake servers could be tested.
- **DLC containers are not implemented.** The key is fetched from the vendor's service with the application identity and derived from a signature file of the original application, which is a copy-protection mechanism (brief section 2). Recorded in `docs/excluded.md`.

## Consequences
New sites are added by editing JSON plus a fixture. Each recipe is only as good as the reading of the upstream class; flows with forms, tokens or scripts are not recipes.
