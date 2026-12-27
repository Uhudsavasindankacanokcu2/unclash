package report

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/fleet"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/semantic"
)

func FormatCheckText(r *semantic.CheckReport) string {
	status := "CLEAN"
	if len(r.Findings) > 0 {
		status = fmt.Sprintf("%d semantic clash(es)", len(r.Findings))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "unclash check  [%s]  %s <-> %s (base=%s)\n", status, r.BranchA, r.BranchB, shortRev(r.BaseRef))
	if len(r.Findings) == 0 {
		b.WriteString("  no cross-file semantic build-poison conflicts detected.\n")
		return b.String()
	}
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "  [%-8s] %-20s %s\n", strings.ToUpper(string(f.Severity)), f.RuleID, f.Title)
		fmt.Fprintf(&b, "             sideA: %s  |  sideB: %s\n", f.SideAFile, f.SideBFile)
		fmt.Fprintf(&b, "             fix:   %s\n", f.Remediation)
	}
	return b.String()
}

func FormatCheckJSON(r *semantic.CheckReport) string {
	b, _ := json.MarshalIndent(r, "", "  ")
	return string(b) + "\n"
}

func FormatCheckSARIF(r *semantic.CheckReport, version string) string {
	results := make([]map[string]any, 0, len(r.Findings))
	for _, f := range r.Findings {
		lvl := "error"
		if f.Severity == semantic.SevMedium {
			lvl = "warning"
		}
		uri := strings.Split(f.SideBFile, ":")[0]
		results = append(results, map[string]any{
			"ruleId":  f.RuleID,
			"level":   lvl,
			"message": map[string]any{"text": f.Title + ". " + f.Detail + " Fix: " + f.Remediation},
			"locations": []map[string]any{{
				"physicalLocation": map[string]any{
					"artifactLocation": map[string]any{"uri": uri},
				},
			}},
		})
	}
	doc := map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []map[string]any{{
			"tool": map[string]any{
				"driver": map[string]any{
					"name":           "unclash",
					"version":        version,
					"informationUri": "https://github.com/Uhudsavasindankacanokcu2/unclash",
				},
			},
			"results": results,
		}},
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return string(b) + "\n"
}

func FormatCheckPRComment(r *semantic.CheckReport) string {
	var b strings.Builder
	b.WriteString("<!-- unclash-pr-comment -->\n")
	fmt.Fprintf(&b, "### unclash Semantic Merge Check (`%s` vs `%s`, %d clash(es))\n\n", r.BranchA, r.BranchB, len(r.Findings))
	if len(r.Findings) == 0 {
		b.WriteString("No cross-file signature drift, duplicate definitions, or removed-import clashes detected.\n")
		return b.String()
	}
	b.WriteString("| Severity | Rule | Side A | Side B | Finding |\n| :--- | :--- | :--- | :--- | :--- |\n")
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "| **%s** | `%s` | `%s` | `%s` | %s |\n",
			strings.ToUpper(string(f.Severity)), f.RuleID, f.SideAFile, f.SideBFile, f.Title)
	}
	return b.String()
}

func FormatMatrixText(r *fleet.MatrixReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "unclash fleet matrix  (%d branches, %d pairs)\n", len(r.Branches), len(r.Pairs))
	fmt.Fprintf(&b, "  diff3 conflicts=%d  ->  unclash structural conflicts=%d  |  semantic clashes=%d\n\n",
		r.TotalDiff3Conflicts, r.TotalUnclashConfl, r.TotalSemanticClash)
	b.WriteString("Pairwise Matrix:\n")
	for _, p := range r.Pairs {
		fmt.Fprintf(&b, "  %-18s <-> %-18s  shared=%-2d  diff3=%-2d  unclash=%-2d  semantic=%-2d  saved=%d\n",
			p.BranchA, p.BranchB, p.SharedFiles, p.Diff3Conflicts, p.UnclashConflicts, p.SemanticClashes, p.CommutativeSaved)
	}
	fmt.Fprintf(&b, "\nRecommended Minimum-Friction Merge Order:\n  %s\n", strings.Join(r.RecommendedOrder, " -> "))
	return b.String()
}

func FormatMatrixJSON(r *fleet.MatrixReport) string {
	b, _ := json.MarshalIndent(r, "", "  ")
	return string(b) + "\n"
}

func RenderMatrixHTML(r *fleet.MatrixReport) string {
	var rows strings.Builder
	for _, p := range r.Pairs {
		cls := "ok"
		if p.UnclashConflicts > 0 || p.SemanticClashes > 0 {
			cls = "crit"
		}
		fmt.Fprintf(&rows, `<tr><td><code>%s</code> &harr; <code>%s</code></td><td>%d</td><td class="warn">%d</td><td class="%s">%d</td><td class="%s">%d</td><td class="ok">+%d</td></tr>`,
			html.EscapeString(p.BranchA), html.EscapeString(p.BranchB),
			p.SharedFiles, p.Diff3Conflicts, cls, p.UnclashConflicts, cls, p.SemanticClashes, p.CommutativeSaved)
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>unclash Fleet Merge Matrix</title>
<style>
:root{color-scheme:dark;--bg:#111110;--card:#181816;--line:#2a2a26;--fg:#f4f3ee;--muted:#9e9b90;--ok:#34d399;--warn:#f59e0b;--crit:#f43f5e}
*{box-sizing:border-box}body{margin:0;padding:32px;background:var(--bg);color:var(--fg);font:14px/1.55 ui-monospace,SFMono-Regular,Menlo,monospace}
.wrap{max-width:1040px;margin:0 auto}h1{margin:0 0 8px;font-size:20px}h2{margin:24px 0 10px;font-size:13px;color:var(--muted);text-transform:uppercase;letter-spacing:.08em}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:12px;margin:18px 0}
.kpi{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px}.kpi .l{font-size:11px;color:var(--muted);text-transform:uppercase}.kpi .v{font-size:22px;font-weight:700}
table{width:100%%;border-collapse:collapse;background:var(--card);border:1px solid var(--line);border-radius:8px;overflow:hidden}
th,td{padding:10px 12px;border-bottom:1px solid var(--line);text-align:left}th{color:var(--muted);font-size:11px;text-transform:uppercase}
.ok{color:var(--ok)}.warn{color:var(--warn)}.crit{color:var(--crit)}
.order{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:14px;color:var(--ok)}
</style>
</head>
<body>
<div class="wrap">
  <h1>unclash Multi-Agent Fleet Collision Matrix</h1>
  <div class="grid">
    <div class="kpi"><div class="l">Branches</div><div class="v">%d</div></div>
    <div class="kpi"><div class="l">diff3 Conflicts</div><div class="v warn">%d</div></div>
    <div class="kpi"><div class="l">unclash Conflicts</div><div class="v ok">%d</div></div>
    <div class="kpi"><div class="l">Semantic Clashes</div><div class="v crit">%d</div></div>
  </div>
  <h2>Recommended Merge Order</h2>
  <div class="order">%s</div>
  <h2>Pairwise Branch Matrix</h2>
  <table><thead><tr><th>Pair</th><th>Shared Files</th><th>diff3</th><th>unclash</th><th>Semantic</th><th>Auto-Resolved</th></tr></thead><tbody>%s</tbody></table>
</div>
</body>
</html>
`,
		len(r.Branches), r.TotalDiff3Conflicts, r.TotalUnclashConfl, r.TotalSemanticClash,
		html.EscapeString(strings.Join(r.RecommendedOrder, " -> ")),
		rows.String(),
	)
}

func shortRev(r string) string {
	if len(r) > 10 {
		return r[:10]
	}
	return r
}
