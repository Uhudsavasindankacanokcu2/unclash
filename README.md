<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="assets/logo-light.svg" />
    <img alt="unclash" src="assets/logo-dark.svg" width="440" />
  </picture>
</p>

<p align="center">
  <a href="https://github.com/Uhudsavasindankacanokcu2/unclash/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Uhudsavasindankacanokcu2/unclash/actions/workflows/ci.yml/badge.svg" /></a>
  <a href="https://github.com/Uhudsavasindankacanokcu2/unclash/releases"><img alt="Release" src="https://img.shields.io/github/v/release/Uhudsavasindankacanokcu2/unclash" /></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg" /></a>
  <a href="https://github.com/sponsors/Uhudsavasindankacanokcu2"><img alt="Sponsor" src="https://img.shields.io/badge/Sponsor-%E2%9D%A4-ea4aaa" /></a>
</p>

# unclash

Single-binary, zero-dependency Go engine that upgrades Git merging for parallel developers and multi-agent coding fleets:

- **Drop-In Structural 3-Way Git Merge Driver (`unclash merge`):** Replaces dumb line-based `diff3` with algebraic import-set merging (`Go`, `Rust`, `TypeScript/JavaScript`, `Python`, `C/C++`), commutative top-level declaration merging (independent functions, methods, structs, and tests appended at the same anchor merge with zero conflicts), recursive JSON AST merging, anchor-preserving YAML 3-way merging (Kubernetes, Helm, Docker Compose, GitHub Actions), section-aware `Cargo.toml`/`.env` key-value merging, Markdown table row merging, and automatic `.git/rr-cache` rerere seeding (`--seed-rerere`). True overlapping scalar or statement edits always emit explicit `<<<<<<<` markers and exit `1` (zero silent data loss).
- **Cross-File Semantic Build-Poison Detector (`unclash check`):** Catches silent conflicts where `git merge` reports 0 textual conflicts yet breaks compilation: `CLASH-SIG-DRIFT` (Branch A changes or deletes a function signature while Branch B adds a call in another file), `CLASH-DUP-DEF` (independent duplicate symbols, HTTP routes, or SQL migration sequence prefixes), and `CLASH-IMPORT-REMOVED`.
- **Multi-Agent Fleet Collision Matrix & Atomic Footprint Leases (`unclash matrix`, `unclash lease`):** Computes an `N x N` branch collision matrix with a minimum-friction merge order, and coordinates parallel AI agents across Git worktrees via lockfile-guarded `.git/unclash/leases.json` symbol/file reservations (`src/auth.rs#verify_token`).

<p align="center">
  <img alt="unclash terminal showcase" src="assets/terminal.svg" width="800" />
</p>

```mermaid
flowchart LR
  A["Parallel Agent Branches / Worktrees"] --> B["unclash lease (Atomic .git Footprint Locks)"]
  A --> C["unclash merge (Structural CST/AST 3-Way Driver)"]
  A --> D["unclash check (Cross-File Semantic Clash Detector)"]
  C --> E["Zero False Conflicts on Commutative Edits"]
  D --> F["Catches Silent Build Poison Before Merge"]
  A --> G["unclash matrix / html (Minimum-Friction Merge Order)"]
```

## Install

Claude Code Marketplace:

```sh
claude plugin install unclash --marketplace Uhudsavasindankacanokcu2/unclash
```

Homebrew:

```sh
brew install Uhudsavasindankacanokcu2/tap/unclash
```

From source (Go 1.24+, zero external modules):

```sh
go build -trimpath -ldflags="-s -w" -o ~/.local/bin/unclash ./cmd/unclash
```

Wire `unclash` into any Git repository as a custom merge driver in one command:

```sh
unclash install-git
```

## Commands

```text
unclash merge <BASE> <OURS> <THEIRS> [-o <OUT>] [--filepath <PATH>] [--seed-rerere] [--repo DIR] [--json]
unclash check <BRANCH_A> <BRANCH_B> [--repo DIR] [--base REV] [--format text|json|sarif] [--comment-body]
unclash matrix [BRANCH...] [--repo DIR] [--json]
unclash lease <claim|release|list> [--repo DIR] [--agent NAME] [--target FILE[#SYMBOL]] [--ttl 15m]
unclash install-git [--repo DIR] [--dry-run] [--uninstall]
unclash html [BRANCH...] [--repo DIR] [-o clash-matrix.html]
unclash mcp
unclash selftest
unclash bench
```

## AI Agent Integration (MCP + Plugins)

Start the stdio JSON-RPC 2.0 MCP server (`unclash mcp`) exposing `unclash_merge`, `unclash_check`, `unclash_matrix`, and `unclash_lease`:

```json
{
  "mcpServers": {
    "unclash": {
      "command": "unclash",
      "args": ["mcp"]
    }
  }
}
```

Native plugin manifests and skills are included for Antigravity (`plugin.json`), Claude Code (`.claude-plugin/plugin.json`), Codex (`.codex-plugin/plugin.json`), Cursor (`.cursor-plugin/plugin.json`), and Gemini CLI (`gemini-extension.json`).

## Benchmark (100 Multi-Agent Scenarios)

Measured on Apple M2 (`unclash bench`, **0.55 ms** total across all 100 scenarios; 2.9 MB static binary, zero external dependencies):

| Category | Standard `diff3` | `unclash` |
| :--- | :--- | :--- |
| Commutative merges (60: imports, parallel functions, JSON/TOML/`.env`/Markdown) | 60/60 false conflicts (100.0%) | **60/60 clean merges (100.0%)** |
| True colliding edits (20: conflicting scalars/statements) | 20/20 conflicts | **20/20 safe refusals (0 silent overwrites)** |
| Cross-file build poison (20: `CLASH-SIG-DRIFT` / `CLASH-DUP-DEF`) | 0/20 caught (0.0%) | **20/20 caught (100.0%)** |

## License

MIT. See [LICENSE](LICENSE) and [SECURITY.md](SECURITY.md).
