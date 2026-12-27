package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/bench"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/fleet"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/mcp"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/merge"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/report"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/selftest"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/semantic"
)

const version = "1.1.0"

func printHelp() {
	fmt.Printf(`unclash %s - Structural 3-way Git merge driver, cross-file semantic build-poison detector, and multi-agent worktree coordinator

USAGE:
  unclash <COMMAND> [ARGS]

COMMANDS:
  merge <BASE> <OURS> <THEIRS> [-o <OUT>] [--filepath <PATH>] [--seed-rerere] [--repo DIR] [--json]
                        Drop-in Git custom merge driver (exit 0 clean, exit 1 true conflict)
  check <BRANCH_A> <BRANCH_B> [--repo DIR] [--base REV] [--format text|json|sarif] [--comment-body]
                        Catch silent cross-file semantic build-poison clashes before merging
  matrix [BRANCH...] [--repo DIR] [--json]
                        Build an N x N branch collision matrix and minimum-friction merge order
  lease <claim|release|list> [--repo DIR] [--agent NAME] [--target FILE[#SYMBOL]] [--ttl 15m]
                        Manage zero-daemon atomic symbol/file footprint leases across worktrees
  install-git [--repo DIR] [--dry-run] [--uninstall]
                        Configure .git/config merge.unclash.driver and .gitattributes
  html [BRANCH...] [--repo DIR] [-o clash-matrix.html]
                        Generate a zero-CDN dark-mode HTML Multi-Agent Fleet Collision Matrix
  mcp                   Run stdio JSON-RPC 2.0 MCP server
  selftest              Run 28 built-in deterministic verification tests
  bench                 Run 100-scenario head-to-head diff3 vs unclash benchmark

FLAGS:
  -h, --help            Print help
  -V, --version         Print version
`, version)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printHelp()
		return
	}
	if args[0] == "-V" || args[0] == "--version" || args[0] == "version" {
		fmt.Printf("unclash %s\n", version)
		return
	}
	cmd := args[0]
	rest := args[1:]
	for _, a := range rest {
		if a == "-h" || a == "--help" {
			printHelp()
			return
		}
	}

	var code int
	switch cmd {
	case "merge":
		code = cmdMerge(rest)
	case "check":
		code = cmdCheck(rest)
	case "matrix":
		code = cmdMatrix(rest)
	case "lease":
		code = cmdLease(rest)
	case "install-git":
		code = cmdInstallGit(rest)
	case "html":
		code = cmdHTML(rest)
	case "mcp":
		if err := mcp.ServeStdio(version, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "mcp error: %v\n", err)
			code = 1
		}
	case "selftest":
		fmt.Printf("Running unclash %s self-tests...\n", version)
		n, err := selftest.Run()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		} else {
			fmt.Printf("All %d/%d self-tests passed.\n", n, n)
		}
	case "bench":
		s := bench.Run100()
		fmt.Print(bench.FormatBench(s))
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s (run `unclash --help`)\n", cmd)
		code = 2
	}
	os.Exit(code)
}

func cmdMerge(args []string) int {
	var pos []string
	var outPath, fileHint string
	repo := "."
	seedRerere := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-o", "--out":
			if i+1 < len(args) {
				outPath = args[i+1]
				i++
			}
		case "--filepath", "-p":
			if i+1 < len(args) {
				fileHint = args[i+1]
				i++
			}
		case "--repo", "-C":
			if i+1 < len(args) {
				repo = args[i+1]
				i++
			}
		case "--seed-rerere":
			seedRerere = true
		case "--json":
			asJSON = true
		default:
			pos = append(pos, args[i])
		}
	}
	if len(pos) < 3 {
		fmt.Fprintln(os.Stderr, "usage: unclash merge <BASE> <OURS> <THEIRS> [-o <OUT>] [--filepath <PATH>] [--seed-rerere]")
		return 2
	}
	b, err1 := os.ReadFile(pos[0])
	o, err2 := os.ReadFile(pos[1])
	t, err3 := os.ReadFile(pos[2])
	if err1 != nil || err2 != nil || err3 != nil {
		fmt.Fprintf(os.Stderr, "read error: %v %v %v\n", err1, err2, err3)
		return 2
	}
	if fileHint == "" {
		fileHint = pos[1]
	}

	res := merge.ThreeWay(fileHint, string(b), string(o), string(t))
	if seedRerere && res.Conflicts == 0 {
		if id, seeded, err := fleet.SeedRerere(repo, string(b), string(o), string(t), res.Merged); err == nil && seeded {
			res.Notes = append(res.Notes, "seeded git rr-cache/"+id)
		}
	}
	if outPath != "" {
		if err := os.WriteFile(outPath, []byte(res.Merged), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
			return 2
		}
		if asJSON {
			jb, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(jb))
		}
	} else if asJSON {
		jb, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(jb))
	} else {
		fmt.Print(res.Merged)
	}
	if res.Conflicts > 0 {
		return 1
	}
	return 0
}

func cmdCheck(args []string) int {
	repo := "."
	var baseRev string
	format := "text"
	commentBody := false
	var branches []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--repo", "-C":
			if i+1 < len(args) {
				repo = args[i+1]
				i++
			}
		case "--base":
			if i+1 < len(args) {
				baseRev = args[i+1]
				i++
			}
		case "--format", "-f":
			if i+1 < len(args) {
				format = strings.ToLower(args[i+1])
				i++
			}
		case "--json":
			format = "json"
		case "--sarif":
			format = "sarif"
		case "--comment-body":
			commentBody = true
		default:
			branches = append(branches, args[i])
		}
	}
	if len(branches) < 2 {
		fmt.Fprintln(os.Stderr, "usage: unclash check <BRANCH_A> <BRANCH_B> [--repo DIR] [--base REV]")
		return 2
	}
	rep, err := semantic.CheckGitBranches(repo, branches[0], branches[1], baseRev)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	if commentBody {
		fmt.Print(report.FormatCheckPRComment(rep))
	} else {
		switch format {
		case "json":
			fmt.Print(report.FormatCheckJSON(rep))
		case "sarif":
			fmt.Print(report.FormatCheckSARIF(rep, version))
		default:
			fmt.Print(report.FormatCheckText(rep))
		}
	}
	if len(rep.Findings) > 0 {
		return 1
	}
	return 0
}

func cmdMatrix(args []string) int {
	repo := "."
	asJSON := false
	var branches []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--repo", "-C":
			if i+1 < len(args) {
				repo = args[i+1]
				i++
			}
		case "--json":
			asJSON = true
		default:
			branches = append(branches, args[i])
		}
	}
	rep, err := fleet.ComputeMatrix(repo, branches)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if asJSON {
		fmt.Print(report.FormatMatrixJSON(rep))
	} else {
		fmt.Print(report.FormatMatrixText(rep))
	}
	return 0
}

func cmdLease(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: unclash lease <claim|release|list> [--repo DIR] [--agent NAME] [--target FILE[#SYMBOL]] [--ttl 15m]")
		return 2
	}
	sub := strings.ToLower(args[0])
	repo := "."
	agent := "agent"
	target := ""
	ttl := 15 * time.Minute

	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--repo", "-C":
			if i+1 < len(args) {
				repo = args[i+1]
				i++
			}
		case "--agent":
			if i+1 < len(args) {
				agent = args[i+1]
				i++
			}
		case "--target":
			if i+1 < len(args) {
				target = args[i+1]
				i++
			}
		case "--ttl":
			if i+1 < len(args) {
				if d, err := time.ParseDuration(args[i+1]); err == nil && d > 0 {
					ttl = d
				}
				i++
			}
		default:
			if target == "" {
				target = args[i]
			}
		}
	}

	switch sub {
	case "claim":
		if target == "" {
			fmt.Fprintln(os.Stderr, "lease claim requires --target <FILE[#SYMBOL]>")
			return 2
		}
		l, conflict, err := fleet.ClaimLease(repo, agent, target, ttl)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		if conflict != nil {
			fmt.Printf("CONFLICT: %s overlaps active lease held by %s on %s (expires %s)\n",
				target, conflict.Agent, conflict.Target, conflict.ExpiresAt.Format(time.RFC3339))
			return 1
		}
		fmt.Printf("CLAIMED: %s reserved %s until %s\n", l.Agent, l.Target, l.ExpiresAt.Format(time.RFC3339))
		return 0
	case "release":
		n, err := fleet.ReleaseLease(repo, agent, target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		fmt.Printf("RELEASED %d lease(s) for %s.\n", n, agent)
		return 0
	case "list", "status":
		list, err := fleet.ListLeases(repo)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		if len(list) == 0 {
			fmt.Println("No active leases.")
			return 0
		}
		for _, l := range list {
			fmt.Printf("  %-16s  %-32s  expires=%s\n", l.Agent, l.Target, l.ExpiresAt.Format(time.RFC3339))
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown lease subcommand: %s\n", sub)
		return 2
	}
}

func cmdInstallGit(args []string) int {
	repo := "."
	dryRun := false
	uninstall := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--repo", "-C":
			if i+1 < len(args) {
				repo = args[i+1]
				i++
			}
		case "--dry-run":
			dryRun = true
		case "--uninstall":
			uninstall = true
		}
	}
	msg, err := fleet.InstallGitDriver(repo, dryRun, uninstall)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Print(msg)
	return 0
}

func cmdHTML(args []string) int {
	repo := "."
	outPath := "clash-matrix.html"
	var branches []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--repo", "-C":
			if i+1 < len(args) {
				repo = args[i+1]
				i++
			}
		case "-o", "--out":
			if i+1 < len(args) {
				outPath = args[i+1]
				i++
			}
		default:
			branches = append(branches, args[i])
		}
	}
	rep, err := fleet.ComputeMatrix(repo, branches)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	html := report.RenderMatrixHTML(rep)
	if err := os.WriteFile(outPath, []byte(html), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		return 1
	}
	fmt.Printf("Wrote offline collision matrix to %s (%d bytes).\n", outPath, len(html))
	return 0
}
