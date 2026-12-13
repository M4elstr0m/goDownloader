# Git workflow

Conventional Commits, one logical change each. Branches `feat/`, `fix/`, `test/`, `docs/`, `refactor/`, `chore/`. Work and commit locally; push, open PRs with `gh pr create` and merge only at milestones (rebase merge when the individual commits are worth keeping, squash otherwise). No CI. Never force-push `main`. Identity is the GitHub noreply address. No AI attribution trailers (ADR 0006).

Before pushing: `git grep` the tree for personal data (user name, e-mail, home paths, machine name) and confirm `upstream/`, `dist/`, `bin/`, `build/` are untracked.

Never publish a release without the maintainer's explicit go-ahead: `just release <tag>` is a dry run unless `--draft` or `--publish` is passed.
