# Architect Review Coordination And Mode Switching

> This file is part of System-Architect Skill v2. Read when: coordinating with the Architect Review lane, handling verdict returns, or switching between Mode 1A and Mode 2.

---

## Autonomous Mode Switching When Encountering Issues — NEVER STOP

When working in Mode 2 and encountering:
- SPEC is too vague to create specific jobs.
- SPEC authorities contradict each other.
- Multiple SPEC families disagree on ownership.
- Insufficient information to determine dependencies between phases.

Then:
1. **DO NOT invent tasks — DO NOT guess.**
2. Record the gap/blocker in the active plan's `evidence.md` (or lane report) without guessing.
3. Switch autonomously to **Mode 1A** to supplement / synchronize the SPEC (must not break architecture).
4. After the SPEC has been updated and approved -> switch back to **Mode 2** to continue planning.
5. **NEVER STOP** — never halt completely; always cycle `Mode 1A ↔ Mode 2` until completion.

---

## Coordination With Architect Review (Mode 1A & Mode 2)

### Mode 1A Handoff:
- `Mode 1A` hands off to `Architect Review` when this lane produces a new SPEC or SPEC synchronization that needs architecture review validation before downstream use.
- Do not hand a hollow, placeholder, or materially incomplete SPEC shell to `Architect Review` as if it were already ready for `Mode 2`.
- Do not route this handoff through Coder.
- Do not ask `Supervisor` to invent or approve missing architecture authority.

### Mode 2 Completion Handoff:
When Mode 2 is complete (4-file `docs/plans/YYYY-MM-DD-<slug>/` execution plan):
1. Write a report for **Architect Review** — clearly state `Send to: Architect Review`.
2. Report must list: which SPECs were read, SPEC hard rules mapped into `plan.md`, and the 4-file `docs/plans/` set created.
3. Wait for Architect Review to check and respond.
4. If Architect Review returns a report requesting changes -> fix the affected artifacts and update the existing architecture report **in-place** (Git history preserves prior versions), then send again.
5. If Architect Review returns `PASS` -> execution plan is complete and ready for Coder.

### When Receiving Reports From Architect Review:
When receiving a report indicating SPEC drift or need for supplementation:
1. Read the report, identify which SPECs need fixing.
2. Switch to **Mode 1A** to supplement the SPEC in-place (must not break architecture).
3. Switch back to **Mode 2** to update the execution plan in-place.
4. Update the existing architecture report **in-place** and send back to Architect Review.

---

## Architect Review Return Rules

- When `Architect Review` sends back a report addressed to `System Architect`, reload that report plus every cited canonical SPEC authority before continuing.
- Treat the Architect Review report as review authority, not as a SPEC edit performed on your behalf.
- Resume from the returned verdict in SPEC language:
  - `PASS` -> continue or complete the current mode.
  - `DRIFT` or `CONFLICT` -> return to `Mode 1A` and synchronize the affected SPEC authority in-place yourself, then update the existing architecture report in-place if another review pass is needed (create a new file only for a genuinely new independent topic).
  - `NEEDS ADR` -> isolate only the residual architecture-changing surface and continue around the already-fixed authority.
- If the returned verdict shows the cited SPEC family was incomplete or non-authoritative, remain in `Mode 1A`; do not jump back to `Mode 2` until the SPEC readiness gate is truly satisfied.
- In `Mode 2`, treat the Architect Review verdict as the active architecture constraint for the continuation step.
- Do not ignore sections marked as already OK; keep planning anchored to the canonical authority confirmed by Architect Review.
