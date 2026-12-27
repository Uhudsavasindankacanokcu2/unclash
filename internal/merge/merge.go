package merge

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
)

type MergeResult struct {
	Strategy            string   `json:"strategy"`
	Merged              string   `json:"merged"`
	Conflicts           int      `json:"conflicts"`
	ResolvedCommutative int      `json:"resolved_commutative"`
	Notes               []string `json:"notes,omitempty"`
}

// ThreeWay dispatches a 3-way merge using the strongest structural strategy for filepath.
func ThreeWay(filePath, base, ours, theirs string) MergeResult {
	if ours == theirs {
		return MergeResult{Strategy: "identical", Merged: ours, Conflicts: 0}
	}
	if ours == base {
		return MergeResult{Strategy: "fast-forward-theirs", Merged: theirs, Conflicts: 0}
	}
	if theirs == base {
		return MergeResult{Strategy: "fast-forward-ours", Merged: ours, Conflicts: 0}
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	baseName := strings.ToLower(filepath.Base(filePath))

	switch {
	case ext == ".json":
		if r, ok := mergeJSON(base, ours, theirs); ok {
			return r
		}
	case ext == ".yml" || ext == ".yaml":
		if r, ok := mergeYAML(base, ours, theirs); ok {
			return r
		}
	case ext == ".toml" || ext == ".ini" || baseName == ".env" || strings.HasPrefix(baseName, ".env."):
		return mergeKeyValueTOML(base, ours, theirs, ext == ".toml")
	case ext == ".md" || ext == ".markdown":
		if r, ok := mergeMarkdown(base, ours, theirs); ok {
			return r
		}
	case isCodeExt(ext):
		if r, ok := mergeCode(ext, base, ours, theirs); ok {
			return r
		}
	}

	d := diff3.MergeLines(base, ours, theirs)
	return MergeResult{
		Strategy:  "diff3-lines",
		Merged:    d.Merged,
		Conflicts: d.Conflicts,
	}
}

func isCodeExt(ext string) bool {
	switch ext {
	case ".go", ".rs", ".ts", ".tsx", ".js", ".jsx", ".py", ".c", ".h", ".cc", ".cpp":
		return true
	default:
		return false
	}
}

// --- Structural JSON 3-Way AST Merge ---

func mergeJSON(base, ours, theirs string) (MergeResult, bool) {
	var bv, ov, tv any
	if json.Unmarshal([]byte(base), &bv) != nil ||
		json.Unmarshal([]byte(ours), &ov) != nil ||
		json.Unmarshal([]byte(theirs), &tv) != nil {
		return MergeResult{}, false
	}

	conflicts := 0
	resolved := 0
	var notes []string
	merged := mergeJSONVal("$", bv, ov, tv, &conflicts, &resolved, &notes)

	if conflicts > 0 {
		// Fall back to emitting valid conflict markers on the exact colliding lines using pretty-printed canonical JSON.
		bp, _ := json.MarshalIndent(bv, "", "  ")
		op, _ := json.MarshalIndent(ov, "", "  ")
		tp, _ := json.MarshalIndent(tv, "", "  ")
		d := diff3.MergeLines(string(bp)+"\n", string(op)+"\n", string(tp)+"\n")
		if d.Conflicts == 0 {
			// Ensure true scalar conflict is never masked.
			d.Conflicts = conflicts
			d.Merged = diff3.FormatConflict(string(op), string(tp)) + "\n"
		}
		return MergeResult{
			Strategy:  "json-ast",
			Merged:    d.Merged,
			Conflicts: conflicts,
			Notes:     notes,
		}, true
	}

	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return MergeResult{}, false
	}
	return MergeResult{
		Strategy:            "json-ast",
		Merged:              string(b) + "\n",
		Conflicts:           0,
		ResolvedCommutative: resolved,
		Notes:               notes,
	}, true
}

func mergeJSONVal(path string, b, o, t any, conflicts, resolved *int, notes *[]string) any {
	if reflect.DeepEqual(o, t) {
		return o
	}
	if reflect.DeepEqual(o, b) {
		return t
	}
	if reflect.DeepEqual(t, b) {
		return o
	}

	bm, bOK := b.(map[string]any)
	om, oOK := o.(map[string]any)
	tm, tOK := t.(map[string]any)
	if bOK && oOK && tOK {
		out := make(map[string]any)
		keySet := make(map[string]bool)
		for k := range bm {
			keySet[k] = true
		}
		for k := range om {
			keySet[k] = true
		}
		for k := range tm {
			keySet[k] = true
		}
		keys := make([]string, 0, len(keySet))
		for k := range keySet {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			bv, inB := bm[k]
			ov, inO := om[k]
			tv, inT := tm[k]
			sub := path + "." + k
			switch {
			case !inB && inO && !inT:
				out[k] = ov
				*resolved++
			case !inB && !inO && inT:
				out[k] = tv
				*resolved++
			case !inB && inO && inT:
				if reflect.DeepEqual(ov, tv) {
					out[k] = ov
				} else {
					*conflicts++
					*notes = append(*notes, fmt.Sprintf("conflicting new key %s", sub))
					out[k] = ov
				}
			case inB && !inO && !inT:
				// both deleted
			case inB && !inO && inT:
				if reflect.DeepEqual(bv, tv) {
					*resolved++ // deleted cleanly by ours
				} else {
					*conflicts++
					*notes = append(*notes, fmt.Sprintf("delete/modify conflict at %s", sub))
					out[k] = tv
				}
			case inB && inO && !inT:
				if reflect.DeepEqual(bv, ov) {
					*resolved++ // deleted cleanly by theirs
				} else {
					*conflicts++
					*notes = append(*notes, fmt.Sprintf("modify/delete conflict at %s", sub))
					out[k] = ov
				}
			default:
				out[k] = mergeJSONVal(sub, bv, ov, tv, conflicts, resolved, notes)
			}
		}
		return out
	}

	// Set-like string arrays (dependencies, keywords, topics, files, includes).
	ba, bA := toStringSlice(b)
	oa, oA := toStringSlice(o)
	ta, tA := toStringSlice(t)
	if bA && oA && tA && isUniqueStrings(ba) && isUniqueStrings(oa) && isUniqueStrings(ta) {
		merged := mergeStringSet(ba, oa, ta)
		*resolved++
		anySlice := make([]any, len(merged))
		for i, s := range merged {
			anySlice[i] = s
		}
		return anySlice
	}

	*conflicts++
	*notes = append(*notes, fmt.Sprintf("conflicting scalar edit at %s", path))
	return o
}

func toStringSlice(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, len(arr))
	for i, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

func isUniqueStrings(s []string) bool {
	seen := make(map[string]bool, len(s))
	for _, x := range s {
		if seen[x] {
			return false
		}
		seen[x] = true
	}
	return true
}

func mergeStringSet(base, ours, theirs []string) []string {
	inB := toSet(base)
	inO := toSet(ours)
	inT := toSet(theirs)

	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}

	// Keep base elements unless deleted by either side.
	for _, x := range base {
		if inO[x] && inT[x] {
			add(x)
		}
	}
	// Add new elements introduced by ours and theirs.
	for _, x := range ours {
		if !inB[x] {
			add(x)
		}
	}
	for _, x := range theirs {
		if !inB[x] {
			add(x)
		}
	}
	return out
}

func toSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// --- Section-Aware TOML / .env Structural 3-Way Merge ---

type kvSection struct {
	header string
	order  []string
	values map[string]string // key -> raw line
	raw    []string          // comments/blank lines
}

func parseKVDoc(text string, isTOML bool) ([]string, map[string]*kvSection) {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	var secOrder []string
	secs := make(map[string]*kvSection)

	getSec := func(hdr string) *kvSection {
		if s, ok := secs[hdr]; ok {
			return s
		}
		s := &kvSection{header: hdr, values: make(map[string]string)}
		secs[hdr] = s
		secOrder = append(secOrder, hdr)
		return s
	}

	cur := getSec("")
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if isTOML && strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			cur = getSec(trim)
			continue
		}
		if trim == "" || strings.HasPrefix(trim, "#") {
			cur.raw = append(cur.raw, line)
			continue
		}
		if k, _, ok := strings.Cut(line, "="); ok {
			key := strings.TrimSpace(k)
			if _, exists := cur.values[key]; !exists {
				cur.order = append(cur.order, key)
			}
			cur.values[key] = line
		} else {
			cur.raw = append(cur.raw, line)
		}
	}
	return secOrder, secs
}

func mergeKeyValueTOML(base, ours, theirs string, isTOML bool) MergeResult {
	bOrder, bSecs := parseKVDoc(base, isTOML)
	oOrder, oSecs := parseKVDoc(ours, isTOML)
	tOrder, tSecs := parseKVDoc(theirs, isTOML)

	allSecs := mergeStringSet(bOrder, oOrder, tOrder)
	// Ensure root section "" stays first if present.
	sort.SliceStable(allSecs, func(i, j int) bool {
		if allSecs[i] == "" {
			return true
		}
		if allSecs[j] == "" {
			return false
		}
		return false
	})

	var out []string
	conflicts := 0
	resolved := 0

	for idx, hdr := range allSecs {
		bs := bSecs[hdr]
		os := oSecs[hdr]
		ts := tSecs[hdr]

		if hdr != "" {
			if idx > 0 && len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			out = append(out, hdr)
		}

		// Collect keys in deterministic order.
		var bKeys, oKeys, tKeys []string
		if bs != nil {
			bKeys = bs.order
		}
		if os != nil {
			oKeys = os.order
		}
		if ts != nil {
			tKeys = ts.order
		}
		keys := mergeStringSet(bKeys, oKeys, tKeys)

		for _, k := range keys {
			bv, inB := getKV(bs, k)
			ov, inO := getKV(os, k)
			tv, inT := getKV(ts, k)

			switch {
			case inO && inT && ov == tv:
				out = append(out, ov)
			case !inB && inO && !inT:
				out = append(out, ov)
				resolved++
			case !inB && !inO && inT:
				out = append(out, tv)
				resolved++
			case !inB && inO && inT:
				conflicts++
				out = append(out, diff3.FormatConflict(ov, tv))
			case inB && inO && inT && ov == bv:
				out = append(out, tv)
				resolved++
			case inB && inO && inT && tv == bv:
				out = append(out, ov)
				resolved++
			case inB && !inO && inT && tv == bv:
				resolved++
			case inB && inO && !inT && ov == bv:
				resolved++
			default:
				conflicts++
				out = append(out, diff3.FormatConflict(ov, tv))
			}
		}
	}

	strat := "env-kv"
	if isTOML {
		strat = "toml-kv"
	}
	return MergeResult{
		Strategy:            strat,
		Merged:              strings.Join(out, "\n") + "\n",
		Conflicts:           conflicts,
		ResolvedCommutative: resolved,
	}
}

func getKV(s *kvSection, k string) (string, bool) {
	if s == nil {
		return "", false
	}
	v, ok := s.values[k]
	return v, ok
}

// --- Markdown Table Row Structural 3-Way Merge ---

func mergeMarkdown(base, ours, theirs string) (MergeResult, bool) {
	if !strings.Contains(base, "|") || !strings.Contains(base, "| ---") && !strings.Contains(base, "| :---") {
		return MergeResult{}, false
	}
	bLines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(base, "\r\n", "\n"), "\n"), "\n")
	oLines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(ours, "\r\n", "\n"), "\n"), "\n")
	tLines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(theirs, "\r\n", "\n"), "\n"), "\n")

	bPre, bRows, bPost, ok1 := splitSingleTable(bLines)
	oPre, oRows, oPost, ok2 := splitSingleTable(oLines)
	tPre, tRows, tPost, ok3 := splitSingleTable(tLines)
	if !ok1 || !ok2 || !ok3 {
		return MergeResult{}, false
	}

	preRes := diff3.MergeLines(strings.Join(bPre, "\n"), strings.Join(oPre, "\n"), strings.Join(tPre, "\n"))
	postRes := diff3.MergeLines(strings.Join(bPost, "\n"), strings.Join(oPost, "\n"), strings.Join(tPost, "\n"))

	bKeyOrder, bMap := indexTableRows(bRows)
	oKeyOrder, oMap := indexTableRows(oRows)
	tKeyOrder, tMap := indexTableRows(tRows)

	keys := mergeStringSet(bKeyOrder, oKeyOrder, tKeyOrder)
	var mergedRows []string
	conflicts := preRes.Conflicts + postRes.Conflicts
	resolved := 0

	for _, k := range keys {
		bv, inB := bMap[k]
		ov, inO := oMap[k]
		tv, inT := tMap[k]
		switch {
		case inO && inT && ov == tv:
			mergedRows = append(mergedRows, ov)
		case !inB && inO && !inT:
			mergedRows = append(mergedRows, ov)
			resolved++
		case !inB && !inO && inT:
			mergedRows = append(mergedRows, tv)
			resolved++
		case inB && inO && inT && ov == bv:
			mergedRows = append(mergedRows, tv)
			resolved++
		case inB && inO && inT && tv == bv:
			mergedRows = append(mergedRows, ov)
			resolved++
		case inB && !inO && inT && tv == bv:
			resolved++
		case inB && inO && !inT && ov == bv:
			resolved++
		default:
			conflicts++
			mergedRows = append(mergedRows, diff3.FormatConflict(ov, tv))
		}
	}

	var parts []string
	if pre := strings.TrimSuffix(preRes.Merged, "\n"); pre != "" {
		parts = append(parts, pre)
	}
	parts = append(parts, mergedRows...)
	if post := strings.TrimSuffix(postRes.Merged, "\n"); post != "" {
		parts = append(parts, post)
	}
	return MergeResult{
		Strategy:            "markdown-table",
		Merged:              strings.Join(parts, "\n") + "\n",
		Conflicts:           conflicts,
		ResolvedCommutative: resolved,
	}, true
}

func splitSingleTable(lines []string) (pre, rows, post []string, ok bool) {
	sepIdx := -1
	for i := 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "|") && strings.Contains(t, "---") {
			sepIdx = i
			break
		}
	}
	if sepIdx < 1 {
		return nil, nil, nil, false
	}
	pre = lines[:sepIdx+1]
	end := sepIdx + 1
	for end < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[end]), "|") {
		end++
	}
	rows = lines[sepIdx+1 : end]
	post = lines[end:]
	return pre, rows, post, true
}

func indexTableRows(rows []string) ([]string, map[string]string) {
	var order []string
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		cells := strings.Split(strings.Trim(strings.TrimSpace(r), "|"), "|")
		key := strings.TrimSpace(cells[0])
		if _, exists := m[key]; !exists {
			order = append(order, key)
		}
		m[key] = r
	}
	return order, m
}
