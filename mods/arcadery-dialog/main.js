// Self-contained GPUI modal overlay for Arcadery (frame: "none", Umbra 2.1):
//   mode: "step-config"  — per-project step skill & settings editor + Skill Audit + Discuss with Pan + inline confirmation diff
//   mode: "risk-warning" — Start-time Risk Warning modal with Continue to Start, Open Step Configuration, and per-risk ack
//   mode: "setup-wizard" — First-run / Add Project shepherd onboarding wizard + Recommended Auto-map CTA
//   mode: "automap"      — Recommended Auto-map screen-movement disclosure, live hardening loop progress, and Stop/Cancel rollback
//   mode: "mode-labels"  — Rename delivery mode labels (single right-click edit OR all-3 Arcadery settings view)
//   mode: "update"       — Self-update check, checksum-verified install, and rollback confirmation dialog
import { View, div } from "gpui-kit";
import { h_flex, v_flex, InputState, Input } from "gpui-base";
import { checking, closeOverlay, exec, home, notify, props, readTextFile, run, setShared, shared, theme } from "herdr";
import { findPan, helper, normPath } from "./env.js";
import { GLASS, GLASS_STRONG, LINE, EDGE, MODAL_BG, PANEL, badge, button, chip, display, infoIcon, mono, tune, veil, well } from "./ui.js";

const AUDIT_EXPERIMENTAL_TIP = "Experimental static check until Skill Quality & Evals (1.3.0) ships properly tested and hardened.";
const NON_MOD_NOTICE = "Original skill files are never modified — Arcadery only adds deterministic workflow guardrails around them.";
const AUTOMAP_DISCLOSURE = "Pan will open a separate isolated Arcadery preview window, and your screen will move around on its own for a bit while Pan tests, adjusts guardrails, and re-tests your mapped skills until they are hardened and stable. Do not click inside the preview window while it runs. Your original skill files are never modified.";

const STEP_LABELS = { plan: "Plan", build: "Build", review: "Review", test: "Test", ship: "Ship", live: "Live check", retro: "Retro" };
const DEFAULT_MODES = { barrage: "Pipeline", flock: "Multi-Harness", solo: "Single-Harness" };
const MODE_DESCS = {
  barrage: "Deterministic Go flow deciding harnesses, skills, prompts, isolation, and hard caps.",
  flock: "Shepherd opens a separate live session per step on its configured harness.",
  solo: "One harness runs every step inside the shepherd's session via native subagents/swarms.",
};

const list = (x) => Array.isArray(x) ? x : [];

export default class ArcaderyDialog extends View {
  init(_props, cx) {
    const p = props() ?? {};
    this.overlay = p.overlay;
    this.mode = p.mode ?? "step-config";
    this.folder = p.folder ?? "";
    this.project = p.project ?? "this project";
    this.step = p.step ?? "review";
    this.version = p.version ?? "";
    this.source = p.source ?? "delivery";
    this.scope = p.scope ?? "repo";
    this.confirming = Boolean(p.startConfirm);
    this.handle = cx.focus_handle();
    this.handle.focus();
    this.loading = false;
    this.saving = false;
    this.error = null;
    this.notice = null;

    // Step-config state
    this.stepData = null;
    this.skills = [];
    this.draft = null;
    this.modelInput = null;
    this.mcpPathInput = null;

    // Risk-warning state
    this.risks = list(p.risks);
    this.acked = new Set();

    // Setup-wizard state
    this.wizKind = "semver";
    this.wizMcp = "none";
    this.wizId = null;
    this.wizProj = null;
    this.wizFolder = null;
    this.wizModel = null;

    // Automap state
    this.automapPhase = "confirm"; // "confirm" | "running" | "done"
    this.automapState = null;
    this.automapCancelled = false;
    this.automapStatePath = "";

    // Mode-labels state
    this.editWay = p.way ?? null; // null = all 3 settings view; "barrage"|"flock"|"solo" = single right-click edit
    this.modeInputs = {};
    this.modeLabels = { ...DEFAULT_MODES, ...(shared("mine.modeLabels") ?? {}) };

    // Update state
    const cachedUpd = shared("mine.update");
    this.updateInfo = (cachedUpd && typeof cachedUpd === "object") ? { ...cachedUpd } : null;
    if (p.latest || p.current || typeof p.updateAvailable === "boolean") {
      this.updateInfo = {
        ...(this.updateInfo ?? {}),
        ...(p.current ? { current: p.current } : {}),
        ...(p.latest ? { latest: p.latest } : {}),
        ...(typeof p.updateAvailable === "boolean" ? { updateAvailable: p.updateAvailable } : {}),
        ...(p.releaseUrl ? { releaseUrl: p.releaseUrl } : {}),
      };
    }

    if (!checking()) {
      setShared("mine.dialogOpen", true);
      setShared("mine.dialogId", this.overlay ?? null);
    }

    if (this.mode === "step-config") this.initStepConfig(cx);
    else if (this.mode === "risk-warning") this.initRiskWarning(cx);
    else if (this.mode === "setup-wizard") this.initSetupWizard(cx);
    else if (this.mode === "automap") this.initAutomap(cx);
    else if (this.mode === "mode-labels") this.initModeLabels(cx);
    else if (this.mode === "update") this.initUpdate(cx);
  }

  async close() {
    if (this.mode === "automap" && this.automapPhase === "running" && this.folder && !this.automapCancelled) {
      this.automapCancelled = true;
      await exec(helper(), ["automap-cancel", "--folder", this.folder, "--json"]).catch(() => null);
    }
    setShared("mine.dialogOpen", false);
    setShared("mine.dialogId", null);
  }

  dismiss() {
    if (this.overlay) closeOverlay(this.overlay);
  }

  // --- Step Config

  initStepConfig(cx) {
    this.modelInput = InputState.new({ value: "" });
    this.modelInput.on("change", (_e, cx) => { if (this.draft) this.draft.model = this.modelInput.value(); cx.notify(); });
    this.mcpPathInput = InputState.new({ value: "" });
    this.mcpPathInput.on("change", (_e, cx) => { if (this.draft && this.draft.mcpMode === "path") this.draft.mcp = this.mcpPathInput.value(); cx.notify(); });
    if (checking()) return;
    this.loadStep(cx);
  }

  loadStep(cx) {
    this.loading = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const [gRes, lRes] = await Promise.all([
          exec(helper(), ["steps", "get", this.step, "--folder", this.folder, "--scope", this.scope, "--json"]),
          exec(helper(), ["steps", "list", "--folder", this.folder, "--json"]),
        ]);
        if (gRes.code) throw new Error((gRes.stderr || "Failed to load step configuration").trim());
        const data = JSON.parse(gRes.stdout);
        const skillsData = !lRes.code ? JSON.parse(lRes.stdout) : { skills: [] };
        this.stepData = data;
        this.skills = list(skillsData?.skills);
        const eff = data.effective ?? {};
        const mcpVal = eff.mcp || "none";
        const mcpMode = mcpVal === "none" || mcpVal === "keep" ? mcpVal : "path";
        this.draft = {
          skill: eff.skill ?? "",
          companions: [...list(eff.companions)],
          guardrails: [...list(eff.guardrails)],
          model: eff.model ?? "",
          effort: eff.effort ?? "",
          mcpMode,
          mcp: mcpVal,
          codeMode: Boolean(eff.codeMode),
          parallel: eff.parallel || "subagents",
          freshReviewer: eff.freshReviewer !== false,
          maxRounds: Number(eff.maxRounds || 3),
          close: eff.close || (this.step === "ship" ? "tag" : ""),
        };
        this.modelInput?.set_value(this.draft.model);
        this.mcpPathInput?.set_value(mcpMode === "path" ? mcpVal : "");
        if (this.confirming && this.stepDiffs().length === 0) {
          // Preview confirmation demo: toggle a visible diff when opened directly in confirm mode.
          if (this.step === "review") this.draft.freshReviewer = !this.draft.freshReviewer;
          else this.draft.maxRounds = this.draft.maxRounds === 3 ? 4 : 3;
        }
      } catch (e) {
        this.error = String(e?.message ?? e);
      }
      this.loading = false;
      cx.notify();
    });
  }

  stepDiffs() {
    if (!this.stepData || !this.draft) return [];
    const before = this.stepData.effective ?? {};
    const d = this.draft;
    const diffs = [];
    const cmp = (field, label, a, b) => {
      const sa = Array.isArray(a) ? a.join(", ") || "none" : String(a ?? "");
      const sb = Array.isArray(b) ? b.join(", ") || "none" : String(b ?? "");
      if (sa !== sb) diffs.push({ field, label, before: sa || "default", after: sb || "default" });
    };
    cmp("skill", "Skill", before.skill ?? "", d.skill);
    cmp("companions", "Companions", list(before.companions), d.companions);
    cmp("model", "Model", before.model ?? "", d.model);
    cmp("effort", "Effort", before.effort ?? "", d.effort);
    cmp("mcp", "MCP", before.mcp || "none", d.mcpMode === "path" ? d.mcp : d.mcpMode);
    cmp("codeMode", "Code mode", Boolean(before.codeMode), d.codeMode);
    cmp("parallel", "Parallel", before.parallel || "subagents", d.parallel);
    cmp("freshReviewer", "Fresh reviewer", before.freshReviewer !== false, d.freshReviewer);
    cmp("maxRounds", "Max rounds", Number(before.maxRounds || 3), d.maxRounds);
    if (this.step === "ship") cmp("close", "Close mode", before.close || "tag", d.close || "tag");
    return diffs;
  }

  draftRisks() {
    const d = this.draft;
    if (!d) return [];
    const warnings = [];
    const mcp = d.mcpMode === "path" ? d.mcp : d.mcpMode;
    if (this.step === "review" && !d.freshReviewer) {
      warnings.push("Disabling Fresh reviewer lets the builder or shepherd pass Review without an independent fresh subagent.");
    }
    if (this.step === "review" && mcp && mcp !== "none") {
      warnings.push(`Enabling MCP (${mcp}) on Review expands tool access on a read-only verification step.`);
    }
    if (this.step === "ship" && d.close === "none") {
      warnings.push("Setting close=\"none\" skips release tag and PR merge verification before Retro.");
    }
    if (this.stepData?.audit?.status === "Static warning") {
      warnings.push("Skill Audit currently reports a Static warning for this step.");
    }
    return warnings;
  }

  saveStep(cx) {
    if (!this.draft || this.saving) return;
    this.saving = true;
    this.error = null;
    cx.notify();
    const d = this.draft;
    const mcpVal = d.mcpMode === "path" ? (d.mcp.trim() || "none") : d.mcpMode;
    const patch = {
      skill: d.skill,
      companions: d.companions,
      guardrails: d.guardrails,
      model: d.model.trim(),
      effort: d.effort,
      mcp: mcpVal,
      codeMode: d.codeMode,
      parallel: d.parallel,
      freshReviewer: d.freshReviewer,
      maxRounds: d.maxRounds,
    };
    if (this.step === "ship") patch.close = d.close || "tag";
    cx.spawn(async (cx) => {
      const r = await exec(helper(), [
        "steps", "set", this.step,
        "--folder", this.folder,
        "--scope", this.scope,
        "--json-patch", JSON.stringify(patch),
        "--json",
      ]).catch((e) => ({ code: 1, stderr: String(e) }));
      this.saving = false;
      if (r.code) {
        this.error = (r.stderr || "Could not save step configuration.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      setShared("mine.dialogResult", { kind: "step-saved", folder: this.folder, step: this.step, at: Date.now() });
      this.dismiss();
    });
  }

  resetStep(cx) {
    if (this.saving) return;
    this.saving = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["steps", "reset", this.step, "--folder", this.folder, "--scope", this.scope, "--json"])
        .catch((e) => ({ code: 1, stderr: String(e) }));
      this.saving = false;
      if (r.code) {
        this.error = (r.stderr || "Could not reset step.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      setShared("mine.dialogResult", { kind: "step-saved", folder: this.folder, step: this.step, at: Date.now() });
      this.confirming = false;
      this.loadStep(cx);
    });
  }

  discussWithPan(cx) {
    const pan = findPan();
    if (!pan) {
      this.error = "Pan is offline. Start Pan from the sidebar and try again.";
      cx.notify();
      return;
    }
    const audit = this.stepData?.audit ?? {};
    const findings = list(audit.findings).map((f) => `${f.code}: ${f.message}`).join("; ") || "none";
    const msg = `/discuss-step project="${this.project}" folder="${this.folder}" step="${this.step}" skill="${this.draft?.skill ?? ""}" audit="${audit.status ?? "unknown"}" findings="${findings}"`;
    this.dismiss();
    run("layout.select", { stack: "stage", child: "pan-view" });
    run("layout.select", { stack: "pan-body", child: "pan-terminal" });
    cx.spawn(async () => {
      const r = await exec("hc", ["send", pan.address, msg]).catch((e) => ({ code: 1, stderr: String(e) }));
      if (r.code) {
        notify({
          title: "Could not send Discuss with Pan",
          body: (r.stderr || "Pan's terminal may have unsent text or stopped.").trim(),
          level: "warning",
        });
      }
    });
  }

  // --- Risk Warning

  initRiskWarning(cx) {
    if (this.risks.length || checking() || !this.folder) return;
    this.loading = true;
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["steps", "risks", "--folder", this.folder, "--json"]).catch(() => null);
      if (r && !r.code) {
        try { this.risks = list(JSON.parse(r.stdout)?.risks); } catch {}
      }
      this.loading = false;
      cx.notify();
    });
  }

  continueFromRisks(cx) {
    if (this.saving) return;
    this.saving = true;
    cx.notify();
    cx.spawn(async () => {
      for (const risk of this.risks) {
        if (!this.acked.has(risk.id)) continue;
        await exec(helper(), [
          "steps", "ack",
          "--folder", this.folder,
          "--step", risk.step,
          "--risk", risk.id,
          "--hash", risk.configHash,
          "--json",
        ]).catch(() => null);
      }
      setShared("mine.dialogResult", {
        kind: "risk-continue",
        source: this.source,
        folder: this.folder,
        version: this.version,
        at: Date.now(),
      });
      this.dismiss();
    });
  }

  openFirstRiskyStep() {
    const firstStep = this.risks[0]?.step ?? "review";
    setShared("mine.dialogResult", {
      kind: "open-step",
      folder: this.folder,
      step: firstStep,
      project: this.project,
      at: Date.now(),
    });
    this.dismiss();
  }

  // --- Setup Wizard

  initSetupWizard() {
    this.wizId = InputState.new({ value: "" });
    this.wizProj = InputState.new({ value: "" });
    this.wizFolder = InputState.new({ value: this.folder || "" });
    this.wizModel = InputState.new({ value: "" });
  }

  createLead(cx) {
    if (this.saving) return;
    const id = this.wizId.value().trim().toLowerCase();
    const project = this.wizProj.value().trim();
    const folder = this.wizFolder.value().trim();
    const model = this.wizModel.value().trim();
    if (!id || !project || !folder) {
      this.error = "Enter shepherd id, project name, and project folder path.";
      cx.notify();
      return;
    }
    this.saving = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      await exec(helper(), ["init", "--json"]).catch(() => null);
      const argv = ["lead", "add", id, "--project", project, "--folder", folder, "--kind", this.wizKind, "--mcp", this.wizMcp, "--json"];
      if (model) argv.push("--model", model);
      const r = await exec(helper(), argv).catch((e) => ({ code: 1, stderr: String(e) }));
      this.saving = false;
      if (r.code) {
        this.error = (r.stderr || "Could not create shepherd.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      this.folder = folder;
      this.project = project;
      this.notice = `Created shepherd ${id} for ${project}.`;
      setShared("mine.dialogResult", { kind: "setup-done", folder, project, id, at: Date.now() });
      cx.notify();
    });
  }

  guideWithPan(cx) {
    const pan = findPan();
    if (!pan) {
      this.error = "Pan is offline. Start Pan from the sidebar and try again.";
      cx.notify();
      return;
    }
    const folderArg = this.wizFolder?.value().trim() || this.folder || "";
    this.dismiss();
    run("layout.select", { stack: "stage", child: "pan-view" });
    run("layout.select", { stack: "pan-body", child: "pan-terminal" });
    cx.spawn(async () => {
      const r = await exec("hc", ["send", pan.address, `/setup-arcadery ${folderArg}`.trim()]).catch((e) => ({ code: 1, stderr: String(e) }));
      if (r.code) notify({ title: "Could not message Pan", body: String(r.stderr || "Send failed"), level: "warning" });
    });
  }

  // --- Automap

  initAutomap() {
    this.automapPhase = "confirm";
    this.automapState = null;
    this.automapCancelled = false;
    this.automapStatePath = "";
  }

  startAutomap(cx) {
    if (!this.folder) {
      this.error = "Choose a project folder first.";
      cx.notify();
      return;
    }
    this.automapCancelled = false;
    this.automapPhase = "running";
    this.error = null;
    const statePath = `${home()}/.cache/mine/automap/dlg-${Date.now()}.json`;
    this.automapStatePath = statePath;
    this.automapState = { pass: 1, maxPasses: 5, phase: "Auditing", message: "Pass 1/5: Auditing -> Adjusting -> Re-testing" };
    cx.notify();
    // Poll live state file written by `arcadery automap-run` so progress updates pass-by-pass.
    cx.spawn(async (cx) => {
      let lastRaw = "";
      while (this.automapPhase === "running" && !this.automapCancelled && this.automapStatePath === statePath) {
        const raw = await readTextFile(statePath).catch(() => null);
        if (raw && raw !== lastRaw && this.automapPhase === "running" && !this.automapCancelled) {
          lastRaw = raw;
          try {
            const parsed = JSON.parse(raw);
            if (parsed && typeof parsed === "object") {
              this.automapState = parsed;
              cx.notify();
            }
          } catch {}
        }
        await cx.sleep(400);
      }
    });
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["automap-run", "--folder", this.folder, "--scope", this.scope, "--state", statePath, "--json"])
        .catch((e) => ({ code: 1, stderr: String(e), stdout: "" }));
      if (this.automapCancelled || this.automapPhase !== "running") return;
      let parsed = null;
      if (r.stdout && r.stdout.trim()) {
        try { parsed = JSON.parse(r.stdout); } catch {}
      }
      if (!parsed) {
        const raw = await readTextFile(statePath).catch(() => null);
        if (raw) { try { parsed = JSON.parse(raw); } catch {} }
      }
      if (this.automapCancelled || this.automapPhase !== "running") return;
      this.automapState = parsed ?? { status: r.code ? "failed" : "converged", message: (r.stderr || r.stdout || "").trim() };
      if (r.code && !this.automapState.message) this.automapState.message = (r.stderr || "Auto-map failed.").trim();
      this.automapPhase = "done";
      if (this.automapState?.committed) {
        setShared("mine.dialogResult", { kind: "step-saved", folder: this.folder, at: Date.now() });
      }
      cx.notify();
    });
  }

  cancelAutomap(cx) {
    this.automapCancelled = true;
    this.automapPhase = "done";
    this.automapState = { status: "cancelled", committed: false, message: "Cancelled by user; no configuration was written." };
    cx.notify();
    cx.spawn(async () => {
      await exec(helper(), ["automap-cancel", "--folder", this.folder, "--json"]).catch(() => null);
    });
  }

  // --- Mode Labels

  initModeLabels(cx) {
    const keys = this.editWay ? [this.editWay] : ["barrage", "flock", "solo"];
    for (const k of keys) {
      const inp = InputState.new({ value: this.modeLabels[k] ?? DEFAULT_MODES[k] });
      inp.on("change", (_e, cx) => { this.modeLabels[k] = inp.value(); cx.notify(); });
      this.modeInputs[k] = inp;
    }
    if (this.editWay && this.modeInputs[this.editWay]) {
      this.modeInputs[this.editWay].focus();
    }
    if (checking()) return;
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["mode", "labels", "--json"]).catch(() => null);
      if (r && !r.code) {
        try {
          const parsed = JSON.parse(r.stdout)?.labels;
          if (parsed) {
            this.modeLabels = { ...DEFAULT_MODES, ...parsed };
            for (const k of keys) this.modeInputs[k]?.set_value(this.modeLabels[k] ?? DEFAULT_MODES[k]);
            cx.notify();
          }
        } catch {}
      }
    });
  }

  saveModeLabels(cx) {
    if (this.saving) return;
    this.saving = true;
    this.error = null;
    cx.notify();
    const keys = this.editWay ? [this.editWay] : ["barrage", "flock", "solo"];
    cx.spawn(async (cx) => {
      let latest = null;
      for (const k of keys) {
        const val = (this.modeInputs[k]?.value() ?? "").trim();
        const argv = val ? ["mode", "label", k, val, "--json"] : ["mode", "label", k, "--reset", "--json"];
        const r = await exec(helper(), argv).catch((e) => ({ code: 1, stderr: String(e) }));
        if (r.code) {
          this.saving = false;
          this.error = (r.stderr || "Invalid mode label.").replace(/^arcadery: /, "").trim();
          cx.notify();
          return;
        }
        try { latest = JSON.parse(r.stdout)?.labels ?? latest; } catch {}
      }
      this.saving = false;
      if (latest) setShared("mine.modeLabels", latest);
      setShared("mine.dialogResult", { kind: "mode-labels", at: Date.now() });
      this.dismiss();
    });
  }

  resetModeLabel(way, cx) {
    if (this.saving) return;
    this.saving = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const argv = way ? ["mode", "label", way, "--reset", "--json"] : ["mode", "label", "--reset-all", "--json"];
      const r = await exec(helper(), argv).catch((e) => ({ code: 1, stderr: String(e) }));
      this.saving = false;
      if (r.code) {
        this.error = (r.stderr || "Could not reset mode label.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      try {
        const labels = JSON.parse(r.stdout)?.labels;
        if (labels) {
          this.modeLabels = { ...DEFAULT_MODES, ...labels };
          setShared("mine.modeLabels", this.modeLabels);
          for (const k of Object.keys(this.modeInputs)) this.modeInputs[k]?.set_value(this.modeLabels[k]);
        }
      } catch {}
      setShared("mine.dialogResult", { kind: "mode-labels", at: Date.now() });
      cx.notify();
    });
  }

  // --- Render Views

  shell(t, title, subtitle, body, footer) {
    return v_flex().id("arcadery-dialog").track_focus(this.handle)
      .on_key_down((e, cx) => {
        if (e.key === "escape") { this.dismiss(); cx.stop_propagation(); }
      })
      .size_full().min_h(0).rounded(12).overflow_hidden()
      .bg(MODAL_BG).border(1).border_color(LINE).text_color(t.foreground)
      .child(h_flex().w_full().px(18).py(14).gap(10).items_center().border_b(1).border_color(LINE)
        .child(v_flex().flex_1().min_w(0).gap(2)
          .child(display(title, 16).text_color(t.foreground))
          .when(Boolean(subtitle), (el) => el.child(div().text_size(12).text_color(t.muted).truncate().child(subtitle))))
        .child(h_flex().id("dlg-close").size(26).items_center().justify_center().rounded(6).cursor_pointer()
          .bg(GLASS).border(1).border_color(LINE).hover((x) => x.bg(GLASS_STRONG))
          .tooltip("Close (Esc)").on_click(() => this.dismiss()).child(mono("×", 14).text_color(t.muted))))
      .child(v_flex().id("dlg-scroll").flex_1().min_h(0).overflow_y_scrollbar().mode("hover").p(18).gap(14)
        .when(Boolean(this.error), (el) => el.child(div().p(10).rounded(8).bg(t.blocked + "1f").border(1).border_color(t.blocked)
          .text_size(12).text_color(t.blocked).whitespace_normal().child(this.error)))
        .when(Boolean(this.notice), (el) => el.child(div().p(10).rounded(8).bg(t.done + "1f").border(1).border_color(t.done)
          .text_size(12).text_color(t.done).whitespace_normal().child(this.notice)))
        .child(body))
      .child(h_flex().w_full().px(18).py(12).gap(8).items_center().border_t(1).border_color(LINE).bg(PANEL).child(footer));
  }

  renderStepConfig(t, cx) {
    const stepTitle = STEP_LABELS[this.step] ?? this.step;
    const data = this.stepData;
    const d = this.draft;
    const audit = data?.audit ?? { status: "Static check: OK", findings: [] };
    const auditTone = audit.status === "Static warning" ? t.blocked : audit.status === "Needs wrapper" ? t.working : t.done;

    if (this.confirming && d) {
      const diffs = this.stepDiffs();
      const warnings = this.draftRisks();
      const body = v_flex().w_full().gap(12)
        .child(div().text_size(12.5).text_color(t.muted).whitespace_normal()
          .child(`Review changes for ${stepTitle} in ${this.project} before writing to ${data?.targetPath ?? ".arcadery.json"}:`))
        .child(v_flex().w_full().p(12).gap(8).rounded(8).bg(GLASS).border(1).border_color(LINE)
          .when(diffs.length === 0, (el) => el.child(div().text_size(12).text_color(t.dim).child("No fields changed.")))
          .children(diffs.map((item) => h_flex().w_full().gap(8).items_center()
            .child(mono(item.label, 11).w(110).flex_none().text_color(t.muted))
            .child(mono(item.before, 11).px(6).py(2).rounded(4).bg(veil("0c")).text_color(t.dim))
            .child(mono("→", 11).text_color(t.dim))
            .child(mono(item.after, 11).px(6).py(2).rounded(4).bg(t.accent + "22").text_color(t.accent)))))
        .when(warnings.length > 0, (el) => el.child(v_flex().w_full().p(12).gap(6).rounded(8).bg(t.blocked + "18").border(1).border_color(t.blocked)
          .child(display("Risks to be aware of", 12.5).text_color(t.blocked))
          .children(warnings.map((w) => div().text_size(12).line_height("17px").text_color(t.foreground).whitespace_normal().child(`• ${w}`)))))
        .child(div().p(10).rounded(8).bg(GLASS).border(1).border_color(LINE).text_size(11.5).text_color(t.muted).whitespace_normal().child(NON_MOD_NOTICE));

      const footer = h_flex().w_full().gap(8).items_center()
        .child(button(t, "dlg-back", "Back", (cx) => { this.confirming = false; cx.notify(); }, { off: this.saving }))
        .child(div().flex_1())
        .child(button(t, "dlg-cancel", "Cancel", () => this.dismiss(), { off: this.saving }))
        .child(button(t, "dlg-confirm-save", this.saving ? "Saving…" : "Confirm & Save", (cx) => this.saveStep(cx), { strong: true, danger: warnings.length > 0, off: this.saving || diffs.length === 0 }));
      return this.shell(t, `Confirm ${stepTitle} changes`, `Applies to ${this.project} only`, body, footer);
    }

    const srcTone = (s) => s === "Project" ? t.accent : s === "Global" ? t.working : t.muted;
    const body = !d
      ? div().py(24).text_size(12.5).text_color(t.dim).child(this.loading ? "Loading step configuration…" : "Unavailable.")
      : v_flex().w_full().gap(14)
        // Target file & scope row
        .child(v_flex().w_full().p(10).gap(6).rounded(8).bg(GLASS).border(1).border_color(LINE)
          .child(h_flex().w_full().gap(8).items_center()
            .child(mono("Config file", 10.5).text_color(t.dim))
            .child(badge(t, data?.gitTracked ? "git-tracked" : "local-only", data?.gitTracked ? t.accent : t.muted))
            .child(div().flex_1())
            .child(chip(t, "scope-repo", "Project (.arcadery.json)", this.scope === "repo", (cx) => { this.scope = "repo"; this.loadStep(cx); }))
            .child(chip(t, "scope-local", "Local only", this.scope === "local", (cx) => { this.scope = "local"; this.loadStep(cx); })))
          .child(mono(data?.targetPath ?? "", 10.5).text_color(t.muted).truncate()))
        // Non-modification guarantee
        .child(div().p(10).rounded(8).bg(t.accent + "12").border(1).border_color(t.accent + "44")
          .text_size(11.5).line_height("16px").text_color(t.foreground).whitespace_normal().child(NON_MOD_NOTICE))
        // Visible Skill Audit (experimental)
        .child(v_flex().w_full().p(12).gap(8).rounded(8).bg(GLASS).border(1).border_color(auditTone + "55")
          .child(h_flex().w_full().gap(8).items_center()
            .child(display("Skill Audit (experimental)", 12.5).text_color(t.foreground))
            .child(infoIcon(t, "dlg-audit-info", AUDIT_EXPERIMENTAL_TIP))
            .child(div().flex_1())
            .child(badge(t, audit.status, auditTone)))
          .when(list(audit.findings).length === 0, (el) => el.child(div().text_size(11.5).text_color(t.muted).child("No static conflicts detected for this step.")))
          .children(list(audit.findings).map((f) => div().text_size(11.5).line_height("16px").text_color(f.severity === "warning" ? t.blocked : t.working).whitespace_normal()
            .child(`• [${f.code}] ${f.message}`))))
        // Primary skill picker
        .child(v_flex().w_full().gap(6)
          .child(h_flex().w_full().items_center().gap(8)
            .child(display("Primary skill", 12.5).text_color(t.foreground))
            .child(div().flex_1())
            .child(h_flex().id("dlg-automap-btn").h(26).px(10).gap(6).items_center().rounded(6).cursor_pointer()
              .bg(t.accent + "20").border(1).border_color(t.accent).hover((x) => x.bg(t.accent + "33"))
              .on_click((_e, cx) => { this.mode = "automap"; this.initAutomap(); cx.notify(); })
              .child(mono("Auto-map my skills", 11).text_color(t.accent))
              .child(badge(t, "Recommended", t.accent))))
          .child(h_flex().w_full().flex_wrap().gap(6)
            .children(this.skills.map((s) => h_flex().id(`sk-${s.name}`).h(28).px(9).gap(6).items_center().rounded(6).cursor_pointer()
              .bg(d.skill === s.name ? t.accent + "26" : GLASS).border(1).border_color(d.skill === s.name ? t.accent : LINE)
              .hover((x) => x.bg(GLASS_STRONG)).tooltip(s.description || s.path)
              .on_click((_e, cx) => { d.skill = s.name; cx.notify(); })
              .child(mono(s.name, 11).text_color(d.skill === s.name ? t.accent : t.foreground))
              .child(badge(t, s.source, srcTone(s.source)))))))
        // Companion skills
        .child(v_flex().w_full().gap(6)
          .child(display("Companion skills", 12).text_color(t.muted))
          .child(h_flex().w_full().flex_wrap().gap(6)
            .children(this.skills.filter((s) => s.name !== d.skill).slice(0, 12).map((s) => {
              const on = d.companions.includes(s.name);
              return chip(t, `comp-${s.name}`, s.name, on, (cx) => {
                d.companions = on ? d.companions.filter((x) => x !== s.name) : [...d.companions, s.name];
                cx.notify();
              });
            }))))
        // Execution & gate controls
        .child(v_flex().w_full().p(12).gap(10).rounded(8).bg(GLASS).border(1).border_color(LINE)
          .child(display("Execution & Gate Controls", 12.5).text_color(t.foreground))
          .child(h_flex().w_full().gap(8).items_center()
            .child(mono("Model", 11).w(96).flex_none().text_color(t.dim))
            .child(Input.new(this.modelInput).flex_1().h(30).px(9).rounded(6).border(1).border_color(LINE).bg(well("66")).text_size(12).text_color(t.foreground)))
          .child(h_flex().w_full().gap(6).items_center()
            .child(mono("Effort", 11).w(96).flex_none().text_color(t.dim))
            .children(["", "low", "medium", "high"].map((e) => chip(t, `eff-${e || "def"}`, e || "default", d.effort === e, (cx) => { d.effort = e; cx.notify(); }))))
          .child(h_flex().w_full().gap(6).items_center()
            .child(mono("MCP", 11).w(96).flex_none().text_color(t.dim))
            .children(["none", "keep", "path"].map((m) => chip(t, `mcp-${m}`, m, d.mcpMode === m, (cx) => {
              d.mcpMode = m;
              if (m !== "path") d.mcp = m;
              cx.notify();
            }, { tone: this.step === "review" && m !== "none" ? t.blocked : t.accent }))))
          .when(d.mcpMode === "path", (el) => el.child(h_flex().w_full().gap(8).items_center()
            .child(mono("MCP path", 11).w(96).flex_none().text_color(t.dim))
            .child(Input.new(this.mcpPathInput).flex_1().h(30).px(9).rounded(6).border(1).border_color(LINE).bg(well("66")).text_size(12).text_color(t.foreground))))
          .child(h_flex().w_full().gap(6).items_center()
            .child(mono("Parallel", 11).w(96).flex_none().text_color(t.dim))
            .children(["subagents", "swarm", "off"].map((p) => chip(t, `par-${p}`, p, d.parallel === p, (cx) => { d.parallel = p; cx.notify(); }))))
          .child(h_flex().w_full().gap(6).items_center()
            .child(mono("Code mode", 11).w(96).flex_none().text_color(t.dim))
            .child(chip(t, "cm-off", "Off", !d.codeMode, (cx) => { d.codeMode = false; cx.notify(); }))
            .child(chip(t, "cm-on", "On", d.codeMode, (cx) => { d.codeMode = true; cx.notify(); })))
          .child(h_flex().w_full().gap(6).items_center()
            .child(mono("Fresh review", 11).w(96).flex_none().text_color(t.dim))
            .child(chip(t, "fr-on", "Required (safe)", d.freshReviewer, (cx) => { d.freshReviewer = true; cx.notify(); }))
            .child(chip(t, "fr-off", "Disabled (risk)", !d.freshReviewer, (cx) => { d.freshReviewer = false; cx.notify(); }, { tone: t.blocked })))
          .child(h_flex().w_full().gap(6).items_center()
            .child(mono("Max rounds", 11).w(96).flex_none().text_color(t.dim))
            .children([2, 3, 4, 5].map((n) => chip(t, `mr-${n}`, String(n), d.maxRounds === n, (cx) => { d.maxRounds = n; cx.notify(); }))))
          .when(this.step === "ship", (el) => el.child(h_flex().w_full().gap(6).items_center()
            .child(mono("Close mode", 11).w(96).flex_none().text_color(t.dim))
            .children(["tag", "pr", "none"].map((c) => chip(t, `cl-${c}`, c, d.close === c, (cx) => { d.close = c; cx.notify(); }, { tone: c === "none" ? t.blocked : t.accent }))))));

    const diffs = this.stepDiffs();
    const footer = h_flex().w_full().gap(8).items_center()
      .child(button(t, "dlg-discuss", "Discuss with Pan", (cx) => this.discussWithPan(cx), { tip: "Start an interactive interview with Pan about this step's skill and guardrails" }))
      .child(button(t, "dlg-reset", "Reset step to default", (cx) => this.resetStep(cx), { off: this.saving || this.loading }))
      .child(div().flex_1())
      .child(button(t, "dlg-cancel", "Cancel", () => this.dismiss()))
      .child(button(t, "dlg-review-save", "Review & Save", (cx) => { this.confirming = true; cx.notify(); }, { strong: true, off: !d || diffs.length === 0 }));

    return this.shell(t, `${stepTitle} · Step Configuration`, `Applies to ${this.project} only`, body, footer);
  }

  renderRiskWarning(t) {
    const body = v_flex().w_full().gap(10)
      .child(div().text_size(12.5).line_height("18px").text_color(t.muted).whitespace_normal()
        .child(`Before starting ${this.version || "this version"} in ${this.project}, review these active configuration risks:`))
      .when(this.risks.length === 0, (el) => el.child(div().text_size(12).text_color(t.dim).child(this.loading ? "Checking step risks…" : "No active risks.")))
      .children(this.risks.map((r) => {
        const on = this.acked.has(r.id);
        return v_flex().id(`risk-${r.id}`).w_full().p(12).gap(6).rounded(8).bg(t.blocked + "14").border(1).border_color(t.blocked + "66")
          .child(h_flex().w_full().gap(8).items_center()
            .child(badge(t, r.step, t.blocked))
            .child(display(r.title, 12.5).text_color(t.foreground)))
          .child(div().text_size(12).line_height("17px").text_color(t.muted).whitespace_normal().child(r.detail))
          .child(h_flex().id(`ack-${r.id}`).pt(4).gap(8).items_center().cursor_pointer()
            .on_click((_e, cx) => {
              if (on) this.acked.delete(r.id); else this.acked.add(r.id);
              cx.notify();
            })
            .child(h_flex().size(16).items_center().justify_center().rounded(4).border(1).border_color(on ? t.accent : EDGE).bg(on ? t.accent + "26" : GLASS)
              .child(mono(on ? "✓" : "", 11).text_color(t.accent)))
            .child(div().text_size(11.5).text_color(t.muted).child("Acknowledge until config changes")));
      }));

    const footer = h_flex().w_full().gap(8).items_center()
      .child(button(t, "risk-open-cfg", "Open Step Configuration", () => this.openFirstRiskyStep()))
      .child(div().flex_1())
      .child(button(t, "risk-cancel", "Cancel", () => this.dismiss()))
      .child(button(t, "risk-continue", "Continue to Start", (cx) => this.continueFromRisks(cx), { strong: true, danger: true, off: this.saving }));

    return this.shell(t, `Risk Warning · ${this.version || this.project}`, `${this.risks.length} unacknowledged configuration risk(s)`, body, footer);
  }

  renderSetupWizard(t) {
    const field = (lbl, inp, placeholder) => v_flex().w_full().gap(4)
      .child(mono(lbl, 10.5).text_color(t.dim))
      .child(Input.new(inp).w_full().h(32).px(10).rounded(6).border(1).border_color(LINE).bg(well("66")).text_size(12.5).text_color(t.foreground))
      .when(Boolean(placeholder), (el) => el.child(div().text_size(11).text_color(t.dim).child(placeholder)));

    const body = v_flex().w_full().gap(12)
      .child(div().text_size(12.5).line_height("18px").text_color(t.muted).whitespace_normal()
        .child("Onboard a repository with its own shepherd and starter roadmap, or let Pan guide you interactively."))
      .child(v_flex().w_full().p(12).gap(10).rounded(8).bg(GLASS).border(1).border_color(LINE)
        .child(field("Shepherd ID (lowercase slug)", this.wizId, "e.g. payments, web, api"))
        .child(field("Project name", this.wizProj, "e.g. Payments Platform"))
        .child(field("Repository folder path", this.wizFolder, "Full path to your local git checkout"))
        .child(h_flex().w_full().gap(6).items_center()
          .child(mono("Roadmap", 11).w(84).flex_none().text_color(t.dim))
          .child(chip(t, "wiz-semver", "SemVer versions", this.wizKind === "semver", (cx) => { this.wizKind = "semver"; cx.notify(); }))
          .child(chip(t, "wiz-jira", "Jira Epics & Stories", this.wizKind === "jira", (cx) => { this.wizKind = "jira"; cx.notify(); })))
        .child(h_flex().w_full().gap(6).items_center()
          .child(mono("MCP", 11).w(84).flex_none().text_color(t.dim))
          .child(chip(t, "wiz-mcp-none", "none (safe)", this.wizMcp === "none", (cx) => { this.wizMcp = "none"; cx.notify(); }))
          .child(chip(t, "wiz-mcp-keep", "keep", this.wizMcp === "keep", (cx) => { this.wizMcp = "keep"; cx.notify(); })))
        .child(field("Default model (optional)", this.wizModel, "Leave empty to use your harness default")))
      .child(h_flex().w_full().p(12).gap(10).items_center().rounded(8).bg(t.accent + "14").border(1).border_color(t.accent + "55")
        .child(v_flex().flex_1().min_w(0).gap(3)
          .child(h_flex().gap(6).items_center()
            .child(display("Auto-map my skills", 13).text_color(t.foreground))
            .child(badge(t, "Recommended", t.accent)))
          .child(div().text_size(11.5).text_color(t.muted).whitespace_normal()
            .child("Discover your existing skills and harden deterministic guardrails in an isolated preview loop.")))
        .child(button(t, "wiz-automap", "Auto-map", (cx) => {
          const f = this.wizFolder.value().trim() || this.folder;
          if (f) this.folder = f;
          this.mode = "automap";
          this.initAutomap();
          cx.notify();
        }, { strong: true })));

    const footer = h_flex().w_full().gap(8).items_center()
      .child(button(t, "wiz-pan", "Guide me with Pan", (cx) => this.guideWithPan(cx)))
      .child(div().flex_1())
      .child(button(t, "wiz-close", "Close", () => this.dismiss()))
      .child(button(t, "wiz-create", this.saving ? "Creating…" : "Add project", (cx) => this.createLead(cx), { strong: true, off: this.saving }));

    return this.shell(t, "Arcadery Setup Wizard", "Zero symlinks · Works on Windows without admin rights", body, footer);
  }

  renderAutomap(t) {
    const st = this.automapState;
    if (this.automapPhase === "confirm") {
      const body = v_flex().w_full().gap(12)
        .child(h_flex().gap(8).items_center()
          .child(display("Auto-map my skills", 14).text_color(t.foreground))
          .child(badge(t, "Recommended", t.accent)))
        .child(v_flex().w_full().p(14).gap(8).rounded(8).bg(t.working + "16").border(1).border_color(t.working)
          .child(display("What will happen on your screen", 12.5).text_color(t.working))
          .child(div().text_size(12.5).line_height("18px").text_color(t.foreground).whitespace_normal().child(AUTOMAP_DISCLOSURE)))
        .child(div().p(10).rounded(8).bg(GLASS).border(1).border_color(LINE).text_size(11.5).text_color(t.muted).whitespace_normal()
          .child(`Target project: ${this.folder || "(none selected)"} · Up to 5 bounded passes (commits only after 2 consecutive clean passes; Stop/Cancel rolls back with zero partial writes).`));
      const footer = h_flex().w_full().gap(8).items_center()
        .child(div().flex_1())
        .child(button(t, "am-cancel", "Cancel", () => this.dismiss()))
        .child(button(t, "am-start", "Start Auto-map", (cx) => this.startAutomap(cx), { strong: true, off: !this.folder }));
      return this.shell(t, "Auto-map my skills", "Recommended · Isolated hardening loop", body, footer);
    }

    if (this.automapPhase === "running") {
      const pass = st?.pass ?? 1, max = st?.maxPasses ?? 5;
      const body = v_flex().w_full().gap(12)
        .child(v_flex().w_full().p(14).gap(8).rounded(8).bg(GLASS).border(1).border_color(t.accent)
          .child(mono(`Pass ${pass}/${max}: ${st?.phase ?? "Auditing"} -> Adjusting -> Re-testing`, 12.5).text_color(t.accent))
          .child(div().text_size(12).text_color(t.muted).whitespace_normal().child(st?.message || "Hardening mapped skills in isolated preview…")))
        .child(div().text_size(11.5).text_color(t.dim).whitespace_normal().child("Do not click inside the preview window while it runs. Stopping cancels cleanly with zero config writes."));
      const footer = h_flex().w_full().gap(8).items_center()
        .child(div().flex_1())
        .child(button(t, "am-stop", "Stop / Cancel", (cx) => this.cancelAutomap(cx), { strong: true, danger: true }));
      return this.shell(t, "Auto-map Running", `Pass ${pass} of ${max}`, body, footer);
    }

    const ok = st?.status === "converged";
    const conflicts = list(st?.conflicts);
    const body = v_flex().w_full().gap(12)
      .child(v_flex().w_full().p(12).gap(6).rounded(8).bg((ok ? t.done : t.blocked) + "18").border(1).border_color(ok ? t.done : t.blocked)
        .child(display(ok ? "Hardened and saved" : `Stopped (${st?.status ?? "error"})`, 13).text_color(ok ? t.done : t.blocked))
        .child(div().text_size(12).text_color(t.foreground).whitespace_normal().child(st?.message ?? "")))
      .when(conflicts.length > 0, (el) => el.child(v_flex().w_full().p(12).gap(6).rounded(8).bg(GLASS).border(1).border_color(LINE)
        .child(display("Conflicts needing your decision", 12).text_color(t.blocked))
        .children(conflicts.map((c) => div().text_size(11.5).text_color(t.muted).whitespace_normal().child(`• [${c.step} · ${c.skill}] ${c.message}`)))));
    const footer = h_flex().w_full().gap(8).items_center()
      .child(div().flex_1())
      .child(button(t, "am-done", "Close", () => this.dismiss(), { strong: true }));
    return this.shell(t, "Auto-map Result", ok ? "2 consecutive clean passes achieved" : "No partial configuration was written", body, footer);
  }

  renderModeLabels(t) {
    const keys = this.editWay ? [this.editWay] : ["barrage", "flock", "solo"];
    const body = v_flex().w_full().gap(12)
      .child(div().text_size(12).line_height("17px").text_color(t.muted).whitespace_normal()
        .child("Customize how delivery modes appear across Arcadery. Internal roadmap history slugs stay backwards-compatible."))
      .children(keys.map((k) => v_flex().w_full().p(12).gap(6).rounded(8).bg(GLASS).border(1).border_color(LINE)
        .child(h_flex().w_full().gap(8).items_center()
          .child(display(DEFAULT_MODES[k], 12.5).text_color(t.foreground))
          .child(mono(`default · ${k}`, 10).text_color(t.dim))
          .child(div().flex_1())
          .child(button(t, `ml-reset-${k}`, "Reset", (cx) => this.resetModeLabel(k, cx), { off: this.saving })))
        .child(div().text_size(11.5).text_color(t.muted).whitespace_normal().child(MODE_DESCS[k]))
        .child(Input.new(this.modeInputs[k]).w_full().h(32).px(10).rounded(6).border(1).border_color(LINE).bg(well("66")).text_size(12.5).text_color(t.foreground))));

    const footer = h_flex().w_full().gap(8).items_center()
      .when(!this.editWay, (el) => el.child(button(t, "ml-reset-all", "Reset all to defaults", (cx) => this.resetModeLabel(null, cx), { off: this.saving })))
      .child(div().flex_1())
      .child(button(t, "ml-cancel", "Cancel", () => this.dismiss(), { off: this.saving }))
      .child(button(t, "ml-save", this.saving ? "Saving…" : "Save", (cx) => this.saveModeLabels(cx), { strong: true, off: this.saving }));

    const title = this.editWay ? `Rename ${DEFAULT_MODES[this.editWay]}` : "Delivery Mode Names";
    return this.shell(t, title, "Right-click any mode label in Arcadery to rename it anytime", body, footer);
  }

  // --- Update

  initUpdate(cx) {
    if (checking() || this.updateInfo?.latest) return;
    this.checkUpdates(cx);
  }

  checkUpdates(cx) {
    if (this.loading || this.saving) return;
    this.loading = true;
    this.error = null;
    this.notice = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["update", "--check", "--json"]).catch((e) => ({ code: 1, stderr: String(e), stdout: "" }));
      this.loading = false;
      if (r.code) {
        this.error = (r.stderr || r.stdout || "Could not check for updates.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      try {
        const info = JSON.parse(r.stdout);
        this.updateInfo = info;
        setShared("mine.update", info);
        if (info.updateAvailable) this.notice = `Update ${info.latest} is available.`;
        else this.notice = info.current === "dev" ? `Development build (latest release: ${info.latest}).` : `You are up to date (${info.current}).`;
      } catch {
        this.error = "Invalid update metadata received.";
      }
      cx.notify();
    });
  }

  installUpdate(cx) {
    const target = this.updateInfo?.latest;
    if (!target || this.saving || this.loading) return;
    this.saving = true;
    this.error = null;
    this.notice = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["update", "--version", target, "--json"]).catch((e) => ({ code: 1, stderr: String(e), stdout: "" }));
      this.saving = false;
      if (r.code) {
        this.error = (r.stderr || r.stdout || "Update failed.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      try {
        const res = JSON.parse(r.stdout);
        setShared("mine.version", res.version);
        const nextInfo = { ...(this.updateInfo ?? {}), current: res.version, latest: res.version, updateAvailable: false };
        this.updateInfo = nextInfo;
        setShared("mine.update", nextInfo);
        this.notice = `Installed ${res.version} (backup: ${res.backupSlot}). Restart Arcadery to load updated panels.`;
      } catch {
        this.notice = `Installed ${target}. Restart Arcadery to load updated panels.`;
      }
      cx.notify();
    });
  }

  rollbackUpdate(cx) {
    if (this.saving || this.loading) return;
    this.saving = true;
    this.error = null;
    this.notice = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(helper(), ["update", "--rollback", "--json"]).catch((e) => ({ code: 1, stderr: String(e), stdout: "" }));
      this.saving = false;
      if (r.code) {
        this.error = (r.stderr || r.stdout || "Rollback failed.").replace(/^arcadery: /, "").trim();
        cx.notify();
        return;
      }
      try {
        const res = JSON.parse(r.stdout);
        setShared("mine.version", res.restoredVersion);
        this.updateInfo = { ...(this.updateInfo ?? {}), current: res.restoredVersion };
        this.notice = `Rolled back to ${res.restoredVersion} (${res.restoredFiles} restored, ${res.removedFiles} removed).`;
      } catch {
        this.notice = "Rollback complete.";
      }
      cx.notify();
    });
  }

  renderUpdate(t) {
    const info = this.updateInfo ?? {};
    const cur = info.current || shared("mine.version") || "dev";
    const latest = info.latest || "";
    const available = Boolean(info.updateAvailable && latest);
    const installLabel = latest ? `Install ${latest}` : "Install";
    const statusText = this.loading
      ? "Checking GitHub Releases…"
      : available
        ? `A newer release (${latest}) is available.`
        : latest
          ? (cur === "dev" ? `Running development build; latest published release is ${latest}.` : `Up to date on ${cur}.`)
          : "Click Check for updates to query the latest published release.";

    const body = v_flex().w_full().gap(12)
      .child(div().text_size(12.5).line_height("18px").text_color(t.muted).whitespace_normal().child(statusText))
      .child(v_flex().w_full().p(12).gap(8).rounded(8).bg(GLASS).border(1).border_color(LINE)
        .child(h_flex().w_full().gap(8).items_center()
          .child(mono("Current version", 11).w(120).flex_none().text_color(t.dim))
          .child(mono(cur, 11.5).text_color(t.foreground)))
        .child(h_flex().w_full().gap(8).items_center()
          .child(mono("Target version", 11).w(120).flex_none().text_color(t.dim))
          .child(mono(latest || "—", 11.5).text_color(available ? t.accent : t.foreground))
          .when(available, (el) => el.child(badge(t, "Update available", t.accent)))))
      .child(div().text_size(11.5).line_height("16px").text_color(t.dim).whitespace_normal()
        .child("Verifies SHA-256 against SHA256SUMS.txt, preserves personal data and settings, and snapshots a timestamped backup for rollback."));

    const footer = h_flex().w_full().gap(8).items_center()
      .child(button(t, "upd-check", this.loading ? "Checking…" : "Check for updates", (cx) => this.checkUpdates(cx), { off: this.loading || this.saving }))
      .child(button(t, "upd-rollback", "Rollback", (cx) => this.rollbackUpdate(cx), { off: this.loading || this.saving }))
      .child(div().flex_1())
      .child(button(t, "upd-cancel", "Cancel", () => this.dismiss(), { off: this.saving }))
      .child(button(t, "upd-install", this.saving ? "Working…" : installLabel, (cx) => this.installUpdate(cx), { strong: true, off: !latest || this.loading || this.saving }));

    return this.shell(t, "Arcadery Updates", "Checksum-verified self-update with atomic rollback", body, footer);
  }

  render(cx) {
    const t = theme();
    tune(t);
    switch (this.mode) {
      case "risk-warning": return this.renderRiskWarning(t);
      case "setup-wizard": return this.renderSetupWizard(t);
      case "automap": return this.renderAutomap(t);
      case "mode-labels": return this.renderModeLabels(t);
      case "update": return this.renderUpdate(t);
      default: return this.renderStepConfig(t, cx);
    }
  }
}
