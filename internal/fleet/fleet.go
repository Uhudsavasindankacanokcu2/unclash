package fleet

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/merge"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/semantic"
)

type PairReport struct {
	BranchA          string `json:"branch_a"`
	BranchB          string `json:"branch_b"`
	SharedFiles      int    `json:"shared_files"`
	Diff3Conflicts   int    `json:"diff3_conflicts"`
	UnclashConflicts int    `json:"unclash_conflicts"`
	SemanticClashes  int    `json:"semantic_clashes"`
	CommutativeSaved int    `json:"commutative_saved"`
	FrictionScore    int    `json:"friction_score"`
}

type MatrixReport struct {
	Branches            []string     `json:"branches"`
	Pairs               []PairReport `json:"pairs"`
	RecommendedOrder    []string     `json:"recommended_order"`
	TotalDiff3Conflicts int          `json:"total_diff3_conflicts"`
	TotalUnclashConfl   int          `json:"total_unclash_conflicts"`
	TotalSemanticClash  int          `json:"total_semantic_clashes"`
}

// ComputeMatrix builds an N x N pairwise conflict matrix across active branches and proposes a greedy minimum-friction merge order.
func ComputeMatrix(repoDir string, branches []string) (*MatrixReport, error) {
	if len(branches) == 0 {
		discovered, err := discoverBranches(repoDir)
		if err != nil {
			return nil, err
		}
		branches = discovered
	}
	if len(branches) < 2 {
		return nil, fmt.Errorf("need at least 2 branches to build a conflict matrix (found %d)", len(branches))
	}

	trees := make(map[string]map[string]string, len(branches))
	for _, br := range branches {
		t, err := semantic.LoadGitTree(repoDir, br)
		if err != nil {
			return nil, err
		}
		trees[br] = t
	}

	rep := &MatrixReport{
		Branches: branches,
		Pairs:    []PairReport{},
	}
	frictionByBranch := make(map[string]int, len(branches))

	for i := 0; i < len(branches); i++ {
		for j := i + 1; j < len(branches); j++ {
			a, b := branches[i], branches[j]
			baseOut, err := gitRun(repoDir, "merge-base", a, b)
			if err != nil {
				continue
			}
			baseRev := strings.TrimSpace(baseOut)
			baseTree, err := semantic.LoadGitTree(repoDir, baseRev)
			if err != nil {
				continue
			}

			aTree := trees[a]
			bTree := trees[b]
			allPaths := unionKeys(baseTree, aTree, bTree)
			pr := PairReport{BranchA: a, BranchB: b}

			for _, p := range allPaths {
				bv := baseTree[p]
				av := aTree[p]
				bv2 := bTree[p]
				if av == bv || bv2 == bv || av == bv2 {
					continue
				}
				pr.SharedFiles++
				d3 := diff3.MergeLines(bv, av, bv2)
				uc := merge.ThreeWay(p, bv, av, bv2)
				pr.Diff3Conflicts += d3.Conflicts
				pr.UnclashConflicts += uc.Conflicts
				if d3.Conflicts > uc.Conflicts {
					pr.CommutativeSaved += d3.Conflicts - uc.Conflicts
				}
			}

			sem := semantic.CheckSnapshots(baseRev, a, b, baseTree, aTree, bTree)
			pr.SemanticClashes = len(sem.Findings)
			pr.FrictionScore = pr.UnclashConflicts*3 + pr.SemanticClashes*5 + pr.SharedFiles

			frictionByBranch[a] += pr.FrictionScore
			frictionByBranch[b] += pr.FrictionScore
			rep.TotalDiff3Conflicts += pr.Diff3Conflicts
			rep.TotalUnclashConfl += pr.UnclashConflicts
			rep.TotalSemanticClash += pr.SemanticClashes
			rep.Pairs = append(rep.Pairs, pr)
		}
	}

	// Minimum-friction merge order: merge cleanest branches first to shrink conflict surface early.
	order := append([]string(nil), branches...)
	sort.SliceStable(order, func(i, j int) bool {
		if frictionByBranch[order[i]] != frictionByBranch[order[j]] {
			return frictionByBranch[order[i]] < frictionByBranch[order[j]]
		}
		return order[i] < order[j]
	})
	rep.RecommendedOrder = order
	return rep, nil
}

func discoverBranches(repoDir string) ([]string, error) {
	out, err := gitRun(repoDir, "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	var outList []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			outList = append(outList, line)
		}
	}
	return outList, nil
}

func unionKeys(maps ...map[string]string) []string {
	set := make(map[string]bool)
	for _, m := range maps {
		for k := range m {
			set[k] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// --- Atomic Cross-Worktree Footprint Leases ---

type Lease struct {
	Agent     string    `json:"agent"`
	Target    string    `json:"target"` // file or file#symbol
	PID       int       `json:"pid"`
	Worktree  string    `json:"worktree,omitempty"`
	ClaimedAt time.Time `json:"claimed_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type leaseStore struct {
	Leases []Lease `json:"leases"`
}

func leaseDir(repoDir string) (string, error) {
	out, err := gitRun(repoDir, "rev-parse", "--git-common-dir")
	if err != nil {
		// Fallback for non-git scratch directories.
		d := filepath.Join(repoDir, ".unclash")
		return d, os.MkdirAll(d, 0755)
	}
	common := strings.TrimSpace(out)
	if !filepath.IsAbs(common) {
		common = filepath.Join(repoDir, common)
	}
	d := filepath.Join(common, "unclash")
	return d, os.MkdirAll(d, 0755)
}

func withLeaseLock(dir string, fn func(store *leaseStore) error) error {
	lockPath := filepath.Join(dir, "leases.lock")
	dataPath := filepath.Join(dir, "leases.json")

	var lockFile *os.File
	var err error
	for attempt := 0; attempt < 25; attempt++ {
		lockFile, err = os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			break
		}
		// Break stale lock older than 10s.
		if fi, statErr := os.Stat(lockPath); statErr == nil && time.Since(fi.ModTime()) > 10*time.Second {
			_ = os.Remove(lockPath)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		return fmt.Errorf("acquire lease lock: %w", err)
	}
	defer func() {
		_ = lockFile.Close()
		_ = os.Remove(lockPath)
	}()

	var st leaseStore
	if raw, rerr := os.ReadFile(dataPath); rerr == nil {
		_ = json.Unmarshal(raw, &st)
	}
	// Prune expired leases automatically.
	now := time.Now().UTC()
	active := st.Leases[:0]
	for _, l := range st.Leases {
		if l.ExpiresAt.After(now) {
			active = append(active, l)
		}
	}
	st.Leases = active

	if err := fn(&st); err != nil {
		return err
	}

	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(dataPath, b, 0644)
}

func ClaimLease(repoDir, agent, target string, ttl time.Duration) (Lease, *Lease, error) {
	dir, err := leaseDir(repoDir)
	if err != nil {
		return Lease{}, nil, err
	}
	now := time.Now().UTC()
	want := Lease{
		Agent:     agent,
		Target:    normalizeTarget(target),
		PID:       os.Getpid(),
		Worktree:  repoDir,
		ClaimedAt: now,
		ExpiresAt: now.Add(ttl),
	}
	var conflict *Lease
	err = withLeaseLock(dir, func(st *leaseStore) error {
		for i, existing := range st.Leases {
			if existing.Agent == want.Agent && existing.Target == want.Target {
				st.Leases[i] = want
				return nil
			}
			if existing.Agent != want.Agent && targetsOverlap(existing.Target, want.Target) {
				cp := existing
				conflict = &cp
				return nil
			}
		}
		st.Leases = append(st.Leases, want)
		return nil
	})
	return want, conflict, err
}

func ReleaseLease(repoDir, agent, target string) (int, error) {
	dir, err := leaseDir(repoDir)
	if err != nil {
		return 0, err
	}
	norm := normalizeTarget(target)
	removed := 0
	err = withLeaseLock(dir, func(st *leaseStore) error {
		kept := st.Leases[:0]
		for _, l := range st.Leases {
			if l.Agent == agent && (norm == "" || norm == "*" || l.Target == norm) {
				removed++
				continue
			}
			kept = append(kept, l)
		}
		st.Leases = kept
		return nil
	})
	return removed, err
}

func ListLeases(repoDir string) ([]Lease, error) {
	dir, err := leaseDir(repoDir)
	if err != nil {
		return nil, err
	}
	var list []Lease
	err = withLeaseLock(dir, func(st *leaseStore) error {
		list = append([]Lease(nil), st.Leases...)
		return nil
	})
	return list, err
}

func normalizeTarget(t string) string {
	t = strings.TrimSpace(strings.ReplaceAll(t, "\\", "/"))
	t = strings.TrimPrefix(t, "./")
	return t
}

func targetsOverlap(a, b string) bool {
	if a == b {
		return true
	}
	af, _, aHasSym := strings.Cut(a, "#")
	bf, _, bHasSym := strings.Cut(b, "#")
	// Whole-file lease overlaps any symbol lease in the same file.
	if af == bf && (!aHasSym || !bHasSym) {
		return true
	}
	// Directory lease (trailing /) overlaps children.
	if strings.HasSuffix(a, "/") && strings.HasPrefix(b, a) {
		return true
	}
	if strings.HasSuffix(b, "/") && strings.HasPrefix(a, b) {
		return true
	}
	return false
}

// InstallGitDriver configures git merge.unclash.driver and .gitattributes in repoDir.
func InstallGitDriver(repoDir string, dryRun, uninstall bool) (string, error) {
	attrPath := filepath.Join(repoDir, ".gitattributes")
	const markerStart = "# unclash-merge-driver:start"
	const markerEnd = "# unclash-merge-driver:end"
	block := strings.Join([]string{
		markerStart,
		"*.go merge=unclash",
		"*.rs merge=unclash",
		"*.ts merge=unclash",
		"*.tsx merge=unclash",
		"*.js merge=unclash",
		"*.py merge=unclash",
		"*.json merge=unclash",
		"*.toml merge=unclash",
		"*.yml merge=unclash",
		"*.yaml merge=unclash",
		"*.md merge=unclash",
		markerEnd,
	}, "\n") + "\n"

	if uninstall {
		if dryRun {
			return "dry-run: would unset merge.unclash.* and remove unclash block from .gitattributes\n", nil
		}
		_, _ = gitRun(repoDir, "config", "--local", "--remove-section", "merge.unclash")
		if raw, err := os.ReadFile(attrPath); err == nil {
			cleaned := stripMarkerBlock(string(raw), markerStart, markerEnd)
			_ = os.WriteFile(attrPath, []byte(cleaned), 0644)
		}
		return "Uninstalled unclash git merge driver.\n", nil
	}

	if dryRun {
		return fmt.Sprintf("dry-run: would run:\n  git config --local merge.unclash.name \"unclash structural 3-way merge\"\n  git config --local merge.unclash.driver \"unclash merge %%O %%A %%B -o %%A --filepath %%P\"\nand append to %s:\n%s", attrPath, block), nil
	}

	if _, err := gitRun(repoDir, "config", "--local", "merge.unclash.name", "unclash structural 3-way merge"); err != nil {
		return "", fmt.Errorf("git config name: %w", err)
	}
	if _, err := gitRun(repoDir, "config", "--local", "merge.unclash.driver", "unclash merge %O %A %B -o %A --filepath %P"); err != nil {
		return "", fmt.Errorf("git config driver: %w", err)
	}

	existing := ""
	if raw, err := os.ReadFile(attrPath); err == nil {
		existing = stripMarkerBlock(string(raw), markerStart, markerEnd)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		existing += "\n"
	}
	if err := os.WriteFile(attrPath, []byte(existing+block), 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("Installed unclash git merge driver in %s (.git/config + .gitattributes).\n", repoDir), nil
}

func stripMarkerBlock(text, start, end string) string {
	sIdx := strings.Index(text, start)
	if sIdx < 0 {
		return text
	}
	eIdx := strings.Index(text[sIdx:], end)
	if eIdx < 0 {
		return text
	}
	cutEnd := sIdx + eIdx + len(end)
	if cutEnd < len(text) && text[cutEnd] == '\n' {
		cutEnd++
	}
	return text[:sIdx] + text[cutEnd:]
}

func gitRun(dir string, args ...string) (string, error) {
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
