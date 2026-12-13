# 0008. Licensing stance: clean rewrite under our own GPLv3

- Status: accepted (2026-12-13), supersedes the "check every upstream license" caution in ADR 0003 and `licenses.md` for upstream code
- Context: The maintainer decided that upstream and third-party licenses are not a concern, because everything is rewritten from scratch and the result is released under our own GPLv3.
- Decision: No upstream code or assets are copied verbatim. Behavior and layout are reproduced by reading source and observing the running app, then writing new Go and web code. Icons are drawn anew as SVG. Paid or proprietary assets (Icons8, Synthetica, JxBrowser) are never copied, because redistributing them would breach their own terms regardless of our license. Go dependencies still get one row in `licenses.md` each, but no audit blocks work (blocked.md B3 is closed).
- Alternatives: port code line by line (rejected earlier: not idiomatic).
- Consequences: faster work. A lawyer review before wide release remains advised (see DISCLAIMER.md).
