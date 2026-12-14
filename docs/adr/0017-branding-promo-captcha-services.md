# 0017: Branding, project showcase, captcha services, power actions

Status: accepted, 2026-12-14

## Decisions
- Logo: the Go gopher (Renee French, CC BY 3.0) until the maintainer supplies one. Credited in Credits and `docs/licenses.md`.
- Closing the window hides it in the system tray (setting `closeToTray`, default on). Quit is in the tray menu and File, Exit.
- Hoster icons are favicons stored under `app/frontend/hosts/`, shown next to the hoster name. Marks belong to their owners, no affiliation is claimed.
- Credits dialog, sponsor banner and project pop-up read `app/frontend/promo.json` (see `docs/promo.md`). The banner is off and the project list empty until the maintainer fills them. The pop-up appears about every 10 starts (7 to 13, random), can be silenced, and only opens https links from that file.
- Captcha solving services (`captcha/services`): 2Captcha, RuCaptcha, Anti-Captcha, CapMonster Cloud (API keys kept as accounts) and local Tesseract. They are tried in the chosen order, then the human window opens. This reverses the earlier exclusion because the maintainer asked for it.
- Auto shutdown or sleep after downloads is set in the right-click menu and in General settings. It is a one-shot trigger when the queue turns idle.
- Locking the screen does not stop the process. Keep awake (on by default) prevents idle sleep on Linux, macOS and Windows while downloads run.
- The updater checks GitHub releases on start (setting `autoUpdate`, default on) and can install signed updates (`autoInstall`, default off).
