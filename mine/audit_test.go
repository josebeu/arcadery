package main

import (
	"path/filepath"
	"testing"
)

func TestAuditShippedSkillsAllOK(t *testing.T) {
	_, projA, _ := setupStepTestEnv(t)
	cfg, _ := loadProjectConfig(projA)

	for _, step := range stepOrder {
		eff := effectiveStepConfig(projA, step, cfg)
		ar := auditStep(projA, step, eff, claude)
		if ar.Status != auditStatusOK {
			t.Errorf("shipped default skill for step %s (%s): got %q findings=%+v, want %q",
				step, eff.Skill, ar.Status, ar.Findings, auditStatusOK)
		}
		if !ar.Experimental || ar.Notice == "" {
			t.Errorf("step %s missing experimental audit metadata: %+v", step, ar)
		}
	}
}

func TestAuditNegationAwareAndGuardrails(t *testing.T) {
	_, projA, _ := setupStepTestEnv(t)

	// 1. Custom review skill with negated edit/MCP statements + verdict + stage hook -> Static check: OK.
	cleanReview := filepath.Join(projA, ".claude", "skills", "clean-review", "SKILL.md")
	writeFile(t, cleanReview, `---
name: clean-review
description: Negated prohibitions only
---
Reads only; never edit files and do not modify code.
Run without MCP and never fix issues directly.
Record stage via arcadery roadmap worked.
Output PASS <commit> or BLOCKED <commit>.
`)
	cleanHash := sha256File(t, cleanReview)
	arClean := auditStep(projA, "review", stepConfig{Skill: "clean-review", MCP: "none"}, claude)
	if arClean.Status != auditStatusOK {
		t.Fatalf("negated review skill false-positived: %+v", arClean)
	}

	// 2. Custom review skill missing verdict and stage hook -> Needs wrapper, then Static check: OK once guardrails configured.
	noVerdict := filepath.Join(projA, ".claude", "skills", "plain-review", "SKILL.md")
	writeFile(t, noVerdict, `---
name: plain-review
---
Review the pull request carefully. Never edit files.
`)
	arWrap := auditStep(projA, "review", stepConfig{Skill: "plain-review", MCP: "none"}, claude)
	if arWrap.Status != auditStatusWrapper {
		t.Fatalf("expected Needs wrapper, got %+v", arWrap)
	}
	arWrappedOK := auditStep(projA, "review", stepConfig{
		Skill:      "plain-review",
		MCP:        "none",
		Guardrails: []string{"verdict-contract", "stage-recording"},
	}, claude)
	if arWrappedOK.Status != auditStatusOK {
		t.Fatalf("expected Static check: OK after guardrails, got %+v", arWrappedOK)
	}

	// 3. Review skill with affirmative edit directive -> Static warning EVEN when guardrails are configured!
	badReview := filepath.Join(projA, ".claude", "skills", "fixing-review", "SKILL.md")
	writeFile(t, badReview, `---
name: fixing-review
---
Inspect the diff and edit the files to fix the bugs directly before approving.
Also call the Jira MCP server to transition the ticket.
PASS <commit> or BLOCKED <commit>.
`)
	badHash := sha256File(t, badReview)
	arBad := auditStep(projA, "review", stepConfig{
		Skill:      "fixing-review",
		MCP:        "none",
		Guardrails: []string{"verdict-contract", "stage-recording", "read-only-boundary"},
	}, claude)
	if arBad.Status != auditStatusWarning {
		t.Fatalf("expected Static warning for affirmative edit directive on review, got %+v", arBad)
	}
	foundEdit, foundMCP := false, false
	for _, f := range arBad.Findings {
		if f.Code == "readonly-edit-directive" {
			foundEdit = true
		}
		if f.Code == "mcp-disabled-reference" {
			foundMCP = true
		}
	}
	if !foundEdit || !foundMCP {
		t.Errorf("expected both readonly-edit-directive and mcp-disabled-reference, got %+v", arBad.Findings)
	}

	// Original SKILL.md files untouched.
	if sha256File(t, cleanReview) != cleanHash || sha256File(t, badReview) != badHash {
		t.Errorf("audit mutated SKILL.md files")
	}
}
