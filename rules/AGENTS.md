# unclash multi-agent merge and semantic clash gate

Before merging parallel branches or editing shared symbols across concurrent worktrees:

1. **Reserve active footprints:** claim symbol or file leases via `unclash lease claim --agent <id> --target <file#symbol>` (or MCP tool `unclash_lease`) and release when done so sibling agents do not collide.
2. **Catch silent cross-file build poison:** run `unclash check <branchA> <branchB>` (or `unclash_check`) before merging to detect signature drift (`CLASH-SIG-DRIFT`), duplicate symbols/routes/migrations (`CLASH-DUP-DEF`), and removed imports (`CLASH-IMPORT-REMOVED`).
3. **Plan minimum-friction merges:** run `unclash matrix` (or `unclash_matrix`) to order multi-agent branch merges cleanly, and install `unclash install-git` so commutative import/declaration/JSON/TOML edits resolve with zero false conflicts.
