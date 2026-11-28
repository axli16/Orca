# Orca Windows UI: Design

Date: 2026-11-26
Status: Draft for approval (builder check done)

Parent design: [2026-11-25-orca-design.md](2026-11-25-orca-design.md). The UI talks to `orcad` only through [docs/protocol.md](../../protocol.md).
Approved mockups (open in a browser): [icon](2026-11-26-orca-windows-ui/icon-mockup.html) (card A3), [window](2026-11-26-orca-windows-ui/window-mockup.html), [panel views](2026-11-26-orca-windows-ui/panel-mockup.html).

Decisions are marked "(user decision)". Calls made by the designer are marked "(my call)" for review.

## Intent

The parent design calls for a floating icon that opens a small panel of vault tasks. From the panel you start a task as a headless Claude Code run, watch it, and answer its permission prompts. `orcad` is built. This document covers the Windows client.

The look follows the user's Portfolio site, not stock Windows 11 (user decision). This replaces the parent spec's "should look native to Windows 11". The Portfolio look is near-black, satin metal with a gold rim light, frosted glass panels and a gold timeline.

## Goals

- The floating icon is a breaching orca: a satin gunmetal orca arched mid-jump, so the icon reads as round, with a gold rim light (user decision, mockup A3).
- The icon shows status. While a task runs, the orca bobs over a gold wake line. When a task needs an answer, it glows gold with a count badge.
- Clicking the icon opens one panel, the "timeline from the sphere" (user decision). The panel grows from the icon's corner, and tasks hang on a gold line. The dot on the line shows the task's state.
- Everything happens in that one panel (user decision, approved mockup). This covers curating tasks, starting them, answering permission prompts, watching or resuming in a terminal, stopping a run, and settings.
- Near-zero CPU when idle, and low memory.

## Non-goals (this version)

- macOS UI (SwiftUI, later).
- Installer, auto-update, start with Windows. The app runs from a `dotnet publish` folder (my call).
- Editing task text in the UI. Text edits happen in Obsidian.
- Showing the session transcript inside the panel. Watching opens Windows Terminal (`task.open`), as in the parent design.

## Anti-goals

- A web view, Electron or any embedded browser. Approach 3 was ruled out for footprint (user decision).
- Animations running while nothing is happening.
- Any state of its own that can drift from `orcad`. The UI holds only what the daemon last told it, plus its own window position.

## Constraints

- Windows 11, .NET 8 SDK (8.0.428 installed), WPF (`net8.0-windows`).
- Per-monitor DPI aware (v2). The art is vector, so it stays sharp at 100% to 200%.
- `orcad` protocol as written in `docs/protocol.md`, plus one new op, `task.stop` (below).

## Approaches considered

All three use WPF on .NET 8. WinUI 3 was set aside because borderless, transparent, always-on-top tool windows are awkward to make in it.

1. **Vector art drawn in WPF (chosen, user decision).** The orca outline becomes XAML geometry, with WPF gradients, blur and drop-shadow effects. The panel is a near-opaque dark fill (see The panel, Window). It stays sharp at any DPI, uses little memory, and animates only while needed. The cost is more work to match the mockup.
2. **WPF with pre-rendered PNG frames of the orca.** This gives an exact match for little art work. It goes soft at 150% or 200% scaling, and each status needs its own frames.
3. **WPF hosting WebView2, reusing the HTML mockups.** This is the fastest way to the exact look. It was dropped because it runs a Chromium process of 150 MB or more beside a tiny icon, against the parent design's "no web UI, low footprint".

## Visual language

Tokens (from the Portfolio site, `src/index.css`):

| Token | Value |
|---|---|
| Gold accent | `#d4af5f` |
| Desktop-dark reference | `#050508` |
| Panel fill | `rgba(20,20,28,0.94)`, no blur |
| Panel edge | 1 px inside stroke `rgba(255,255,255,0.08)`, corner radius 18 |
| Panel shadow | `0 24 60 rgba(0,0,0,0.7)` |
| Text: primary / body / muted | `#e4e4ea` / `#b8b8c0` / `#6c6c78` |
| Project label | 10 px, uppercase, letter spacing 0.12 em, `#6c6c78` |
| Mono (last line, results, prompt) | Cascadia Code, then Consolas, 11 px, `#7c7c88` |
| UI font | Segoe UI Variable (my call: Inter is not on Windows by default) |
| Gold button | fill `#d4af5f`, text `#14110a`, radius 7 |
| Plain button | fill `rgba(255,255,255,0.06)`, 1 px stroke `rgba(255,255,255,0.12)`, text `#c8c8d0` |

## The icon

### Art

The geometry comes from the approved mockup (`icon-mockup.html`, the `SRC` paths and the bend in its script):

- A straight, right-facing orca in a 190 x 110 box. It has body, pectoral fin, white patches (eye patch, chin and belly, flank) and a grey saddle.
- The orca is bent along an arc so it looks mid-jump. With R = 54, MIDX = 95, MIDY = 62 and PHI0 = 0.18, each point (x, y) maps to radius `r = R + (MIDY - y)`. Its angle is `phi = (x - MIDX) / R + PHI0`, and the point is `(r sin phi, -r cos phi)`. Curves are sampled into polylines before the bend: Béziers at 16 steps, lines at 6.
- The bent geometry is generated once by a small script and committed as a XAML `Geometry` resource (my call). The app does no geometry math at runtime.

Layers (satin finish, A3):

1. Gold rim light: two copies of the body, filled `#d4af5f`, offset (3, -2.5) and (-3, 1.5) at opacity 0.95 and 0.6, blurred about 2.6 px.
2. Drop shadow under the orca: 0, 9, blur 7, black at 0.7.
3. Body and pectoral fin: a radial gradient centred on the arc centre, radius 84, with stops 0.30 `#07070a`, 0.60 `#15151c`, 0.85 `#2c2c36`, 0.95 `#4c4c58`, 1.0 `#3a3a44`.
4. Saddle: `#8a8a96` at 0.3.
5. White patches: a diagonal gradient `#e4e4ea` to `#b8b8c2` to `#7a7a86`.
6. Outline: 0.9 px `rgba(212,175,95,0.55)`.
7. A3 has no specular streak and no sheen (user decision).

The icon window is 70 x 70 DIP (my call, as in the mockup's panel corner).

### States

| State | When | Look |
|---|---|---|
| Idle | No session Running or NeedsYou | Static |
| Running | At least one session Running or Queued, none NeedsYou | Orca bobs (translate Y 0 to -4, rotate -4° to 4°, 2.6 s ease in-out, loop). A gold wake line under it sweeps left to right (1.4 s loop) |
| Needs you | At least one pending permission prompt or `project.needsFolder` | Gold glow pulses (1.8 s). The badge shows the number of pending prompts plus folder requests (my call) |
| Offline | The pipe is not connected | Orca at 40% opacity, no badge (my call) |

Needs you wins over Running. Storyboards start only on entering a state and stop on leaving it. The orca visual uses `CacheMode = BitmapCache`, so the transform animation does not re-render the blur effects.

### Behaviour

- The window is borderless, transparent, topmost, has no taskbar entry (tool window style) and is not activated by showing it.
- Drag moves it. A press that moves less than 4 px counts as a click (my call). The position is saved to `%AppData%\Orca\ui.json` (UI-owned, my call). On start, and when displays change, the icon is moved back into the work area if it would be off screen.
- Left click toggles the panel.
- Right click opens a small menu in the panel style with Settings and Quit Orca (my call; there is no taskbar or tray entry to quit from).

## The panel

### Window

- A separate borderless, topmost tool window, 330 DIP wide. Its height fits the content, up to 70% of the work area, then the list scrolls.
- The panel opens with its top-left corner under the icon, so the orca sits on the panel's corner as in the mockup. If there is no room to the right or below, it flips to the other side (my call).
- It closes only on a click on the orca, or on Esc; clicking elsewhere leaves it open (Andrew, 2026-11-27). Opening it moves keyboard focus into it.
- No blur behind the panel (user decision). Windows gives a real acrylic backdrop only to a non-layered window, which forces small DWM corners (about 8 px), the DWM shadow and no window open animation. Instead the panel is a transparent (layered) WPF window that draws its own 18 px corners, deep shadow and open animation, filled with the near-opaque panel fill.
- Open and close: a 150 ms fade plus scale from 0.96, anchored at the icon (my call).

### Views

The panel has three views: List, Start and Settings. Start and Settings slide in over List, and Back returns to it (user decision, approved mockup).

**Header (List view).** It holds the tabs Active, Inbox and Backlog, each with a count. The current tab is gold. A tab other than the current one gets a gold dot when it holds a task that needs you (my call). ⚙ opens Settings.

**Sync banner.** When `sync.status` has `ok:false`, a gold-edged banner sits above the list with the message and **Resume sync** (`sync.resume`). It goes away on the next `sync.status` with `ok:true`.

**Timeline rows.** Rows sit on a 1 px gold line (`rgba(212,175,95,0.35)`). Each row shows:

- the project label
- the task text
- one mono line:
  - running or needs you: the session's `LastLine`
  - finished: the session's `Result`, or the task's `Result`
  - otherwise nothing

The dot on the line shows the state:

| State | Dot |
|---|---|
| Not started | grey ring |
| Running or Queued | gold, soft glow |
| Needs you | gold with a halo |
| Finished, Failed or Ran before | dim grey |

A Failed session's mono line is shown in a muted red, `#e0414b` at 0.8 (my call).

**Row order in each tab** (my call): needs you, then running or queued, then not started in file order, then finished, failed and ran before.

**Done tasks are hidden** (user decision). A task marked `- [x]` never appears in the panel and is not counted in tab counts. It stays in `Tasks.md` with its result, so it is found in the vault only. Marking a task done in the panel makes it disappear; there is no undo in the panel (undo in Obsidian).

**Ran before** (my call). After an `orcad` restart, sessions are gone from memory, so `tasks.list` gives `session: null` even for a task whose `Tasks.md` holds a `SessionID`. Such a task shows as "Ran before": dim dot, mono line "Ran before · result unknown" or its `Result` if one is recorded.

**Permission prompt on a row.** A row with a pending prompt shows `ToolName: summary` and **Deny** / **Allow**. The summary is:

- `command` for Bash
- `file_path` for Write, Edit and Read
- the URL for WebFetch
- otherwise compact JSON, truncated to 2 lines

If a task has more than one pending prompt, the oldest shows first with "+N more". Allow and Deny send `permission.answer`. Deny sends message "Denied in Orca" (my call).

**Folder request on a row.** On `project.needsFolder`, or the `needs folder` error from `task.start`, the row shows "No folder for <Project> yet." and **Choose folder…**. That opens the Windows folder picker. The UI then sends `project.setFolder`, then `task.start` again with the same prompt and mode.

**Row actions** show under a row on hover or keyboard focus (user decision, approved mockup):

| Task state | Actions |
|---|---|
| Not started, Active tab | ▶ Start, ✓ Done, ⇣ Backlog, ✕ Delete |
| Not started, Inbox tab | ▶ Start, ⇡ Keep (to Active), ⇣ Backlog, ✕ Delete |
| Not started, Backlog tab | ▶ Start, ⇡ Activate, ✕ Delete |
| Running, Queued or Needs you | ↗ Watch (`task.open`), ■ Stop (`task.stop`) |
| Finished, Failed or Ran before | ↗ Resume in terminal (`task.open`), ▶ Start again, ✓ Done, ✕ Delete (my call) |

Every action button has a tooltip and an automation name. Delete asks for a second click: the ✕ turns gold, "Delete?", for 3 s (my call). It is the only action that removes a line from the vault.

**Start (2026-11-27, Andrew).** ▶ no longer builds a prompt or shows the Start view: it sends `task.start` with the task text as the prompt and the settings `default_mode`, then `task.open`, which opens Windows Terminal in the task's repo on the live tail view. A needs-folder start opens the terminal once the folder is chosen. The Start view below is kept but unreached.

**Start view (superseded).** ▶ calls `task.prompt` and shows the Start view at once with a spinner and the note "Building prompt… the first one can take 2 min". When the prompt arrives, it fills an editable mono text box. Below it is an Ask / Auto segmented picker, defaulting to `mode`, with one line explaining the chosen mode. Then Cancel and **Start**, which sends `task.start` and returns to List. If `skip_picker` is true, ▶ calls `task.prompt` then `task.start` with the returned prompt and mode, and the Start view is not shown (user decision, approved mockup). If `task.prompt` fails, the text box gets the raw task text (my call; it matches the daemon's own fallback).

**Settings view.** It shows every Settings field from the protocol:

- Vault, Repos folder, Ollama URL and model, and Claude path, as text fields with a browse button for folders.
- Default mode as a segmented control.
- Skip the mode picker and Sync vault with git as toggles.
- Auto allows as a comma-separated list.
- Project folders as a sub-list of project to folder rows, each with browse and remove.

Save calls `settings.get`, applies only the edited fields, then calls `settings.set`, as `docs/protocol.md` requires. A note says vault, sessions, projects and Ollama changes apply after an `orcad` restart.

**Offline.** If the pipe is not connected, the panel shows one line, "orcad is not running", with **Start orcad** and the last error (my call).

## Talking to orcad

- **Pipe name:** `\\.\pipe\orcad-<name>`. `<name>` is `WindowsIdentity.GetCurrent().Name` (`DOMAIN\user`) with every character outside `[A-Za-z0-9._-]` replaced by `_`. Go's `os/user` builds the name the same way. Local accounts also carry the machine prefix, as checked on 2026-11-26.
- **Framing:** one JSON object per line, UTF-8, `\n`. Requests get increasing integer ids. Replies are matched by id, because they can come out of order. Events go to the UI thread.
- **On connect:** call `tasks.list` and `settings.get`. Permission prompts replayed on connect are deduplicated by `ID`. A task's prompts are dropped on `session.updated` with `Finished` or `Failed`.
- **Refresh:** `tasks.changed` triggers `tasks.list`. `session.updated` patches one task's session in place.
- **Starting orcad:** if the pipe is missing at launch, the UI starts `orcad.exe serve` from its own folder, hidden with no console window, then retries for 5 s (my call). `orcad` keeps running when the UI quits, so runs continue (my call).
- **Reconnect:** when the pipe drops, the UI goes Offline and retries at 1 s, 2 s, 5 s, then every 5 s.

## Backend change: `task.stop`

This is a new op. Args `{id}`. The behaviour (my call):

- Queued: remove it from the project queue and delete the runner's session entry, so the task is back to not started. Clear the task's `SessionID` in `Tasks.md` (`daemon.start` records the new id at queue time, and that session never ran, so Resume would fail). No `session.updated` is sent: the `Tasks.md` edit raises `tasks.changed`, and the next `tasks.list` returns `session: null` (my call). This needs a store call that clears the session id.
- Running or NeedsYou: kill the `claude` process and its whole process tree. On Windows that covers `orcad mcp-permission` and any tool child. Use a job object or `taskkill /T /F`. The session ends `Failed` with `IsError: true` and `Result: "Stopped"`. Pending prompts are withdrawn by the existing end-of-session path, and `session.updated` is sent.
- A task with no live session replies with error `not running`.
- Add it to `docs/protocol.md`, with a test in `internal/session` and `internal/daemon`.

The runner keeps no process handle today (`session.Runner` starts `exec.Cmd` in `run` and keeps only `Session`), so it needs to keep one per task.

## Project layout

- `ui/windows/Orca.App/`: WPF app (`net8.0-windows`), with no NuGet dependencies beyond the BCL (my call).
- `ui/windows/Orca.App.Tests/`: xUnit tests for the pipe client (framing, id matching, events, reconnect), the pipe name, row ordering, the icon state rule, and the prompt summary.
- `ui/windows/tools/`: the script that generates the orca XAML geometry from the mockup paths.
- Build: `dotnet publish -c Release -r win-x64 --self-contained false`. `orcad.exe` is copied next to `Orca.exe`. README gains a "Windows UI" section.

## Left to the builder

- MVVM structure and file split inside `Orca.App`.
- Exact timings and easing beyond those given.
- How `task.stop` kills the process tree.
- Glyphs for the action icons (Segoe Fluent Icons is fine) and their exact size (24 DIP round buttons in the mockup).
