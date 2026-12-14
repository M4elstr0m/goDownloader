# Network dashboard and speed test

The Network tab (toolbar, chart icon) is a small dashboard for everything download related, drawn with SVG in the colours of the current theme.

- **Tiles**: current, average and peak speed, record, network drops, active downloads, open connections (with sparklines), remaining bytes, time left for the whole queue and data downloaded today.
- **Charts** (time range 1 minute to 1 hour): total speed, speed stacked by host, speed of each download, open connections. Hover a chart for a crosshair and a tooltip with every value at that moment, click a legend entry to hide a series.
- **Queue**: donut of links by state (running, waiting, paused, in the Links tab, finished, failed) and a table of running downloads with progress, speed and ETA.
- **Bandwidth on this computer**: how much of your line goDownloader, other applications and free headroom use (see `privacy.md` for what is measured and how).
- **History**: bytes per day for 7, 30 or 90 days and the share of each host (`history.json` in the config folder).
- **File hosts**: speed now, average and best per host.

## Speed test
The panel runs the official **Speedtest CLI by Ookla** when it is installed (the program `speedtest` on your PATH, Ookla's own build, from speedtest.net/apps/cli). goDownloader does not ship it and does not download it.

- The first run needs your consent in the panel: a checkbox for Ookla's license and privacy policy, which the CLI demands (`--accept-license --accept-gdpr`). A test contacts Ookla and shows them your address.
- The command line is fixed (`--progress=no --format=json`, plus `--interface=<name>` when a network interface is selected under Privacy). Nothing typed by a person reaches it, the environment is reduced to PATH, HOME and LANG, the run is limited to 150 seconds and 1 MB of output.
- With a VPN interface selected the test is bound to it. If that interface is down the test refuses to run instead of leaving through another connection.
- Programs that are also named `speedtest` (the Python speedtest-cli) are refused: `speedtest --version` must say "Speedtest by Ookla".
- Results (download, upload, ping, jitter, packet loss, server, provider, interface, result link) are kept in `speedtest.json` (last 200) and charted. "Clear results" empties it.
- Not available through `SetSpeedtestRunner` from the web API (that method stays internal).

Tests: `speedtest/` (parser, fixed arguments, refusal of foreign programs), `app/speedtest_test.go` (consent, one run at a time, interface guard, persistence) and `ui_test/dashboard_test.go` (tiles, queue donut, tooltip, legend toggle, ranges, speed test flow with a fake `speedtest`). The real Ookla binary was not available here, so the JSON fixture follows Ookla's documented output.
