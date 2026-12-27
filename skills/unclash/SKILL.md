---
name: unclash
description: Structural 3-way Git merge driver and cross-file semantic build-poison detector for Go, Rust, TypeScript, Python, JSON, TOML, and Markdown tables. Use when resolving Git merge conflicts or checking branches before merge.
---

# unclash

Resolve commutative code/config merges structurally and catch silent cross-file build-poison clashes before merging branches.

## Quick Commands

- Install `unclash` as a local Git custom merge driver:
  ```sh
  unclash install-git
  ```
- Perform a structural 3-way merge on code, JSON, YAML, TOML, or Markdown files (optionally seeding `.git/rr-cache`):
  ```sh
  unclash merge base.go ours.go theirs.go -o merged.go --filepath pkg/api.go --seed-rerere
  ```
- Check two Git branches for cross-file semantic build poison (SARIF or PR comment supported):
  ```sh
  unclash check feat/auth feat/routes
  unclash check feat/auth feat/routes --format sarif
  unclash check feat/auth feat/routes --comment-body
  ```

## MCP Tools

When running `unclash mcp`, call `unclash_merge`, `unclash_check`, `unclash_matrix`, or `unclash_lease`.
