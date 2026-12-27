package merge

import (
	"fmt"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
)

// mergeYAML performs an anchor- and comment-preserving structural 3-way merge for
// Kubernetes, Helm values, GitHub Actions, and Docker Compose YAML manifests.
func mergeYAML(base, ours, theirs string) (MergeResult, bool) {
	bDocs := splitYAMLDocs(base)
	oDocs := splitYAMLDocs(ours)
	tDocs := splitYAMLDocs(theirs)
	if len(bDocs) != len(oDocs) || len(bDocs) != len(tDocs) {
		return MergeResult{}, false
	}

	var mergedDocs []string
	totalConflicts := 0
	totalResolved := 0
	var notes []string

	for i := range bDocs {
		bd, od, td := bDocs[i], oDocs[i], tDocs[i]
		if od == td {
			mergedDocs = append(mergedDocs, od)
			continue
		}
		if od == bd {
			mergedDocs = append(mergedDocs, td)
			continue
		}
		if td == bd {
			mergedDocs = append(mergedDocs, od)
			continue
		}

		bTree, okB := parseYAMLBlock(splitLinesKeep(bd), 0)
		oTree, okO := parseYAMLBlock(splitLinesKeep(od), 0)
		tTree, okT := parseYAMLBlock(splitLinesKeep(td), 0)
		if !okB || !okO || !okT {
			return MergeResult{}, false
		}

		mergedTree, conflicts, resolved, docNotes := mergeYAMLBlock(bTree, oTree, tTree)
		totalConflicts += conflicts
		totalResolved += resolved
		notes = append(notes, docNotes...)
		if conflicts == 0 {
			mergedDocs = append(mergedDocs, renderYAMLBlock(mergedTree))
		}
	}

	if totalConflicts > 0 {
		d := diff3.MergeLines(base, ours, theirs)
		if d.Conflicts == 0 {
			d.Conflicts = totalConflicts
			d.Merged = diff3.FormatConflict(ours, theirs)
		}
		return MergeResult{
			Strategy:  "yaml-ast",
			Merged:    d.Merged,
			Conflicts: totalConflicts,
			Notes:     notes,
		}, true
	}

	out := strings.Join(mergedDocs, "---\n")
	if !strings.HasSuffix(out, "\n") && (strings.HasSuffix(ours, "\n") || strings.HasSuffix(theirs, "\n")) {
		out += "\n"
	}
	return MergeResult{
		Strategy:            "yaml-ast",
		Merged:              out,
		Conflicts:           0,
		ResolvedCommutative: totalResolved,
		Notes:               notes,
	}, true
}

func splitYAMLDocs(s string) []string {
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var docs []string
	var cur []string
	for _, l := range lines {
		if strings.TrimSpace(l) == "---" {
			docs = append(docs, strings.Join(cur, "\n"))
			cur = nil
			continue
		}
		cur = append(cur, l)
	}
	docs = append(docs, strings.Join(cur, "\n"))
	return docs
}

func splitLinesKeep(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return lines
}

type yamlBlockKind int

const (
	yamlKindMapping yamlBlockKind = iota
	yamlKindSeq
	yamlKindRaw
)

type yamlBlock struct {
	kind         yamlBlockKind
	indent       int
	entries      []yamlEntry // for mapping
	items        []yamlItem  // for sequence
	rawLines     []string    // for raw/scalar blocks
	tailComments []string    // trailing blank/comment lines
}

type yamlEntry struct {
	key          string
	leadComments []string
	headerLine   string     // exact line `  key: val # comment` or `  key: &anchor`
	hasChildren  bool       // true when followed by indented child block
	children     *yamlBlock // nested mapping/seq/raw
}

type yamlItem struct {
	id           string // stable key for keyed list (e.g. "name=api" or exact trimmed scalar)
	leadComments []string
	firstLine    string     // e.g. `  - name: api` or `  - "8080:8080"`
	hasSubMap    bool       // true when item is a mapping object (`- name: api\n    image: ...`)
	subMap       *yamlBlock // normalized mapping of item's fields
	rawLines     []string   // exact lines for non-mapping list items
}

func lineIndent(line string) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}

func isBlankOrComment(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "#")
}

func extractYAMLKey(trimmed string) (string, string, bool) {
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	// Handle quoted or bare keys before `:` followed by space or EOL.
	inSingle := false
	inDouble := false
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c == '\'' && !inDouble {
			inSingle = !inSingle
		} else if c == '"' && !inSingle {
			inDouble = !inDouble
		} else if c == ':' && !inSingle && !inDouble {
			if i+1 == len(trimmed) || trimmed[i+1] == ' ' || trimmed[i+1] == '\t' {
				k := strings.TrimSpace(trimmed[:i])
				v := strings.TrimSpace(trimmed[i+1:])
				if k != "" {
					return k, v, true
				}
				return "", "", false
			}
		}
	}
	return "", "", false
}

func parseYAMLBlock(lines []string, minIndent int) (*yamlBlock, bool) {
	// Find first content line to determine block kind and indent.
	firstIdx := -1
	for i, l := range lines {
		if !isBlankOrComment(l) {
			firstIdx = i
			break
		}
	}
	if firstIdx < 0 {
		return &yamlBlock{kind: yamlKindRaw, indent: minIndent, rawLines: append([]string(nil), lines...)}, true
	}

	baseInd := lineIndent(lines[firstIdx])
	firstTrim := strings.TrimSpace(lines[firstIdx])
	if strings.HasPrefix(firstTrim, "- ") || firstTrim == "-" {
		return parseYAMLSeq(lines, baseInd)
	}
	if _, _, ok := extractYAMLKey(firstTrim); ok {
		return parseYAMLMapping(lines, baseInd)
	}
	return &yamlBlock{kind: yamlKindRaw, indent: baseInd, rawLines: append([]string(nil), lines...)}, true
}

func parseYAMLMapping(lines []string, baseInd int) (*yamlBlock, bool) {
	blk := &yamlBlock{kind: yamlKindMapping, indent: baseInd}
	var pending []string
	seenKeys := make(map[string]bool)

	i := 0
	for i < len(lines) {
		l := lines[i]
		if isBlankOrComment(l) {
			pending = append(pending, l)
			i++
			continue
		}
		ind := lineIndent(l)
		if ind != baseInd {
			return nil, false
		}
		k, val, ok := extractYAMLKey(strings.TrimSpace(l))
		if !ok {
			return nil, false
		}
		if seenKeys[k] {
			// Duplicate YAML keys at same level: fall back cleanly to raw block.
			return nil, false
		}
		seenKeys[k] = true

		ent := yamlEntry{
			key:          k,
			leadComments: pending,
			headerLine:   l,
		}
		pending = nil
		i++

		// Collect indented child block lines (including any nested blank/comment lines before next sibling).
		childStart := i
		for i < len(lines) {
			if isBlankOrComment(lines[i]) {
				i++
				continue
			}
			ci := lineIndent(lines[i])
			ct := strings.TrimSpace(lines[i])
			// In YAML, block sequences under a mapping key may sit at the SAME indent as the key!
			if ci > baseInd || (ci == baseInd && val == "" && (strings.HasPrefix(ct, "- ") || ct == "-")) {
				i++
				continue
			}
			break
		}
		// Trim trailing blank/comment lines back to next sibling's leading comments.
		childEnd := i
		for childEnd > childStart && isBlankOrComment(lines[childEnd-1]) {
			childEnd--
		}
		if childEnd < i {
			i = childEnd
		}

		if childEnd > childStart {
			// Preserve literal/folded block scalars (`|`, `>`) as raw blocks.
			trimVal := strings.TrimSpace(stripInlineComment(val))
			if strings.HasPrefix(trimVal, "|") || strings.HasPrefix(trimVal, ">") {
				ent.hasChildren = true
				ent.children = &yamlBlock{
					kind:     yamlKindRaw,
					indent:   baseInd + 2,
					rawLines: append([]string(nil), lines[childStart:childEnd]...),
				}
			} else {
				childBlk, ok := parseYAMLBlock(lines[childStart:childEnd], baseInd+1)
				if !ok {
					childBlk = &yamlBlock{
						kind:     yamlKindRaw,
						indent:   baseInd + 2,
						rawLines: append([]string(nil), lines[childStart:childEnd]...),
					}
				}
				ent.hasChildren = true
				ent.children = childBlk
			}
		}
		blk.entries = append(blk.entries, ent)
	}
	blk.tailComments = pending
	return blk, true
}

func parseYAMLSeq(lines []string, baseInd int) (*yamlBlock, bool) {
	blk := &yamlBlock{kind: yamlKindSeq, indent: baseInd}
	var pending []string
	seenIDs := make(map[string]bool)

	i := 0
	for i < len(lines) {
		l := lines[i]
		if isBlankOrComment(l) {
			pending = append(pending, l)
			i++
			continue
		}
		ind := lineIndent(l)
		trim := strings.TrimSpace(l)
		if ind != baseInd || (!strings.HasPrefix(trim, "- ") && trim != "-") {
			return nil, false
		}
		itemStart := i
		i++
		for i < len(lines) {
			if isBlankOrComment(lines[i]) {
				i++
				continue
			}
			if lineIndent(lines[i]) > baseInd {
				i++
				continue
			}
			break
		}
		itemEnd := i
		for itemEnd > itemStart+1 && isBlankOrComment(lines[itemEnd-1]) {
			itemEnd--
		}
		if itemEnd < i {
			i = itemEnd
		}

		rawItem := append([]string(nil), lines[itemStart:itemEnd]...)
		item := buildYAMLItem(rawItem, baseInd, pending)
		pending = nil
		if seenIDs[item.id] {
			// Non-unique list items cannot be merged as a keyed set safely.
			return nil, false
		}
		seenIDs[item.id] = true
		blk.items = append(blk.items, item)
	}
	blk.tailComments = pending
	return blk, true
}

func buildYAMLItem(raw []string, baseInd int, lead []string) yamlItem {
	first := raw[0]
	afterDash := strings.TrimPrefix(strings.TrimSpace(first), "-")
	afterDashTrim := strings.TrimSpace(afterDash)

	// Check if this sequence element is a mapping item (e.g. `- name: api\n    image: ...`).
	if k, v, ok := extractYAMLKey(afterDashTrim); ok {
		// Normalize first line by replacing `- ` with spaces so it parses as a standard mapping.
		dashPos := strings.Index(first, "-")
		normFirst := first[:dashPos] + " " + first[dashPos+1:]
		normLines := make([]string, 0, len(raw))
		normLines = append(normLines, normFirst)
		normLines = append(normLines, raw[1:]...)
		if sub, subOK := parseYAMLMapping(normLines, lineIndent(normFirst)); subOK {
			id := ""
			// Prefer `name`, `id`, `key`, or `mountPath` as stable identity key.
			for _, idKey := range []string{"name", "id", "key", "mountPath", "containerPort"} {
				for _, e := range sub.entries {
					if e.key == idKey {
						_, ev, _ := extractYAMLKey(strings.TrimSpace(e.headerLine))
						id = idKey + "=" + strings.Trim(stripInlineComment(ev), `"' `)
						break
					}
				}
				if id != "" {
					break
				}
			}
			if id == "" {
				id = k + "=" + strings.Trim(stripInlineComment(v), `"' `)
			}
			return yamlItem{
				id:           id,
				leadComments: lead,
				firstLine:    first,
				hasSubMap:    true,
				subMap:       sub,
				rawLines:     raw,
			}
		}
	}

	// Scalar sequence element (`- "8080:8080"` or `- redis`).
	return yamlItem{
		id:           "scalar:" + strings.TrimSpace(stripInlineComment(afterDashTrim)),
		leadComments: lead,
		firstLine:    first,
		hasSubMap:    false,
		rawLines:     raw,
	}
}

func stripInlineComment(s string) string {
	inS, inD := false, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inD {
				inS = !inS
			}
		case '"':
			if !inS {
				inD = !inD
			}
		case '#':
			if !inS && !inD && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return strings.TrimSpace(s)
}

func renderYAMLBlock(b *yamlBlock) string {
	var lines []string
	switch b.kind {
	case yamlKindRaw:
		lines = append(lines, b.rawLines...)
	case yamlKindMapping:
		for _, e := range b.entries {
			lines = append(lines, e.leadComments...)
			lines = append(lines, e.headerLine)
			if e.hasChildren && e.children != nil {
				childStr := renderYAMLBlock(e.children)
				if childStr != "" {
					lines = append(lines, strings.Split(childStr, "\n")...)
				}
			}
		}
		lines = append(lines, b.tailComments...)
	case yamlKindSeq:
		for _, it := range b.items {
			lines = append(lines, it.leadComments...)
			if it.hasSubMap && it.subMap != nil && len(it.subMap.entries) > 0 {
				subLines := strings.Split(renderYAMLBlock(it.subMap), "\n")
				// Re-attach `- ` on the first non-comment line of the item.
				placed := false
				for idx, sl := range subLines {
					if !placed && !isBlankOrComment(sl) && len(sl) >= b.indent+2 {
						subLines[idx] = strings.Repeat(" ", b.indent) + "- " + sl[b.indent+2:]
						placed = true
					}
				}
				lines = append(lines, subLines...)
			} else {
				lines = append(lines, it.rawLines...)
			}
		}
		lines = append(lines, b.tailComments...)
	}
	return strings.Join(lines, "\n")
}

func entryCanonical(e yamlEntry) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(e.headerLine, " \t"))
	if e.hasChildren && e.children != nil {
		b.WriteByte('\n')
		b.WriteString(renderYAMLBlock(e.children))
	}
	return b.String()
}

func itemCanonical(it yamlItem) string {
	if it.hasSubMap && it.subMap != nil {
		return renderYAMLBlock(it.subMap)
	}
	return strings.Join(it.rawLines, "\n")
}

func mergeYAMLBlock(b, o, t *yamlBlock) (*yamlBlock, int, int, []string) {
	bs := renderYAMLBlock(b)
	os := renderYAMLBlock(o)
	ts := renderYAMLBlock(t)
	if os == ts {
		return o, 0, 0, nil
	}
	if os == bs {
		return t, 0, 0, nil
	}
	if ts == bs {
		return o, 0, 0, nil
	}

	if b.kind != o.kind || b.kind != t.kind {
		return o, 1, 0, []string{"incompatible YAML block structure change"}
	}

	switch b.kind {
	case yamlKindMapping:
		return mergeYAMLMappings(b, o, t)
	case yamlKindSeq:
		return mergeYAMLSeqs(b, o, t)
	default:
		d := diff3.MergeLines(bs+"\n", os+"\n", ts+"\n")
		if d.Conflicts > 0 {
			return o, d.Conflicts, 0, []string{"conflicting raw YAML block"}
		}
		return &yamlBlock{kind: yamlKindRaw, indent: b.indent, rawLines: splitLinesKeep(d.Merged)}, 0, 1, nil
	}
}

func mergeYAMLMappings(b, o, t *yamlBlock) (*yamlBlock, int, int, []string) {
	bMap := make(map[string]yamlEntry, len(b.entries))
	oMap := make(map[string]yamlEntry, len(o.entries))
	tMap := make(map[string]yamlEntry, len(t.entries))
	for _, e := range b.entries {
		bMap[e.key] = e
	}
	for _, e := range o.entries {
		oMap[e.key] = e
	}
	for _, e := range t.entries {
		tMap[e.key] = e
	}

	var order []string
	seen := make(map[string]bool)
	for _, list := range [][]yamlEntry{b.entries, o.entries, t.entries} {
		for _, e := range list {
			if !seen[e.key] {
				seen[e.key] = true
				order = append(order, e.key)
			}
		}
	}

	out := &yamlBlock{kind: yamlKindMapping, indent: b.indent, tailComments: o.tailComments}
	conflicts, resolved := 0, 0
	var notes []string

	for _, k := range order {
		be, inB := bMap[k]
		oe, inO := oMap[k]
		te, inT := tMap[k]

		switch {
		case !inB && inO && !inT:
			out.entries = append(out.entries, oe)
			resolved++
		case !inB && !inO && inT:
			out.entries = append(out.entries, te)
			resolved++
		case !inB && inO && inT:
			if entryCanonical(oe) == entryCanonical(te) {
				out.entries = append(out.entries, oe)
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("conflicting new YAML key %q", k))
				out.entries = append(out.entries, oe)
			}
		case inB && !inO && !inT:
			// both deleted
		case inB && !inO && inT:
			if entryCanonical(be) == entryCanonical(te) {
				resolved++
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("delete/modify conflict on YAML key %q", k))
				out.entries = append(out.entries, te)
			}
		case inB && inO && !inT:
			if entryCanonical(be) == entryCanonical(oe) {
				resolved++
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("modify/delete conflict on YAML key %q", k))
				out.entries = append(out.entries, oe)
			}
		default:
			bc, oc, tc := entryCanonical(be), entryCanonical(oe), entryCanonical(te)
			if oc == tc {
				out.entries = append(out.entries, oe)
			} else if oc == bc {
				out.entries = append(out.entries, te)
				resolved++
			} else if tc == bc {
				out.entries = append(out.entries, oe)
				resolved++
			} else if be.hasChildren && oe.hasChildren && te.hasChildren &&
				strings.TrimSpace(be.headerLine) == strings.TrimSpace(oe.headerLine) &&
				strings.TrimSpace(be.headerLine) == strings.TrimSpace(te.headerLine) {
				mergedChild, c, r, n := mergeYAMLBlock(be.children, oe.children, te.children)
				conflicts += c
				resolved += r
				notes = append(notes, n...)
				mergedEnt := oe
				mergedEnt.children = mergedChild
				out.entries = append(out.entries, mergedEnt)
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("conflicting YAML scalar/anchor edit on key %q", k))
				out.entries = append(out.entries, oe)
			}
		}
	}
	return out, conflicts, resolved, notes
}

func mergeYAMLSeqs(b, o, t *yamlBlock) (*yamlBlock, int, int, []string) {
	bMap := make(map[string]yamlItem, len(b.items))
	oMap := make(map[string]yamlItem, len(o.items))
	tMap := make(map[string]yamlItem, len(t.items))
	for _, it := range b.items {
		bMap[it.id] = it
	}
	for _, it := range o.items {
		oMap[it.id] = it
	}
	for _, it := range t.items {
		tMap[it.id] = it
	}

	var order []string
	seen := make(map[string]bool)
	for _, list := range [][]yamlItem{b.items, o.items, t.items} {
		for _, it := range list {
			if !seen[it.id] {
				seen[it.id] = true
				order = append(order, it.id)
			}
		}
	}

	out := &yamlBlock{kind: yamlKindSeq, indent: b.indent, tailComments: o.tailComments}
	conflicts, resolved := 0, 0
	var notes []string

	for _, id := range order {
		bi, inB := bMap[id]
		oi, inO := oMap[id]
		ti, inT := tMap[id]

		switch {
		case !inB && inO && !inT:
			out.items = append(out.items, oi)
			resolved++
		case !inB && !inO && inT:
			out.items = append(out.items, ti)
			resolved++
		case !inB && inO && inT:
			if itemCanonical(oi) == itemCanonical(ti) {
				out.items = append(out.items, oi)
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("conflicting new YAML list item %q", id))
				out.items = append(out.items, oi)
			}
		case inB && !inO && !inT:
			// both deleted
		case inB && !inO && inT:
			if itemCanonical(bi) == itemCanonical(ti) {
				resolved++
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("delete/modify conflict on YAML list item %q", id))
				out.items = append(out.items, ti)
			}
		case inB && inO && !inT:
			if itemCanonical(bi) == itemCanonical(oi) {
				resolved++
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("modify/delete conflict on YAML list item %q", id))
				out.items = append(out.items, oi)
			}
		default:
			bc, oc, tc := itemCanonical(bi), itemCanonical(oi), itemCanonical(ti)
			if oc == tc {
				out.items = append(out.items, oi)
			} else if oc == bc {
				out.items = append(out.items, ti)
				resolved++
			} else if tc == bc {
				out.items = append(out.items, oi)
				resolved++
			} else if bi.hasSubMap && oi.hasSubMap && ti.hasSubMap {
				mergedSub, c, r, n := mergeYAMLMappings(bi.subMap, oi.subMap, ti.subMap)
				conflicts += c
				resolved += r
				notes = append(notes, n...)
				mergedItem := oi
				mergedItem.subMap = mergedSub
				out.items = append(out.items, mergedItem)
			} else {
				conflicts++
				notes = append(notes, fmt.Sprintf("conflicting YAML list item edit %q", id))
				out.items = append(out.items, oi)
			}
		}
	}
	return out, conflicts, resolved, notes
}
