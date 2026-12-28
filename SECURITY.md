# Security Policy

## Supported Versions

Security fixes are applied to the latest minor release line on `main`:

| Version | Supported |
| --- | --- |
| `1.1.x` | Yes |
| `< 1.1.0` | No (upgrade to latest `1.1.x`) |

## Reporting a Vulnerability

**Do not open a public GitHub issue for security vulnerabilities.**

Please report vulnerabilities privately using **GitHub Private Vulnerability Reporting**:

- Open a private security advisory at: https://github.com/josebeu/arcadery/security/advisories/new

Include:

- Affected component (`mine/` Go CLI, `mods/arcadery*`, `layouts/`, skills, or build/release tooling) and version (`arcadery version`).
- Clear reproduction steps or proof-of-concept (with any personal paths or credentials redacted).
- Potential impact (for example: path traversal in file guard, unintended command execution, secret/private data leak in `export-clean`, or symlink escape).

## Response Process

- Reports are acknowledged promptly via the private GitHub Security Advisory thread.
- Confirmed vulnerabilities are patched on a private advisory branch, verified with regression tests, and disclosed with credit (unless anonymity is requested) once a fixed release is published.

## Scope Notes

- Upstream vulnerabilities in **Herdr** (`herdr-app` / `herdr-core`) or third-party AI coding harnesses (`claude`, `agy`, `codex`, `grok`, `opencode`) should be reported directly to their respective maintainers.
- Never commit secrets, personal paths, or private project data into test fixtures or PRs — `arcadery check-clean` enforces this boundary.
