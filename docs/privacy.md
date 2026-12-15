# Privacy and VPN

All of this is in Settings, Privacy (and Reconnect for the presets). The default is off, nothing changes until you choose.

## Bind to an interface (VPN)
`bindInterface` makes every connection of the download engine use one network interface, for example `wg0`, `tun0` or `tailscale0`.
- The connection uses the IPv4 address of that interface as its source and, on Linux, `SO_BINDTODEVICE` (best effort, it needs privileges on old kernels).
- It fails closed: if the interface does not exist, is down or has no IPv4 address, the connection is refused with a clear error. There is no fallback to the normal route, so a dropped VPN cannot leak your real address.
- Only IPv4 is used while bound, so there is no IPv6 leak either.
- Proxies and DNS over HTTPS go through the same interface.
- Torrents: the client binds all its sockets to the interface and refuses to start without it (see `plugins.md`).
- The updater, captcha services and the web UI use their own connections and are not bound.

## VPN guard
With `vpnGuard` on, a check every two seconds stops all downloads the moment the interface goes away, shows a notification, and starts them again when it returns (only if the guard stopped them).

## DNS over HTTPS
`dohUrl` resolves names through an RFC 8484 server (presets: Cloudflare, Google, Quad9) and then connects to the returned address. Results are cached for their TTL, at most five minutes. The address of the DNS server itself is looked up with the system resolver.

## Proxy rules per host
`proxyRules` is an ordered list of host patterns (`files.example.com`, or `.example.com` for the domain and its subdomains) with a proxy URL or `direct`. The first match wins over the global proxy setting. Credentials come from the Account Manager entry of the proxy host, never from the URL.

## User agent per host
`uaRules` sets the `User-Agent` sent to matching hosts. goDownloader never rotates or fakes its identity on its own; this is only what you configure (see `blocked.md` B7).

## Reconnect presets
Reconnect, New VPN server: fills the reconnect command with `mullvad reconnect`, `nordvpn connect`, `protonvpn-cli reconnect` or `expressvpn connect smart`. The command runs without a shell, like any custom reconnect command.

## Cookies per host and browser checks
Some sites answer with a browser check (a page that must run a script) before they serve anything. goDownloader does not solve such checks and says so in the link's error. If you pass the check in your own browser, you can copy that browser's cookie header into Settings, Privacy, Cookies per host and its user agent into the user agent rule of the same host; both are then sent to that host only. The cookie is kept in `settings.json` in your config folder, so treat that file like a password. Checks are tied to the browser that passed them, so this does not always work.
