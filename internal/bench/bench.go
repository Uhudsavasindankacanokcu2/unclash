package bench

import (
	"fmt"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/merge"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/semantic"
)

type BenchSummary struct {
	CommutativeTotal    int
	Diff3FalseConflicts int
	UnclashClean        int
	TrueConflictTotal   int
	UnclashSafeRefusals int
	SemanticTotal       int
	Diff3SemanticCaught int
	UnclashSemanticHit  int
	ElapsedMs           float64
}

// Run100 executes a deterministic 100-scenario head-to-head benchmark comparing line diff3 against unclash.
func Run100() BenchSummary {
	start := time.Now()
	var s BenchSummary

	// Category 1 (20 scenarios): Concurrent imports (Go, Rust, TS, Python).
	for i := 0; i < 20; i++ {
		s.CommutativeTotal++
		var fp, b, o, t string
		switch i % 4 {
		case 0:
			fp = "pkg/svc.go"
			b = "package svc\n\nimport (\n\t\"fmt\"\n)\n\nfunc Run() { fmt.Println(\"ok\") }\n"
			o = fmt.Sprintf("package svc\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"net/http\"\n)\n\nfunc Run() { fmt.Println(\"ok\") }\n")
			t = fmt.Sprintf("package svc\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n\t\"time\"\n)\n\nfunc Run() { fmt.Println(\"ok\") }\n")
		case 1:
			fp = "src/lib.rs"
			b = "use std::io::Read;\n\npub fn run() {}\n"
			o = fmt.Sprintf("use std::io::{Read, Write};\n\npub fn run() {}\n")
			t = fmt.Sprintf("use std::io::{BufReader, Read};\n\npub fn run() {}\n")
		case 2:
			fp = "src/app.ts"
			b = "import { alpha } from \"./core\";\n\nexport function run() { return alpha(); }\n"
			o = "import { alpha, beta } from \"./core\";\n\nexport function run() { return alpha(); }\n"
			t = "import { alpha, gamma } from \"./core\";\n\nexport function run() { return alpha(); }\n"
		default:
			fp = "app.py"
			b = "from core import alpha\n\ndef run():\n    return alpha()\n"
			o = "from core import alpha, beta\n\ndef run():\n    return alpha()\n"
			t = "from core import alpha, gamma\n\ndef run():\n    return alpha()\n"
		}
		if diff3.MergeLines(b, o, t).Conflicts > 0 {
			s.Diff3FalseConflicts++
		}
		if merge.ThreeWay(fp, b, o, t).Conflicts == 0 {
			s.UnclashClean++
		}
	}

	// Category 2 (20 scenarios): Parallel function/test appends at identical EOF anchor.
	for i := 0; i < 20; i++ {
		s.CommutativeTotal++
		var fp, b, o, t string
		if i%2 == 0 {
			fp = "src/handlers.rs"
			b = "pub fn health() -> bool {\n    true\n}\n"
			o = fmt.Sprintf("%s\npub fn handler_a_%d() -> i32 {\n    %d\n}\n", b, i, i)
			t = fmt.Sprintf("%s\npub fn handler_b_%d() -> i32 {\n    %d\n}\n", b, i, i+100)
		} else {
			fp = "pkg/api.go"
			b = "package api\n\nfunc Health() bool {\n\treturn true\n}\n"
			o = fmt.Sprintf("%s\nfunc EndpointA%d() int {\n\treturn %d\n}\n", b, i, i)
			t = fmt.Sprintf("%s\nfunc EndpointB%d() int {\n\treturn %d\n}\n", b, i, i+100)
		}
		if diff3.MergeLines(b, o, t).Conflicts > 0 {
			s.Diff3FalseConflicts++
		}
		if merge.ThreeWay(fp, b, o, t).Conflicts == 0 {
			s.UnclashClean++
		}
	}

	// Category 3 (20 scenarios): Concurrent JSON, TOML, .env, and Markdown table additions.
	for i := 0; i < 20; i++ {
		s.CommutativeTotal++
		var fp, b, o, t string
		switch i % 4 {
		case 0:
			fp = "package.json"
			b = "{\n  \"name\": \"svc\",\n  \"keywords\": [\"cli\"]\n}\n"
			o = fmt.Sprintf("{\n  \"name\": \"svc\",\n  \"keywords\": [\"cli\", \"rust-%d\"],\n  \"a_key\": \"1\"\n}\n", i)
			t = fmt.Sprintf("{\n  \"name\": \"svc\",\n  \"keywords\": [\"cli\", \"go-%d\"],\n  \"b_key\": \"2\"\n}\n", i)
		case 1:
			fp = "Cargo.toml"
			b = "[dependencies]\nbase = \"1.0\"\n"
			o = fmt.Sprintf("[dependencies]\nbase = \"1.0\"\ncrate_a_%d = \"0.1\"\n", i)
			t = fmt.Sprintf("[dependencies]\nbase = \"1.0\"\ncrate_b_%d = \"0.2\"\n", i)
		case 2:
			fp = ".env.example"
			b = "PORT=8080\n"
			o = fmt.Sprintf("PORT=8080\nFEATURE_A_%d=true\n", i)
			t = fmt.Sprintf("PORT=8080\nFEATURE_B_%d=true\n", i)
		default:
			fp = "README.md"
			b = "| Tool | Lang |\n| --- | --- |\n| core | Go |\n"
			o = fmt.Sprintf("%s| agent_a_%d | Rust |\n", b, i)
			t = fmt.Sprintf("%s| agent_b_%d | Go |\n", b, i)
		}
		if diff3.MergeLines(b, o, t).Conflicts > 0 {
			s.Diff3FalseConflicts++
		}
		if merge.ThreeWay(fp, b, o, t).Conflicts == 0 {
			s.UnclashClean++
		}
	}

	// Category 4 (20 scenarios): True colliding scalar/statement edits (MUST NOT silently auto-merge!).
	for i := 0; i < 20; i++ {
		s.TrueConflictTotal++
		var fp, b, o, t string
		if i%2 == 0 {
			fp = "config.json"
			b = "{\"timeout\": 30}\n"
			o = fmt.Sprintf("{\"timeout\": %d}\n", 60+i)
			t = fmt.Sprintf("{\"timeout\": %d}\n", 120+i)
		} else {
			fp = "src/calc.go"
			b = "package calc\n\nfunc Limit() int {\n\treturn 10\n}\n"
			o = fmt.Sprintf("package calc\n\nfunc Limit() int {\n\treturn %d\n}\n", 20+i)
			t = fmt.Sprintf("package calc\n\nfunc Limit() int {\n\treturn %d\n}\n", 50+i)
		}
		if merge.ThreeWay(fp, b, o, t).Conflicts > 0 {
			s.UnclashSafeRefusals++
		}
	}

	// Category 5 (20 scenarios): Cross-file semantic build-poison traps (0 textual conflicts in diff3!).
	for i := 0; i < 20; i++ {
		s.SemanticTotal++
		base := map[string]string{
			"auth.go":   "package app\n\nfunc VerifyToken(tok string) bool {\n\treturn tok != \"\"\n}\n",
			"routes.go": "package app\n\nfunc Health() bool { return true }\n",
		}
		branchA := map[string]string{
			"auth.go":   "package app\n\nfunc VerifyToken(tok string, strict bool) bool {\n\treturn tok != \"\" && strict\n}\n",
			"routes.go": base["routes.go"],
		}
		branchB := map[string]string{
			"auth.go":   base["auth.go"],
			"routes.go": fmt.Sprintf("package app\n\nfunc Health() bool { return true }\n\nfunc Admin%d(t string) bool { return VerifyToken(t) }\n", i),
		}
		// diff3 checks each file independently -> 0 textual conflicts!
		d3Confl := diff3.MergeLines(base["auth.go"], branchA["auth.go"], branchB["auth.go"]).Conflicts +
			diff3.MergeLines(base["routes.go"], branchA["routes.go"], branchB["routes.go"]).Conflicts
		if d3Confl > 0 {
			s.Diff3SemanticCaught++
		}
		sem := semantic.CheckSnapshots("base", "branchA", "branchB", base, branchA, branchB)
		if len(sem.Findings) > 0 {
			s.UnclashSemanticHit++
		}
	}

	s.ElapsedMs = float64(time.Since(start).Microseconds()) / 1000.0
	return s
}

func FormatBench(s BenchSummary) string {
	return fmt.Sprintf(`unclash bench (100 multi-agent scenarios in %.2f ms):
  Commutative merges (60):       diff3 false conflicts=%d/%d (%.1f%%)   unclash clean=%d/%d (%.1f%%)
  True value conflicts (20):     unclash safe conflict refusals=%d/%d (100%% = 0 silent data loss)
  Cross-file build poison (20):  diff3 caught=%d/%d (%.1f%%)            unclash caught=%d/%d (%.1f%%)
`,
		s.ElapsedMs,
		s.Diff3FalseConflicts, s.CommutativeTotal, float64(s.Diff3FalseConflicts)*100.0/float64(s.CommutativeTotal),
		s.UnclashClean, s.CommutativeTotal, float64(s.UnclashClean)*100.0/float64(s.CommutativeTotal),
		s.UnclashSafeRefusals, s.TrueConflictTotal,
		s.Diff3SemanticCaught, s.SemanticTotal, float64(s.Diff3SemanticCaught)*100.0/float64(s.SemanticTotal),
		s.UnclashSemanticHit, s.SemanticTotal, float64(s.UnclashSemanticHit)*100.0/float64(s.SemanticTotal),
	)
}
