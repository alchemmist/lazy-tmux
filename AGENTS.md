# Working on lazy-tmux

Start at the [wiki router](docs/README.md). Take only the narrowest relevant route. Check constraints and decisions, then verify important behavior against source and tests. Use isolated tmux servers, homes and data directories for experiments; restore replays commands and several CLI paths install a Pi extension.

Maintain the wiki as part of implementation, without waiting for a separate request. Correct inaccuracies, capture durable discoveries on existing canonical pages first, preserve historical context and repair links and indexes as concepts change.

Before committing or finishing, review the entire change against the [impact checklist](docs/maintenance.md) and run `python3 scripts/test_quality_wiki.py`. Update affected documentation in the same logical change. Work is incomplete if relevant knowledge is wrong or materially missing. Skip cosmetic churn when nothing durable changed.
