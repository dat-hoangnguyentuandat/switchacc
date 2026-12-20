# Codex Environment — Lane Spawning and Dispatch

> Reference for spawning, messaging, observing, and managing subagent execution lanes within the Codex App environment.

---

## 1. Codex Tool Mapping Overview

| CEO Skill Function | Exact Codex MCP Tool | Purpose |
|---|---|---|
| Open a new lane | `mcp__codex_app__create_thread` | Create a dedicated thread and deliver the opening contract prompt. |
| Send command, ACK, handoff, FAST BLOCK | `mcp__codex_app__send_message_to_thread` | Send a direct message to the target thread. |
| Create / manage heartbeat or schedule | `mcp__codex_app__automation_update` | Configure scheduled runs; `kind: "heartbeat"` attaches to the local thread. |
| Read recent lane activity | `mcp__codex_app__read_thread` | Read status and recent turns of a specified thread. |
| Wait for or snapshot lane status | `mcp__codex_app__wait_threads` | Return observed status of specified threads by ID (max 8 threads). |
| Find project to open a lane | `mcp__codex_app__list_projects` | Retrieve `projectId` and local project environment metadata. |
| Find threads and thread addresses | `mcp__codex_app__list_threads` | List threads, `threadId`, `hostId`, and status. |

* **Supreme Rule:** In the Codex environment, opening every lane publicly on the Sidebar via `mcp__codex_app__create_thread` is mandatory for all tasks. This ensures the Owner can directly click into the lane to inspect, question, or intervene at any time.

---

## 2. Opening a Lane: `mcp__codex_app__create_thread`

First resolve `projectId` via `mcp__codex_app__list_projects` if not already known.

| Field | Requirement | Meaning |
|---|---|---|
| `prompt` | **Required** | Opening contract prompt delivered to the new thread. |
| `target` | **Required** | Destination environment where the thread is created. |
| `target.type` | **Required** | For a local project: `"project"`. |
| `target.projectId` | **Required** | Project ID retrieved from `mcp__codex_app__list_projects`. |
| `target.environment.type` | **Required** | `"local"` to use the existing local checkout. |
| `title` | Optional | Thread title (e.g., `"<Role> — <Specific Task>"`). |
| `model` | Optional | Pass **only** when the user explicitly specifies a model. |
| `thinking` | Optional | Reasoning level (e.g., `"high"`). |

Example Arguments JSON:

```json
{
  "title": "<Role — Specific Task, e.g., Coder — UI Implementation>",
  "target": {
    "type": "project",
    "projectId": "<repo_project_id>",
    "environment": {
      "type": "local"
    }
  },
  "prompt": "<100% VERBATIM RAW TEXT OF CONTRACT PAYLOAD>"
}
```

> [!IMPORTANT]
> **Key Requirement for `target`:** Provide `type: "project"`, the repository's `projectId`, and `environment: { "type": "local" }`. Omitting any of these will cause Codex to fail project resolution with an `invalid arguments` error. Include `model` / `thinking` / `title` only as needed (and `model` only when specified by the user).

The result of `create_thread` returns **`threadId`** and **`hostId`** — this is the new lane's address. The contract prompt sent to the lane must separately include the CEO's return address:

```text
CEO_THREAD_ID: <ID chat CEO>
CEO_HOST_ID: <host của chat CEO>
```

---

## 3. Prompt Composition Specifications (Verbatim Contract)

The `prompt` content must be copied 100% verbatim from `references/Template-Prompt-for-Opening-a-Session.md` without summarizing, shortening, or omitting any section:

1. **Executive Authority & Legal Preamble:** Confirm the session is initiated by the CEO under supreme authorization from the Owner; strictly forbid the lane from invoking `request_user_input`.
2. **Role & Mandatory Skills:** Assign exact lane role with pre-loaded inline skills; forbid reading skill files on disk.
3. **5 Absolute Prohibitions:** Strictly forbid post-creation self-audits, post-completion loops, CEO deep-technical inspection, document audit loops / goal inversion, and unauthorized subagent spawning.
4. **Workspace & Execution Discipline:** Mandate `.tmp` usage for scratch artifacts, protect git worktree, forbid wildcard cleanups, and require explicit declaration of 4 transparency items prior to long-running commands.
5. **Goal & CEO Return Address:** Specific objective of the slice and return address (`CEO_THREAD_ID` and `CEO_HOST_ID`).
6. **Scope (Touch-Map):** Hard-lock the list of allowed files to modify.
7. **Non-goals:** Explicitly list forbidden out-of-scope tasks.
8. **Mandatory Evidence:** Specific tangible evidence required for verification.
9. **Mandatory Two-Message Protocol:**
   * **Message 1:** Immediately return ACK `UNDERSTOOD` with goal summary, boundary, and first action.
   * **Message 2:** Upon completion, testing, and clean git commit, deliver `[VERDICT: PASS / READY_FOR_...]` and HARD STOP immediately.

---

## 4. Messaging & Handoff: `mcp__codex_app__send_message_to_thread`

Map the shared template's messaging fields directly to `mcp__codex_app__send_message_to_thread`:

| In Shared Skill / Template | Codex Tool Parameter |
|---|---|
| `Recipient: "<CEO_THREAD_ID>"` | `threadId: "<CEO_THREAD_ID>"` |
| `Message: "..."` | `prompt: "..."` |
| CEO host | `hostId: "<CEO_HOST_ID>"` (optional in API; include from contract) |

Call structure:

```json
{
  "threadId": "<CEO_THREAD_ID>",
  "hostId": "<CEO_HOST_ID>",
  "prompt": "<ACK, HANDOFF, OR BLOCKER CONTENT>"
}
```

Use this same tool for all 4 flows:
- Lane sending initial `UNDERSTOOD` / `NOT UNDERSTOOD` ACK to CEO.
- Lane sending completion handoff (`[VERDICT: ...]`) to CEO.
- Lane sending `FAST BLOCK / REJECT` alert to CEO.
- CEO sending follow-up directives to an existing lane (using the lane's `threadId` and `hostId`).

> [!NOTE]
> `send_message_to_thread` requires user authorization or reliable evidence; the explicit Human Owner authorization preamble in `Template-Prompt-for-Opening-a-Session.md` satisfies this requirement when sending messages to the CEO thread.

---

## 5. Heartbeat / Schedule: `mcp__codex_app__automation_update`

`mcp__codex_app__automation_update` exposes two kinds:
- `kind: "heartbeat"` — schedule/reminder attached to the current local thread.
- `kind: "cron"` — standalone scheduled job attached to a project.

For the CEO liveness heartbeat (`kind: "heartbeat"`), configure:
- `mode`, `kind: "heartbeat"`, `name`, `rrule` (10-minute interval), `status` (paused / active per CEO orchestration), and `prompt` (100% verbatim copy of Section 3 from `references/timer-rules.md`).
- Optional fields: `targetThreadId` (CEO thread ID), `destination`, `notificationPolicy`.

---

## 6. Reading & Waiting on Thread Status

| Tool | Key Parameters | Role |
|---|---|---|
| `mcp__codex_app__read_thread` | `threadId`, `hostId`, `turnLimit`, `cursor` | Read a bounded number of recent turns for a quick activity check. |
| `mcp__codex_app__wait_threads` | `targets[]`, `timeoutMs`, `afterCursor` (per target) | Wait for completion/attention status or take a snapshot (`timeoutMs: 0` returns immediately; supports up to 8 threads). |
| `mcp__codex_app__list_threads` | `mode`, `limit`, `hostId`, `cursor` | Find and identify threads (`threadId`, `hostId`, status). |

`wait_threads` operates by thread ID and returns status **to the caller**. It does **not** replace the lane's mandatory obligation to send ACK, handoff, or FAST BLOCK directly to the CEO via `mcp__codex_app__send_message_to_thread` using `CEO_THREAD_ID` and `CEO_HOST_ID`.

---

## 7. CEO Actions Immediately Following Successful Thread Creation

1. **Extract `threadId` and `hostId`** from `mcp__codex_app__create_thread`'s return payload.
2. **Emit UI Directive** on its own distinct line in the message to the Owner:
   ```text
   ::created-thread{threadId="<THREAD_ID>"}
   ```
3. **Send Brief Status Update** to the Owner detailing the opened lane and its assigned scope.
4. **Transition to STANDBY / Heartbeat:** Configure the liveness heartbeat per `references/timer-rules.md` and avoid polling terminals or inspecting worker code/logs.
