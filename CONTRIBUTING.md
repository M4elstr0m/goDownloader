# Contributing to goDownloader

Thanks for your interest in improving goDownloader. Before opening a pull request, please read this in full.

## How to contribute

1. Fork the repository and create a branch off `main` (one branch per feature or fix).
2. Make your change, with tests (see below).
3. Open a pull request describing what it does and why.
4. A maintainer will review it. There is no guarantee of acceptance, feedback and iteration are part of the process.

You can also request a feature (for example a new hoster) by opening a discussion or an issue on GitHub. This is a good way to contribute too.

## Before you push

```
just test      # unit, integration and browser-driven UI tests (needs chromium)
just lint      # go vet and gofmt
```

- Every UI feature needs an automated test in `ui_test/`. Nothing is checked by hand.
- A new hoster needs an offline test with a fixture. `docs/plugins.md` and `docs/recipes.md` explain the steps. Real-site tests live behind the `live` build tag and only use legal, harmless files.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat(plugins): ...`, `fix(engine): ...`).
- Keep code comments for the non-obvious why only. Docs go in the same commit as the change.
- Do not commit personal data, build output, or anything from `upstream/`.

## Translations

The interface is translated with one JSON file per language in `app/frontend/locales/` (`fr.json` is a complete example). To add or improve a language, copy `en.json`, translate the values, keep the `{placeholders}`, run `go test ./i18nkeys` and open a pull request. A partial translation is welcome, missing strings fall back to English. Details in [docs/i18n.md](docs/i18n.md).

## What we do not accept

- Copy-protection or captcha bypasses, and code that probes a service while pretending to be another client.
- Code or assets copied from JDownloader or other projects. This is a clean rewrite.
- Telemetry, and anything that needs the user to hand over an API key just to run the app.

## Contributor agreement

By submitting a pull request, or otherwise contributing code, documentation or any other material to this repository ("Contribution"), you agree to the following, without needing to sign anything separately:

1. **License.** Your Contribution is licensed under the same terms as the project (AGPLv3 with the supplement in `DISCLAIMER.md`).
2. **Originality.** You confirm the Contribution is your own original work, or that you otherwise have the right to submit it under these terms.
3. **No obligation.** The maintainer is not obligated to use, merge or maintain your Contribution.

Opening a pull request against this repository constitutes your agreement to these terms.
