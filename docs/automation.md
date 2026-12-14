# Automation: programs and notifications

Settings, Automation. Everything is off until you add it.

## Run a program (hooks)
A hook starts one program when a file finishes (`finish`) or when the queue becomes idle (`idle`). It is the most sensitive feature of the application, so it is restricted on purpose:

- **Desktop only.** Hooks can only be created, changed or tested from the desktop window (or by editing `<config>/hooks.json` yourself). The web UI, the remote API and any script with an access token cannot set them: the methods are not in the HTTP API at all (`TestFinishAndIdleHooksRunAndNotificationsAreSent`, `TestHooksAndNotificationsCannotBeChangedFromTheWeb`).
- **No shell.** The program is started directly with an argument list. `{file}`, `{dir}`, `{name}`, `{package}`, `{host}`, `{size}` and `{count}` are replaced inside single arguments, so a file called `a; rm -rf ~` is just text. A value that starts with `-` gets `./` in front so it cannot become an option.
- **Absolute path, never from PATH.** The program must exist, be a regular executable file, not be writable by everyone, and not be inside the download folder (symlinks are resolved). Downloaded files are never run.
- **Pinned.** When you save, the SHA-256 of the program is recorded. If the file changes afterwards the hook refuses to run until you save it again.
- **Confirmation.** The desktop UI shows the exact command and asks before saving or testing it.
- **Small environment, no input, a time limit.** Only PATH, HOME, LANG, display and session variables are passed, so tokens in your environment never reach it. Standard input is empty, output is kept to 2 KB in the log, the default time limit is 30 seconds (at most 600) and the whole process group is killed at the limit.
- **One at a time.** Hooks run from a queue of 64 jobs, one after another.
- **Logged.** Every saved, failed or noisy run appears in the log (Help, Create a Log).

## Notification targets
Webhook (JSON), Discord webhook, ntfy topic and Telegram bot, for the events finish, failed, idle (all done) and vpn (interface lost). Messages only contain the file name, package, host and size. The address or token is stored in `<config>/notify.json` (mode 0600), never shown again after adding, and, like hooks, can only be added or removed from the desktop window. `http://` is only accepted for this computer or private networks. Requests use the engine's HTTP client, so a bound interface, proxy rules and DNS over HTTPS apply.
