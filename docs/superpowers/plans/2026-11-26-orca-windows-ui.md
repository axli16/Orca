# Orca Windows UI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the WPF client for `orcad`: a floating breaching-orca icon that opens one timeline panel to curate, start, watch, stop and answer Claude Code runs. Add the `task.stop` op it needs to `orcad`.

**Architecture:** The WPF app (`ui/windows/Orca.App`) holds no logic of its own beyond view state. A pipe client speaks the line-delimited JSON of `docs/protocol.md`. `AppState` folds replies and events into what the views show. Pure static helpers decide row state, order, actions, icon state and window placement, and those helpers carry the unit tests. Views are XAML with the Portfolio tokens. The orca art is vector geometry generated once from the approved mockup. One Go change adds `task.stop` to the runner and daemon.

**Tech Stack:** .NET 8 (`net8.0-windows`, WPF), System.Text.Json, xUnit. Node 24 for the one-off geometry script. Go 1.27 for the `orcad` change.

**Spec:** `docs/superpowers/specs/2026-11-26-orca-windows-ui-design.md` (parent: `docs/superpowers/specs/2026-11-25-orca-design.md`, contract: `docs/protocol.md`). Mockups: `docs/superpowers/specs/2026-11-26-orca-windows-ui/`.

## Global Constraints

- No NuGet packages in `Orca.App` beyond the BCL. Tests may use xUnit and its runner packages only.
- No WebView2, Electron or embedded browser.
- Per-monitor DPI aware v2 (`app.manifest`).
- No animation or timer runs while the icon is Idle or Offline. Storyboards start on entering Running or NeedsYou and stop on leaving.
- Done tasks (`Done == true`) are never shown and never counted.
- Pipe name: `orcad-` + `WindowsIdentity.GetCurrent().Name` with every char outside `[A-Za-z0-9._-]` replaced by `_`.
- `settings.set` is a full replace. Always `settings.get` immediately before, and change only edited fields.
- Tokens: gold `#d4af5f`; panel fill `#F014141C` (rgba 20,20,28,0.94); panel edge `#14FFFFFF`; text `#e4e4ea` / `#b8b8c0` / `#6c6c78`; mono `#7c7c88`; failed line `#CCE0414B`; gold button text `#14110a`. UI font "Segoe UI Variable, Segoe UI"; mono "Cascadia Code, Consolas".
- `orcad` stays buildable for `GOOS=darwin`: platform code goes in `_windows.go` / `_other.go` files.
- Copy fixed by the spec: "Building prompt… the first one can take 2 min", "No folder for {Project} yet.", "Choose folder…", "Resume sync", "orcad is not running", "Start orcad", "Delete?", "Ran before · result unknown", "Denied in Orca", "Stopped", "Vault paths and Ollama apply after orcad restarts.".

## Review Focus

1. **orcad restarts or the pipe drops mid-request.** Pending requests must fail with "disconnected", not hang. The icon goes Offline, the client reconnects, the state reloads, and prompts replayed on connect are not duplicated. Tests: Task 2 (`PendingRequestFailsOnDrop`, `ReconnectsAfterDrop`), Task 4 (`ReplayedPromptIsDeduped`).
2. **A huge or odd tool input in a permission prompt** (Write with a whole file, no `command` field, non-object input). The summary must stay short and must never throw. Test: Task 3 (`PromptSummary` theory cases).
3. **A double click on ▶ or Allow, or any op that returns an error** (`task <id> already Running`, `task not found`). The error is shown in the panel and nothing crashes. Test: Task 4 (`FailedActionSetsLastError`).
4. **The icon's saved position is off screen** after a monitor is unplugged or the DPI changes. The icon must come back fully inside a work area. Test: Task 5 (`ClampToWorkArea` cases).
5. **Ollama is slow (up to 180 s) and the user leaves the Start view.** A late `task.prompt` reply must not reopen Start or start the task. Test: Task 4 (`LatePromptAfterCancelIsIgnored`).

---

## File structure

```
orcad/internal/session/runner.go        + Stop, process handles, stopped flag
orcad/internal/session/kill_windows.go  killTree via taskkill /T /F
orcad/internal/session/kill_other.go    killTree via Process.Kill
orcad/internal/daemon/daemon.go         + "task.stop" case
docs/protocol.md                         + task.stop
ui/windows/Orca.sln
ui/windows/publish.ps1                   builds orcad.exe + publishes app into ui/windows/dist/
ui/windows/tools/gen-orca-geometry.mjs   one-off: mockup paths -> Assets/OrcaGeometry.xaml
ui/windows/Orca.App/
  Orca.App.csproj, app.manifest, App.xaml(.cs)
  Ipc/PipeName.cs, Ipc/OrcadClient.cs, Ipc/IOrcad.cs, Ipc/OrcadException.cs
  Core/Models.cs        DTOs (TaskItem, SessionInfo, PermissionRequest, OrcaSettings, PromptReply)
  Core/Rows.cs          RowState, RowAction, Classify, Order, ActionsFor, PromptSummary, MonoLine
  Core/IconLogic.cs     IconState, IconStateFor
  Core/AppState.cs      folds replies/events; exposes Changed event
  Core/TaskActions.cs   start flow, folder retry, simple ops, LastError
  Core/SettingsMerge.cs ApplyEdits
  Core/Placement.cs     IsClick, ClampToWorkArea, PlacePanel
  Core/UiSettings.cs    %AppData%\Orca\ui.json load/save
  Assets/OrcaGeometry.xaml (generated), Assets/Theme.xaml
  Interop/NativeMethods.cs
  Views/OrcaIcon.xaml(.cs), IconWindow.xaml(.cs), PanelWindow.xaml(.cs),
  Views/TaskListView.xaml(.cs), StartView.xaml(.cs), SettingsView.xaml(.cs)
ui/windows/Orca.App.Tests/  (xUnit, net8.0-windows, references Orca.App)
```

---

### Task 1: `task.stop` in orcad

**Files:**
- Modify: `orcad/internal/session/runner.go`
- Create: `orcad/internal/session/kill_windows.go`, `orcad/internal/session/kill_other.go`
- Modify: `orcad/internal/daemon/daemon.go` (the `handle` switch)
- Modify: `docs/protocol.md` (ops list and error table)
- Test: `orcad/internal/session/runner_test.go`, `orcad/internal/daemon/daemon_test.go`

**Interfaces:**
- Produces: `var ErrNotRunning = errors.New("not running")`; `func (r *Runner) Stop(taskID string) (wasQueued bool, err error)`. Op `task.stop` with args `{id}`, result null, errors `not running` and `task not found`.

- [ ] **Step 1: Write failing runner tests** in `runner_test.go`, using the existing `helperCmd("block", ...)` and `waitState`:
  - `TestStopRunning`: t1 and t2 in project A, t1 Running with a gate that is never written, t2 Queued. `r.Stop("t1")` returns `(false, nil)`. `waitState(t, r, "t1", Failed)` has `Result == "Stopped"` and `IsError == true`. Then t2 reaches Running. Release t2's gate and t2 Finishes.
  - `TestStopQueued`: t1 Running (gate held), t2 Queued. `r.Stop("t2")` returns `(true, nil)`. `r.Get("t2")` returns `ok == false`. Release t1's gate; t1 Finishes. After 200 ms, t2 is still absent (it never ran).
  - `TestStopNotRunning`: `r.Stop("nope")` returns `ErrNotRunning`. After a session Finishes, `Stop` on it also returns `ErrNotRunning`.
- [ ] **Step 2:** Run `cd orcad; go test ./internal/session -run TestStop -v`. Expected: FAIL (`r.Stop undefined`).
- [ ] **Step 3: Implement.**
  - `Runner` gains `procs map[string]*exec.Cmd` and `stopped map[string]bool`, guarded by `mu`.
  - `exec` registers `cmd` under the lock right after `cmd.Start()`. If `stopped[taskID]` is already set, it calls `killTree` at once. It removes the entry after `Wait`.
  - `Stop`:
    - Queued: remove the job from `waiting[project]`, delete `byTask[taskID]`, return `true`.
    - Running or NeedsYou: set `stopped`, then call `killTree(procs[taskID].Process)` if a process is registered.
    - Anything else: `ErrNotRunning`.
  - `run`'s final update: if `stopped[taskID]`, set `State=Failed, IsError=true, Result="Stopped"`, then clear the flag.
  - `killTree(p *os.Process) error`:
    - Windows: `exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run()`, falling back to `p.Kill()` on error.
    - Other platforms: `p.Kill()`, with comment `// shortcut: kills only the claude process; children exit on stdin EOF. Use a process group if a child outlives it.`
- [ ] **Step 4:** Run `go test ./internal/session -race`. Expected: PASS.
- [ ] **Step 5: Write failing daemon tests** in `daemon_test.go` (pattern of `TestStartToDone`, helper mode `block`):
  - `TestStopQueuedClearsSession`: two tasks in Orca. Start both; the second is Queued. `task.stop` the second. `Tasks.md`'s line for it contains `orca:id=<id> -->` with no `session=`. `tasks.list` shows `session == null` for it.
  - `TestStopRunning`: start one task, `c.wait("session.updated", state(session.Failed))`, and the listed session `Result == "Stopped"`.
  - `TestStopUnknown`: `task.stop` on an id with no session replies `ok:false` with error `not running`.
- [ ] **Step 6: Implement** `case "task.stop":` in `handle`:
  - `wasQueued, err := d.runner.Stop(a.ID)`.
  - If `wasQueued`, call `d.store.SetSession(a.ID, "")`. Its error goes to stderr like `start` does; the reply is still ok.
  - Return `err`.
- [ ] **Step 7:** Run `go test ./... -race`, `go vet ./...` and `$env:GOOS="darwin"; go vet ./...; Remove-Item env:GOOS`. Expected: all pass.
- [ ] **Step 8: Update `docs/protocol.md`.**
  - Add `### task.stop` after `task.open`: Args `{id}`. Queued: the task goes back to not started and its `Tasks.md` session id is cleared; there is no `session.updated`, and the file edit raises `tasks.changed`. Running or waiting: the process tree is killed and `session.updated` arrives with `Failed`, `IsError` true and `Result` `"Stopped"`.
  - Add the example pair `{"id":14,"op":"task.stop","args":{"id":"a1b2c3d4"}}` / `{"id":14,"ok":true}`.
  - Add the error table row `task.stop | not running | the task has no queued or live session`.
- [ ] **Step 9: Commit** `feat(orcad): add task.stop for queued and running sessions`.

---

### Task 2: Solution, pipe name and pipe client

**Files:**
- Create: `ui/windows/Orca.sln`, `ui/windows/Orca.App/Orca.App.csproj`, `ui/windows/Orca.App/app.manifest`, `ui/windows/Orca.App/App.xaml(.cs)` (empty app, no StartupUri yet), `ui/windows/Orca.App.Tests/Orca.App.Tests.csproj`
- Create: `ui/windows/Orca.App/Ipc/PipeName.cs`, `IOrcad.cs`, `OrcadException.cs`, `OrcadClient.cs`
- Modify: `.gitignore` (add `ui/windows/**/bin/`, `ui/windows/**/obj/`, `ui/windows/dist/`)
- Test: `ui/windows/Orca.App.Tests/PipeNameTests.cs`, `OrcadClientTests.cs`

**Interfaces:**
- Produces:
  - `static class PipeName { string ForUser(string identityName); string Current(); }`. It returns the pipe name without the `\\.\pipe\` prefix, for example `orcad-PC_andre`.
  - `interface IOrcad { Task<JsonElement?> RequestAsync(string op, object? args = null, CancellationToken ct = default); }`
  - `class OrcadException(string message) : Exception`.
  - `sealed class OrcadClient : IOrcad, IAsyncDisposable`:
    - ctor `OrcadClient(Func<CancellationToken, Task<Stream>> connect)` and `static OrcadClient ForCurrentUser()`
    - `event Action<string, JsonElement>? EventReceived` (event name, `data`)
    - `event Action<bool>? ConnectionChanged`
    - `bool IsConnected`
    - `Task RunAsync(CancellationToken ct)`, the connect, read and reconnect loop.
- Requests are serialized with `JsonSerializer` using default (PascalCase-preserving) options. Callers pass anonymous objects with lowercase member names matching protocol args (`new { id, prompt, mode }`).

- [ ] **Step 1: Create the projects.**
  - `dotnet new wpf -n Orca.App -o ui/windows/Orca.App -f net8.0`
  - `dotnet new xunit -n Orca.App.Tests -o ui/windows/Orca.App.Tests -f net8.0`
  - Set the test project's `TargetFramework` to `net8.0-windows` and `<UseWPF>true</UseWPF>`, and add a reference to Orca.App.
  - Create `Orca.sln` with both projects.
  - In the app csproj, set `Nullable` enable and `ApplicationManifest` app.manifest. The manifest has `<dpiAwareness>PerMonitorV2</dpiAwareness>`.
- [ ] **Step 2: Write failing tests.**
  - `PipeName.ForUser("PC\\andre") == "orcad-PC_andre"`
  - `ForUser("CORP\\a.b-c d") == "orcad-CORP_a.b-c_d"`
  - `OrcadClientTests`, each using a real `NamedPipeServerStream` with a random name:
    - `RequestGetsReply`: the server reads a line with `op == "tasks.list"` and `id` 1, then writes `{"id":1,"ok":true,"result":[]}`. The result is an empty array.
    - `RepliesMatchedById`: two concurrent requests; the server answers id 2 first, then id 1. Each task gets its own result.
    - `ErrorReplyThrows`: the server answers `{"id":1,"ok":false,"error":"needs folder"}`. `OrcadException.Message == "needs folder"`.
    - `EventsAreRaised`: the server writes `{"event":"tasks.changed","data":null}`. `EventReceived` fires with `"tasks.changed"`.
    - `PendingRequestFailsOnDrop`: the server reads the request and closes. The request throws `OrcadException("disconnected")` within 2 s.
    - `ReconnectsAfterDrop`: the server closes, then accepts again. `ConnectionChanged` fires `true, false, true`.
    - `RequestWhileOfflineThrows`: throws `OrcadException("orcad is not running")` immediately.
- [ ] **Step 3:** Run `dotnet test ui/windows/Orca.sln`. Expected: FAIL (types missing).
- [ ] **Step 4: Implement.**
  - Ids are an `int` counter. Pending requests live in a `ConcurrentDictionary<int, TaskCompletionSource<JsonElement?>>`.
  - Writes go through a `SemaphoreSlim(1)`, one UTF-8 line plus `\n` each.
  - The read loop uses `StreamReader.ReadLineAsync`. A reply with `ok:true` and no `result` completes with `null`.
  - On drop, fail all pending requests with "disconnected" and raise `ConnectionChanged(false)`.
  - Reconnect delays are 1 s, 2 s, 5 s, then 5 s forever.
  - Events and continuations are raised on the reader thread; marshalling to the UI thread is the views' job (Task 4's `AppState` takes a `SynchronizationContext`).
- [ ] **Step 5:** Run `dotnet test ui/windows/Orca.sln`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(ui): WPF solution, pipe name and orcad pipe client`.

---

### Task 3: Models and row logic

**Files:**
- Create: `ui/windows/Orca.App/Core/Models.cs`, `Core/Rows.cs`, `Core/IconLogic.cs`
- Test: `ui/windows/Orca.App.Tests/RowsTests.cs`, `IconLogicTests.cs`, `ModelsTests.cs`

**Interfaces:**
- Produces:
  - `record SessionInfo(string TaskID, string Project, string Dir, string SessionID, string Mode, string State, string LastLine, string Result, bool IsError)`
  - `record TaskItem(string ID, string Project, string Text, string Section, bool Done, string Result, string SessionID, [property: JsonPropertyName("session")] SessionInfo? Session)`
  - `record PermissionRequest(string ID, string TaskID, string ToolName, JsonElement Input)`
  - `record PromptReply([property: JsonPropertyName("prompt")] string Prompt, [property: JsonPropertyName("mode")] string Mode, [property: JsonPropertyName("skip_picker")] bool SkipPicker)`
  - `class OrcaSettings` with snake_case `[JsonPropertyName]` for every field in the protocol's Settings table (`VaultPath`, `SessionsDir`, `ProjectsDir`, `ReposRoot`, `ProjectFolders` as `Dictionary<string,string>`, `OllamaUrl`, `OllamaModel`, `DefaultMode`, `SkipModePicker`, `AutoAllowedTools` as `List<string>`, `GitSync`, `ClaudePath`). It also has `OrcaSettings Clone()`, a deep copy.
  - `enum RowState { NotStarted, Queued, Running, NeedsYou, Finished, Failed, RanBefore }`
  - `enum RowAction { Start, Done, Backlog, Keep, Activate, Delete, Watch, Stop, Resume }`
  - `static class Rows`:
    - `RowState Classify(TaskItem t, bool hasPrompt, bool needsFolder)`
    - `IReadOnlyList<TaskItem> ForTab(IEnumerable<TaskItem> all, string section, Func<TaskItem, RowState> state)`
    - `IReadOnlyList<RowAction> ActionsFor(RowState s, string section)`
    - `string? MonoLine(TaskItem t, RowState s)`
    - `string PromptSummary(PermissionRequest p)`
  - `enum IconState { Offline, Idle, Running, NeedsYou }`
  - `static class IconLogic { (IconState State, int Badge) For(bool connected, IEnumerable<RowState> rows, int pendingPrompts, int folderRequests); }`

- [ ] **Step 1: Write failing tests.**
  - `ModelsTests`: deserialize the `tasks.list` and `settings.get` example replies from `docs/protocol.md`. The fields round-trip, `Session.State == "Running"`, and `ProjectFolders` is empty.
  - `Classify` theory:
    - hasPrompt → NeedsYou; needsFolder → NeedsYou
    - session `NeedsYou` → NeedsYou; `Running` → Running; `Queued` → Queued; `Finished` → Finished; `Failed` → Failed
    - session null and `SessionID != ""` → RanBefore; session null and no SessionID → NotStarted
  - `ForTab`:
    - Done tasks are excluded.
    - Only tasks of `section` are included.
    - Order is rank NeedsYou=0, Running/Queued=1, NotStarted=2, Finished/Failed/RanBefore=3, stable by input order within a rank.
  - `ActionsFor` table, exact lists from the spec:
    - (NotStarted, "Active") = [Start, Done, Backlog, Delete]
    - (NotStarted, "Inbox") = [Start, Keep, Backlog, Delete]
    - (NotStarted, "Backlog") = [Start, Activate, Delete]
    - Running, Queued and NeedsYou = [Watch, Stop]
    - Finished, Failed and RanBefore = [Resume, Start, Done, Delete]
  - `MonoLine`:
    - Running and NeedsYou → `Session.LastLine`
    - Finished/Failed → `Session.Result`, falling back to `TaskItem.Result`
    - RanBefore → `TaskItem.Result` if it is not empty, else "Ran before · result unknown"
    - NotStarted → null
  - `PromptSummary` theory:
    - Bash `{"command":"npm test"}` → `Bash: npm test`
    - Write `{"file_path":"C:\\x.txt","content":"<10 KB>"}` → `Write: C:\x.txt`
    - WebFetch `{"url":"https://a"}` → `WebFetch: https://a`
    - Grep `{"pattern":"x","path":"src"}` → starts with `Grep: {"pattern":"x"` and is at most 160 chars
    - input `[]` or a string → `Tool: ` plus its raw JSON, cut to 160 chars with `…`
  - `IconLogic.For`:
    - not connected → (Offline, 0)
    - any NeedsYou row or a pending prompt or folder request → (NeedsYou, prompts + folders)
    - any Running/Queued → (Running, 0)
    - otherwise (Idle, 0)
- [ ] **Step 2:** Run `dotnet test`. Expected: FAIL.
- [ ] **Step 3: Implement** the signatures above. All of it is pure static code with no WPF types.
- [ ] **Step 4:** Run `dotnet test`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ui): task models, row state, ordering, actions and icon state`.

---

### Task 4: AppState and task actions

**Files:**
- Create: `ui/windows/Orca.App/Core/AppState.cs`, `Core/TaskActions.cs`, `Core/SettingsMerge.cs`
- Test: `ui/windows/Orca.App.Tests/AppStateTests.cs`, `TaskActionsTests.cs`, `SettingsMergeTests.cs`, plus `FakeOrcad : IOrcad`. The fake records calls and returns canned replies or throws `OrcadException`.

**Interfaces:**
- Consumes: `IOrcad`, `OrcadClient` events, the Task 3 models and `Rows`.
- Produces:
  - `sealed class AppState` with ctor `AppState(IOrcad orcad, SynchronizationContext? ui)`. Its members:
    - `bool Connected`, `IReadOnlyList<TaskItem> Tasks`, `OrcaSettings? Settings`
    - `IReadOnlyDictionary<string, List<PermissionRequest>> PromptsByTask`, oldest first
    - `IReadOnlySet<string> FolderRequests`, holding task ids
    - `(bool Ok, string Message) Sync`, `string? LastError`, `event Action? Changed`
    - `Task OnConnectedAsync()`, which calls `tasks.list` then `settings.get`
    - `void OnDisconnected()`
    - `Task OnEventAsync(string name, JsonElement data)`
    - `RowState StateOf(TaskItem t)`
  - `sealed class TaskActions` with ctor `TaskActions(IOrcad orcad, AppState state)`. Its members:
    - `Task<PromptReply?> BeginStartAsync(string id, CancellationToken ct)`. It returns null when the reply came after `ct` was cancelled. On an `OrcadException` it returns `new PromptReply(task.Text, settings.DefaultMode, false)`.
    - `Task StartAsync(string id, string prompt, string mode)`. On error `needs folder` it adds `id` to `FolderRequests` and remembers `(prompt, mode)`.
    - `Task ChooseFolderAsync(string id, string folder)`. It sends `project.setFolder` with the task's project, then `task.start` with the remembered prompt and mode, then clears the request.
    - `Task MoveAsync(string id, string section)`, `DeleteAsync(string id)`, `DoneAsync(string id)`, `OpenAsync(string id)`, `StopAsync(string id)`
    - `Task AnswerAsync(PermissionRequest p, bool allow)`. A deny sends message "Denied in Orca".
    - `Task ResumeSyncAsync()`, `Task SaveSettingsAsync(OrcaSettings original, OrcaSettings edited)`
    - Every method catches `OrcadException` and sets `state.LastError` to its message. Nothing throws to the view.
  - `static class SettingsMerge { OrcaSettings ApplyEdits(OrcaSettings fresh, OrcaSettings original, OrcaSettings edited); }`

- [ ] **Step 1: Write failing tests.**
  - `ReplayedPromptIsDeduped`: the same `permission.requested` ID delivered twice gives one entry.
  - `PromptsDroppedOnSessionEnd`: on `session.updated` with State `Finished` or `Failed`, that task's prompts and its folder request are removed.
  - `TasksChangedRefreshes`: `tasks.changed` causes exactly one `tasks.list` call, and `Tasks` is replaced.
  - `SessionUpdatedPatches`: the task's `Session` is replaced in place with no `tasks.list` call.
  - `SyncStatusTracked`: `ok:false` sets `Sync`; `ok:true` clears it.
  - `NeedsFolderEventAddsRequest`: `project.needsFolder` adds the `task_id`.
  - `DisconnectClearsPrompts`: `OnDisconnected` sets `Connected=false` and clears prompts, because they are replayed on reconnect.
  - `FailedActionSetsLastError`: the fake throws `OrcadException("task a already Running")` on `task.start`. `StartAsync` completes, `LastError == "task a already Running"`, and `Changed` fired.
  - `LatePromptAfterCancelIsIgnored`: the fake delays its `task.prompt` reply. Cancel the token before it replies; `BeginStartAsync` returns null and sends no `task.start`.
  - `NeedsFolderThenChooseFolderRestarts`: the first `task.start` throws `needs folder`. `ChooseFolderAsync("a", "C:\\r")` sends `project.setFolder {project:"Tyr", folder:"C:\\r"}`, then `task.start` with the same prompt and mode.
  - `DenySendsMessage`: `AnswerAsync(p, false)` sends `permission.answer {id, allow:false, message:"Denied in Orca"}`.
  - `ApplyEdits`:
    - Edited `DefaultMode` ask→auto over a `fresh` whose `ProjectFolders` gained `Tyr` keeps `Tyr` and sets auto.
    - An edited folder `Orca` changes only that key.
    - A folder removed in `edited` is removed from the result.
    - An unedited field takes `fresh`'s value.
- [ ] **Step 2:** Run `dotnet test`. Expected: FAIL.
- [ ] **Step 3: Implement.**
  - `AppState` posts `Changed` through `ui` when it is not null.
  - `SaveSettingsAsync` sends `settings.get`, then `ApplyEdits`, then `settings.set {settings}`.
- [ ] **Step 4:** Run `dotnet test`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(ui): app state, task actions and settings merge`.

---

### Task 5: Orca art, icon window and placement

**Files:**
- Create: `ui/windows/tools/gen-orca-geometry.mjs`, `ui/windows/Orca.App/Assets/OrcaGeometry.xaml` (generated, committed), `Assets/Theme.xaml`
- Create: `ui/windows/Orca.App/Views/OrcaIcon.xaml(.cs)`, `Views/IconWindow.xaml(.cs)`, `Interop/NativeMethods.cs`, `Core/Placement.cs`, `Core/UiSettings.cs`
- Modify: `ui/windows/Orca.App/App.xaml(.cs)`
- Test: `ui/windows/Orca.App.Tests/PlacementTests.cs`, `OrcaIconRenderTests.cs`

**Interfaces:**
- Consumes: `IconLogic.For`, `AppState.Changed`, `OrcadClient`.
- Produces:
  - `static class Placement`:
    - `bool IsClick(Point down, Point up)`: true when the move is under 4 DIP each way.
    - `Point ClampToWorkArea(Point topLeft, Size size, IReadOnlyList<Rect> workAreas)`
    - `Rect PlacePanel(Rect icon, Size panel, Rect workArea)`
  - `record UiSettings(double X, double Y)` with `static UiSettings? Load(string path)` and `void Save(string path)`.
  - `OrcaIcon : UserControl` with dependency properties `IconState State` and `int Badge`.
  - `IconWindow : Window` with ctor `IconWindow(AppState state, TaskActions actions)` and `event Action? TogglePanel`.
  - Resource keys in `OrcaGeometry.xaml`: `OrcaBody`, `OrcaPec`, `OrcaWhite`, `OrcaSaddle` (Geometry) and `OrcaBounds` (Rect).

- [ ] **Step 1: Write the generator.**
  - It copies `SRC` and the bend constants verbatim from `docs/superpowers/specs/2026-11-26-orca-windows-ui/icon-mockup.html`: R 54, MIDX 95, MIDY 62, PHI0 0.18, Béziers at 16 steps, lines at 6.
  - It writes `OrcaGeometry.xaml`, a ResourceDictionary of `PathGeometry` with `Figures="M … L … Z"` and 2-decimal coordinates, plus the square `OrcaBounds` as `x,y,w,h`: the body and fin bounds padded by 6 each side.
  - Run `node ui/windows/tools/gen-orca-geometry.mjs`. Expected: the file is written, and `OrcaBounds` is about 140 wide and centred near (0, -20).
- [ ] **Step 2: Write failing tests.**
  - `IsClick((0,0),(3,3))` is true and `IsClick((0,0),(4,0))` is false.
  - `ClampToWorkArea`, with the icon 70×70:
    - (5000, 5000) with one work area 0,0,1920,1040 → (1850, 970)
    - (-200, 100) → (0, 100)
    - A point inside the second monitor's area stays as it is.
    - A point between monitors snaps into the nearest area by centre distance.
  - `PlacePanel` returns the visible panel rect (not the window with its shadow margin). With the icon 70×70, panel 330×400 and work area 0,0,1920,1040:
    - The normal placement is `Left = icon.Left + 10`, `Top = icon.Top + 44`, from the mockup offsets (slot left -10, top -4; panel 40 below the slot top). So the orca overlaps the panel's top-left corner.
    - icon at (100,100) → (110,144,330,400)
    - icon at (1800,100) → flips horizontally: `Right = icon.Right - 10`, giving (1530,144)
    - icon at (100,900) → flips vertically: `Bottom = icon.Bottom - 44`, giving (110,526)
    - The result is always clamped inside the work area.
  - `OrcaIconRenderTests` (STA thread): render `OrcaIcon` with State Idle at 140×140 through `RenderTargetBitmap`. At least 15% of pixels are non-transparent, and a gold-ish pixel (R>150, G>120, B<120) exists. Save the PNG to the test output folder as `orca-icon.png`.
- [ ] **Step 3:** Run `dotnet test`. Expected: FAIL.
- [ ] **Step 4: Implement `Placement` and `UiSettings`.** The path is `%AppData%\Orca\ui.json`. `Load` returns null when the file is missing or invalid.
- [ ] **Step 5: Implement `Theme.xaml`** with the Global Constraints tokens as `SolidColorBrush` and `FontFamily` resources, and button styles `GoldButton`, `PlainButton` and `RoundAction` (24 DIP circle, gradient `#22222c`→`#15151c`, 1 px `#14FFFFFF` edge).
- [ ] **Step 6: Implement `OrcaIcon`.**
  - A `Viewbox` around a `Canvas` sized to `OrcaBounds`. Layers are in spec order:
    1. Two rim copies of `OrcaBody`, `#d4af5f`, `TranslateTransform` (3,-2.5) at opacity 0.95 and (-3,1.5) at 0.6, inside a `Grid` with `BlurEffect Radius=5`.
    2. A body group with `DropShadowEffect` (Direction 270, ShadowDepth 9, BlurRadius 14, Opacity 0.7).
    3. Body and fin filled with a `RadialGradientBrush MappingMode=Absolute Center=0,0 GradientOrigin=0,0 RadiusX=RadiusY=84`, stops 0.30 `#07070a`, 0.60 `#15151c`, 0.85 `#2c2c36`, 0.95 `#4c4c58`, 1.0 `#3a3a44`.
    4. Saddle `#8a8a96` at 0.3.
    5. White patches with `LinearGradientBrush` 0,0→1,1: `#e4e4ea`, `#b8b8c2` at 0.6, `#7a7a86`.
    6. Outline stroke `#8Cd4af5f`, 0.9.
  - The visual root has `CacheMode=BitmapCache`.
  - Badge: a gold ellipse with min width 18 at the top right, showing `Badge` when it is above 0.
  - States:
    - Offline: opacity 0.4.
    - Running: start storyboard Bob (TranslateY 0→-4 and Rotate -4→4, 2.6 s, SineEase InOut, AutoReverse, Forever) and Wake (a 2 px gold `LinearGradientBrush` line under the orca whose offset sweeps, 1.4 s, Forever).
    - NeedsYou: start Glow (a gold `DropShadowEffect` blur 2→12 and opacity 0.2→0.65, 1.8 s AutoReverse, Forever) and show the badge.
    - On every state change, stop the storyboards of the old state.
- [ ] **Step 7: Implement `IconWindow`.**
  - 70×70, `WindowStyle=None`, `AllowsTransparency=True`, `Background=Transparent`, `Topmost=True`, `ShowInTaskbar=False`, `ShowActivated=False`.
  - On `SourceInitialized`, add `WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE` through `NativeMethods.GetWindowLongPtr/SetWindowLongPtr`.
  - Left button down records the point and calls `DragMove()`. On up, if `IsClick`, raise `TogglePanel`; otherwise save `UiSettings`.
  - Right click opens a `ContextMenu` styled with the panel tokens, with "Settings" (raises `TogglePanel`, then the panel shows Settings) and "Quit Orca" (`Application.Current.Shutdown()`).
  - On load, and on `SystemEvents.DisplaySettingsChanged`, apply `ClampToWorkArea` over every screen's work area. Get them with `NativeMethods.EnumDisplayMonitors`/`GetMonitorInfo`, converted to DIP. The default position is the top right of the primary work area, inset 24.
  - On `AppState.Changed`, set `State` and `Badge` from `IconLogic.For`.
- [ ] **Step 8: Implement App startup.**
  - Take a single-instance `Mutex` named `Local\Orca.App`; a second instance exits.
  - Create `OrcadClient.ForCurrentUser()`, `AppState` with the dispatcher `SynchronizationContext`, `TaskActions` and the `IconWindow`. Wire `ConnectionChanged` and `EventReceived` into `AppState`.
  - If the first connect fails, start `Path.Combine(AppContext.BaseDirectory, "orcad.exe") serve` with `CreateNoWindow`, `UseShellExecute=false`, and keep retrying for 5 s.
  - Start `RunAsync`.
- [ ] **Step 9:** Run `dotnet test`. Expected: PASS. Open `orca-icon.png` and compare it with card A3 in `icon-mockup.html`: arch shape, gold rim behind, no white streak.
- [ ] **Step 10: Manual check.**
  - Run `go build -o ui/windows/Orca.App/bin/Debug/net8.0-windows/orcad.exe ./cmd/orcad` from `orcad/`, then `dotnet run --project ui/windows/Orca.App`.
  - The orca appears top right and can be dragged; it is back in place after a restart.
  - Stop orcad: the orca dims. orcad restarts on the next launch.
- [ ] **Step 11: Commit** `feat(ui): orca icon art, icon window, placement and startup`.

---

### Task 6: Panel window and task list

**Files:**
- Create: `ui/windows/Orca.App/Views/PanelWindow.xaml(.cs)`, `Views/TaskListView.xaml(.cs)`
- Modify: `ui/windows/Orca.App/App.xaml.cs`, to create the panel and wire `TogglePanel`
- Test: manual (the logic is covered by Tasks 3 and 4)

**Interfaces:**
- Consumes: `AppState`, `TaskActions`, `Rows`, `Placement.PlacePanel`, `Theme.xaml`.
- Produces:
  - `PanelWindow : Window` with ctor `PanelWindow(AppState state, TaskActions actions)`, `void ShowAt(Rect iconRect)`, `void ShowView(PanelView v)` and `enum PanelView { List, Start, Settings }`.
  - `TaskListView : UserControl`, which raises `StartRequested(TaskItem)` and `SettingsRequested`.

- [ ] **Step 1: `PanelWindow`.**
  - Window: 330 wide, `SizeToContent=Height`, `MaxHeight` = 70% of the work area, transparent, topmost, `ShowInTaskbar=False`, tool window style.
  - Content: a `Border` with corner radius 18, background `#F014141C`, a 1 px inner `#14FFFFFF` edge, and `DropShadowEffect` (BlurRadius 60, ShadowDepth 24, Opacity 0.7). The window has 40 DIP transparent margins so the shadow is not clipped.
  - `ShowAt`: the window's `Left/Top` is `PlacePanel(...)` minus the 40 DIP shadow margin. After `Show()`, re-raise the icon above the panel (`icon.Topmost = false; icon.Topmost = true;`) so the orca stays on the panel's corner. Then animate opacity 0→1 and `ScaleTransform` 0.96→1 over 150 ms, with the transform origin at the icon's corner.
  - Close on `Deactivated` and on `Esc` with the reverse 150 ms animation, then `Hide()`. Activate the window and focus the first row on open.
  - The content host swaps `TaskListView`, `StartView` and `SettingsView`. A swap slides 16 DIP in X over 150 ms (my call, within the spec's "slide in").
- [ ] **Step 2: `TaskListView` header.**
  - Tabs Active, Inbox and Backlog with counts. A count is the number of `ForTab` rows. The current tab is gold.
  - A non-current tab with any NeedsYou row shows a 6 DIP gold dot. ⚙ on the right raises `SettingsRequested`.
- [ ] **Step 3: Sync banner** shown when `!Sync.Ok`. It is gold-edged (`#59d4af5f` stroke, `#14d4af5f` fill) and shows the message with a "Resume sync" `GoldButton` that calls `ResumeSyncAsync`.
- [ ] **Step 4: LastError line.** When `LastError` is set, show one muted-red line under the header. It clears on the next successful action, or when the user clicks it.
- [ ] **Step 5: Timeline rows** in a `ScrollViewer` (vertical, auto).
  - A 1 px `#59d4af5f` line on the left.
  - Each row has a 9 DIP dot:
    - NotStarted: grey ring
    - Running or Queued: gold with a soft glow
    - NeedsYou: gold with a 3 DIP halo
    - Finished, Failed or RanBefore: `#3a3a44`
  - Each row shows the project label (10 DIP uppercase, letter spacing via `Typography`), the text (wraps) and `MonoLine` (mono, 11; Failed in `#CCE0414B`).
  - NeedsYou rows with a prompt show `PromptSummary` of the oldest prompt, "+N more" when there are several, then "Deny" (`PlainButton`) and "Allow" (`GoldButton`).
  - Rows in `FolderRequests` show "No folder for {Project} yet." and a "Choose folder…" `GoldButton`. It opens `Microsoft.Win32.OpenFolderDialog`, then calls `ChooseFolderAsync`.
- [ ] **Step 6: Row actions.** Show `RoundAction` buttons from `ActionsFor` while the row is hovered or has keyboard focus.

  | Action | Glyph | Tooltip and `AutomationProperties.Name` | Call |
  |---|---|---|---|
  | Start | ▶ (gold) | Start | raises `StartRequested` |
  | Done | ✓ | Mark done | `DoneAsync` |
  | Backlog | ⇣ | Move to Backlog | `MoveAsync(id, "Backlog")` |
  | Keep | ⇡ | Keep | `MoveAsync(id, "Active")` |
  | Activate | ⇡ | Move to Active | `MoveAsync(id, "Active")` |
  | Delete | ✕ | Delete | see below |
  | Watch | ↗ | Watch in terminal | `OpenAsync` |
  | Resume | ↗ | Resume in terminal | `OpenAsync` |
  | Stop | ■ | Stop | `StopAsync` |

  Delete: the first click turns the button gold and shows "Delete?" for 3 s with a `DispatcherTimer` that runs only during the confirm. A second click calls `DeleteAsync`.
- [ ] **Step 7: Offline view.** When `!Connected`, replace the list with "orcad is not running", the last error, and a "Start orcad" button that uses the same launch code as App startup.
- [ ] **Step 8: Manual check** against a scratch vault. Copy the README's ORCA_CONFIG_DIR test setup, with `git_sync` false and fake `claude_path` unchanged.
  - Rows appear in the right tabs. Done tasks are absent. Hover shows the right actions.
  - Backlog, Keep and Delete (with confirm) edit `Tasks.md`.
  - The banner shows after a `sync.status ok:false`.
  - Click-away closes the panel and Esc closes it.
  - Compare against `window-mockup.html` and `panel-mockup.html`.
- [ ] **Step 9: Commit** `feat(ui): timeline panel, rows, prompts and row actions`.

---

### Task 7: Start and Settings views

**Files:**
- Create: `ui/windows/Orca.App/Views/StartView.xaml(.cs)`, `Views/SettingsView.xaml(.cs)`
- Modify: `ui/windows/Orca.App/Views/PanelWindow.xaml.cs`, to route `StartRequested` and `SettingsRequested`
- Test: manual (the logic is in Task 4)

**Interfaces:**
- Consumes: `TaskActions.BeginStartAsync`, `StartAsync`, `SaveSettingsAsync`, `AppState.Settings`.

- [ ] **Step 1: Start flow.** On `StartRequested(t)`:
  - Create a `CancellationTokenSource` owned by `StartView`, and show `StartView` with the spinner and "Building prompt… the first one can take 2 min".
  - Call `BeginStartAsync`. A null result means cancelled, so do nothing.
  - If `SkipPicker` is set, call `StartAsync(t.ID, reply.Prompt, reply.Mode)` and return to List without showing the editor.
  - Otherwise fill the editor.
  - Back, Cancel and closing the panel cancel the token.
- [ ] **Step 2: `StartView` layout.**
  - "‹ Back", the project label and the task text.
  - Label "PROMPT" over a mono `TextBox` (AcceptsReturn, wraps, min 92 DIP, max 220 then scrolls).
  - Label "PERMISSIONS" over an Ask/Auto segmented control, with the active segment marked by a 2 DIP gold underline.
  - One mono line below it:
    - Ask: "Ask: every tool use waits for your Allow."
    - Auto: "Auto: edits and {AutoAllowedTools joined by ', '} run without asking; anything else still asks."
  - "Cancel" (`PlainButton`) and "Start" (`GoldButton`). Start calls `StartAsync` and returns to List.
- [ ] **Step 3: `SettingsView`.**
  - On open, call `settings.get` and keep `original` as a `Clone()`.
  - Fields:
    - Vault, Repos folder and Claude path, as text plus a "…" browse button that uses `OpenFolderDialog` for folders.
    - Ollama URL and Ollama model, as text.
    - Default mode, as segmented Ask/Auto.
    - "Skip the mode picker" and "Sync vault with git", as toggles: a 28×16 track, gold when on.
    - "Auto allows", as comma-separated text, trimmed and empty entries dropped.
    - "Project folders ›", which opens a sub-list in place of project → folder rows, each with browse and ✕ remove.
  - Footer note in mono: "Vault paths and Ollama apply after orcad restarts."
  - Save calls `SaveSettingsAsync(original, edited)` and returns to List. Back discards.
- [ ] **Step 4: Manual check.**
  - ▶ shows the spinner, then the prompt. Edit it, choose Auto, Start: the row goes Running and the orca bobs. Stop works.
  - With "skip picker" on, ▶ starts at once.
  - A project with no folder shows "Choose folder…", and choosing one starts the task.
  - Change the default mode in Settings, then check `%AppData%\Orca\settings.json` (or the scratch config): only that field changed.
- [ ] **Step 5: Commit** `feat(ui): start and settings views`.

---

### Task 8: Publish script, README and end-to-end run

**Files:**
- Create: `ui/windows/publish.ps1`
- Modify: `README.md` (new "Windows UI" section; drop "The native UI ... is not built yet" and the line pointing to the pipe snippet as the only way in)
- Test: manual end-to-end

- [ ] **Step 1: `publish.ps1`.**
  - `go build -o ui/windows/dist/orcad.exe ./cmd/orcad`, run in `orcad/`.
  - `dotnet publish ui/windows/Orca.App -c Release -r win-x64 --self-contained false -o ui/windows/dist`.
  - Exit non-zero if either fails.
- [ ] **Step 2:** Run `pwsh ui/windows/publish.ps1` (or `powershell -File`). Expected: `ui/windows/dist/Orca.exe` and `orcad.exe` exist.
- [ ] **Step 3: README "Windows UI" section.**
  - Requirements: the .NET 8 Desktop Runtime.
  - Build: `ui/windows/publish.ps1`.
  - Run: `ui/windows/dist/Orca.exe`; it starts orcad if needed.
  - Using it: click the orca, right-click for Settings or Quit, drag to move.
  - Note that quitting the UI leaves orcad and its runs going.
- [ ] **Step 4: End-to-end run** on a scratch vault with real Claude Code (as in the backend's E2E):
  1. Start a task in Ask mode.
  2. Allow a Write prompt from the panel. The badge goes 1→0.
  3. The session finishes, and the row shows the result.
  4. ↗ Resume opens Windows Terminal with `claude --resume`.
  5. Mark the task done. It disappears, and `Tasks.md` has `- [x]` plus the result.
  6. Watch the Task Manager CPU for `Orca.exe` while idle for 60 s. Expected: 0% with no running task.
- [ ] **Step 5: Commit** `feat(ui): publish script and README for the Windows UI`.
