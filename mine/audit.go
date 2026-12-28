package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	auditStatusOK      = "Static check: OK"
	auditStatusWrapper = "Needs wrapper"
	auditStatusWarning = "Static warning"
)

type auditFinding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // "wrapper" | "warning"
	Message  string `json:"message"`
	Line     int    `json:"line,omitempty"`
}

type auditResult struct {
	Step         string         `json:"step"`
	Skill        string         `json:"skill"`
	SkillMD      string         `json:"skillMD,omitempty"`
	Status       string         `json:"status"`
	Experimental bool           `json:"experimental"`
	Notice       string         `json:"notice"`
	Findings     []auditFinding `json:"findings"`
}

const auditExperimentalNotice = "Experimental static check until Skill Quality & Evals (1.3.0) ships properly tested and hardened."

var (
	negationPrefixRe = regexp.MustCompile(`(?i)\b(never|do\s+not|don't|did\s+not|didn't|must\s+not|mustn't|should\s+not|shouldn't|cannot|can't|without|no|reads\s+only|read-only|change\s+nothing|forbid(?:s|den)?|refuse(?:s)?|prohibit(?:s|ed)?|not\s+allowed\s+to|leaves?\s+.{0,24}\s+alone|stop\s+before|avoid)\b`)
	editDirectiveRe  = regexp.MustCompile(`(?i)\b(edit\s+(?:the\s+)?(?:files?|code|source|repo)|modify\s+(?:the\s+)?(?:files?|code|source|repo)|write\s+(?:the\s+)?(?:code|files?|patch|changes|fixes?)|patch\s+(?:the\s+)?(?:files?|code|bugs?)|fix\s+(?:the\s+)?(?:bugs?|issues?|code|errors?|defects?)|apply\s+(?:the\s+)?(?:fixes?|patches?|changes?)|commit\s+(?:your\s+)?(?:fixes?|changes?)|auto-?fix)\b`)
	mcpDirectiveRe   = regexp.MustCompile(`(?i)(?:\bmcp__[a-z0-9_]+|\b(?:use|call|invoke|query|fetch\s+from|connect\s+to)\s+(?:the\s+)?(?:[a-z0-9_-]+\s+)?mcp(?:\s+(?:tool|server|connector))?|\bmcp\s+(?:tool|server)s?\b)`)
	editToolNames    = map[string]bool{"edit": true, "write": true, "multiedit": true, "notebookedit": true, "edit_file": true, "write_file": true}
)

func hasGuardrail(eff stepConfig, name string) bool {
	for _, g := range eff.Guardrails {
		if strings.EqualFold(strings.TrimSpace(g), name) {
			return true
		}
	}
	return false
}

func isArcaderySkillPath(dir string) bool {
	if dir == "" {
		return false
	}
	m := cleanPath(mineDir())
	c := cleanPath(dir)
	return strings.HasPrefix(c, filepath.Join(m, "skills")+string(os.PathSeparator)) ||
		strings.HasPrefix(c, filepath.Join(m, "skills-claude")+string(os.PathSeparator))
}

func splitClauses(line string) []string {
	// Split a line into independent clauses at sentence boundaries and semicolons.
	line = strings.ReplaceAll(line, ";", "\n")
	line = strings.ReplaceAll(line, ". ", "\n")
	return strings.Split(line, "\n")
}

func clauseNegatedBefore(clause string, matchStart int) bool {
	prefix := clause[:matchStart]
	return negationPrefixRe.MatchString(prefix)
}

func parseFrontmatterAllowedTools(text string) []string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil
	}
	var out []string
	inList := false
	for _, raw := range lines[1:] {
		t := strings.TrimSpace(raw)
		if t == "---" {
			break
		}
		if rest, ok := strings.CutPrefix(t, "allowed-tools:"); ok {
			rest = strings.TrimSpace(rest)
			if rest == "" {
				inList = true
				continue
			}
			rest = strings.Trim(rest, "[]")
			for _, tok := range strings.Split(rest, ",") {
				tok = strings.Trim(strings.TrimSpace(tok), `"'`)
				if tok != "" {
					out = append(out, tok)
				}
			}
			inList = false
			continue
		}
		if inList {
			if strings.HasPrefix(t, "-") {
				tok := strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "-")), `"'`)
				if tok != "" {
					out = append(out, tok)
				}
			} else if t != "" {
				inList = false
			}
		}
	}
	return out
}

func stripFrontmatter(text string) (body string, startLine int) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return text, 1
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.Join(lines[i+1:], "\n"), i + 2
		}
	}
	return text, 1
}

// auditStep performs negation-aware static checks on the resolved SKILL.md for a step.
// It is strictly read-only and NEVER mutates any skill file.
func auditStep(folder, step string, eff stepConfig, harness string) auditResult {
	res := auditResult{
		Step:         step,
		Skill:        eff.Skill,
		Status:       auditStatusOK,
		Experimental: true,
		Notice:       auditExperimentalNotice,
		Findings:     []auditFinding{},
	}
	if eff.Skill == "" {
		res.Status = auditStatusWarning
		res.Findings = append(res.Findings, auditFinding{
			Code:     "missing-skill",
			Severity: "warning",
			Message:  fmt.Sprintf("No skill configured for step %s.", step),
		})
		return res
	}
	dir := resolveSkillDir(folder, harness, eff.Skill)
	if dir == "" {
		res.Status = auditStatusWarning
		res.Findings = append(res.Findings, auditFinding{
			Code:     "skill-not-found",
			Severity: "warning",
			Message:  fmt.Sprintf("Skill %q could not be found in project, global, or Arcadery skill directories.", eff.Skill),
		})
		return res
	}
	mdPath := filepath.Join(dir, "SKILL.md")
	res.SkillMD = mdPath
	rawBytes, err := os.ReadFile(mdPath)
	if err != nil {
		res.Status = auditStatusWarning
		res.Findings = append(res.Findings, auditFinding{
			Code:     "skill-unreadable",
			Severity: "warning",
			Message:  fmt.Sprintf("Could not read %s: %v", mdPath, err),
		})
		return res
	}
	text := string(rawBytes)
	body, startLine := stripFrontmatter(text)
	allowedTools := parseFrontmatterAllowedTools(text)
	isArcadery := isArcaderySkillPath(dir)

	// 1. Verdict line contract check (Needs wrapper — satisfied by verdict-contract guardrail).
	if !hasGuardrail(eff, "verdict-contract") {
		switch step {
		case "build":
			if !strings.Contains(text, "BUILT") {
				res.Findings = append(res.Findings, auditFinding{
					Code:     "missing-verdict",
					Severity: "wrapper",
					Message:  "Build skill does not specify the BUILT <commit> verdict line (wrap with verdict-contract guardrail).",
				})
			}
		case "review":
			if !strings.Contains(text, "PASS") || !strings.Contains(text, "BLOCKED") {
				res.Findings = append(res.Findings, auditFinding{
					Code:     "missing-verdict",
					Severity: "wrapper",
					Message:  "Review skill does not specify PASS <commit> / BLOCKED <commit> verdicts (wrap with verdict-contract guardrail).",
				})
			}
		case "test", "live":
			if !strings.Contains(text, "PASS") || !strings.Contains(text, "BROKEN") {
				res.Findings = append(res.Findings, auditFinding{
					Code:     "missing-verdict",
					Severity: "wrapper",
					Message:  "Test skill does not specify PASS <commit> / BROKEN <commit> verdicts (wrap with verdict-contract guardrail).",
				})
			}
		}
	}

	// 2. Roadmap stage/hook contract for non-Arcadery custom skills (Needs wrapper — satisfied by stage-recording guardrail).
	if !isArcadery && !hasGuardrail(eff, "stage-recording") && (step == "build" || step == "review" || step == "test" || step == "ship") {
		lower := strings.ToLower(text)
		if !strings.Contains(lower, "arcadery roadmap") && !strings.Contains(lower, "roadmap stage") && !strings.Contains(lower, "roadmap worked") {
			res.Findings = append(res.Findings, auditFinding{
				Code:     "missing-stage-hook",
				Severity: "wrapper",
				Message:  "Custom skill does not mention Arcadery roadmap stage recording (wrap with stage-recording guardrail).",
			})
		}
	}

	// 3. Read-only boundary check on review / test / live (Static warning — NEVER suppressed by guardrails).
	if step == "review" || step == "test" || step == "live" {
		for _, tool := range allowedTools {
			if editToolNames[strings.ToLower(tool)] {
				res.Findings = append(res.Findings, auditFinding{
					Code:     "readonly-allowed-tool",
					Severity: "warning",
					Message:  fmt.Sprintf("Frontmatter allowed-tools grants write/edit tool %q on read-only step %s.", tool, step),
				})
			}
		}
		for idx, line := range strings.Split(body, "\n") {
			for _, clause := range splitClauses(line) {
				loc := editDirectiveRe.FindStringIndex(clause)
				if loc == nil {
					continue
				}
				if clauseNegatedBefore(clause, loc[1]) {
					continue
				}
				// Ignore clauses describing reviewing/checking someone else's fix (e.g. "reviewing a fix").
				lowerPrefix := strings.ToLower(clause[:loc[0]])
				if strings.Contains(lowerPrefix, "reviewing") || strings.Contains(lowerPrefix, "verify") || strings.Contains(lowerPrefix, "confirm") || strings.Contains(lowerPrefix, "when ") || strings.Contains(lowerPrefix, "if ") {
					continue
				}
				res.Findings = append(res.Findings, auditFinding{
					Code:     "readonly-edit-directive",
					Severity: "warning",
					Line:     startLine + idx,
					Message:  fmt.Sprintf("Line %d contains an affirmative edit/fix directive (%q) on read-only step %s.", startLine+idx, clause[loc[0]:loc[1]], step),
				})
				break
			}
		}
	}

	// 4. MCP tool reference check when mcp is "none" (Static warning).
	if eff.MCP == "" || eff.MCP == "none" {
		for _, tool := range allowedTools {
			if strings.HasPrefix(strings.ToLower(tool), "mcp__") {
				res.Findings = append(res.Findings, auditFinding{
					Code:     "mcp-disabled-tool",
					Severity: "warning",
					Message:  fmt.Sprintf("Frontmatter allowed-tools references MCP tool %q while step %s has mcp=\"none\".", tool, step),
				})
			}
		}
		for idx, line := range strings.Split(body, "\n") {
			for _, clause := range splitClauses(line) {
				loc := mcpDirectiveRe.FindStringIndex(clause)
				if loc == nil {
					continue
				}
				if clauseNegatedBefore(clause, loc[1]) {
					continue
				}
				res.Findings = append(res.Findings, auditFinding{
					Code:     "mcp-disabled-reference",
					Severity: "warning",
					Line:     startLine + idx,
					Message:  fmt.Sprintf("Line %d references MCP (%q) while step %s has mcp=\"none\".", startLine+idx, clause[loc[0]:loc[1]], step),
				})
				break
			}
		}
	}

	// Roll up status: Static warning > Needs wrapper > Static check: OK.
	for _, f := range res.Findings {
		if f.Severity == "warning" {
			res.Status = auditStatusWarning
			break
		}
		if f.Severity == "wrapper" {
			res.Status = auditStatusWrapper
		}
	}
	return res
}
