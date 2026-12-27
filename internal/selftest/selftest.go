package selftest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/bench"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/fleet"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/mcp"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/merge"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/report"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/semantic"
)

func check(ok bool, msg string) error {
	if !ok {
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// Run executes all 24 deterministic self-tests.
func Run() (int, error) {
	cases := []struct {
		name string
		fn   func() error
	}{
		{"01_diff3_non_overlapping_and_conflict", t01},
		{"02_go_import_algebra_3way_set", t02},
		{"03_rust_braced_use_algebra", t03},
		{"04_ts_named_import_algebra", t04},
		{"05_python_from_import_algebra", t05},
		{"06_go_parallel_func_appends_zero_conflict", t06},
		{"07_rust_parallel_fn_and_delete_untouched", t07},
		{"08_code_same_fn_disjoint_and_reindent", t08},
		{"09_code_true_overlapping_statement_conflict", t09},
		{"10_code_duplicate_new_fn_same_name_conflict", t10},
		{"11_json_ast_nested_keys_and_set_arrays", t11},
		{"12_json_true_scalar_conflict_preserved", t12},
		{"13_toml_cargo_concurrent_dependencies", t13},
		{"14_env_concurrent_keys_and_conflict", t14},
		{"15_markdown_table_row_commutative_merge", t15},
		{"16_semantic_sig_drift_silent_build_poison", t16},
		{"17_semantic_dup_symbol_route_and_migration", t17},
		{"18_semantic_removed_import_clash", t18},
		{"19_real_git_repo_branch_semantic_check", t19},
		{"20_real_git_repo_fleet_matrix_and_order", t20},
		{"21_atomic_footprint_lease_claim_overlap_release", t21},
		{"22_install_and_uninstall_git_merge_driver", t22},
		{"23_benchmark_100_scenarios_invariant", t23},
		{"24_reports_sarif_pr_html_and_mcp_roundtrip", t24},
	}

	for _, tc := range cases {
		if err := tc.fn(); err != nil {
			return 0, fmt.Errorf("FAIL %s: %w", tc.name, err)
		}
		fmt.Printf("  [PASS] %s\n", tc.name)
	}
	return len(cases), nil
}

func t01() error {
	b := "a\nb\nc\nd\n"
	o := "A\nb\nc\nd\n"
	t := "a\nb\nc\nD\n"
	r := diff3.MergeLines(b, o, t)
	c := diff3.MergeLines(b, "X\nb\nc\nd\n", "Y\nb\nc\nd\n")
	return check(r.Conflicts == 0 && r.Merged == "A\nb\nc\nD\n" && c.Conflicts == 1, "diff3 basic merge/conflict failed")
}

func t02() error {
	b := "package p\n\nimport (\n\t\"fmt\"\n\t\"io\"\n)\n\nfunc F() {}\n"
	o := "package p\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc F() {}\n"
	t := "package p\n\nimport (\n\t\"fmt\"\n\t\"io\"\n\t\"strings\"\n)\n\nfunc F() {}\n"
	r := merge.ThreeWay("a.go", b, o, t)
	return check(r.Conflicts == 0 && strings.Contains(r.Merged, `"os"`) && strings.Contains(r.Merged, `"strings"`) && !strings.Contains(r.Merged, `"io"`), "Go import 3-way set algebra failed")
}

func t03() error {
	b := "use std::io::Read;\n\npub fn f() {}\n"
	o := "use std::io::{Read, Write};\n\npub fn f() {}\n"
	t := "use std::io::{BufReader, Read};\n\npub fn f() {}\n"
	r := merge.ThreeWay("lib.rs", b, o, t)
	return check(r.Conflicts == 0 && strings.Contains(r.Merged, "BufReader") && strings.Contains(r.Merged, "Write"), "Rust use algebra failed")
}

func t04() error {
	b := "import { a } from \"./m\";\n\nexport function f() {}\n"
	o := "import { a, b } from \"./m\";\n\nexport function f() {}\n"
	t := "import { a, c } from \"./m\";\n\nexport function f() {}\n"
	r := merge.ThreeWay("x.ts", b, o, t)
	return check(r.Conflicts == 0 && strings.Contains(r.Merged, "a, b, c"), "TS import algebra failed")
}

func t05() error {
	b := "from core import a\n\ndef f():\n    return 1\n"
	o := "from core import a, b\n\ndef f():\n    return 1\n"
	t := "from core import a, c\n\ndef f():\n    return 1\n"
	r := merge.ThreeWay("x.py", b, o, t)
	return check(r.Conflicts == 0 && strings.Contains(r.Merged, "a, b, c"), "Python import algebra failed")
}

func t06() error {
	b := "package api\n\nfunc Health() bool {\n\treturn true\n}\n"
	o := b + "\nfunc Login() bool {\n\treturn true\n}\n"
	t := b + "\nfunc Logout() bool {\n\treturn true\n}\n"
	d3 := diff3.MergeLines(b, o, t)
	uc := merge.ThreeWay("api.go", b, o, t)
	return check(d3.Conflicts > 0 && uc.Conflicts == 0 && strings.Contains(uc.Merged, "Login") && strings.Contains(uc.Merged, "Logout"), "Go parallel func append failed")
}

func t07() error {
	b := "pub fn keep() {}\n\npub fn old_fn() {}\n"
	o := "pub fn keep() {}\n\npub fn new_a() {}\n"
	t := "pub fn keep() {}\n\npub fn old_fn() {}\n\npub fn new_b() {}\n"
	uc := merge.ThreeWay("lib.rs", b, o, t)
	return check(uc.Conflicts == 0 && !strings.Contains(uc.Merged, "old_fn") && strings.Contains(uc.Merged, "new_a") && strings.Contains(uc.Merged, "new_b"), "Rust delete+append merge failed")
}

func t08() error {
	b := "package p\n\nfunc Run() int {\n\ta := 1\n\tb := 2\n\tc := 3\n\treturn a + b + c\n}\n"
	o := "package p\n\nfunc Run() int {\n\ta := 10\n\tb := 2\n\tc := 3\n\treturn a + b + c\n}\n"
	t := "package p\n\nfunc Run() int {\n\ta := 1\n\tb := 2\n\tc := 30\n\treturn a + b + c\n}\n"
	uc := merge.ThreeWay("run.go", b, o, t)
	return check(uc.Conflicts == 0 && strings.Contains(uc.Merged, "a := 10") && strings.Contains(uc.Merged, "c := 30"), "inner disjoint function body merge failed")
}

func t09() error {
	b := "package p\n\nfunc Rate() int {\n\treturn 10\n}\n"
	o := "package p\n\nfunc Rate() int {\n\treturn 20\n}\n"
	t := "package p\n\nfunc Rate() int {\n\treturn 30\n}\n"
	uc := merge.ThreeWay("rate.go", b, o, t)
	return check(uc.Conflicts == 1 && strings.Contains(uc.Merged, "<<<<<<<"), "true overlapping statement conflict must fail safely")
}

func t10() error {
	b := "package p\n\nfunc Base() {}\n"
	o := b + "\nfunc Helper() int { return 1 }\n"
	t := b + "\nfunc Helper() int { return 2 }\n"
	uc := merge.ThreeWay("h.go", b, o, t)
	return check(uc.Conflicts == 1, "conflicting brand-new declarations with same name must conflict")
}

func t11() error {
	b := `{"name":"app","keywords":["cli"],"deps":{"a":"1"}}`
	o := `{"name":"app","keywords":["cli","go"],"deps":{"a":"1","b":"2"}}`
	t := `{"name":"app","keywords":["cli","mcp"],"deps":{"a":"1","c":"3"}}`
	uc := merge.ThreeWay("package.json", b, o, t)
	return check(uc.Conflicts == 0 && strings.Contains(uc.Merged, `"b": "2"`) && strings.Contains(uc.Merged, `"c": "3"`) && strings.Contains(uc.Merged, `"go"`) && strings.Contains(uc.Merged, `"mcp"`), "JSON AST merge failed")
}

func t12() error {
	b := `{"timeout":30}`
	o := `{"timeout":60}`
	t := `{"timeout":90}`
	uc := merge.ThreeWay("cfg.json", b, o, t)
	return check(uc.Conflicts > 0, "JSON conflicting scalar must not silently merge")
}

func t13() error {
	b := "[dependencies]\nbase = \"1.0\"\n"
	o := "[dependencies]\nbase = \"1.0\"\nserde = \"1.0\"\n"
	t := "[dependencies]\nbase = \"1.0\"\ntokio = \"1.0\"\n"
	uc := merge.ThreeWay("Cargo.toml", b, o, t)
	return check(uc.Conflicts == 0 && strings.Contains(uc.Merged, "serde") && strings.Contains(uc.Merged, "tokio"), "Cargo.toml concurrent deps failed")
}

func t14() error {
	b := "PORT=8080\n"
	o := "PORT=8080\nLOG_LEVEL=debug\n"
	t := "PORT=8080\nMETRICS=true\n"
	uc := merge.ThreeWay(".env.example", b, o, t)
	bad := merge.ThreeWay(".env.example", b, "PORT=9000\n", "PORT=9001\n")
	return check(uc.Conflicts == 0 && strings.Contains(uc.Merged, "METRICS=true") && bad.Conflicts == 1, ".env merge failed")
}

func t15() error {
	b := "| Name | Lang |\n| --- | --- |\n| core | Go |\n"
	o := b + "| counterex | Rust |\n"
	t := b + "| unclash | Go |\n"
	uc := merge.ThreeWay("README.md", b, o, t)
	return check(uc.Conflicts == 0 && strings.Contains(uc.Merged, "counterex") && strings.Contains(uc.Merged, "unclash"), "Markdown table commutative merge failed")
}

func t16() error {
	base := map[string]string{
		"auth.go":   "package p\n\nfunc Verify(tok string) bool { return true }\n",
		"routes.go": "package p\n\nfunc Home() {}\n",
	}
	a := map[string]string{
		"auth.go":   "package p\n\nfunc Verify(tok string, strict bool) bool { return strict }\n",
		"routes.go": base["routes.go"],
	}
	b := map[string]string{
		"auth.go":   base["auth.go"],
		"routes.go": "package p\n\nfunc Home() {}\n\nfunc Admin(t string) bool { return Verify(t) }\n",
	}
	rep := semantic.CheckSnapshots("base", "feat-auth", "feat-admin", base, a, b)
	return check(len(rep.Findings) == 1 && rep.Findings[0].RuleID == "CLASH-SIG-DRIFT", "expected CLASH-SIG-DRIFT")
}

func t17() error {
	base := map[string]string{"main.go": "package p\n"}
	a := map[string]string{
		"main.go":               "package p\n",
		"a.go":                  "package p\nfunc InitCache() {}\nfunc r() { mux.HandleFunc(\"/api/v1/items\", h) }\n",
		"migrations/0042_a.sql": "CREATE TABLE a (id INT);",
	}
	b := map[string]string{
		"main.go":               "package p\n",
		"b.go":                  "package p\nfunc InitCache() {}\nfunc r2() { mux.HandleFunc(\"/api/v1/items\", h2) }\n",
		"migrations/0042_b.sql": "CREATE TABLE b (id INT);",
	}
	rep := semantic.CheckSnapshots("base", "branchA", "branchB", base, a, b)
	return check(len(rep.Findings) == 3, fmt.Sprintf("expected 3 CLASH-DUP-DEF findings, got %d", len(rep.Findings)))
}

func t18() error {
	base := map[string]string{
		"util.ts": "export function formatDate(d: string) { return d; }\n",
		"view.ts": "export function render() { return ''; }\n",
	}
	a := map[string]string{
		"util.ts": "export function parseDate(d: string) { return d; }\n",
		"view.ts": base["view.ts"],
	}
	b := map[string]string{
		"util.ts": base["util.ts"],
		"view.ts": "import { formatDate } from \"./util\";\nexport function render() { return ''; }\n",
	}
	rep := semantic.CheckSnapshots("base", "refactor", "ui", base, a, b)
	return check(len(rep.Findings) == 1 && rep.Findings[0].RuleID == "CLASH-IMPORT-REMOVED", "expected CLASH-IMPORT-REMOVED")
}

func makeTempGitRepo() (string, error) {
	dir, err := os.MkdirTemp("", "unclash-git-*")
	if err != nil {
		return "", err
	}
	run := func(args ...string) error {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid",
		)
		return cmd.Run()
	}
	if err := run("init", "-b", "main"); err != nil {
		return "", err
	}
	_ = os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package app\n\nfunc Check(id string) bool { return true }\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "api.go"), []byte("package app\n\nfunc Health() bool { return true }\n"), 0644)
	if err := run("add", "-A"); err != nil {
		return "", err
	}
	if err := run("commit", "-m", "base"); err != nil {
		return "", err
	}
	// Branch A changes Check signature & adds func A
	_ = run("checkout", "-b", "agent-a")
	_ = os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package app\n\nfunc Check(id string, role string) bool { return role != \"\" }\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "api.go"), []byte("package app\n\nfunc Health() bool { return true }\n\nfunc AgentA() {}\n"), 0644)
	_ = run("commit", "-am", "agent-a")

	// Branch B calls old Check(id) & adds func B
	_ = run("checkout", "main")
	_ = run("checkout", "-b", "agent-b")
	_ = os.WriteFile(filepath.Join(dir, "api.go"), []byte("package app\n\nfunc Health() bool { return true }\n\nfunc AgentB(id string) bool { return Check(id) }\n"), 0644)
	_ = run("commit", "-am", "agent-b")
	return dir, nil
}

func t19() error {
	dir, err := makeTempGitRepo()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	rep, err := semantic.CheckGitBranches(dir, "agent-a", "agent-b", "")
	if err != nil {
		return err
	}
	return check(len(rep.Findings) == 1 && rep.Findings[0].RuleID == "CLASH-SIG-DRIFT", "git branch semantic check failed")
}

func t20() error {
	dir, err := makeTempGitRepo()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	mat, err := fleet.ComputeMatrix(dir, []string{"main", "agent-a", "agent-b"})
	if err != nil {
		return err
	}
	return check(mat.TotalDiff3Conflicts >= 1 && mat.TotalUnclashConfl == 0 && mat.TotalSemanticClash == 1 && len(mat.RecommendedOrder) == 3,
		fmt.Sprintf("matrix expected diff3>=1 unclash=0 semantic=1, got %+v", mat))
}

func t21() error {
	dir, err := os.MkdirTemp("", "unclash-lease-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	_, c1, err := fleet.ClaimLease(dir, "codex-1", "src/auth.rs#verify", 5*time.Minute)
	if err != nil || c1 != nil {
		return fmt.Errorf("initial claim failed")
	}
	// Disjoint symbol in same file succeeds!
	_, c2, err := fleet.ClaimLease(dir, "claude-2", "src/auth.rs#logout", 5*time.Minute)
	if err != nil || c2 != nil {
		return fmt.Errorf("disjoint symbol claim should succeed")
	}
	// Whole-file claim by another agent overlaps!
	_, c3, err := fleet.ClaimLease(dir, "cursor-3", "src/auth.rs", 5*time.Minute)
	if err != nil || c3 == nil {
		return fmt.Errorf("overlapping file lease must conflict")
	}
	n, err := fleet.ReleaseLease(dir, "codex-1", "*")
	if err != nil || n != 1 {
		return fmt.Errorf("release failed")
	}
	return nil
}

func t22() error {
	dir, err := makeTempGitRepo()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if _, err := fleet.InstallGitDriver(dir, false, false); err != nil {
		return err
	}
	attr, err := os.ReadFile(filepath.Join(dir, ".gitattributes"))
	if err != nil || !strings.Contains(string(attr), "merge=unclash") {
		return fmt.Errorf("missing .gitattributes entry")
	}
	if _, err := fleet.InstallGitDriver(dir, false, true); err != nil {
		return err
	}
	attr2, _ := os.ReadFile(filepath.Join(dir, ".gitattributes"))
	return check(!strings.Contains(string(attr2), "merge=unclash"), "uninstall did not clean .gitattributes")
}

func t23() error {
	s := bench.Run100()
	return check(
		s.CommutativeTotal == 60 && s.UnclashClean == 60 &&
			s.Diff3FalseConflicts == 60 &&
			s.TrueConflictTotal == 20 && s.UnclashSafeRefusals == 20 &&
			s.SemanticTotal == 20 && s.Diff3SemanticCaught == 0 && s.UnclashSemanticHit == 20,
		fmt.Sprintf("100-scenario benchmark mismatch: %+v", s),
	)
}

func t24() error {
	rep := &semantic.CheckReport{
		BaseRef: "abcdef1234",
		BranchA: "feat-a",
		BranchB: "feat-b",
		Findings: []semantic.Finding{{
			RuleID:    "CLASH-SIG-DRIFT",
			Severity:  semantic.SevCritical,
			Symbol:    "Verify",
			SideAFile: "auth.go:3",
			SideBFile: "api.go:9",
			Title:     "Signature drift",
		}},
	}
	sarif := report.FormatCheckSARIF(rep, "1.0.0")
	pr := report.FormatCheckPRComment(rep)
	html := report.RenderMatrixHTML(&fleet.MatrixReport{
		Branches:         []string{"a", "b"},
		RecommendedOrder: []string{"a", "b"},
	})
	r1, ok1 := mcp.HandleRequest("1.0.0", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	r2, ok2 := mcp.HandleRequest("1.0.0", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	r3, ok3 := mcp.HandleRequest("1.0.0", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"unclash_merge","arguments":{"filepath":"Cargo.toml","base":"[deps]\na = \"1\"\n","ours":"[deps]\na = \"1\"\nb = \"2\"\n","theirs":"[deps]\na = \"1\"\nc = \"3\"\n"}}}`)
	return check(
		strings.Contains(sarif, "sarif-2.1.0.json") &&
			strings.Contains(pr, "<!-- unclash-pr-comment -->") &&
			strings.Contains(html, "Recommended Merge Order") &&
			ok1 && strings.Contains(r1, "serverInfo") &&
			ok2 && strings.Contains(r2, "unclash_lease") &&
			ok3 && strings.Contains(r3, `\"conflicts\": 0`),
		"reports or MCP roundtrip failed",
	)
}
