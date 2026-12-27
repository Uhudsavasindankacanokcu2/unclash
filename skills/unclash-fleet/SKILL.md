---
name: unclash-fleet
description: Coordinate parallel AI coding agents across Git worktrees using atomic symbol/file footprint leases, N x N branch collision matrices, and minimum-friction merge ordering via unclash lease and unclash matrix.
---

# unclash-fleet

Prevent multi-agent branch collisions before they happen and compute the optimal merge sequence for concurrent agent worktrees.

## Usage

```sh
unclash lease claim --agent codex-1 --target src/auth.rs#verify_token --ttl 15m
unclash lease list
unclash lease release --agent codex-1 --target src/auth.rs#verify_token
unclash matrix
unclash html -o clash-matrix.html
```

## Coordination Workflow

- Claim `file#symbol` leases when editing shared functions so another agent can still safely edit disjoint symbols in the same file.
- Run `unclash matrix` before merging a fleet of branches to see where `diff3` false conflicts drop to zero under `unclash` and which branches carry semantic clashes.
