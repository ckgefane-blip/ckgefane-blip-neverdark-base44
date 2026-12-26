# AI Developer Protocol — NEVERDARK

**Canonical Repository:** `https://github.com/ckgefane-blip/neverdark`  
**Core Rule:** GitHub is the single authoritative source of truth for NEVERDARK. No completed engineering work may remain local-only, inside a private chat history, or undocumented.

Every authorised AI developer (Antigravity, Claude Code, Codex, etc.) and human developer must follow this protocol on every task.

---

## 1. Start of Work (Mandatory Before Any Edit)

1. Identify the repository root and confirm you are working only inside `neverdark` (do not touch unrelated projects).
2. Read this file (`AI_DEVELOPER_PROTOCOL.md`) completely.
3. Read the existing `HANDOVER.md` completely.
4. Read any relevant controlled records referenced in `HANDOVER.md` (e.g., `STATUS.md`, `CLAUDE_BRIEF.md`, `reports/`).
5. Inspect actual Git state:
   ```bash
   git branch --show-current
   git rev-parse HEAD
   git status --short
   git remote -v
   git ls-remote origin
   ```
6. Compare local `HEAD` against the remote branch. If another developer has pushed newer commits, inspect and reconcile safely before editing.
7. Identify unfinished work and active uncommitted changes from previous developers.
8. Never assume a previous milestone is complete without inspecting the actual code and test evidence.

---

## 2. During Work

1. Work strictly within the authorised branch and task scope.
2. Preserve all existing work — never reset, clean, discard, overwrite, or silently stash another developer's changes.
3. Do not introduce unapproved dependencies, replacement services, or competing architectures.
4. Keep implementation, tests, and documentation consistent.
5. Run relevant builds, static checks, and automated tests after meaningful changes.
6. Never commit or log secrets, bot tokens, API keys, private keys, `.env` files, customer data, or build artifacts (`*.exe`, temporary archives).
7. Respect every project-specific security rule:
   - Never expose raw Account Keys or VPN credentials in logs or reports.
   - Keep payment providers disabled in production unless explicitly authorised by the owner.
   - Do not modify live Xray configs, production hosting, or customer access without explicit owner approval.
   - Keep the existing `@neverdark_vpn_bot` — never create a replacement bot.

---

## 3. End of Every Completed Work Unit (Mandatory)

A work unit is **not complete** until all steps below succeed:

1. Inspect the full `git status` and `git diff`.
2. Run relevant verification (for example: `gofmt`, `go vet ./...`, `go build ./...`, `go test ./... -count=1`, `flutter test --no-pub`, `flutter analyze`, and Android Kotlin compile where applicable).
3. Update the existing `HANDOVER.md` (do not create a competing handover file) with:
   - Current branch and base/latest commit SHA.
   - Exact files changed.
   - What was completed.
   - What remains unfinished.
   - Exact test commands and actual exit codes/results.
   - Deployment, staging, and infrastructure state.
   - Known bugs, limitations, and outstanding risks.
   - Security restrictions and owner approvals required.
   - Exact next action for the next developer.
4. Stage **only** intended project files (never stage unrelated files, build artifacts, or secrets).
5. Commit the completed work with a clear, scoped commit message.
6. Push to the authorised remote branch on GitHub (`git push` — **never force-push**).
7. Verify remotely (e.g., `git ls-remote origin` / GitHub API) that the new commit SHA and the updated `HANDOVER.md` are visible on GitHub.
8. Report the resulting commit SHA, remote branch, exact files changed, test results, excluded files, and next action.

If a push fails:
- Do **not** force-push.
- Do **not** discard local changes.
- Preserve local work and report the exact failure reason.

---

## 4. `HANDOVER.md` Required Contents

`HANDOVER.md` must always reflect actual verified state (never intentions or unsupported claims) and include:
- Project purpose and architecture.
- Current development branch and latest known remote commit SHA.
- Current implementation state (completed vs incomplete milestones).
- Exact files/components changed in the latest work.
- Tests and verification evidence (including blocked/skipped checks).
- Deployment, staging, and infrastructure state.
- Known bugs, limitations, and outstanding risks.
- Security restrictions and owner approvals required.
- Controlled documents and their modification rules.
- Exact next task and instructions for a new developer.

---

## 5. Controlled Document Governance

- `HANDOVER.md` **must** be updated at the end of every completed work unit per the owner's standing directive.
- Other controlled documents remain **protected** and must **not** be modified without explicit owner approval:
  - `STATUS.md`
  - `CLAUDE_BRIEF.md`
  - `reports/PAYMENTS_AUDIT_AND_MIGRATION.md`
  - `reports/PAYMENTS_BLUEPRINT_BUILD.md`
  - `reports/PAYMENTS_PHASE_0*_HANDOVER.md`
  - `reports/nexus/*`
- Do not create redundant `README`, `STATUS`, `ARCHITECTURE`, `CHANGELOG`, or `DECISIONS` files where suitable existing documents already serve those purposes.

---

## 6. Multi-Developer Continuity & Branch Coordination

- GitHub is authoritative; never rely on another developer's local files or chat history.
- Always fetch/inspect remote state before starting.
- Coordinate branches explicitly; do not modify `main` without explicit owner approval.
- Do not assume two developers can safely edit the same branch simultaneously without coordination.
- If another developer pushed commits to the same branch while you were working, stop and reconcile non-destructively (rebase/merge only when safe and authorized; never discard either side; never force-push).
- Never push unfinished, unverified, or secret-containing work.
