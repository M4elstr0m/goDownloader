# Captchas

Like the original, goDownloader does not solve bot checks on its own. A plugin that meets a captcha asks the broker (`captcha/`), and the question is answered by a person in the app or by a solving service the user configured.

| Kind | Where it is answered |
|---|---|
| `image` (picture with letters) | The captcha window of the app: picture and text box. Used by Keep2Share, XFileSharing and YetiShare sites. |
| `recaptcha2`, `hcaptcha`, `turnstile` | The captcha window of the app: the provider's own widget is loaded in a locked down frame (`/captcha/widget`, content security policy limited to the provider's hosts), the person clicks it, the token goes back to the plugin. |
| Any of the above | A solving service (`captcha/services`: 2captcha family, CapMonster, DeathByCaptcha and others) when the user entered a key. |

## Limit shared with the original
The widget page is served from the app's own address, not from the hoster's. A provider only accepts that when the site key is not bound to the hoster's domain. Most file hosters do not bind their keys, some do (Cloudflare Turnstile keys can be). For a bound key the widget shows an error and the original has the same limit: it needs its browser extension to load the real page. Use a solving service for those sites.

Nothing in the app clicks or solves a widget by itself.
