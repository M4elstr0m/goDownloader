> FROZEN. Original project brief, stored unchanged except for anonymization. Never edit. Changes of direction go into a new ADR in `docs/adr/`.

## 0. META: STORE THIS PROMPT
- Save this entire prompt, unchanged except for anonymization, to `docs/PROMPT.md`.
- Never edit it afterwards. Make it read-only (`chmod a-w`) and state in `CLAUDE.md` that it is frozen.
- Changes of direction go into a new ADR in `docs/adr/`, never into this file.
- Anonymize: never write my real name, username, e-mail, machine name, home paths or tokens into any file, commit, PR or doc. Use placeholders (`<user>`, `~/`, relative paths). Git identity must use the GitHub noreply address. If you notice personal data already written anywhere, remove it and note the fix in an ADR.
- The sections of this file are reusable on their own in other projects, so keep each section self-contained.
 
## 1. PROJECT
Port JDownloader2 to Go + Wails v3 for Windows, Linux (linux first) and macOS. The project is called **goDownloader**.
If JDownloader2 source is not on my computer, download it in a gitignored subfolder of this repo.
 
## 2. LEGAL
- Release under GPLv3. Keep upstream copyright notices, credit the original authors, and mark our changes with dates.
- Use JDownloader binaries and source code as a good base. I have Ghidra if needed.
- Check the license of every library, icon, font and asset before using it, and record it in `docs/licenses.md`.
- Do not use the JDownloader name or logo as our branding. State in the README and About screen that the project is unofficial and not affiliated with AppWork.
- Do not implement DRM or copy-protection circumvention. This is a free project.
- Add `DISCLAIMER.md` as a supplement permitted by GPLv3 section 7: the software is provided as is, with no warranty, and users are solely responsible for complying with applicable laws and the terms of the sites they use. Show it in the About screen. Say in the README that a lawyer should review it before a wide release.
 
## 3. ENGINEERING
- Idiomatic Go, not line-by-line translation. Use the standard library first, and add a dependency only when it clearly pays off.
- The engine (queue, resume, chunks, checksums, accounts, plugins) is a headless library with a CLI, separate from the Wails UI.
- Behavior should match upstream. Write tests that compare against it where possible.
- Hoster plugins sit behind one clear interface and are ported one at a time.
- Store credentials in the OS keychain. Never log secrets.
- Reproducible builds: pin tool versions in `go.mod` and in the justfile.

* JDownloader2 had a browser extension for capchas, we will try to improve this by allowing users to answer captchas directly inside the Jdownloader app. in a seamless window.

 
## 4. UI
- First recreate the upstream layout and workflows with Wails v3 and a web frontend.
- Use CSS variables for every color, spacing, radius and font, so I can apply my own theme later by replacing one file.
- I will supply the theme and the new features later. Do not start them before parity.
 
## 5. GIT WORKFLOW
- Use `git` and `gh` yourself for everything.
- Commit small and often, with Conventional Commits: `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `chore:`, `perf:`, `build:`. One logical change per commit. Optional scope, e.g. `feat(engine): resume partial downloads`.
- One branch per feature, named `feat/...`, `fix/...`, `test/...`, `docs/...`, `refactor/...`, `chore/...`.
- Each branch is merged through a pull request that you create and merge yourself with `gh`. PR titles use the same Conventional Commit format. Use squash merge unless a linear history of the commits is more useful.
- Do not spam GitHub. Work and commit locally, and push branches, open PRs and merge them only when a large step is done (a milestone, not each feature). Then push everything and merge the pending PRs in one go.
- No CI for now. Do not add GitHub Actions.
- End commit messages with `Co-Authored-By: Claude <noreply@anthropic.com>` and end PR descriptions with `Generated with Claude Code`, where relevant.
- Never force-push to `main`, never rewrite published history, never commit secrets, `upstream/` or build output.
 
## 6. DOCUMENTATION AND MEMORY
The docs are how you recover after your context is cleared. They must always be as current as possible: update them in the same commit as the change they describe.
- `CLAUDE.md`: short. Project summary, conventions, and a list of the docs below. Mark `docs/PROMPT.md` as frozen.
- `docs/adr/NNNN-title.md`: one Architecture Decision Record per decision (context, decision, alternatives, consequences, status). Add one for every real choice, and supersede rather than edit old ones.
- `docs/progress.md`: what is done, what is in progress, what is next, and exactly where to resume.
- `docs/architecture.md`: modules, boundaries and data flow.
- `docs/upstream-map.md`: upstream modules, size, and port status.
- `docs/plugins.md`: plugin interface, plus a table of plugins and their status.
- `docs/excluded.md`: closed or license-blocked parts.
- `docs/licenses.md`: third-party licenses.
- `docs/git-workflow.md`, `docs/testing.md`, `docs/release.md`, `docs/glossary.md`: write each once it becomes relevant.
- `docs/blocked.md`: things you skipped (see section 7), with the reason and what is needed.
- Write for a reader with no memory of this session. A fresh Claude should be able to resume from `CLAUDE.md` plus `docs/progress.md` alone.
 
## 7. AUTONOMY WHEN I AM AWAY
- If I say something like "I'm gone for 2 hours", work independently for that whole time and make the most of it. I cannot answer or restart you while I am away.
- If you get stuck or need a decision, do not stop and do not ask. Record it in `docs/blocked.md` (what, why, options, your recommendation), skip it, and continue with the next useful task.
- For choices that are cheap to undo, make the most reasonable choice, write an ADR, and go on. Never take irreversible or destructive actions without me, such as deleting data, force-pushing or publishing a release.
- Before the time is over, update all docs, make sure everything is committed, and leave a short summary in `docs/progress.md`: what was done, what was skipped, what you need from me.

* Never apply system wide changes that may expose my computer, or my identity to useless risks.

 
## 8. TASKS AND RELEASES (just)
- Use `just` for every recurring task. Keep a `justfile` with at least: `build`, `run`, `dev`, `test`, `lint`, `fmt`, `clean`, `release`.
- `just release <version>` builds binaries for Windows, Linux and macOS (amd64 and arm64 where supported), packages them (zip or tar.gz), generates `checksums.txt`, builds a changelog from the Conventional Commits since the last tag, tags the commit, and creates the GitHub release with `gh release create`, including release notes with a header, highlights, changes grouped by type, and the disclaimer. Inspired by GoReleaser, but implemented as a recipe and scripts, not with GoReleaser itself.
- Support `--draft` and a dry run. Never publish a release without my explicit go-ahead.

* Releases should have install scripts as well (for desktop entries, window icons, start menu, $path, etc...)

- Document it in `docs/release.md`.
 
## 9. ORDER OF WORK
1. No code yet. Map the upstream architecture, modules, approximate line counts, licenses and closed parts. Propose a port order. Save everything to `docs/`, create the first ADRs, and wait for my approval.
2. Set up the repo, `CLAUDE.md`, the justfile and the docs skeleton.
3. Implement one complete download end to end: add a link, resolve, download, resume, show in the UI.
4. Port plugins one at a time, from the most famous platform to the less famous: refer to JDownloader's installed plugins!.
5. Reach parity first. New features, fixes to upstream behavior and my theme come after.
6. Ask me before any decision that is hard to undo, but mostly try to work in autonomy.

## 10. START

You can start working now. I let you in perfect autonomy for 2 hours. And remember: make no mistake.
