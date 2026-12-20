# Mode 1B — Specification Report Authoring

> This file is part of System-Architect Skill v2. Read when: the Owner requests writing a specification report (Mode 1B).

---

## 1. Trigger Rule & Purpose

- **Post-Mode 0 Trigger Rule:**
  - After **Mode 0** discussion is completed:
    - When the Owner instructs to write a **SPEC** -> enter **Mode 1A**.
    - When the Owner instructs to write a **report** -> enter **Mode 1B**.
- **Purpose:** Not every problem requires authoring or modifying formal `Docs/SPEC/*` files. Mode 1B produces a self-contained **Specification Report** that bridges architectural alignment (Mode 0) directly to implementation so that a Coder can implement accurately without making architectural guesses.
- **Single-Report Rule:** In Mode 1B, **the Specification Report IS the lane report**. Do not write a separate generic lane completion report; include the lane lifecycle metadata (Scope, Output Files, Commit Reference) within this same report.

---

## 2. Storage & Naming Convention

Follow `references/reporting-and-artifact-lifecycle.md`:
- **Folder:** `reports/system-architect/`
- **File name:** `reports/system-architect/rp_system-architect_<YYMMDD>_<HHMMSS>_by_<model_slug>_<scope>.md`
- **Strategic In-Place Update Rule:** When revising an existing Specification Report for the same topic upon Owner discussion or feedback, update that existing file **in-place** — Git history (`git log -p`) serves as the version archive. Create a new timestamped file only when starting a genuinely new independent topic.
- Stage and commit the report before finishing (unless explicitly instructed otherwise by the Owner/contract).

---

## 3. Core Principles

1. **First-Principles 3-Question Rule (`Input -> Output -> Problem Solved`):** Every Mode 1B Specification Report MUST explicitly verify and state: (1) **What is the Input? (Đầu vào là gì?)**, (2) **What is the Required Output? (Yêu cầu đầu ra là gì?)**, and (3) **What problem/requirement does it solve? (Giải quyết được vấn đề/yêu cầu gì?)** before prescribing concrete implementation steps.
2. **Production-Ready from Day 1:** Never downgrade design to a temporary MVP or stopgap. Security, error handling, concurrency, failure recovery, and observability must be designed in.
3. **Grounded in Codebase Reality (As-Is vs. Should-Be):** Every file path, module boundary, struct/type, function name, and variable name prescribed in the report MUST be verified against the actual repository source code before writing. Never invent unverified symbols. At the same time, never treat the existing codebase as the architectural standard — when a change is designed, explicitly specify what is added, removed, or modified and what problem it solves.
4. **Zero Architectural Ambiguity for Coder:** Unlike `Docs/SPEC/*` (Mode 1A), which forbids code-level details, Mode 1B **MUST** specify concrete file touch-maps, contracts, data flows, state transitions, and **exact function names and variable names** so the Coder can read and implement directly without having to design architecture.

---

## 4. Mandatory Report Structure

Every Mode 1B Specification Report MUST contain all four core sections below, plus the Lane Metadata block:

### Section 1: Owner Request
- Exact problem statement and objective requested by the Owner.
- Explicit **In-Scope** and **Non-Goals / Out-of-Scope** boundaries.
- Non-negotiable constraints or rules mandated by the Owner.

### Section 2: Agreed Discussion Outcomes
- Summary of all architectural decisions aligned and approved during discussion (Mode 0) or explicitly mandated.
- Core **Invariants** and **Ownership Boundaries** (which module/layer owns which state, data, and responsibility).
- Trade-offs evaluated and why alternatives were rejected.
- Residual open questions (explicitly `None` if all points are settled).

### Section 3: Implementation Approach
- High-level technical architecture of the chosen solution.
- Explicit change delta summary: for every change, state **what is added, what is removed, what is modified -> and what problem it solves** after applying the discussed architecture to the codebase.
- Rollout / compatibility strategy (e.g., clean rename vs. backward compatibility, migration impact).

### Section 4: Detailed Implementation Blueprint (Coder-Ready)
Must provide complete, unambiguous engineering specifications using the **Implementation Blueprint** standard:

1. **Touch-Map (File & Module Ownership):**
   - Exact list of files to create, modify, rename, or delete, with the specific responsibility of each file.
2. **Contracts, Interfaces & Schemas:**
   - Exact input/output types, data structures, CLI/API signatures, config keys, and error contracts.
3. **Concrete Symbols (Function Names & Variable Names):**
   - Exact names of new or modified functions, methods, constants, and key variables, along with their signatures and responsibilities.
4. **Data Flow & State Transitions:**
   - Step-by-step execution sequence from entry point to persistence/output, including state transitions.
5. **Invariants & Edge Cases:**
   - Mandatory runtime invariants, concurrency/locking rules, validation guards, error/fallback behavior, and boundary cases that must be preserved.
6. **Implementation Order & Verification Criteria:**
   - Ordered sequence of implementation steps (what must be done first vs. last).
   - Exact build commands, unit/integration test cases, and expected assertions required to prove correctness.

### Lane Metadata (Integrated with Specification Report)
Because the Mode 1B report IS the lane report, include a concise metadata header or footer covering:
- **Scope** (what this session produced)
- **Output Files Created / Modified** (e.g., this report path)
- **Commit Reference** (recorded when committed)

---

## 5. Forbidden Anti-Patterns in Mode 1B

1. **Vague Handoff:** Leaving module boundaries, interfaces, or symbol responsibilities ambiguous so the Coder has to guess architecture.
2. **Unverified Symbols:** Writing file paths, function names, or variable names from memory without inspecting the actual codebase.
3. **Modifying `Docs/SPEC/*` or Product Code Without Mandate:** Mode 1B writes the Specification Report only unless explicitly instructed otherwise.
4. **Duplicate Lane Reports:** Creating a second separate `rp_system-architect_...` summary file on top of the Mode 1B Specification Report.
