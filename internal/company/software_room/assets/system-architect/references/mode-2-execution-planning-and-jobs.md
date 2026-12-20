# Mode 2 — Execution Planning (Using Planner Skill & Templates)

> This file is part of System-Architect Skill v2. Read when: entering Mode 2 to write an execution plan from approved `Docs/SPEC/*` (Mode 1A) or an approved Specification Report (Mode 1B), or to cross-check a plan produced by a separate `Strategic Planner` lane.

## Core Rule

Use the **`planner` skill** and its **4 bundled templates** as the single source of truth for execution planning. Do **not** invent a separate or parallel execution plan format, custom phase/job folders, or separate progress/decision logs outside `docs/plans/YYYY-MM-DD-<slug>/`.

## 1. Load Planner Skill & Templates via Runtime (Mandatory)

Fetch all 5 assets through CLI or MCP (do not look for template files on disk):

- `ceo-kit strategic-planner` *(or MCP `get_lane_skill(lane="strategic-planner")`)*
- `ceo-kit strategic-planner plan-template`
- `ceo-kit strategic-planner actual-status-template`
- `ceo-kit strategic-planner evidence-template`
- `ceo-kit strategic-planner benchmark-template`
*(or MCP `get_lane_reference(lane="strategic-planner", reference="<template>")`)*

## 2. Mode 2 Operating Rules (System Architect Guardrails)

1. **Follow Planner 100%:** Produce the standard 4-file set in `docs/plans/YYYY-MM-DD-<slug>/` (`*-plan.md`, `*-actual-status.md`, `*-evidence.md`, `*-benchmark.md`) strictly following `planner/SKILL.md` and the 4 templates. Place SPEC hard rules directly under `## Rules` / `## Requirements` of `*-plan.md` with SPEC traceability (do not require creating or committing `AGENTS.md`, which is managed and gitignored by `ceo-kit init`).
2. **First-Principles Lock:** Ground phase/slice decomposition in `Input -> Output -> Problem Solved` against the live codebase (`As-Is`) and approved architecture.
3. **Dynamic Switch to Mode 1A (No Guessing):** If a required SPEC is missing or conflicting while writing the plan, stop planning that gap, switch to **Mode 1A** to update the SPEC first, then resume Mode 2.
4. **In-Place Update:** When revising an active plan for the same topic after Owner feedback, update the existing `docs/plans/YYYY-MM-DD-<slug>/` files **in-place** (Git history preserves prior versions) instead of creating duplicate plan folders.
5. **Cross-Check Mode (Independent `Strategic Planner` Lane):** When the Owner delegates plan authoring to a dedicated `Strategic Planner` lane, verify its 4-file `docs/plans/` set against the approved SPEC/Mode 1B report and Planner standard before issuing `Plan PASS` to CEO.

## 3. Reporting & Commit

Follow `references/reporting-and-artifact-lifecycle.md`: commit only owned artifacts (`docs/plans/<slug>/*` and the lane report in `reports/system-architect/*`) with a clean worktree, and send to CEO only upon direct Owner order.
