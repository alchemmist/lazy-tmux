# Working on lazy-tmux

Start at the [wiki router](docs/README.md). Take only the narrowest relevant route. Check constraints and decisions, then verify important behavior against source and tests. Use isolated tmux servers, homes and data directories for experiments; restore replays commands and several CLI paths install a Pi extension.

Maintain the wiki as part of implementation, without waiting for a separate request. Correct inaccuracies, capture durable discoveries on existing canonical pages first, preserve historical context and repair links and indexes as concepts change.

Before committing or finishing, review the entire change against the [impact checklist](docs/maintenance.md) and run `python3 scripts/test_quality_wiki.py`. Update affected documentation in the same logical change. Work is incomplete if relevant knowledge is wrong or materially missing. Skip cosmetic churn when nothing durable changed.

## Pull requests

Use the [ready-to-merge skill](.agents/skills/ready-to-merge/SKILL.md) when opening a PR, preparing it for review or addressing feedback as the author. Open new PRs as drafts against `main`. Never return an open non-draft PR to draft. Before marking ready or requesting review, resolve conflicts and feedback and verify required CI, including the Quality Graph aggregate, on the exact PR head. Stop before merging.
