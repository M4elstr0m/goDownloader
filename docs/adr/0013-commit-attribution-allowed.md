# 0013. Claude attribution is allowed again

- Status: accepted (2026-12-13), supersedes ADR 0006
- Context: The maintainer said to ignore the global instruction against attribution and to add the co-author line and the generated-with footer.
- Decision: Commits end with `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`. Pull request descriptions end with `🤖 Generated with [Claude Code](https://claude.com/claude-code)`. History already pushed stays as it is (no rewriting of published history).
- Consequences: new commits carry attribution, older ones do not.
