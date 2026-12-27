package semantic

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type Severity string

const (
	SevCritical Severity = "critical"
	SevHigh     Severity = "high"
	SevMedium   Severity = "medium"
)

type Finding struct {
	RuleID      string   `json:"rule_id"`
	Severity    Severity `json:"severity"`
	Symbol      string   `json:"symbol"`
	SideAFile   string   `json:"side_a_file"`
	SideBFile   string   `json:"side_b_file"`
	Title       string   `json:"title"`
	Detail      string   `json:"detail"`
	Remediation string   `json:"remediation"`
}

type CheckReport struct {
	BaseRef  string    `json:"base_ref"`
	BranchA  string    `json:"branch_a"`
	BranchB  string    `json:"branch_b"`
	Findings []Finding `json:"findings"`
}

type symDef struct {
	name    string
	kind    string
	arity   int // -1 for non-callable
	file    string
	line    int
	sigHash string
}

type callRef struct {
	name string
	file string
	line int
}

type snapshotIndex struct {
	defs       map[string]symDef // symbol -> def
	routes     map[string]string // "METHOD /path" -> file
	migrations map[string]string // numeric prefix "0042" -> file
	calls      map[string][]callRef
	imports    map[string][]callRef
}

// CheckSnapshots compares two divergent repository snapshots (ours, theirs) against a common base
// to catch cross-file semantic build-poison bugs that textual `git merge` merges silently.
func CheckSnapshots(baseRef, branchA, branchB string, baseFiles, aFiles, bFiles map[string]string) *CheckReport {
	baseIdx := indexSnapshot(baseFiles)
	aIdx := indexSnapshot(aFiles)
	bIdx := indexSnapshot(bFiles)

	rep := &CheckReport{
		BaseRef:  baseRef,
		BranchA:  branchA,
		BranchB:  branchB,
		Findings: []Finding{},
	}

	// Direction 1: A mutates/deletes a symbol, B introduces new call or import to it.
	checkDirectional(branchA, branchB, baseIdx, aIdx, bIdx, &rep.Findings)
	// Direction 2: B mutates/deletes a symbol, A introduces new call or import to it.
	checkDirectional(branchB, branchA, baseIdx, bIdx, aIdx, &rep.Findings)

	// Duplicate global definitions introduced independently by both branches in different files.
	for sym, defA := range aIdx.defs {
		if _, existed := baseIdx.defs[sym]; existed {
			continue
		}
		if defB, ok := bIdx.defs[sym]; ok && defA.file != defB.file {
			rep.Findings = append(rep.Findings, Finding{
				RuleID:      "CLASH-DUP-DEF",
				Severity:    SevCritical,
				Symbol:      sym,
				SideAFile:   fmt.Sprintf("%s:%d", defA.file, defA.line),
				SideBFile:   fmt.Sprintf("%s:%d", defB.file, defB.line),
				Title:       fmt.Sprintf("Duplicate symbol '%s' added independently in two different files", sym),
				Detail:      fmt.Sprintf("%s defines %s '%s' in %s:%d while %s defines it in %s:%d; git merge succeeds textually then fails compilation.", branchA, defA.kind, sym, defA.file, defA.line, branchB, defB.file, defB.line),
				Remediation: "Rename one definition or consolidate both into a shared module before merging.",
			})
		}
	}

	// Duplicate HTTP route registrations introduced independently by both branches.
	for route, fileA := range aIdx.routes {
		if _, existed := baseIdx.routes[route]; existed {
			continue
		}
		if fileB, ok := bIdx.routes[route]; ok && fileA != fileB {
			rep.Findings = append(rep.Findings, Finding{
				RuleID:      "CLASH-DUP-DEF",
				Severity:    SevCritical,
				Symbol:      route,
				SideAFile:   fileA,
				SideBFile:   fileB,
				Title:       fmt.Sprintf("Duplicate HTTP route '%s' registered on both branches", route),
				Detail:      fmt.Sprintf("%s registers '%s' in %s while %s registers the same route in %s.", branchA, route, fileA, branchB, fileB),
				Remediation: "Deduplicate or namespace the HTTP route before merging.",
			})
		}
	}

	// Colliding numbered SQL migration prefixes (e.g. 0042_add_users.sql vs 0042_add_orders.sql).
	for prefix, fileA := range aIdx.migrations {
		if _, existed := baseIdx.migrations[prefix]; existed {
			continue
		}
		if fileB, ok := bIdx.migrations[prefix]; ok && fileA != fileB {
			rep.Findings = append(rep.Findings, Finding{
				RuleID:      "CLASH-DUP-DEF",
				Severity:    SevCritical,
				Symbol:      "migration_" + prefix,
				SideAFile:   fileA,
				SideBFile:   fileB,
				Title:       fmt.Sprintf("Colliding SQL migration sequence '%s' added on both branches", prefix),
				Detail:      fmt.Sprintf("%s adds %s while %s adds %s with the same migration version prefix.", branchA, fileA, branchB, fileB),
				Remediation: "Renumber one migration file to the next sequential version before merging.",
			})
		}
	}

	sort.Slice(rep.Findings, func(i, j int) bool {
		if rep.Findings[i].Severity != rep.Findings[j].Severity {
			return sevRank(rep.Findings[i].Severity) > sevRank(rep.Findings[j].Severity)
		}
		if rep.Findings[i].RuleID != rep.Findings[j].RuleID {
			return rep.Findings[i].RuleID < rep.Findings[j].RuleID
		}
		return rep.Findings[i].Symbol < rep.Findings[j].Symbol
	})
	return rep
}

func checkDirectional(mutBranch, callBranch string, baseIdx, mutIdx, callIdx *snapshotIndex, out *[]Finding) {
	for sym, bDef := range baseIdx.defs {
		mDef, stillExists := mutIdx.defs[sym]
		deleted := !stillExists
		sigChanged := stillExists && (bDef.arity != mDef.arity || bDef.sigHash != mDef.sigHash)
		if !deleted && !sigChanged {
			continue
		}

		// Find NEW call sites added by callBranch that were not present in base.
		baseCalls := countCallsByFile(baseIdx.calls[sym])
		for _, cr := range callIdx.calls[sym] {
			if cr.file == bDef.file {
				continue // same-file textual conflict handled by merge driver
			}
			if baseCalls[cr.file] > 0 {
				baseCalls[cr.file]--
				continue
			}
			reason := fmt.Sprintf("deleted '%s'", sym)
			if sigChanged {
				reason = fmt.Sprintf("changed '%s' arity/signature (%d -> %d args)", sym, bDef.arity, mDef.arity)
			}
			*out = append(*out, Finding{
				RuleID:      "CLASH-SIG-DRIFT",
				Severity:    SevCritical,
				Symbol:      sym,
				SideAFile:   fmt.Sprintf("%s:%d", bDef.file, bDef.line),
				SideBFile:   fmt.Sprintf("%s:%d", cr.file, cr.line),
				Title:       fmt.Sprintf("Silent build poison: %s %s while %s added a new call in %s", mutBranch, reason, callBranch, cr.file),
				Detail:      fmt.Sprintf("Git merges these two files with 0 textual conflicts, but %s:%d calls '%s' against the pre-change signature from %s.", cr.file, cr.line, sym, bDef.file),
				Remediation: fmt.Sprintf("Rebase %s onto %s and update call site %s:%d to match the new signature.", callBranch, mutBranch, cr.file, cr.line),
			})
			break
		}

		// Find NEW imports of a deleted symbol on callBranch.
		if deleted {
			baseImps := countCallsByFile(baseIdx.imports[sym])
			for _, ir := range callIdx.imports[sym] {
				if baseImps[ir.file] > 0 {
					baseImps[ir.file]--
					continue
				}
				*out = append(*out, Finding{
					RuleID:      "CLASH-IMPORT-REMOVED",
					Severity:    SevHigh,
					Symbol:      sym,
					SideAFile:   fmt.Sprintf("%s:%d", bDef.file, bDef.line),
					SideBFile:   fmt.Sprintf("%s:%d", ir.file, ir.line),
					Title:       fmt.Sprintf("Removed symbol '%s' on %s is newly imported by %s", sym, mutBranch, callBranch),
					Detail:      fmt.Sprintf("%s removed '%s' from %s while %s added an import of '%s' in %s:%d.", mutBranch, sym, bDef.file, callBranch, sym, ir.file, ir.line),
					Remediation: fmt.Sprintf("Update imports in %s:%d or retain a deprecated alias for '%s'.", ir.file, ir.line, sym),
				})
				break
			}
		}
	}
}

func countCallsByFile(refs []callRef) map[string]int {
	m := make(map[string]int)
	for _, r := range refs {
		m[r.file]++
	}
	return m
}

func indexSnapshot(files map[string]string) *snapshotIndex {
	idx := &snapshotIndex{
		defs:       make(map[string]symDef),
		routes:     make(map[string]string),
		migrations: make(map[string]string),
		calls:      make(map[string][]callRef),
		imports:    make(map[string][]callRef),
	}

	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, p := range paths {
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".sql" {
			base := filepath.Base(p)
			if pref := leadingDigits(base); len(pref) >= 3 {
				idx.migrations[pref] = p
			}
			continue
		}
		if !isCodeFile(ext) {
			continue
		}
		content := files[p]
		lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
		for i, raw := range lines {
			ln := i + 1
			trim := strings.TrimSpace(raw)
			if trim == "" || strings.HasPrefix(trim, "//") || strings.HasPrefix(trim, "#") {
				continue
			}

			// Extract top-level definitions.
			defName := ""
			if d, ok := parseDef(ext, p, ln, trim); ok {
				idx.defs[d.name] = d
				defName = d.name
			}

			// Extract HTTP routes (e.g. GET("/api/...", HandleFunc("/v1/..."))
			if route := extractRoute(trim); route != "" {
				idx.routes[route] = p
			}

			// Extract imports of named symbols.
			for _, sym := range extractImportedSymbols(ext, trim) {
				idx.imports[sym] = append(idx.imports[sym], callRef{name: sym, file: p, line: ln})
			}

			// Extract function/method call sites (for single-line definitions, scan only the body after '{').
			callSrc := trim
			if defName != "" {
				if lb := strings.Index(trim, "{"); lb >= 0 {
					callSrc = trim[lb+1:]
				} else {
					callSrc = ""
				}
			}
			for _, cname := range extractCalls(callSrc) {
				idx.calls[cname] = append(idx.calls[cname], callRef{name: cname, file: p, line: ln})
			}
		}
	}
	return idx
}

func parseDef(ext, file string, line int, trim string) (symDef, bool) {
	switch ext {
	case ".go":
		if strings.HasPrefix(trim, "func ") {
			rest := strings.TrimSpace(strings.TrimPrefix(trim, "func "))
			if strings.HasPrefix(rest, "(") {
				if rp := strings.Index(rest, ")"); rp > 0 {
					rest = strings.TrimSpace(rest[rp+1:])
				}
			}
			name, args, ok := parseNameAndArgs(rest)
			if ok && name != "main" && name != "init" {
				return symDef{name: name, kind: "func", arity: countParams(args), file: file, line: line, sigHash: normalizeSig(args)}, true
			}
		}
	case ".rs":
		s := trim
		for _, pref := range []string{"pub(crate) ", "pub ", "async ", "unsafe "} {
			s = strings.TrimPrefix(s, pref)
		}
		if strings.HasPrefix(s, "fn ") {
			name, args, ok := parseNameAndArgs(strings.TrimPrefix(s, "fn "))
			if ok && name != "main" {
				return symDef{name: name, kind: "fn", arity: countParams(args), file: file, line: line, sigHash: normalizeSig(args)}, true
			}
		}
	case ".ts", ".tsx", ".js", ".jsx":
		s := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(trim, "export default "), "export "), "async ")
		if strings.HasPrefix(s, "function ") {
			name, args, ok := parseNameAndArgs(strings.TrimPrefix(s, "function "))
			if ok {
				return symDef{name: name, kind: "function", arity: countParams(args), file: file, line: line, sigHash: normalizeSig(args)}, true
			}
		}
	case ".py":
		s := strings.TrimPrefix(trim, "async ")
		if strings.HasPrefix(s, "def ") {
			name, args, ok := parseNameAndArgs(strings.TrimPrefix(s, "def "))
			if ok && !strings.HasPrefix(name, "__") {
				return symDef{name: name, kind: "def", arity: countParams(args), file: file, line: line, sigHash: normalizeSig(args)}, true
			}
		}
	}
	return symDef{}, false
}

func parseNameAndArgs(rest string) (string, string, bool) {
	lp := strings.Index(rest, "(")
	if lp <= 0 {
		return "", "", false
	}
	name := strings.TrimSpace(rest[:lp])
	// Strip generic parameters like foo<T>
	if lt := strings.Index(name, "<"); lt > 0 {
		name = strings.TrimSpace(name[:lt])
	}
	if lb := strings.Index(name, "["); lb > 0 {
		name = strings.TrimSpace(name[:lb])
	}
	if !isIdent(name) {
		return "", "", false
	}
	rp := strings.Index(rest[lp+1:], ")")
	if rp < 0 {
		return name, "", true
	}
	return name, strings.TrimSpace(rest[lp+1 : lp+1+rp]), true
}

func countParams(args string) int {
	args = strings.TrimSpace(args)
	if args == "" {
		return 0
	}
	depth := 0
	count := 1
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case '(', '[', '<', '{':
			depth++
		case ')', ']', '>', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				count++
			}
		}
	}
	return count
}

func normalizeSig(args string) string {
	return strings.Join(strings.Fields(args), " ")
}

func extractCalls(line string) []string {
	var out []string
	seen := make(map[string]bool)
	for i := 0; i < len(line); i++ {
		if line[i] != '(' || i == 0 {
			continue
		}
		j := i - 1
		for j >= 0 && isIdentChar(line[j]) {
			j--
		}
		name := line[j+1 : i]
		if len(name) < 2 || isKeyword(name) || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func extractImportedSymbols(ext, trim string) []string {
	var out []string
	switch ext {
	case ".ts", ".tsx", ".js", ".jsx":
		if strings.HasPrefix(trim, "import ") {
			lb, rb := strings.Index(trim, "{"), strings.Index(trim, "}")
			if lb > 0 && rb > lb {
				for _, item := range strings.Split(trim[lb+1:rb], ",") {
					item = strings.TrimSpace(strings.Split(strings.TrimSpace(item), " as ")[0])
					if isIdent(item) {
						out = append(out, item)
					}
				}
			}
		}
	case ".rs":
		if strings.HasPrefix(trim, "use ") {
			body := strings.TrimSuffix(strings.TrimPrefix(trim, "use "), ";")
			if lb, rb := strings.Index(body, "{"), strings.LastIndex(body, "}"); lb > 0 && rb > lb {
				for _, item := range strings.Split(body[lb+1:rb], ",") {
					item = strings.TrimSpace(item)
					if isIdent(item) {
						out = append(out, item)
					}
				}
			} else if idx := strings.LastIndex(body, "::"); idx > 0 {
				item := strings.TrimSpace(body[idx+2:])
				if isIdent(item) {
					out = append(out, item)
				}
			}
		}
	case ".py":
		if strings.HasPrefix(trim, "from ") && strings.Contains(trim, " import ") {
			parts := strings.SplitN(trim, " import ", 2)
			for _, item := range strings.Split(parts[1], ",") {
				item = strings.TrimSpace(strings.Split(strings.TrimSpace(item), " as ")[0])
				if isIdent(item) {
					out = append(out, item)
				}
			}
		}
	}
	return out
}

func extractRoute(line string) string {
	for _, pat := range []string{`HandleFunc("`, `.Get("`, `.Post("`, `.Put("`, `.Delete("`, `.GET("`, `.POST("`, `route("`, `@app.get("`, `@app.post("`} {
		if idx := strings.Index(line, pat); idx >= 0 {
			rest := line[idx+len(pat):]
			if q := strings.Index(rest, `"`); q > 0 {
				path := rest[:q]
				if strings.HasPrefix(path, "/") {
					return strings.ToUpper(strings.Trim(pat, `.@("`)) + " " + path
				}
			}
		}
	}
	return ""
}

// CheckGitBranches loads base = git merge-base(branchA, branchB) and compares both branches semantically.
func CheckGitBranches(repoDir, branchA, branchB, explicitBase string) (*CheckReport, error) {
	base := explicitBase
	if base == "" {
		b, err := gitOut(repoDir, "merge-base", branchA, branchB)
		if err != nil {
			return nil, fmt.Errorf("git merge-base %s %s: %w", branchA, branchB, err)
		}
		base = strings.TrimSpace(b)
	}
	baseFiles, err := LoadGitTree(repoDir, base)
	if err != nil {
		return nil, err
	}
	aFiles, err := LoadGitTree(repoDir, branchA)
	if err != nil {
		return nil, err
	}
	bFiles, err := LoadGitTree(repoDir, branchB)
	if err != nil {
		return nil, err
	}
	return CheckSnapshots(base, branchA, branchB, baseFiles, aFiles, bFiles), nil
}

// LoadGitTree reads tracked text/code files from a git rev into memory.
func LoadGitTree(repoDir, rev string) (map[string]string, error) {
	out, err := gitOut(repoDir, "ls-tree", "-r", "--name-only", rev)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree %s: %w", rev, err)
	}
	files := make(map[string]string)
	for _, p := range strings.Split(strings.TrimSpace(out), "\n") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		bn := strings.ToLower(filepath.Base(p))
		if !isCodeFile(ext) && ext != ".sql" && ext != ".json" && ext != ".toml" && ext != ".md" && !strings.HasPrefix(bn, ".env") {
			continue
		}
		body, err := gitOut(repoDir, "show", rev+":"+p)
		if err == nil {
			files[p] = body
		}
	}
	return files, nil
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	b, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isCodeFile(ext string) bool {
	switch ext {
	case ".go", ".rs", ".ts", ".tsx", ".js", ".jsx", ".py", ".c", ".h", ".cc", ".cpp":
		return true
	default:
		return false
	}
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isIdentChar(s[i]) {
			return false
		}
	}
	return true
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isKeyword(s string) bool {
	switch s {
	case "if", "for", "while", "switch", "return", "func", "fn", "match", "catch", "sizeof", "len", "cap", "make", "new", "append", "print", "println", "fmt", "range":
		return true
	default:
		return false
	}
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

func sevRank(s Severity) int {
	switch s {
	case SevCritical:
		return 3
	case SevHigh:
		return 2
	default:
		return 1
	}
}
