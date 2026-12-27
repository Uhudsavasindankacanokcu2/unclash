package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unclash/internal/fleet"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/merge"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/report"
	"github.com/Uhudsavasindankacanokcu2/unclash/internal/semantic"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

func ServeStdio(version string, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		resp, ok := HandleRequest(version, line)
		if !ok {
			continue
		}
		if _, err := fmt.Fprintln(w, resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func HandleRequest(version, line string) (string, bool) {
	var req rpcRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return "", false
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return "", false
	}
	id := req.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}

	resp := rpcResponse{JSONRPC: "2.0", ID: id}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "unclash", "version": version},
		}
	case "tools/list":
		resp.Result = map[string]any{
			"tools": []map[string]any{
				{
					"name":        "unclash_merge",
					"description": "Perform a structural 3-way merge across base, ours, and theirs content for code, JSON, YAML (anchor-preserving), TOML, .env, or Markdown tables, with optional git rerere cache seeding.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"filepath":    map[string]any{"type": "string"},
							"base":        map[string]any{"type": "string"},
							"ours":        map[string]any{"type": "string"},
							"theirs":      map[string]any{"type": "string"},
							"seed_rerere": map[string]any{"type": "boolean"},
							"repo":        map[string]any{"type": "string"},
						},
						"required": []string{"filepath", "base", "ours", "theirs"},
					},
				},
				{
					"name":        "unclash_check",
					"description": "Detect cross-file semantic build-poison clashes (signature drift, duplicate symbols/routes/migrations, removed imports) between two Git branches.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"repo":     map[string]any{"type": "string"},
							"branch_a": map[string]any{"type": "string"},
							"branch_b": map[string]any{"type": "string"},
							"base":     map[string]any{"type": "string"},
						},
						"required": []string{"branch_a", "branch_b"},
					},
				},
				{
					"name":        "unclash_matrix",
					"description": "Compute an N x N multi-branch conflict matrix (diff3 vs unclash structural vs semantic clashes) and minimum-friction merge order.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"repo":     map[string]any{"type": "string"},
							"branches": map[string]any{"type": "string"},
						},
					},
				},
				{
					"name":        "unclash_lease",
					"description": "Claim, release, or list atomic file/symbol footprint leases in .git/unclash/leases.json to prevent parallel AI agents from colliding.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"action": map[string]any{"type": "string"},
							"repo":   map[string]any{"type": "string"},
							"agent":  map[string]any{"type": "string"},
							"target": map[string]any{"type": "string"},
							"ttl":    map[string]any{"type": "string"},
						},
						"required": []string{"action"},
					},
				},
			},
		}
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Result = toolErr("invalid params: " + err.Error())
		} else {
			out, err := dispatch(params.Name, params.Arguments)
			if err != nil {
				resp.Result = toolErr(err.Error())
			} else {
				resp.Result = map[string]any{
					"content": []map[string]any{{"type": "text", "text": out}},
				}
			}
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found"}
	}
	b, _ := json.Marshal(resp)
	return string(b), true
}

func toolErr(msg string) map[string]any {
	return map[string]any{
		"isError": true,
		"content": []map[string]any{{"type": "text", "text": msg}},
	}
}

func sarg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	v, _ := args[key].(string)
	return strings.TrimSpace(v)
}

func dispatch(name string, args map[string]any) (string, error) {
	switch name {
	case "unclash_merge":
		fp := sarg(args, "filepath")
		base, _ := args["base"].(string)
		ours, _ := args["ours"].(string)
		theirs, _ := args["theirs"].(string)
		if fp == "" {
			return "", fmt.Errorf("unclash_merge requires 'filepath'")
		}
		res := merge.ThreeWay(fp, base, ours, theirs)
		if seed, _ := args["seed_rerere"].(bool); seed && res.Conflicts == 0 {
			repo := sarg(args, "repo")
			if repo == "" {
				repo = "."
			}
			if id, ok, err := fleet.SeedRerere(repo, base, ours, theirs, res.Merged); err == nil && ok {
				res.Notes = append(res.Notes, "seeded git rr-cache/"+id)
			}
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), nil

	case "unclash_check":
		repo := sarg(args, "repo")
		if repo == "" {
			repo = "."
		}
		a := sarg(args, "branch_a")
		b := sarg(args, "branch_b")
		if a == "" || b == "" {
			return "", fmt.Errorf("unclash_check requires 'branch_a' and 'branch_b'")
		}
		rep, err := semantic.CheckGitBranches(repo, a, b, sarg(args, "base"))
		if err != nil {
			return "", err
		}
		return report.FormatCheckText(rep), nil

	case "unclash_matrix":
		repo := sarg(args, "repo")
		if repo == "" {
			repo = "."
		}
		var brs []string
		if raw := sarg(args, "branches"); raw != "" {
			for _, x := range strings.Split(raw, ",") {
				if t := strings.TrimSpace(x); t != "" {
					brs = append(brs, t)
				}
			}
		}
		rep, err := fleet.ComputeMatrix(repo, brs)
		if err != nil {
			return "", err
		}
		return report.FormatMatrixText(rep), nil

	case "unclash_lease":
		repo := sarg(args, "repo")
		if repo == "" {
			repo = "."
		}
		act := strings.ToLower(sarg(args, "action"))
		switch act {
		case "claim":
			agent := sarg(args, "agent")
			target := sarg(args, "target")
			if agent == "" || target == "" {
				return "", fmt.Errorf("lease claim requires 'agent' and 'target'")
			}
			ttl := 15 * time.Minute
			if rawTTL := sarg(args, "ttl"); rawTTL != "" {
				if d, err := time.ParseDuration(rawTTL); err == nil && d > 0 {
					ttl = d
				}
			}
			l, conflict, err := fleet.ClaimLease(repo, agent, target, ttl)
			if err != nil {
				return "", err
			}
			if conflict != nil {
				return fmt.Sprintf("CONFLICT: target %s overlaps active lease held by %s on %s (expires %s)", target, conflict.Agent, conflict.Target, conflict.ExpiresAt.Format(time.RFC3339)), nil
			}
			return fmt.Sprintf("CLAIMED: %s reserved %s until %s", l.Agent, l.Target, l.ExpiresAt.Format(time.RFC3339)), nil
		case "release":
			agent := sarg(args, "agent")
			if agent == "" {
				return "", fmt.Errorf("lease release requires 'agent'")
			}
			n, err := fleet.ReleaseLease(repo, agent, sarg(args, "target"))
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("RELEASED %d lease(s) for %s", n, agent), nil
		case "list", "status":
			list, err := fleet.ListLeases(repo)
			if err != nil {
				return "", err
			}
			if len(list) == 0 {
				return "No active leases.", nil
			}
			b, _ := json.MarshalIndent(list, "", "  ")
			return string(b), nil
		default:
			return "", fmt.Errorf("unknown lease action %q (use claim|release|list)", act)
		}

	default:
		_ = os.Getenv("HOME")
		return "", fmt.Errorf("unknown tool %q", name)
	}
}
