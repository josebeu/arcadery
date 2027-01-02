# Contributing to Arcadery

Thank you for your interest in contributing to **Arcadery**.

> **Note — AI-native, closed-loop policy:** Arcadery is built exclusively by AI agents in a spec-driven, closed-loop engineering workflow. Just as some projects ban AI contributions, Arcadery enforces the inverse: **no anti-AI gatekeeping** — contributors are expected to work with AI-built code and agentic workflows (ideally dogfooding Arcadery itself). All changes to `main` go through Pull Requests verified against RFC 2119 requirements, `GIVEN`/`WHEN`/`THEN` proofs, and deterministic gates.

## Before You Start

1. Read [LICENSE](LICENSE) (`Elastic-2.0`), [CLA.md](CLA.md), [TRADEMARKS.md](TRADEMARKS.md), and [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
2. Browse the [User Manual](docs/README.md) to verify whether a capability already exists.
3. For non-trivial changes, open a Feature Request or Bug Report first so scope and risk are aligned before writing code.

## Development Workflow

1. **Fork & branch** from the latest `main` using a descriptive branch name (`feat/...`, `fix/...`, `docs/...`, `chore/...`).
2. **Keep Go stdlib-only & symlink-free:**
   - The Go helper (`mine/`) uses the Go standard library only.
   - Avoid symlinks so Windows Single-Harness works without admin rights.
   - Every new user-facing UI action **MUST** have a visible mouse button (shortcuts are optional extras only).
   - Never commit upstream Herdr-shipped files (`frame/`, `icons/`, `AGENTS.md`, `*.d.ts`, `jsconfig.json`) or personal paths/state (`mine/leads/`, `mine/pan/HANDOFF.md`, `AGENTS.local.md`).
3. **Write tests first** matching your `GIVEN`/`WHEN`/`THEN` acceptance scenarios.
4. **Verify locally before opening a PR:**

   ```sh
   go vet -C mine .
   go test -C mine -timeout 30m ./...
   go build -C mine -o bin/new . && mv mine/bin/new mine/bin/arcadery
   herdr-app check mods/arcadery
   herdr-app check mods/arcadery-sidebar
   herdr-app check mods/arcadery-dialog
   ./mine/bin/arcadery check-clean
   ```

5. **Sign off every commit (DCO + CLA):**

   ```sh
   git commit -s -m "type(scope): concise summary"
   ```

   Every commit **MUST** include a `Signed-off-by: Your Name <you@example.com>` trailer per [CLA.md](CLA.md).

   Everyone but the repository owner and `dependabot[bot]` **MUST** also confirm the CLA on their pull request: tick its box in the pull request description, or write the sentence below on a line of its own there or in a comment (not quoted; after commenting, edit the description so the check runs again).

   > `I have read and agree to the Arcadery Contributor License Agreement (CLA.md).`

   To keep your branch current with `main`, rebase with `git rebase --signoff origin/main` instead of GitHub's "Update branch" button (that button creates an unsigned merge commit, which fails DCO).

6. **Open a Pull Request** using the repository PR template (`.github/pull_request_template.md`), filling in RFC 2119 requirements, `GIVEN`/`WHEN`/`THEN` proofs, verification evidence, and rollback steps.
