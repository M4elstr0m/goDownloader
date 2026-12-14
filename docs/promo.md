# Credits, sponsor banner and project pop-up

Edit `app/frontend/promo.json`:
- `author`: name, GitHub URL and a line of text for the Credits dialog (Help, Credits).
- `sponsor`: set `enabled` to true to show a thin banner under the menu; `text` and `url` (https) are required.
- `projects`: list of `{name, description, url}`. When the list is empty nothing is shown. Otherwise a random project pops up about every `everyStarts` (default 10) starts of the app. The counter is stored next to `settings.json` in `promo-state.json`.
Only https links that start with the author URL, the sponsor URL or equal a project URL can be opened by the app.
