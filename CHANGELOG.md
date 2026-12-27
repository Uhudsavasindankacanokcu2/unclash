# Changelog

## v1.0.0

- Added drop-in Git custom merge driver (`unclash merge`) with structural 3-way merging for Go, Rust, TypeScript/JavaScript, Python, C/C++ (import set algebra + top-level declaration commutative merge + indentation-tolerant inner diff3), JSON AST, TOML/`.env`, and Markdown tables.
- Added cross-file semantic build-poison detector (`unclash check`) catching `CLASH-SIG-DRIFT`, `CLASH-DUP-DEF` (symbols, HTTP routes, SQL migration sequence collisions), and `CLASH-IMPORT-REMOVED`.
- Added multi-agent worktree `N x N` collision matrix + minimum-friction merge-order planner (`unclash matrix`, `unclash html`), atomic `.git/unclash/leases.json` footprint leases (`unclash lease`), `unclash install-git`, SARIF 2.1.0, PR comments, stdio MCP server (`unclash mcp`), 24 self-tests, and a 100-scenario head-to-head `diff3` vs `unclash` benchmark.
