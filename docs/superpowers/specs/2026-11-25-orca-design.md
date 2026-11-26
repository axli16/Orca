# Orca — Design

Date: 2026-11-25
Status: Approved 2026-11-25

Decisions are marked "(user decision)". Calls made by the designer are marked "(my call)" for review.

## Intent

Orca is a low-profile orchestration layer between a markdown vault and Claude Code.
It is a to-do list where any task can be turned into a Claude Code run with one click.
It exists so the user never has to leave their flow to decide "what next" or to kick off
an agent: tasks surface from the notes they already write, and agents run in the background.

First user: the author, on Windows, against the Odin vault (`C:\Users\andre\GitHub\Odin`).
Later: macOS, then possibly other users connecting their own AI subscription.

## Goals

- Floating, always-on-top icon. Click opens a small custom popover listing tasks. Click away closes it.
- Tasks come from the vault: `- [ ]` checkboxes plus tasks extracted by a local model from free-text session logs.
- User curates tasks: keep (active), move to backlog, delete.
- Start a task: a headless Claude Code session runs a prompt built by the task manager agent.
- Before starting, user picks permission mode per task: **Ask** or **Auto**. A global setting gives the default and can skip the picker.
- Running task shows live status. Clicking it brings up the session in a real terminal.
- When the session ends, its result is shown on the task; user marks it done or leaves it open.
- Native UI per OS. Backend shared, so moving to macOS rewrites only the UI.

## Non-goals (v1)

- macOS UI (next version; backend must already run there).
- Other users: onboarding, licensing, installer polish, configurable vault layouts beyond a settings file.
- Cloud AI for task extraction (later: user's own subscription).
- Click-through HUD overlay (replaced by the icon + popover).

## Anti-goals

- Heavy: no Electron, no web UI, no always-busy background CPU. Idle should be near zero CPU.
- Own database as source of truth. The vault is the truth; Orca must not drift from it.
- Cloud services or accounts of its own.
- Running agents silently with more permission than the user chose.

## Constraints

- Windows 11 first. Backend must also build and run on macOS.
- Claude Code CLI is installed and logged in with the user's subscription (no API key).
- Ollama runs locally (GTX 1080-class GPU, 8 GB VRAM); model is configurable.
- Vault layout (Odin): projects in `10_Projects/<Project>/`, session logs in `20_Memory/Sessions/YYYY-MM-DD-log.md`.
- Repos live in `C:\Users\andre\GitHub\<Project>`.

## Approaches considered

**UI framework**
- Avalonia (one C# UI for both OSes): least work, slightly non-native feel.
- **WPF on Windows + SwiftUI on macOS — chosen.** Most native; UI written twice, acceptable because the backend is shared and the UI is thin.
- Tauri (Rust + web UI): cross-platform but web rendering, against the low-profile goal.

**Driving Claude Code**
- **Headless CLI — chosen.** `claude -p "<prompt>" --output-format stream-json`, permission requests routed to Orca via `--permission-prompt-tool`, take-over via `claude --resume <session-id>` in a real terminal. Uses the subscription login.
- Hidden real terminal per task (pseudo-terminal): true terminal view, but status/output only by scraping screen text. Fragile.
- Claude Agent SDK sidecar: clean callbacks, but extra runtime and API-key billing instead of the subscription.

## Architecture

```
 ┌──────────────┐  local socket (JSON)  ┌───────────────────────────────┐
 │ Orca UI      │◀─────────────────────▶│ orcad (backend daemon)        │
 │ WPF (Win)    │  commands + events    │  vault watcher                │
 │ SwiftUI (Mac)│                       │  task store (reads/writes .md)│
 └──────────────┘                       │  task manager agent (Ollama)  │
                                        │  session runner (claude -p)   │
                                        │  permission bridge (MCP tool) │
                                        └───────────────────────────────┘
```

### orcad (backend)

- Separate headless process. Owns all logic; UI is a view plus input.
- Language: **Go (user decision)**: single static binary, cross-compiles to Windows and macOS,
  lowest memory and idle footprint. UI and backend share only the JSON contract.
- UI connects over a **named pipe on Windows / Unix domain socket on macOS** (my call), not a TCP port.
  Reason: a localhost port can be reached by any local process or a browser page, and this daemon can launch
  agents with Auto permissions. The socket is restricted to the current user.
- Protocol: newline-delimited JSON. Requests (list tasks, set state, start task, approve/deny permission, open terminal)
  and pushed events (task changed, session progress, permission request, session finished).
- UI starts orcad if it is not running. orcad has no UI of its own.

### Task store (vault is the truth)

- Each project has `10_Projects/<Project>/Tasks.md` (my call), with sections `## Inbox`, `## Active` and `## Backlog`.
  Newly found tasks land in Inbox, waiting for the user to keep (Active), backlog, or delete them (my call).
- Only session logs (`20_Memory/Sessions/`) are scanned for new tasks. Checkboxes found there are copied into
  `Tasks.md` with an id; the log itself is history and is not edited (my call).
- Logs written by Orca's own Claude Code runs are scanned like any other; the existing-task list passed to the
  model prevents duplicates (my call).
- A task is a checkbox line with a hidden id comment, e.g.
  `- [ ] Refactor C++ concurrency logic <!-- orca:id=7f3a -->`.
  Obsidian shows it as a normal task.
- Keep = under Active. Backlog = moved under Backlog. Delete = line removed. Done = `- [x]`, with a one-line
  result summary indented under it.
- Tasks without a project go to `10_Projects/_Inbox/Tasks.md` (my call).
- Manual edits in Obsidian are picked up by the watcher; Orca never overwrites a line it did not identify by id.
- **Git (user decision):** the vault is a git repo that agents also push to. After a change, orcad waits a few
  seconds to batch edits, then pulls (rebase), commits only the `Tasks.md` files it changed, and pushes to main.
  On a conflict it does not force anything: it stops syncing and shows a warning in the popover.

### Task manager agent (local, Ollama)

- **Extraction:** when a watched session log is saved, orcad sends the changed text plus the current task list
  to the model, with a strict prompt to return a JSON array of new tasks only, each with a project name.
  Passing the existing list prevents re-adding tasks that are done, edited, or deleted.
  Explicit `- [ ]` lines in the log are taken by regex, without the model.
- **Prompt building:** when the user starts a task, the model builds the Claude Code prompt from the task text plus
  that project's `_Project_Status.md`. The start dialog shows the prompt so the user can edit it before running.
- Ollama down: extraction is skipped (checkbox regex still works); prompt building falls back to the raw task text.

### Session runner

- Working folder: the repo matching the task's project (`C:\Users\andre\GitHub\<Project>`).
  If no folder exists, the UI asks once and orcad remembers the mapping in its settings.
- Runs `claude -p "<prompt>" --output-format stream-json` in that folder, parses the stream for progress and the final result.
- **Ask mode:** permission requests go to a small MCP tool provided by orcad (via `--permission-prompt-tool`).
  The task shows "needs you"; the user approves or denies from the popover.
- **Auto mode:** runs with `--permission-mode acceptEdits` plus an allow-list of tools/commands from settings (my call).
  It does not use full permission bypass. A request outside the allow-list falls back to the Ask bridge and the
  task shows "needs you" (my call), so the permission tool is wired into every run.
- **Watch, then take over (user decision):** clicking a *running* task opens a terminal (Windows Terminal) showing
  the live output read-only; the headless run keeps going. Clicking a *finished* task opens a real terminal running
  `claude --resume <session-id>` in the same folder, where the user can continue interactively.
- One running session per project folder; further starts in the same project queue (my call, avoids two agents editing one repo).
- Session transcripts are kept in orcad's app-data folder, not in the vault; only the summary goes into `Tasks.md`.

### Windows UI (WPF, .NET 8)

- Floating icon: small borderless topmost window, draggable, no taskbar entry, position remembered.
  Icon shows a badge for running tasks and for "needs you".
- Popover: opens next to the icon, closes on focus loss.

```
   (◉)
 ┌──────────────────────────┐
 │ Orca                     │
 │ ▸ Refactor C++ concur.  ▶│   ▶ start
 │ ▸ Update GenICam regs   ●│   ● running
 │ ▸ Fix TCP driver        ⚠│   ⚠ needs you
 │ ── Backlog (3) ──────────│
 └──────────────────────────┘
```

- Per task: start (opens start dialog: editable prompt + Ask/Auto), backlog/activate, delete, mark done, open terminal.
- Settings: vault path, watched paths, Ollama model, default mode and "skip picker", Auto allow-list, project-to-folder mappings.

## Left to the builder

- Exact JSON message schema between UI and orcad.
- Watcher debounce timing and how "changed text" is diffed.
- Extraction and prompt-building system prompts.
- Icon art and popover styling (should look native to Windows 11).
- How the MCP permission tool talks back to orcad.
