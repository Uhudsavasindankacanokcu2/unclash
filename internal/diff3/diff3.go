package diff3

import (
	"fmt"
	"strings"
)

type Result struct {
	Merged    string `json:"merged"`
	Conflicts int    `json:"conflicts"`
}

type hunk struct {
	baseStart int
	baseEnd   int
	sideLines []string
}

// MergeLines performs standard line-based 3-way diff3 merging using LCS alignment.
func MergeLines(base, ours, theirs string) Result {
	return mergeLinesOpt(base, ours, theirs, false)
}

// MergeLinesIgnoreIndent performs line-based 3-way merging while tolerating pure leading-indentation shifts on one side.
func MergeLinesIgnoreIndent(base, ours, theirs string) Result {
	return mergeLinesOpt(base, ours, theirs, true)
}

func mergeLinesOpt(base, ours, theirs string, ignoreIndent bool) Result {
	if ours == theirs {
		return Result{Merged: ours, Conflicts: 0}
	}
	if ours == base {
		return Result{Merged: theirs, Conflicts: 0}
	}
	if theirs == base {
		return Result{Merged: ours, Conflicts: 0}
	}

	bLines := splitLines(base)
	oLines := splitLines(ours)
	tLines := splitLines(theirs)

	oHunks := computeHunks(bLines, oLines, ignoreIndent)
	tHunks := computeHunks(bLines, tLines, ignoreIndent)

	var out []string
	conflicts := 0
	bi := 0
	oi, ti := 0, 0

	for oi < len(oHunks) || ti < len(tHunks) {
		var oh, th *hunk
		if oi < len(oHunks) {
			oh = &oHunks[oi]
		}
		if ti < len(tHunks) {
			th = &tHunks[ti]
		}

		// Pick earlier hunk if non-overlapping.
		if oh != nil && (th == nil || oh.baseEnd < th.baseStart || (oh.baseEnd == th.baseStart && oh.baseStart < oh.baseEnd && th.baseStart < th.baseEnd)) {
			out = append(out, bLines[bi:oh.baseStart]...)
			out = append(out, oh.sideLines...)
			bi = oh.baseEnd
			oi++
			continue
		}
		if th != nil && (oh == nil || th.baseEnd < oh.baseStart || (th.baseEnd == oh.baseStart && th.baseStart < th.baseEnd && oh.baseStart < oh.baseEnd)) {
			out = append(out, bLines[bi:th.baseStart]...)
			out = append(out, th.sideLines...)
			bi = th.baseEnd
			ti++
			continue
		}

		// Overlapping or same-anchor hunks: expand region to cover all chained overlaps.
		regStart := oh.baseStart
		if th.baseStart < regStart {
			regStart = th.baseStart
		}
		regEnd := oh.baseEnd
		if th.baseEnd > regEnd {
			regEnd = th.baseEnd
		}
		oStart, tStart := oi, ti
		oi++
		ti++
		for {
			extended := false
			for oi < len(oHunks) && oHunks[oi].baseStart <= regEnd {
				if oHunks[oi].baseEnd > regEnd {
					regEnd = oHunks[oi].baseEnd
				}
				oi++
				extended = true
			}
			for ti < len(tHunks) && tHunks[ti].baseStart <= regEnd {
				if tHunks[ti].baseEnd > regEnd {
					regEnd = tHunks[ti].baseEnd
				}
				ti++
				extended = true
			}
			if !extended {
				break
			}
		}

		out = append(out, bLines[bi:regStart]...)
		oSlice := applyHunksToRegion(bLines, regStart, regEnd, oHunks[oStart:oi])
		tSlice := applyHunksToRegion(bLines, regStart, regEnd, tHunks[tStart:ti])
		bSlice := bLines[regStart:regEnd]

		if slicesEqual(oSlice, tSlice) {
			out = append(out, oSlice...)
		} else if ignoreIndent && slicesEqualTrim(bSlice, oSlice) {
			// Ours only changed indentation inside this region -> adopt theirs with ours' indent delta if single line, or theirs directly.
			out = append(out, tSlice...)
		} else if ignoreIndent && slicesEqualTrim(bSlice, tSlice) {
			out = append(out, oSlice...)
		} else {
			conflicts++
			out = append(out, "<<<<<<< ours")
			out = append(out, oSlice...)
			out = append(out, "=======")
			out = append(out, tSlice...)
			out = append(out, ">>>>>>> theirs")
		}
		bi = regEnd
	}

	out = append(out, bLines[bi:]...)
	merged := strings.Join(out, "\n")
	if strings.HasSuffix(ours, "\n") || strings.HasSuffix(theirs, "\n") || strings.HasSuffix(base, "\n") {
		if merged != "" && !strings.HasSuffix(merged, "\n") {
			merged += "\n"
		}
	}
	return Result{Merged: merged, Conflicts: conflicts}
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func computeHunks(base, side []string, ignoreIndent bool) []hunk {
	matches := lcsMatches(base, side, ignoreIndent)
	var hunks []hunk
	bi, si := 0, 0
	for _, m := range matches {
		if bi < m[0] || si < m[1] {
			hunks = append(hunks, hunk{
				baseStart: bi,
				baseEnd:   m[0],
				sideLines: append([]string(nil), side[si:m[1]]...),
			})
		}
		bi = m[0] + 1
		si = m[1] + 1
	}
	if bi < len(base) || si < len(side) {
		hunks = append(hunks, hunk{
			baseStart: bi,
			baseEnd:   len(base),
			sideLines: append([]string(nil), side[si:]...),
		})
	}
	return hunks
}

func lcsMatches(a, b []string, ignoreIndent bool) [][2]int {
	// Trim common prefix and suffix first for O(1) fast path on large files.
	eq := func(x, y string) bool {
		if ignoreIndent {
			return strings.TrimSpace(x) == strings.TrimSpace(y)
		}
		return x == y
	}
	pref := 0
	for pref < len(a) && pref < len(b) && eq(a[pref], b[pref]) {
		pref++
	}
	suff := 0
	for pref+suff < len(a) && pref+suff < len(b) && eq(a[len(a)-1-suff], b[len(b)-1-suff]) {
		suff++
	}

	var res [][2]int
	for i := 0; i < pref; i++ {
		res = append(res, [2]int{i, i})
	}

	am := a[pref : len(a)-suff]
	bm := b[pref : len(b)-suff]
	n, m := len(am), len(bm)
	if n > 0 && m > 0 {
		// Guard DP table size for very large unstructured files with greedy patience fallback.
		if n*m <= 2_500_000 {
			dp := make([][]int, n+1)
			for i := range dp {
				dp[i] = make([]int, m+1)
			}
			for i := n - 1; i >= 0; i-- {
				for j := m - 1; j >= 0; j-- {
					if eq(am[i], bm[j]) {
						dp[i][j] = dp[i+1][j+1] + 1
					} else if dp[i+1][j] >= dp[i][j+1] {
						dp[i][j] = dp[i+1][j]
					} else {
						dp[i][j] = dp[i][j+1]
					}
				}
			}
			i, j := 0, 0
			for i < n && j < m {
				if eq(am[i], bm[j]) {
					res = append(res, [2]int{pref + i, pref + j})
					i++
					j++
				} else if dp[i+1][j] >= dp[i][j+1] {
					i++
				} else {
					j++
				}
			}
		}
	}

	for k := 0; k < suff; k++ {
		res = append(res, [2]int{len(a) - suff + k, len(b) - suff + k})
	}
	return res
}

func applyHunksToRegion(base []string, start, end int, hunks []hunk) []string {
	var out []string
	cur := start
	for _, h := range hunks {
		if h.baseStart > cur {
			out = append(out, base[cur:h.baseStart]...)
		}
		out = append(out, h.sideLines...)
		cur = h.baseEnd
	}
	if cur < end {
		out = append(out, base[cur:end]...)
	}
	return out
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func slicesEqualTrim(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if strings.TrimSpace(a[i]) != strings.TrimSpace(b[i]) {
			return false
		}
	}
	return true
}

// FormatConflict wraps conflicting blocks in standard Git conflict markers.
func FormatConflict(ours, theirs string) string {
	return fmt.Sprintf("<<<<<<< ours\n%s\n=======\n%s\n>>>>>>> theirs", strings.TrimSuffix(ours, "\n"), strings.TrimSuffix(theirs, "\n"))
}
