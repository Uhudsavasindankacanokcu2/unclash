package merge

import (
	"sort"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/diff3"
)

type codeDoc struct {
	preamble  []string
	imports   []string // normalized canonical import atoms
	declOrder []string
	decls     map[string]string
}

// mergeCode performs structural 3-way import-set algebra and top-level declaration merging.
func mergeCode(ext, base, ours, theirs string) (MergeResult, bool) {
	bd, ok1 := parseCodeDoc(ext, base)
	od, ok2 := parseCodeDoc(ext, ours)
	td, ok3 := parseCodeDoc(ext, theirs)
	if !ok1 || !ok2 || !ok3 {
		return MergeResult{}, false
	}

	conflicts := 0
	resolved := 0

	// 1. Merge preamble (package clause, module doc comments).
	preRes := diff3.MergeLines(
		strings.Join(bd.preamble, "\n"),
		strings.Join(od.preamble, "\n"),
		strings.Join(td.preamble, "\n"),
	)
	conflicts += preRes.Conflicts

	// 2. 3-way algebraic import set merge: (Base U Added_O U Added_T) \ (Removed_O U Removed_T).
	mergedImports := mergeStringSet(bd.imports, od.imports, td.imports)
	sort.Strings(mergedImports)
	if !slicesEqualStr(bd.imports, od.imports) && !slicesEqualStr(bd.imports, td.imports) {
		resolved++
	}

	// 3. 3-way top-level declaration commutative merge keyed by declaration identity.
	allKeys := mergeStringSet(bd.declOrder, od.declOrder, td.declOrder)
	var mergedDecls []string
	for _, key := range allKeys {
		bv, inB := bd.decls[key]
		ov, inO := od.decls[key]
		tv, inT := td.decls[key]

		switch {
		case inO && inT && ov == tv:
			mergedDecls = append(mergedDecls, ov)
		case !inB && inO && !inT:
			mergedDecls = append(mergedDecls, ov)
			resolved++
		case !inB && !inO && inT:
			mergedDecls = append(mergedDecls, tv)
			resolved++
		case !inB && inO && inT:
			// Both branches added a brand-new declaration with the SAME key but different bodies -> true conflict!
			conflicts++
			mergedDecls = append(mergedDecls, diff3.FormatConflict(ov, tv))
		case inB && inO && inT && ov == bv:
			mergedDecls = append(mergedDecls, tv)
			resolved++
		case inB && inO && inT && tv == bv:
			mergedDecls = append(mergedDecls, ov)
			resolved++
		case inB && !inO && inT && tv == bv:
			resolved++ // deleted cleanly by ours
		case inB && inO && !inT && ov == bv:
			resolved++ // deleted cleanly by theirs
		case inB && !inO && !inT:
			// deleted by both
		case inB && inO && inT:
			// Both modified the same declaration -> merge body with indentation-tolerant diff3.
			inner := diff3.MergeLinesIgnoreIndent(bv, ov, tv)
			conflicts += inner.Conflicts
			if inner.Conflicts == 0 {
				resolved++
			}
			mergedDecls = append(mergedDecls, strings.TrimSuffix(inner.Merged, "\n"))
		default:
			conflicts++
			mergedDecls = append(mergedDecls, diff3.FormatConflict(ov, tv))
		}
	}

	var sections []string
	if p := strings.TrimSpace(preRes.Merged); p != "" {
		sections = append(sections, strings.TrimSuffix(preRes.Merged, "\n"))
	}
	if len(mergedImports) > 0 {
		sections = append(sections, formatImports(ext, mergedImports))
	}
	sections = append(sections, mergedDecls...)

	out := strings.Join(sections, "\n\n") + "\n"
	return MergeResult{
		Strategy:            "code-structural-" + strings.TrimPrefix(ext, "."),
		Merged:              out,
		Conflicts:           conflicts,
		ResolvedCommutative: resolved,
	}, true
}

func parseCodeDoc(ext, src string) (codeDoc, bool) {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(src, "\r\n", "\n"), "\n"), "\n")
	doc := codeDoc{decls: make(map[string]string)}

	var pendingComments []string
	i := 0
	seenDecl := false

	for i < len(lines) {
		raw := lines[i]
		trim := strings.TrimSpace(raw)

		if trim == "" {
			if !seenDecl && len(pendingComments) > 0 {
				doc.preamble = append(doc.preamble, pendingComments...)
				pendingComments = nil
			}
			i++
			continue
		}

		// Preamble package / header lines before first declaration.
		if !seenDecl && (strings.HasPrefix(trim, "package ") || strings.HasPrefix(trim, "#![")) {
			doc.preamble = append(doc.preamble, pendingComments...)
			pendingComments = nil
			doc.preamble = append(doc.preamble, raw)
			i++
			continue
		}

		// Imports.
		if !seenDecl {
			if imps, nextI, ok := consumeImport(ext, lines, i); ok {
				doc.imports = append(doc.imports, imps...)
				i = nextI
				continue
			}
		}

		// Attach leading doc comments / attributes / decorators to the next declaration.
		if isLeadingTrivia(ext, trim) {
			pendingComments = append(pendingComments, raw)
			i++
			continue
		}

		// Top-level declaration block.
		key, endI, ok := consumeDecl(ext, lines, i)
		if !ok {
			return codeDoc{}, false
		}
		seenDecl = true
		blockLines := append([]string(nil), pendingComments...)
		blockLines = append(blockLines, lines[i:endI]...)
		pendingComments = nil

		// Disambiguate rare duplicate keys inside a single file.
		origKey := key
		suffix := 2
		for {
			if _, exists := doc.decls[key]; !exists {
				break
			}
			key = origKey + "#" + string(rune('0'+suffix))
			suffix++
		}
		doc.declOrder = append(doc.declOrder, key)
		doc.decls[key] = strings.Join(blockLines, "\n")
		i = endI
	}

	if len(doc.declOrder) == 0 && len(doc.imports) == 0 {
		return codeDoc{}, false
	}
	return doc, true
}

func isLeadingTrivia(ext, trim string) bool {
	if ext == ".py" {
		return strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "@")
	}
	return strings.HasPrefix(trim, "//") || strings.HasPrefix(trim, "/*") || strings.HasPrefix(trim, "#[") || strings.HasPrefix(trim, "@")
}

func consumeImport(ext string, lines []string, i int) ([]string, int, bool) {
	trim := strings.TrimSpace(lines[i])
	switch ext {
	case ".go":
		if strings.HasPrefix(trim, "import (") {
			var imps []string
			j := i + 1
			for j < len(lines) {
				t := strings.TrimSpace(lines[j])
				if t == ")" {
					return imps, j + 1, true
				}
				if t != "" && !strings.HasPrefix(t, "//") {
					imps = append(imps, t)
				}
				j++
			}
			return nil, i, false
		}
		if strings.HasPrefix(trim, "import ") {
			return []string{strings.TrimSpace(strings.TrimPrefix(trim, "import "))}, i + 1, true
		}

	case ".rs":
		if strings.HasPrefix(trim, "use ") && strings.HasSuffix(trim, ";") {
			body := strings.TrimSuffix(strings.TrimPrefix(trim, "use "), ";")
			return expandRustUse(strings.TrimSpace(body)), i + 1, true
		}

	case ".ts", ".tsx", ".js", ".jsx":
		if strings.HasPrefix(trim, "import ") {
			return expandJSImport(trim), i + 1, true
		}

	case ".py":
		if strings.HasPrefix(trim, "import ") {
			return []string{trim}, i + 1, true
		}
		if strings.HasPrefix(trim, "from ") && strings.Contains(trim, " import ") {
			parts := strings.SplitN(trim, " import ", 2)
			var out []string
			for _, item := range strings.Split(parts[1], ",") {
				item = strings.TrimSpace(item)
				if item != "" {
					out = append(out, parts[0]+" import "+item)
				}
			}
			return out, i + 1, true
		}

	case ".c", ".h", ".cc", ".cpp":
		if strings.HasPrefix(trim, "#include ") {
			return []string{trim}, i + 1, true
		}
	}
	return nil, i, false
}

func expandRustUse(body string) []string {
	lb := strings.Index(body, "{")
	rb := strings.LastIndex(body, "}")
	if lb > 0 && rb > lb {
		prefix := strings.TrimSpace(body[:lb])
		inner := body[lb+1 : rb]
		var out []string
		for _, item := range strings.Split(inner, ",") {
			item = strings.TrimSpace(item)
			if item != "" {
				out = append(out, prefix+item)
			}
		}
		return out
	}
	return []string{body}
}

func expandJSImport(line string) []string {
	lb := strings.Index(line, "{")
	rb := strings.Index(line, "}")
	fromIdx := strings.Index(line, " from ")
	if lb > 0 && rb > lb && fromIdx > rb {
		src := strings.TrimSuffix(strings.TrimSpace(line[fromIdx+6:]), ";")
		var out []string
		for _, item := range strings.Split(line[lb+1:rb], ",") {
			item = strings.TrimSpace(item)
			if item != "" {
				out = append(out, "named:"+src+":"+item)
			}
		}
		return out
	}
	return []string{line}
}

func formatImports(ext string, atoms []string) string {
	switch ext {
	case ".go":
		if len(atoms) == 1 {
			return "import " + atoms[0]
		}
		var b strings.Builder
		b.WriteString("import (\n")
		for _, a := range atoms {
			b.WriteString("\t" + a + "\n")
		}
		b.WriteString(")")
		return b.String()

	case ".rs":
		// Group Rust `use` statements sharing the same `prefix::` cleanly.
		groups := make(map[string][]string)
		var groupOrder []string
		var singles []string
		for _, a := range atoms {
			if idx := strings.LastIndex(a, "::"); idx > 0 {
				pref := a[:idx+2]
				item := a[idx+2:]
				if _, ok := groups[pref]; !ok {
					groupOrder = append(groupOrder, pref)
				}
				groups[pref] = append(groups[pref], item)
			} else {
				singles = append(singles, "use "+a+";")
			}
		}
		sort.Strings(groupOrder)
		var lines []string
		lines = append(lines, singles...)
		for _, pref := range groupOrder {
			items := groups[pref]
			sort.Strings(items)
			if len(items) == 1 {
				lines = append(lines, "use "+pref+items[0]+";")
			} else {
				lines = append(lines, "use "+pref+"{"+strings.Join(items, ", ")+"};")
			}
		}
		return strings.Join(lines, "\n")

	case ".ts", ".tsx", ".js", ".jsx":
		groups := make(map[string][]string)
		var srcs []string
		var raw []string
		for _, a := range atoms {
			if strings.HasPrefix(a, "named:") {
				rest := strings.TrimPrefix(a, "named:")
				colon := strings.LastIndex(rest, ":")
				src := rest[:colon]
				sym := rest[colon+1:]
				if _, ok := groups[src]; !ok {
					srcs = append(srcs, src)
				}
				groups[src] = append(groups[src], sym)
			} else {
				raw = append(raw, a)
			}
		}
		sort.Strings(srcs)
		var lines []string
		lines = append(lines, raw...)
		for _, src := range srcs {
			syms := groups[src]
			sort.Strings(syms)
			lines = append(lines, "import { "+strings.Join(syms, ", ")+" } from "+src+";")
		}
		return strings.Join(lines, "\n")

	case ".py":
		groups := make(map[string][]string)
		var mods []string
		var raw []string
		for _, a := range atoms {
			if strings.HasPrefix(a, "from ") && strings.Contains(a, " import ") {
				parts := strings.SplitN(a, " import ", 2)
				if _, ok := groups[parts[0]]; !ok {
					mods = append(mods, parts[0])
				}
				groups[parts[0]] = append(groups[parts[0]], parts[1])
			} else {
				raw = append(raw, a)
			}
		}
		sort.Strings(mods)
		var lines []string
		lines = append(lines, raw...)
		for _, m := range mods {
			syms := groups[m]
			sort.Strings(syms)
			lines = append(lines, m+" import "+strings.Join(syms, ", "))
		}
		return strings.Join(lines, "\n")

	default:
		return strings.Join(atoms, "\n")
	}
}

func consumeDecl(ext string, lines []string, start int) (string, int, bool) {
	first := lines[start]
	trim := strings.TrimSpace(first)
	key := extractDeclKey(ext, trim)
	if key == "" {
		return "", start, false
	}

	if ext == ".py" {
		// Indentation-based Python block.
		baseIndent := leadingSpaces(first)
		j := start + 1
		for j < len(lines) {
			t := strings.TrimSpace(lines[j])
			if t == "" {
				j++
				continue
			}
			if leadingSpaces(lines[j]) <= baseIndent {
				break
			}
			j++
		}
		for j > start+1 && strings.TrimSpace(lines[j-1]) == "" {
			j--
		}
		return key, j, true
	}

	// Brace-delimited declaration (Go, Rust, TS, JS, C/C++).
	depth := 0
	seenBrace := false
	for j := start; j < len(lines); j++ {
		o, c := countBraces(lines[j])
		if o > 0 {
			seenBrace = true
		}
		depth += o - c
		if seenBrace && depth <= 0 {
			return key, j + 1, true
		}
		// Single-line declaration without braces (e.g. const/type alias/export const).
		if !seenBrace && j == start && (strings.HasSuffix(strings.TrimSpace(lines[j]), ";") ||
			(ext == ".go" && !strings.HasSuffix(strings.TrimSpace(lines[j]), "{") && !strings.HasSuffix(strings.TrimSpace(lines[j]), "("))) {
			return key, j + 1, true
		}
	}
	return key, len(lines), true
}

func extractDeclKey(ext, trim string) string {
	switch ext {
	case ".go":
		if strings.HasPrefix(trim, "func ") {
			rest := strings.TrimSpace(strings.TrimPrefix(trim, "func "))
			recv := ""
			if strings.HasPrefix(rest, "(") {
				if rp := strings.Index(rest, ")"); rp > 0 {
					recv = strings.TrimSpace(rest[1:rp]) + "."
					rest = strings.TrimSpace(rest[rp+1:])
				}
			}
			name := takeIdent(rest)
			if name != "" {
				return "func:" + recv + name
			}
		}
		for _, kw := range []string{"type ", "const ", "var "} {
			if strings.HasPrefix(trim, kw) {
				name := takeIdent(strings.TrimSpace(strings.TrimPrefix(trim, kw)))
				if name != "" {
					return strings.TrimSpace(kw) + ":" + name
				}
			}
		}

	case ".rs":
		s := trim
		for _, pref := range []string{"pub(crate) ", "pub(super) ", "pub ", "async ", "unsafe ", "extern \"C\" "} {
			s = strings.TrimPrefix(s, pref)
		}
		for _, kw := range []string{"fn ", "struct ", "enum ", "trait ", "type ", "const ", "static ", "mod "} {
			if strings.HasPrefix(s, kw) {
				name := takeIdent(strings.TrimSpace(strings.TrimPrefix(s, kw)))
				if name != "" {
					return strings.TrimSpace(kw) + ":" + name
				}
			}
		}
		if strings.HasPrefix(s, "impl ") {
			hdr := s
			if lb := strings.Index(hdr, "{"); lb > 0 {
				hdr = strings.TrimSpace(hdr[:lb])
			}
			return "impl:" + hdr
		}

	case ".ts", ".tsx", ".js", ".jsx":
		s := strings.TrimPrefix(trim, "export default ")
		s = strings.TrimPrefix(s, "export ")
		s = strings.TrimPrefix(s, "async ")
		for _, kw := range []string{"function ", "class ", "interface ", "type ", "enum ", "const ", "let "} {
			if strings.HasPrefix(s, kw) {
				name := takeIdent(strings.TrimSpace(strings.TrimPrefix(s, kw)))
				if name != "" {
					return strings.TrimSpace(kw) + ":" + name
				}
			}
		}

	case ".py":
		s := strings.TrimPrefix(trim, "async ")
		for _, kw := range []string{"def ", "class "} {
			if strings.HasPrefix(s, kw) {
				name := takeIdent(strings.TrimSpace(strings.TrimPrefix(s, kw)))
				if name != "" {
					return strings.TrimSpace(kw) + ":" + name
				}
			}
		}
		if idx := strings.Index(trim, "="); idx > 0 {
			name := takeIdent(strings.TrimSpace(trim[:idx]))
			if name != "" {
				return "var:" + name
			}
		}

	case ".c", ".h", ".cc", ".cpp":
		if lp := strings.Index(trim, "("); lp > 0 {
			fields := strings.Fields(trim[:lp])
			if len(fields) > 0 {
				name := strings.TrimLeft(fields[len(fields)-1], "*")
				if name != "" {
					return "fn:" + name
				}
			}
		}
		for _, kw := range []string{"struct ", "enum ", "typedef "} {
			if strings.HasPrefix(trim, kw) {
				return "type:" + takeIdent(strings.TrimPrefix(trim, kw))
			}
		}
	}
	return ""
}

func takeIdent(s string) string {
	end := 0
	for end < len(s) {
		c := s[end]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			end++
		} else {
			break
		}
	}
	return s[:end]
}

func leadingSpaces(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func countBraces(line string) (int, int) {
	o, c := 0, 0
	inStr := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inStr != 0 {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '{' {
			o++
		} else if ch == '}' {
			c++
		}
	}
	return o, c
}

func slicesEqualStr(a, b []string) bool {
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
