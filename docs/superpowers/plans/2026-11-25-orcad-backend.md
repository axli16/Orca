# orcad Backend Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build `orcad`, the headless Go daemon that turns the Odin vault into a task list and runs tasks as headless Claude Code sessions, controlled over a per-user local socket.

**Architecture:** One Go binary with three subcommands: `serve` (the daemon), `mcp-permission` (the MCP stdio tool Claude Code calls for permission prompts; it relays to the daemon) and `tail` (read-only live view of a session transcript, opened in Windows Terminal). The vault's `Tasks.md` files are the source of truth; orcad edits them in place and syncs them with git. The UI (separate plan) speaks newline-delimited JSON over a named pipe.

**Tech Stack:** Go 1.23+, `github.com/fsnotify/fsnotify`, `github.com/Microsoft/go-winio` (Windows named pipe), stdlib `net/http` for Ollama, `git` and `claude` CLIs via `os/exec`.

**Spec:** `docs/superpowers/specs/2026-11-25-orca-design.md`

The WPF UI is a separate plan, written after this one ships; it depends only on `docs/protocol.md` from Task 9.

## Global Constraints

- Vault is the truth: no database. Only orcad-private state (log offsets, transcripts) lives in the app-data folder.
- Never overwrite a `Tasks.md` line not identified by an `orca:id`; preserve every other line byte-for-byte, including `\r\n` endings.
- IPC over named pipe `\\.\pipe\orcad-<username>` on Windows (current user only), Unix socket `<UserConfigDir>/Orca/orcad.sock` (mode 0600) on macOS. No TCP port.
- Auto mode is `--permission-mode acceptEdits` plus the settings allow-list. Never `bypassPermissions` or `--dangerously-skip-permissions`.
- Every run gets the permission prompt tool, so anything not pre-approved reaches the user.
- One running session per project folder; later starts queue.
- Git: pull with rebase, commit only `Tasks.md` files orcad changed, push to `main`; never force. On failure, stop syncing and report.
- Backend must build for `GOOS=darwin` as well as `windows` (`go vet` clean for both).
- Ollama down or malformed: extraction skipped and retried later, prompt falls back to raw task text. Never crash.
- Idle: no polling loops; only fsnotify events and timers.

## Review Focus

1. Tasks.md hand-edited in Obsidian (CRLF endings, manual checkboxes without ids, reordered sections, free text): parse/edit must keep untouched lines byte-identical. Test in Task 2.
2. Ollama down, slow, or returning malformed JSON: no crash, log offset not advanced so the text is retried. Test in Task 5.
3. Git pull conflict or rejected push: no force, local file intact, sync paused and status reported. Test in Task 6.
4. `claude` missing from PATH, exits non-zero, or ends without a `result` event: task goes to `failed` with a message and the project queue moves on. Test in Task 7.
5. UI disconnects while a permission request is pending: request stays pending and is resent on reconnect; Claude keeps waiting. Test in Task 9.

---

## File structure

```
orcad/
  go.mod                         module github.com/axli16/orca/orcad
  cmd/orcad/main.go              subcommands: serve | mcp-permission | tail
  internal/config/config.go      Settings, Load/Save, paths
  internal/tasks/doc.go          Tasks.md parse + in-place edits (pure)
  internal/tasks/store.go        per-project files, ids, atomic writes
  internal/llm/ollama.go         ExtractTasks, BuildPrompt
  internal/extract/scanner.go    session-log scanning, offsets, dedupe
  internal/vaultgit/sync.go      debounced pull/commit/push
  internal/session/runner.go     spawn claude, stream-json, queue, transcripts
  internal/permission/broker.go  pending requests, answers
  internal/permission/mcp.go     minimal MCP stdio server for the tool
  internal/ipc/listen_windows.go / listen_unix.go
  internal/ipc/server.go         NDJSON protocol, dispatch, events
  internal/daemon/daemon.go      wiring, fsnotify, open terminal
docs/protocol.md                 UI <-> orcad contract
```

---

### Task 1: Module, settings

**Files:**
- Create: `orcad/go.mod`, `orcad/internal/config/config.go`
- Test: `orcad/internal/config/config_test.go`

**Interfaces:**
- Produces:
  - `type Settings struct` with JSON fields: `VaultPath string "vault_path"`, `SessionsDir "sessions_dir"` (default `20_Memory/Sessions`), `ProjectsDir "projects_dir"` (default `10_Projects`), `ReposRoot "repos_root"` (default `C:\Users\andre\GitHub`), `ProjectFolders map[string]string "project_folders"`, `OllamaURL "ollama_url"` (default `http://100.93.71.27:11434`, Ollama on alixerstorage over Tailscale), `OllamaModel "ollama_model"` (default `gemma4:e4b`), `DefaultMode "default_mode"` (`ask`|`auto`, default `ask`), `SkipModePicker bool "skip_mode_picker"`, `AutoAllowedTools []string "auto_allowed_tools"` (default `["Read","Grep","Glob"]`), `GitSync bool "git_sync"` (default `true`), `ClaudePath "claude_path"` (default `claude`). `VaultPath` default `C:\Users\andre\GitHub\Odin`.
  - `func Dir() (string, error)` — `os.UserConfigDir()/Orca`, created if missing.
  - `func Load(dir string) (Settings, error)` — missing `settings.json` returns defaults and writes them; unknown fields ignored; missing fields take defaults.
  - `func Save(dir string, s Settings) error`
  - `func (s Settings) RepoFor(project string) (path string, ok bool)` — `ProjectFolders[project]` if set, else `ReposRoot/project` if that directory exists, else `ok=false`.

- [ ] **Step 1: Install Go and init module**

Run: `winget install GoLang.Go` then, in `orcad/`, `go mod init github.com/axli16/orca/orcad`
Expected: `go version` prints `go1.23` or newer.

- [ ] **Step 2: Write failing tests** `TestLoadMissingWritesDefaults` (temp dir: `Load` returns `DefaultMode=="ask"`, `GitSync==true`, file now exists), `TestLoadPartialKeepsDefaults` (file `{"ollama_model":"x"}` gives `OllamaModel=="x"` and `SessionsDir=="20_Memory/Sessions"`), `TestRepoFor` (mapping wins; existing `ReposRoot/Foo` dir gives ok; missing gives `ok==false`).

- [ ] **Step 3: Run** `go test ./internal/config/` — Expected: FAIL (undefined).

- [ ] **Step 4: Implement** `config.go` as above. Unmarshal onto a defaults-filled struct so missing fields keep defaults.

- [ ] **Step 5: Run** `go test ./internal/config/` — Expected: PASS.

- [ ] **Step 6: Commit** `feat(orcad): module and settings`

---

### Task 2: Tasks.md document model

**Files:**
- Create: `orcad/internal/tasks/doc.go`
- Test: `orcad/internal/tasks/doc_test.go`

**Interfaces:**
- Produces:
  - `type Section string` with `Inbox="Inbox"`, `Active="Active"`, `Backlog="Backlog"`.
  - `type Task struct { ID, Project, Text string; Section Section; Done bool; Result, SessionID string }`
  - `type Doc struct` (unexported fields: lines, line ending).
  - `func Parse(project string, data []byte) *Doc`
  - `func (d *Doc) Tasks() []Task`
  - `func (d *Doc) Add(s Section, text string) string` (returns new id)
  - `func (d *Doc) Move(id string, s Section) error`, `Delete(id string) error`, `SetDone(id string, done bool, result string) error`, `SetSession(id, sessionID string) error`
  - `func (d *Doc) AssignIDs() bool` — gives ids to checkbox lines that lack one; true if any changed.
  - `func (d *Doc) Bytes() []byte`
  - `var ErrNotFound`

**Format** (exact):
```
# Tasks

## Inbox
- [ ] Refactor C++ concurrency logic <!-- orca:id=7f3a91c2 -->

## Active
- [x] Fix TCP driver <!-- orca:id=0b12aa34 session=3e1f...-uuid -->
  - Result: Fixed race in socket close.

## Backlog
```
- Task line regex: `^- \[( |x|X)\] (.*?)(?:\s*<!-- orca:id=([0-9a-f]{8})(?: session=([0-9a-f-]{36}))? -->)?\s*$`.
- A task's section is the nearest `## Inbox|Active|Backlog` heading above it; tasks under any other heading are ignored (not edited).
- `Result` is the following line matching `^  - Result: (.*)$`; it belongs to and moves/deletes with its task.
- Missing sections are created at the end, in order Inbox, Active, Backlog, when `Add`/`Move` need them. A new file is `# Tasks\n` plus the three headings.
- Ids: 8 random hex chars (`crypto/rand`).
- Line ending: detect `\r\n` from the first line break, write back the same.
- `Move` appends the task (with its Result line) as the last task line of the target section.

- [ ] **Step 1: Write failing tests**
  - `TestRoundTripUntouched`: a CRLF document with free text, a manual `- [ ] no id` line, a `## Notes` section with a checkbox, and orca tasks; `Parse(...).Bytes()` equals input exactly.
  - `TestTasksParse`: returns section, done, id, session, result correctly; the checkbox under `## Notes` is not returned.
  - `TestMoveKeepsResult`: moving a done task with Result line to Backlog moves both lines; all other lines unchanged.
  - `TestDeleteRemovesResult`, `TestSetDone` (writes `- [x]` and `  - Result: <r>`; `SetDone(id,false,"")` writes `- [ ]` and removes the Result line).
  - `TestAddCreatesMissingSection`: doc with only `## Active` gets `## Inbox` appended with the task.
  - `TestAssignIDs`: manual `- [ ] no id` under Active gets ` <!-- orca:id=xxxxxxxx -->`; text kept.
  - `TestNotFound`: `Move("deadbeef", Active)` returns `ErrNotFound`.

- [ ] **Step 2: Run** `go test ./internal/tasks/` — Expected: FAIL.
- [ ] **Step 3: Implement** `doc.go`. Keep a `[]string` of lines; edits splice lines; `Bytes` joins with the detected ending.
- [ ] **Step 4: Run** `go test ./internal/tasks/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): Tasks.md document model`

---

### Task 3: Task store

**Files:**
- Create: `orcad/internal/tasks/store.go`
- Test: `orcad/internal/tasks/store_test.go`

**Interfaces:**
- Consumes: `Parse`, `Doc` methods (Task 2); `config.Settings` fields `VaultPath`, `ProjectsDir`.
- Produces:
  - `type Store struct` ; `func NewStore(projectsRoot string, onWrite func(path string)) *Store` — `onWrite` is called after each file write (git sync hook).
  - `func (s *Store) Projects() ([]string, error)` — directory names under `projectsRoot`, plus `_Inbox`.
  - `func (s *Store) List() ([]Task, error)` — all tasks from every `<project>/Tasks.md`; calls `AssignIDs` and writes back if it changed anything.
  - `func (s *Store) Add(project string, sec Section, text string) (Task, error)` — unknown project goes to `_Inbox`; creates folder/file if missing.
  - `func (s *Store) Move(id string, sec Section) error`, `Delete(id string) error`, `SetDone(id string, done bool, result string) error`, `SetSession(id, sessionID string) error`, `Get(id string) (Task, error)`.
  - Writes are atomic (write `Tasks.md.tmp`, rename). A `sync.Mutex` serializes all operations.

- [ ] **Step 1: Write failing tests** with a temp projects root holding `Orca/` and `Sandman/`:
  - `TestAddUnknownProjectGoesToInbox`: `Add("Nope", Inbox, "x")` creates `_Inbox/Tasks.md`; task `Project=="_Inbox"`.
  - `TestListAcrossProjects`: tasks from two files, each with its project.
  - `TestOpsByID`: `Move`/`SetDone`/`Delete` find the task in whichever file holds it; `onWrite` received that file's path.
  - `TestListAssignsIDs`: a hand-written `- [ ] manual` gets an id on `List()` and the file is rewritten.
- [ ] **Step 2: Run** `go test ./internal/tasks/` — Expected: FAIL.
- [ ] **Step 3: Implement** `store.go`.
- [ ] **Step 4: Run** `go test ./internal/tasks/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): task store`

---

### Task 4: Ollama client

**Files:**
- Create: `orcad/internal/llm/ollama.go`
- Test: `orcad/internal/llm/ollama_test.go`

**Interfaces:**
- Produces:
  - `type Client struct { URL, Model string; HTTP *http.Client }` (timeout 60 s).
  - `type Extracted struct { Text string "json:text"; Project string "json:project" }`
  - `func (c *Client) ExtractTasks(ctx context.Context, logText string, existing []string, projects []string) ([]Extracted, error)`
  - `func (c *Client) BuildPrompt(ctx context.Context, taskText, projectStatus string) (string, error)`
- Both call `POST {URL}/api/chat` with `"stream": false`. `ExtractTasks` sets `"format"` to the JSON schema `{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"object","properties":{"text":{"type":"string"},"project":{"type":"string"}},"required":["text","project"]}}},"required":["tasks"]}` and parses `message.content` as `{"tasks":[...]}`. System prompts are the builder's; the extraction one must say: actionable tasks only, exclude anything in `existing`, `project` must be one of `projects` or `""`.
- Non-200, transport error, or unparseable content returns a non-nil error.

- [ ] **Step 1: Write failing tests** with `httptest.Server`: `TestExtractParses` (server returns `{"message":{"content":"{\"tasks\":[{\"text\":\"Update GenICam XML registers\",\"project\":\"Orca\"}]}"}}`, result has 1 item; request body has `"stream":false` and the model name), `TestExtractMalformed` (content `not json` gives error), `TestExtractDown` (closed server gives error), `TestBuildPrompt` (returns content string).
- [ ] **Step 2: Run** `go test ./internal/llm/` — Expected: FAIL.
- [ ] **Step 3: Implement** `ollama.go`.
- [ ] **Step 4: Run** `go test ./internal/llm/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): ollama client`

---

### Task 5: Session-log scanner

**Files:**
- Create: `orcad/internal/extract/scanner.go`
- Test: `orcad/internal/extract/scanner_test.go`

**Interfaces:**
- Consumes: `tasks.Store` (`List`, `Add`, `Projects`), `llm.Client.ExtractTasks` via the interface below.
- Produces:
  - `type Extractor interface { ExtractTasks(ctx context.Context, logText string, existing, projects []string) ([]llm.Extracted, error) }`
  - `type Scanner struct`; `func NewScanner(store *tasks.Store, ex Extractor, statePath string) *Scanner`
  - `func (s *Scanner) Scan(ctx context.Context, logPath string) (added int, err error)`
- State: `statePath` JSON `{ "<abs log path>": <bytes processed> }`. New text = bytes after the offset; if the file is shorter than the offset, the whole file is new.
- Steps inside `Scan`: (1) regex `^\s*- \[ \] (.+)$` lines in new text become tasks; project = text before `:` in the nearest preceding `## ` heading if it is in `Projects()`, else `_Inbox`. (2) Remaining new text (checkbox lines removed) goes to `ExtractTasks` with `existing` = texts of all current tasks. (3) Dedupe both against existing task texts (case-insensitive, trimmed). (4) Add all to section `Inbox`. (5) Advance offset only if steps 2–4 succeeded; if the extractor errors, regex tasks are still added but the offset is not advanced.
- Rerunning after an extractor error must not duplicate the regex tasks (step 3 covers it).

- [ ] **Step 1: Write failing tests** with a fake Extractor and a temp vault:
  - `TestRegexTasksUseHeadingProject`: log `## Orca: stuff\n- [ ] Write protocol doc\n` adds task to `Orca` Inbox.
  - `TestOnlyNewTextScanned`: scanning twice after appending one line calls the extractor with only the appended text.
  - `TestExtractorErrorKeepsOffset` (Review Focus 2): extractor returns error; regex tasks added; second scan with a working extractor receives the same text again; no duplicate regex task.
  - `TestDedupe`: extractor returns a task whose text matches an existing one (different case) — not added.
  - `TestTruncatedLogRescanned`: file rewritten shorter, whole file is scanned.
- [ ] **Step 2: Run** `go test ./internal/extract/` — Expected: FAIL.
- [ ] **Step 3: Implement** `scanner.go`.
- [ ] **Step 4: Run** `go test ./internal/extract/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): session-log scanner`

---

### Task 6: Vault git sync

**Files:**
- Create: `orcad/internal/vaultgit/sync.go`
- Test: `orcad/internal/vaultgit/sync_test.go`

**Interfaces:**
- Produces:
  - `type Status struct { OK bool; Message string }`
  - `func New(repo string, delay time.Duration, onStatus func(Status)) *Syncer` (daemon uses `delay = 5*time.Second`)
  - `func (s *Syncer) Changed(path string)` — records the path, (re)starts the delay timer.
  - `func (s *Syncer) Flush() error` — runs immediately: `git pull --rebase --autostash`, `git add -- <paths>`, `git commit -m "orca: update tasks"` (skip if nothing staged), `git push origin HEAD:main`.
  - After a failure, `Changed` keeps recording paths but does not sync until `Resume()`; `onStatus` gets `OK:false` with git's last stderr line. On a failed rebase it runs `git rebase --abort`.
  - `func (s *Syncer) Resume()`
- Only `git` via `exec.Command`, with `-C repo`.

- [ ] **Step 1: Write failing tests** using temp repos (bare `origin` + two clones):
  - `TestFlushCommitsAndPushes`: change `10_Projects/Orca/Tasks.md` in clone A, `Changed` + `Flush`; clone B pulls and sees it; only that file in the commit.
  - `TestConflictPausesSync` (Review Focus 3): A and B edit the same line; B pushes first; A's `Flush` returns error, `onStatus` got `OK:false`, A's working file still has A's text, no `rebase` in progress (`.git/rebase-merge` absent), and origin is unchanged by A.
  - `TestDebounce`: three `Changed` calls within the delay give one commit.
- [ ] **Step 2: Run** `go test ./internal/vaultgit/` — Expected: FAIL.
- [ ] **Step 3: Implement** `sync.go`.
- [ ] **Step 4: Run** `go test ./internal/vaultgit/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): vault git sync`

---

### Task 7: Session runner

**Files:**
- Create: `orcad/internal/session/runner.go`
- Test: `orcad/internal/session/runner_test.go`

**Interfaces:**
- Produces:
  - `type State string`: `Queued`, `Running`, `NeedsYou`, `Finished`, `Failed`.
  - `type Mode string`: `Ask="ask"`, `Auto="auto"`.
  - `type Session struct { TaskID, Project, Dir, SessionID string; Mode Mode; State State; LastLine, Result string; IsError bool }`
  - `type Runner struct { Cmd func(dir string, args []string) *exec.Cmd; TranscriptDir string; OnUpdate func(Session) }`
  - `func (r *Runner) Start(taskID, project, dir, prompt string, mode Mode, allowed []string, mcpConfigPath string) (Session, error)` — generates the session UUID, queues if the project already has a running session, else spawns.
  - `func (r *Runner) Get(taskID string) (Session, bool)`, `func (r *Runner) SetNeedsYou(taskID string, on bool)`
  - `func TranscriptPath(dir, taskID string) string` — `<dir>/<taskID>.jsonl`.
- Args (exact): `-p --output-format stream-json --verbose --session-id <uuid> --mcp-config <mcpConfigPath> --permission-prompt-tool mcp__orca__approve` plus for `ask`: `--permission-mode default`; for `auto`: `--permission-mode acceptEdits --allowedTools <comma-joined allowed>`. Prompt goes on stdin (avoids Windows quoting limits). Working dir = `dir`. Env adds `ORCA_TASK_ID=<taskID>` (read by `orcad mcp-permission`).
- Stream: each stdout line is appended raw to the transcript. Parse `type`: `assistant` text content updates `LastLine` (first 120 chars); `result` sets `Result` from `result` (first line, 120 chars) and `IsError` from `is_error`. Process exit: `Finished` if a `result` event arrived and `is_error` false, else `Failed` with `Result` = stderr last line or `exit code N` or `no result event`. Then start the next queued task for that project.
- Default `Cmd` is `exec.Command(settings.ClaudePath, args...)` with `cmd.Dir = dir`.

- [ ] **Step 1: Write failing tests** using the Go helper-process pattern (`Cmd` re-runs the test binary with `-test.run=TestHelperProcess` and an env var selecting the fake behavior):
  - `TestArgsAskAndAuto`: captured args match the exact lists above; prompt read from stdin equals the given prompt.
  - `TestStreamToFinished`: fake prints an `assistant` line then `{"type":"result","subtype":"success","is_error":false,"result":"Done.\nmore"}`; final state `Finished`, `Result=="Done."`; transcript has both lines.
  - `TestFailures` (Review Focus 4): fake exits 1 with stderr `boom` gives `Failed`, `Result=="boom"`; fake exits 0 with no result gives `Failed`, `Result=="no result event"`; `Cmd` pointing at a missing binary gives `Start` error-free but state `Failed` with the exec error.
  - `TestQueuePerProject`: two starts on the same project — second is `Queued` until the first ends, then `Running`; a start on another project runs at once.
- [ ] **Step 2: Run** `go test ./internal/session/` — Expected: FAIL.
- [ ] **Step 3: Implement** `runner.go`.
- [ ] **Step 4: Run** `go test ./internal/session/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): session runner`

---

### Task 8: Permission broker and MCP tool

**Files:**
- Create: `orcad/internal/permission/broker.go`, `orcad/internal/permission/mcp.go`
- Test: `orcad/internal/permission/broker_test.go`, `orcad/internal/permission/mcp_test.go`

**Interfaces:**
- Produces:
  - `type Request struct { ID, TaskID, ToolName string; Input json.RawMessage }`
  - `type Answer struct { Allow bool; Message string }`
  - `func NewBroker(onRequest func(Request)) *Broker`
  - `func (b *Broker) Ask(ctx context.Context, taskID, tool string, input json.RawMessage) Answer` — blocks until answered or ctx done (ctx done gives deny, `"cancelled"`).
  - `func (b *Broker) Answer(id string, a Answer) error`, `func (b *Broker) Pending() []Request`
  - `func ServeMCP(in io.Reader, out io.Writer, ask func(tool string, input json.RawMessage) Answer) error` — newline-delimited JSON-RPC 2.0 over stdio. Handles `initialize` (protocolVersion echoed, `capabilities: {"tools":{}}`, serverInfo `orca`), `notifications/initialized` (no reply), `tools/list` (one tool `approve`, inputSchema object with `tool_name` string, `input` object, `tool_use_id` string), `tools/call` for `approve`: returns `{"content":[{"type":"text","text":<json>}]}` where `<json>` is `{"behavior":"allow","updatedInput":<input>}` or `{"behavior":"deny","message":<msg>}`. Unknown methods return JSON-RPC error `-32601`.

- [ ] **Step 1: Write failing tests**
  - `TestBrokerAskAnswer`: `Ask` in a goroutine; `onRequest` fired; `Pending()` has it; `Answer(id, allow)` unblocks with allow; `Pending()` empty after.
  - `TestBrokerCancel`: ctx cancel gives deny.
  - `TestMCPFlow`: feed `initialize`, `tools/list`, `tools/call` lines; assert the three responses, including exact allow JSON with `updatedInput` equal to the input, and the deny shape when `ask` denies.
- [ ] **Step 2: Run** `go test ./internal/permission/` — Expected: FAIL.
- [ ] **Step 3: Implement** both files.
- [ ] **Step 4: Run** `go test ./internal/permission/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(orcad): permission broker and MCP tool`

---

### Task 9: IPC server and protocol

**Files:**
- Create: `orcad/internal/ipc/listen_windows.go` (`//go:build windows`), `orcad/internal/ipc/listen_unix.go` (`//go:build !windows`), `orcad/internal/ipc/server.go`, `docs/protocol.md`
- Test: `orcad/internal/ipc/server_test.go`

**Interfaces:**
- Produces:
  - `func Listen() (net.Listener, string, error)` — Windows: `winio.ListenPipe(\\.\pipe\orcad-<user>, &winio.PipeConfig{SecurityDescriptor: <SDDL granting only the current user SID>})`; Unix: socket at `config.Dir()/orcad.sock`, removed first if stale, chmod 0600. Returns the address.
  - `func Dial() (net.Conn, error)` — client side (used by `mcp-permission` and `tail`).
  - `type Handler func(op string, args json.RawMessage) (any, error)`
  - `type Server struct`; `func NewServer(h Handler, onConnect func() []Event) *Server`; `func (s *Server) Serve(l net.Listener) error`; `func (s *Server) Broadcast(e Event)`
  - `type Event struct { Event string "json:event"; Data any "json:data" }`
- Wire format (also written to `docs/protocol.md`, which is the contract the UI plan uses): one JSON object per line. Request `{"id":1,"op":"tasks.list","args":{}}`; reply `{"id":1,"ok":true,"result":...}` or `{"id":1,"ok":false,"error":"..."}`; event `{"event":"tasks.changed","data":...}`.
- Ops (args → result): `tasks.list` → `[Task+session]`; `task.move {id,section}`; `task.delete {id}`; `task.done {id,done}` (result summary taken from the session); `task.prompt {id}` → `{prompt, mode, skip_picker}`; `task.start {id,prompt,mode}`; `task.open {id}` (running → `tail` view, finished → `claude --resume`); `project.setFolder {project,folder}`; `permission.answer {id,allow,message}`; `permission.request {task_id,tool_name,input}` → `{allow,message}` (used by `mcp-permission`; blocks); `settings.get`; `settings.set {settings}`; `sync.resume`.
- Events: `tasks.changed`, `session.updated {Session}`, `permission.requested {Request}`, `sync.status {ok,message}`, `project.needsFolder {task_id,project}`.
- `onConnect` events are sent to each new connection first; the daemon uses it to resend every pending permission request.

- [ ] **Step 1: Write failing tests** (on a `net.Pipe`/loopback listener, not the OS socket):
  - `TestRequestReply`: handler echo; reply has matching `id`, `ok:true`.
  - `TestErrorReply`: handler error gives `ok:false` with message.
  - `TestBroadcast`: two clients both receive an event.
  - `TestReconnectReplaysPending` (Review Focus 5): `onConnect` returns a `permission.requested` event; a client connecting after a disconnect receives it first.
  - `TestListenDial` (real OS listener): `Listen` then `Dial` round-trips one request.
- [ ] **Step 2: Run** `go test ./internal/ipc/` — Expected: FAIL.
- [ ] **Step 3: Implement** files and write `docs/protocol.md` from the lists above with one example per op and event.
- [ ] **Step 4: Run** `go test ./internal/ipc/` and `GOOS=darwin go vet ./...` — Expected: PASS, vet clean.
- [ ] **Step 5: Commit** `feat(orcad): IPC server and protocol`

---

### Task 10: Daemon wiring and commands

**Files:**
- Create: `orcad/internal/daemon/daemon.go`, `orcad/cmd/orcad/main.go`
- Test: `orcad/internal/daemon/daemon_test.go`

**Interfaces:**
- Consumes: everything above.
- Produces: `func Run(ctx context.Context, s config.Settings, dir string) error`; binary `orcad` with:
  - `orcad serve` (default): load settings, write `<dir>/mcp.json` = `{"mcpServers":{"orca":{"command":"<abs orcad path>","args":["mcp-permission"]}}}`, listen, watch, serve.
  - `orcad mcp-permission`: `ServeMCP` on stdin/stdout; `ask` dials the daemon and sends `permission.request` with `task_id` from env `ORCA_TASK_ID` (runner sets it on the claude process).
  - `orcad tail <task-id>`: prints the transcript as readable lines (assistant text, tool names, final result), follows the file until a `result` line, then waits for Enter.
- Wiring rules:
  - fsnotify on `<vault>/<SessionsDir>` (`*-log.md` → `Scanner.Scan`) and `<vault>/<ProjectsDir>/*/Tasks.md` (→ `tasks.changed`), each debounced 500 ms. Scan all logs once at start.
  - Store `onWrite` → `Syncer.Changed` when `GitSync`; `Syncer` status → `sync.status`.
  - `task.prompt`: `BuildPrompt(task.Text, <project>/_Project_Status.md contents or "")`; on error returns the raw task text.
  - `task.start`: `RepoFor(project)`; if not ok, broadcast `project.needsFolder` and return error `needs folder`. Else `Runner.Start`, then `Store.SetSession`.
  - Broker `onRequest` → `Runner.SetNeedsYou(true)` + `permission.requested`; on answer → `SetNeedsYou(false)`.
  - `task.done {done:true}` writes `Store.SetDone(id, true, session.Result)`.
  - `task.open`: running → `wt.exe -d <dir> <orcad> tail <id>`; finished → `wt.exe -d <dir> <claude> --resume <session-id>`. On non-Windows return error `not supported` (Mac UI comes later).

- [ ] **Step 1: Write failing tests** (temp vault, fake extractor, fake claude via `Runner.Cmd`, in-process server on a loopback listener):
  - `TestLogSaveAddsInboxTask`: writing a session log with `- [ ] X` under `## Orca: y` produces a `tasks.changed` event and `tasks.list` contains X in `Orca`/`Inbox`.
  - `TestStartNeedsFolder`: project with no repo gives `project.needsFolder` and error; after `project.setFolder`, start succeeds.
  - `TestStartToDone`: start → `session.updated` Running → Finished; `task.done` writes `- [x]` and `  - Result: Done.` into `Tasks.md`.
  - `TestPermissionRoundTrip`: a `permission.request` from a second client produces `permission.requested` on the UI client and `NeedsYou`; `permission.answer` allow unblocks it with allow.
- [ ] **Step 2: Run** `go test ./internal/daemon/` — Expected: FAIL.
- [ ] **Step 3: Implement** `daemon.go` and `main.go`.
- [ ] **Step 4: Run** `go test ./...` — Expected: all PASS. Then `go build -o bin/orcad.exe ./cmd/orcad` and `GOOS=darwin go build ./...` — Expected: both build.
- [ ] **Step 5: Manual end-to-end check against the real CLI** (temp project folder with a git repo):
  1. Start `bin/orcad.exe serve` with settings pointing at a scratch copy of a vault.
  2. With a small NDJSON client (`go run ./cmd/orcad` is not a client; use PowerShell or a 20-line Go test client), `task.start` a task `Create hello.txt containing hi` in `ask` mode.
  3. Expected: a `permission.requested` event for `Write`; answer allow; `session.updated` reaches `Finished`; `hello.txt` exists; transcript in `<dir>/sessions/`.
  4. `task.open` while running opens Windows Terminal with the tail view; after finishing it opens `claude --resume`.
  Record any difference in CLI behavior (flag names, event shapes) in `docs/protocol.md` and fix before committing.
- [ ] **Step 6: Commit** `feat(orcad): daemon wiring and commands`
