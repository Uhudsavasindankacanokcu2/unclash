package fleet

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
)

// SeedRerere computes Git's canonical rr-cache conflict ID and normalized preimage from
// a diff3 conflict that unclash resolved cleanly, writing .git/rr-cache/<id>/{preimage,postimage}.
// Returns (conflictID, seeded, error).
func SeedRerere(repoDir, base, ours, theirs, resolved string) (string, bool, error) {
	d := diff3.MergeLines(base, ours, theirs)
	if d.Conflicts == 0 {
		return "", false, nil
	}

	preimage, conflictID, ok := normalizeDiff3ForRerere(d.Merged)
	if !ok || conflictID == "" {
		return "", false, nil
	}

	gitCommon, err := resolveGitCommonDir(repoDir)
	if err != nil {
		return "", false, err
	}
	entryDir := filepath.Join(gitCommon, "rr-cache", conflictID)
	if err := os.MkdirAll(entryDir, 0755); err != nil {
		return "", false, fmt.Errorf("mkdir rr-cache: %w", err)
	}
	if err := os.WriteFile(filepath.Join(entryDir, "preimage"), []byte(preimage), 0644); err != nil {
		return "", false, fmt.Errorf("write preimage: %w", err)
	}
	if err := os.WriteFile(filepath.Join(entryDir, "postimage"), []byte(resolved), 0644); err != nil {
		return "", false, fmt.Errorf("write postimage: %w", err)
	}
	return conflictID, true, nil
}

func resolveGitCommonDir(repoDir string) (string, error) {
	if repoDir == "" {
		repoDir = "."
	}
	out, err := gitRun(repoDir, "rev-parse", "--git-common-dir")
	if err == nil {
		p := strings.TrimSpace(out)
		if !filepath.IsAbs(p) {
			p = filepath.Join(repoDir, p)
		}
		return p, nil
	}
	fallback := filepath.Join(repoDir, ".git")
	if fi, statErr := os.Stat(fallback); statErr == nil && fi.IsDir() {
		return fallback, nil
	}
	return "", fmt.Errorf("cannot locate .git directory for %s: %w", repoDir, err)
}

// normalizeDiff3ForRerere strips branch labels from conflict markers, orders each hunk's
// two sides lexicographically (matching Git's rerere.c canonicalization), and computes the
// SHA-1 conflict ID over `<sideA>\x00<sideB>\x00` for every conflict hunk.
func normalizeDiff3ForRerere(diff3Text string) (string, string, bool) {
	lines := strings.Split(strings.ReplaceAll(diff3Text, "\r\n", "\n"), "\n")
	var pre strings.Builder
	h := sha1.New()
	hunks := 0

	i := 0
	for i < len(lines) {
		line := lines[i]
		if strings.HasPrefix(line, "<<<<<<<") {
			i++
			var sideA, sideB []string
			inB := false
			closed := false
			for i < len(lines) {
				cur := lines[i]
				if strings.HasPrefix(cur, "=======") && !inB {
					inB = true
					i++
					continue
				}
				if strings.HasPrefix(cur, ">>>>>>>") && inB {
					closed = true
					i++
					break
				}
				if inB {
					sideB = append(sideB, cur)
				} else {
					sideA = append(sideA, cur)
				}
				i++
			}
			if !closed {
				return "", "", false
			}
			aStr := strings.Join(sideA, "\n")
			if len(sideA) > 0 {
				aStr += "\n"
			}
			bStr := strings.Join(sideB, "\n")
			if len(sideB) > 0 {
				bStr += "\n"
			}
			if aStr > bStr {
				aStr, bStr = bStr, aStr
			}
			hunks++
			_, _ = h.Write([]byte(aStr))
			_, _ = h.Write([]byte{0})
			_, _ = h.Write([]byte(bStr))
			_, _ = h.Write([]byte{0})

			pre.WriteString("<<<<<<<\n")
			pre.WriteString(aStr)
			pre.WriteString("=======\n")
			pre.WriteString(bStr)
			pre.WriteString(">>>>>>>\n")
			continue
		}
		pre.WriteString(line)
		if i+1 < len(lines) {
			pre.WriteByte('\n')
		}
		i++
	}
	if hunks == 0 {
		return "", "", false
	}
	return pre.String(), hex.EncodeToString(h.Sum(nil)), true
}
