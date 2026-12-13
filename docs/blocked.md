# Blocked and skipped items

## B1. Upstream source not available
- What: JDownloader2 source (SVN at `svn.jdownloader.org`) is not on this machine. HTTP access answers 401. The svn:// port 3690 answers, but no `svn` client is installed and `svnkit.jar` is not present in the install (only a dependency descriptor).
- Why skipped: installing a package system wide, or downloading a third-party client jar, was not authorized, and the brief forbids risky system changes.
- Options: (a) install `subversion` and run `svn checkout svn://svn.jdownloader.org/jdownloader` into `upstream/` (gitignored); (b) download SVNKit from Maven Central into `upstream/tools/`; (c) keep working from the compiled install with a decompiler (Ghidra, or the JEB/REA tooling).
- Recommendation: (a), it is one command. Until then behavior is derived from the installed classes and public documentation.

## B2. Approval gate of step 9.1
- What: the brief says to wait for approval after mapping upstream, yet also grants 2 hours of full autonomy.
- Resolution: treated as autonomy winning, see ADR 0002. The port order stays a proposal and is cheap to change.
