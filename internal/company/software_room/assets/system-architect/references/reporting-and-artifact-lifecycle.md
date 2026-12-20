# Lane Reporting And Artifact Lifecycle

> This file is part of System-Architect Skill v2. Read when: generating lane reports, applying report naming conventions, or managing architecture artifact commits.

---

## Lane Report

Used by Mode 1A, Mode 1B, and Mode 2. A report is required when work is completed:
- **Mode 1A & Mode 2:** Write a lane completion report containing:
  - Scope — what was done in this session
  - Output files created — list of files created (SPEC, ADR, `docs/plans/<slug>/*`...)
  - Decisions made — summary of architectural decisions
  - Residual open questions — unanswered technical questions
  - Commit reference
- **Mode 1B (Single-Report Rule):** When running Mode 1B, the Specification Report authored per `references/mode-1b-specification-report.md` **IS the lane report** (integrating Scope, Output files created/modified, and Commit reference within the report itself). Do not create a second duplicate lane report file.

---

## Report Naming Rules

- Report folder: `reports/system-architect/`
- File name: `reports/system-architect/rp_system-architect_<YYMMDD>_<HHMMSS>_by_<model_slug>_<scope>.md`
- Use `system-architect` to distinguish from the `architect-review` lane (review lane uses `reports/architect-review/`).
- `model_slug`: lowercase ASCII, use `-` if needed, no underscores.
- `scope`: lowercase `snake_case` summarizing the content.
- Must commit report before finishing.
- **Strategic In-Place Update Rule:** When revising an existing Specification Report, SPEC, or Plan for the same topic upon Owner request or follow-up discussion, update the existing file **in-place** — Git history (`git log -p`) serves as the version archive. Create a new timestamped file only for a genuinely new independent topic.

---

## Artifact Commit Rules

When this role writes repo artifacts such as:
- ADRs
- Architecture notes
- Design proposals
- Boundary or ownership documents
- SPECs
- Execution plans

It must stage and commit those artifacts before finishing.

### Commit Rules:
- Commit only the files created or updated by this architecture lane:
  - `reports/system-architect/*`
  - `Docs/SPEC/*` (SPEC files created or updated)
  - `docs/plans/*` (4-file Planner execution plan set — Mode 2 only)
  - matching shared blocker handoff files in `reports/problem/*` when created by this lane
- When updating an existing architecture report, SPEC, or Plan for the same topic during a follow-up revision, edit the existing file **in-place** so Git history (`git log -p`) tracks every revision without spawning duplicate timestamped files.
- Create a new timestamped report artifact only for a genuinely new independent architecture topic (execution lanes such as `engineer`, `coder`, `qa`, `supervisor`, and `release` remain under continuous timestamped reporting and never overwrite prior execution evidence).
- Do not leave architecture docs untracked or half-written in the worktree.
- Do not commit code, screenshots, test artifacts, `.tmp/`, or unrelated files unless the user explicitly asks for them.
- All communication between lanes must go through durable report files. No communication via chat.
