# 0006. Commit attribution

- Status: superseded by ADR 0013
- Context: The brief says to end commits with a Claude co-author line "where relevant". The maintainer's global instructions say never to add Claude or Anthropic co-author lines or generated-by footers.
- Decision: Global maintainer instructions win. No co-author trailer, no PR footer. Git identity is the maintainer's configured GitHub noreply address.
- Consequences: commit history carries no AI attribution.
